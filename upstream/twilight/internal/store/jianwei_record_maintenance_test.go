package store

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestJianweiRecordsDeleteWithRevisionAndProtectActiveState(t *testing.T) {
	s, _, _ := retentionFixture(t)
	for _, status := range []string{"success", "success", "running"} {
		if err := s.AddSchedulerRun(SchedulerRun{JobID: "record-job", Status: status, StartedAt: time.Now().Unix()}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.MaintenanceRecords("scheduler")
	if err != nil {
		t.Fatal(err)
	}
	deleted := false
	for _, r := range rows {
		if r.Deletable {
			if err = s.DeleteMaintenanceRecord("scheduler", r.ID, "stale"); err != ErrConflict {
				t.Fatal(err)
			}
			if err = s.DeleteMaintenanceRecord("scheduler", r.ID, r.Revision); err != nil {
				t.Fatal(err)
			}
			deleted = true
		} else if err = s.DeleteMaintenanceRecord("scheduler", r.ID, r.Revision); err != ErrConflict {
			t.Fatal("protected run deleted", err)
		}
	}
	if !deleted {
		t.Fatal("no deletable historical run")
	}
	d := ConsoleDraft{ID: "record-draft", Module: "overview", Expected: strings.Repeat("a", 64), Reason: "fixture"}
	if err = s.SaveConsoleDraft(d); err != nil {
		t.Fatal(err)
	}
	rows, _ = s.MaintenanceRecords("drafts")
	r := rows[0]
	if err = s.TransitionConsoleDraft(d.ID, 1, "draft", "applying", "", ""); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteMaintenanceRecord("drafts", r.ID, r.Revision); err != ErrConflict {
		t.Fatal("stale draft deleted", err)
	}
	rows, _ = s.MaintenanceRecords("drafts")
	if rows[0].Deletable {
		t.Fatal("applying draft deletable")
	}
}

func TestJianweiOrderRecordRemovalRetainsFinancialFacts(t *testing.T) {
	s, _, _ := retentionFixture(t)
	s.mu.Lock()
	err := s.mutateAndSaveLocked(func() error {
		s.state.ShopOrders["closed"] = ShopOrder{ID: "closed", Status: "refunded", Revision: 2, ReceivedCents: 1999, ReceiptHash: "receipt-proof", CodeKey: "issued-key"}
		s.state.ShopOrders["active"] = ShopOrder{ID: "active", Status: "review", Revision: 1}
		return nil
	})
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := s.MaintenanceRecords("orders")
	for _, r := range rows {
		if r.ID == "closed" {
			if err = s.DeleteMaintenanceRecord("orders", r.ID, r.Revision); err != nil {
				t.Fatal(err)
			}
		} else if r.ID == "active" {
			if err = s.DeleteMaintenanceRecord("orders", r.ID, r.Revision); err != ErrConflict {
				t.Fatal(err)
			}
		}
	}
	r, found := s.ShopOrder("closed")
	if !found || r.AdminArchivedAt == 0 || r.ReceivedCents != 1999 || r.ReceiptHash != "receipt-proof" || r.CodeKey != "issued-key" {
		t.Fatal("financial facts changed", r)
	}
}
func TestJianweiMaintenanceReadsAndDeletesDedicatedQueueWithoutErasingCheckpoints(t *testing.T) {
	s, _, _ := retentionFixture(t)
	job := "maintenance-real-queue"
	activeJob := "maintenance-cancelling-queue"
	defer s.db.Exec(`DELETE FROM twilight_job_runs WHERE job_id IN ($1,$2)`, job, activeJob)
	ids := []int64{}
	for i, kind := range []string{"auto", "manual", "auto", "manual"} {
		data, _ := json.Marshal(SchedulerRun{JobID: job, Status: "success", Type: kind, Trigger: kind, StartedAt: time.Now().Unix() + int64(i), Logs: []string{"private-log-must-not-be-listed"}, Summary: map[string]any{"fixture": "private"}})
		var id int64
		if err := s.db.QueryRow(`INSERT INTO twilight_job_runs(job_id,status,created_at,payload) VALUES($1,'success',$2,$3::jsonb) RETURNING id`, job, time.Now().Unix(), string(data)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	data, _ := json.Marshal(SchedulerRun{JobID: activeJob, Type: "manual", StartedAt: time.Now().Unix()})
	if _, err := s.db.Exec(`INSERT INTO twilight_job_runs(job_id,status,created_at,payload) VALUES($1,'cancel_requested',$2,$3::jsonb)`, activeJob, time.Now().Unix(), string(data)); err != nil {
		t.Fatal(err)
	}
	rows, err := s.MaintenanceRecords("scheduler")
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(rows)
	if strings.Contains(string(encoded), "private-log") {
		t.Fatal("queue payload exposed")
	}
	seen := 0
	for _, r := range rows {
		if r.Title != job && r.Title != activeJob {
			continue
		}
		seen++
		can := r.ID == strconv.FormatInt(ids[0], 10) || r.ID == strconv.FormatInt(ids[1], 10)
		if r.Deletable != can {
			t.Fatal("wrong queue protection", r)
		}
		if can {
			if err = s.DeleteMaintenanceRecord("scheduler", r.ID, "stale"); err != ErrConflict {
				t.Fatal(err)
			}
			if err = s.DeleteMaintenanceRecord("scheduler", r.ID, r.Revision); err != nil {
				t.Fatal(err)
			}
			var count int
			if err = s.db.QueryRow(`SELECT count(*) FROM twilight_job_runs WHERE id=$1`, r.ID).Scan(&count); err != nil || count != 0 {
				t.Fatal("queue receipt not deleted", count, err)
			}
		} else if err = s.DeleteMaintenanceRecord("scheduler", r.ID, r.Revision); err != ErrConflict {
			t.Fatal("checkpoint or active cancellation removed", err)
		}
	}
	if seen != 5 {
		t.Fatal("dedicated queue missing", seen)
	}
}
