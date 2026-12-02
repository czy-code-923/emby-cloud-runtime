package store

import (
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
