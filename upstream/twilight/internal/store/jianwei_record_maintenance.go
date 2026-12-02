package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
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
	if kind == "runtime" {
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
					if recordRevision(r) != revision || schedulerRecordProtected(r, s.state.SchedulerRuns) {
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
	if r.Status == "running" || r.Status == "queued" {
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
