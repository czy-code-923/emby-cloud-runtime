package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"
)

type MaintenanceRecord struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	At        int64  `json:"at"`
	Revision  string `json:"revision"`
	Deletable bool   `json:"deletable"`
}

func recordRevision(v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func (s *Store) MaintenanceRecords(kind string) ([]MaintenanceRecord, error) {
	out := []MaintenanceRecord{}
	if kind == "scheduler" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		queued, err := schedulerMaintenanceRows(ctx, s.db)
		if err != nil {
			return nil, err
		}
		s.mu.RLock()
		legacy := append([]SchedulerRun(nil), s.state.SchedulerRuns...)
		s.mu.RUnlock()
		duplicates := map[int64]bool{}
		for _, r := range legacy {
			duplicates[r.ID] = true
		}
		runs := mergeSchedulerHistory(legacy, queued)
		current := map[int64]bool{}
		for _, r := range queued {
			current[r.ID] = true
		}
		for _, r := range runs {
			at := r.StartedAt
			if at == 0 {
				at = r.CreatedAt
			}
			out = append(out, MaintenanceRecord{strconv.FormatInt(r.ID, 10), r.JobID, r.Status, at, schedulerMaintenanceRevision(r), !schedulerRecordProtected(r, runs) && !(duplicates[r.ID] && current[r.ID])})
		}
	} else if kind == "runtime" {
		rows, _ := s.RuntimeLogs(100, 0)
		for _, r := range rows {
			out = append(out, MaintenanceRecord{strconv.FormatInt(r.ID, 10), r.Level, "stored", r.Time, recordRevision(r.ID), true})
		}
	} else {
		s.mu.RLock()
		defer s.mu.RUnlock()
		switch kind {
		case "orders":
			for _, r := range s.state.ShopOrders {
				status := r.Status
				if r.AdminArchivedAt > 0 {
					status = "archived"
				}
				out = append(out, MaintenanceRecord{r.ID, r.Product.Name, status, r.CreatedAt, recordRevision(r), r.AdminArchivedAt == 0 && orderRecordCanArchive(r)})
			}
		case "scheduler":
			for _, r := range s.state.SchedulerRuns {
				out = append(out, MaintenanceRecord{strconv.FormatInt(r.ID, 10), r.JobID, r.Status, r.StartedAt, recordRevision(r), !schedulerRecordProtected(r, s.state.SchedulerRuns)})
			}
		case "drafts":
			for _, r := range s.state.Console.Drafts {
				out = append(out, MaintenanceRecord{r.ID, r.Reason, r.Status, r.At, recordRevision(r), r.Status != "applying" && r.Status != "applied" && r.Status != "overridden"})
			}
		default:
			return nil, ErrInvalid
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].At == out[j].At {
			return out[i].ID > out[j].ID
		}
		return out[i].At > out[j].At
	})
	if len(out) > 100 {
		out = out[:100]
	}
	return out, nil
}
func (s *Store) DeleteMaintenanceRecord(kind, id, revision string) error {
	if revision == "" {
		return ErrInvalid
	}
	if kind == "scheduler" {
		handled, err := s.deleteQueuedMaintenanceRecord(id, revision)
		if handled || err != nil {
			return err
		}
	}
	if kind == "runtime" {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 {
			return ErrInvalid
		}
		if recordRevision(n) != revision {
			return ErrConflict
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		result, err := s.db.ExecContext(ctx, "DELETE FROM twilight_runtime_logs WHERE id=$1", n)
		if err != nil {
			return err
		}
		count, _ := result.RowsAffected()
		if count == 0 {
			return ErrNotFound
		}
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		switch kind {
		case "orders":
			r, found := s.state.ShopOrders[id]
			if found {
				if recordRevision(r) != revision || r.AdminArchivedAt > 0 || !orderRecordCanArchive(r) {
					return ErrConflict
				}
				r.AdminArchivedAt = time.Now().Unix()
				r.Revision++
				s.state.ShopOrders[id] = r
				return nil
			}
		case "scheduler":
			for i, r := range s.state.SchedulerRuns {
				if strconv.FormatInt(r.ID, 10) == id {
					if schedulerMaintenanceRevision(r) != revision || schedulerRecordProtected(r, s.state.SchedulerRuns) {
						return ErrConflict
					}
					s.state.SchedulerRuns = append(append([]SchedulerRun{}, s.state.SchedulerRuns[:i]...), s.state.SchedulerRuns[i+1:]...)
					return nil
				}
			}
		case "drafts":
			r, found := s.state.Console.Drafts[id]
			if found {
				if recordRevision(r) != revision || r.Status == "applying" || r.Status == "applied" || r.Status == "overridden" {
					return ErrConflict
				}
				delete(s.state.Console.Drafts, id)
				return nil
			}
		default:
			return ErrInvalid
		}
		return ErrNotFound
	})
}

// The newest receipt per job is also the scheduler's cadence checkpoint.
func schedulerRecordProtected(r SchedulerRun, runs []SchedulerRun) bool {
	if SchedulerRunActive(r.Status) {
		return true
	}
	for _, other := range runs {
		if other.JobID == r.JobID && other.ID > r.ID && ((r.Type != "auto" && r.Trigger != "auto") || other.Type == "auto" || other.Trigger == "auto") {
			return false
		}
	}
	return true
}
func orderRecordCanArchive(r ShopOrder) bool {
	return r.Status == "cancelled" || r.Status == "closed_unpaid" || r.Status == "refunded" || r.Status == "redeemed"
}

// Queue history is stored separately from the legacy business-state JSON.
// Read only bounded metadata: logs, parameters and summaries never enter this page.
const schedulerMaintenanceColumns = `id,status,owner,lease_until,heartbeat_at,created_at,payload - 'logs' - 'params' - 'summary'`

func schedulerMaintenanceRevision(r SchedulerRun) string {
	r.Logs = nil
	r.Params = nil
	r.Summary = nil
	return recordRevision(r)
}
func schedulerMaintenanceRows(ctx context.Context, db schedulerQueryer) ([]SchedulerRun, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+schedulerMaintenanceColumns+` FROM twilight_job_runs ORDER BY id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []SchedulerRun{}
	for rows.Next() {
		r, err := scanQueuedRun(rows.Scan)
		if err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
func (s *Store) deleteQueuedMaintenanceRecord(id, revision string) (bool, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 {
		return true, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return true, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, schedulerQueueLock); err != nil {
		return true, err
	}
	r, err := scanQueuedRun(tx.QueryRowContext(ctx, `SELECT `+schedulerMaintenanceColumns+` FROM twilight_job_runs WHERE id=$1 FOR UPDATE`, n).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	// A duplicated migration receipt remains protected instead of resurfacing after deletion.
	var duplicate bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM twilight_state CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(state->'scheduler_runs')='array' THEN state->'scheduler_runs' ELSE '[]'::jsonb END) item(value) WHERE twilight_state.id=1 AND (item.value->>'id')::bigint=$1)`, n).Scan(&duplicate); err != nil {
		return true, err
	}
	if duplicate || SchedulerRunActive(r.Status) || schedulerMaintenanceRevision(r) != revision {
		return true, ErrConflict
	}
	var newer bool
	query := `SELECT EXISTS(SELECT 1 FROM twilight_job_runs WHERE job_id=$1 AND id>$2)`
	if err = tx.QueryRowContext(ctx, query, r.JobID, r.ID).Scan(&newer); err != nil {
		return true, err
	}
	if !newer {
		return true, ErrConflict
	}
	if r.Type == "auto" || r.Trigger == "auto" {
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM twilight_job_runs WHERE job_id=$1 AND id>$2 AND (payload->>'type'='auto' OR payload->>'trigger'='auto'))`, r.JobID, r.ID).Scan(&newer); err != nil {
			return true, err
		}
		if !newer {
			return true, ErrConflict
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM twilight_job_runs WHERE id=$1`, n); err != nil {
		return true, err
	}
	return true, tx.Commit()
}
