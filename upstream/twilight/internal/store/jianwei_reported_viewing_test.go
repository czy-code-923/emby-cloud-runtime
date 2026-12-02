package store

import (
	"github.com/prejudice-studio/twilight/internal/retention"
	"testing"
)

func TestJianweiReportedViewingUnionsNativeSamplesAndRejectsSeekPauseGap(t *testing.T) {
	s, u, now := retentionFixture(t)
	report := PlaybackReport{UID: u.UID, Device: "device", Item: "movie", Session: "session", Kind: "movie"}
	send := func(at, pos int64, paused bool) {
		t.Helper()
		report.Position = pos
		report.Paused = paused
		if err := s.ObservePlaybackReport(report, now+at); err != nil {
			t.Fatal(err)
		}
	}
	send(0, 0, false)
	send(30, 30, false)
	if err := s.ObserveRetention([]RetentionObservation{{UID: u.UID, Session: "native", Item: "movie", Position: 0, Playing: true}}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.ObserveRetention([]RetentionObservation{{UID: u.UID, Session: "native", Item: "movie", Position: 30, Playing: true}}, now+30); err != nil {
		t.Fatal(err)
	}
	send(30, 30, false)
	send(40, 40, true)
	send(60, 40, false)
	send(90, 70, false)
	send(120, 99999, false)
	send(220, 100099, false)
	v, _ := s.MemberViewing(u.UID, now+220)
	if v.Seconds != 70 || v.LastWatchedAt != now+90 {
		t.Fatal("duplicate/native overlap, pause, seek or gap inflated viewing", v)
	}
	other, e := s.CreateUser(User{Username: "other-reported-viewer", Role: RoleNormal, Active: true, EmbyID: "other", ExpiredAt: now + 86400})
	if e != nil {
		t.Fatal(e)
	}
	v, _ = s.MemberViewing(other.UID, now+220)
	if v.Seconds != 0 || v.LastWatchedAt != 0 {
		t.Fatal("viewer isolation failed")
	}
	report.Kind = "audio"
	if s.ObservePlaybackReport(report, now+250) != ErrInvalid {
		t.Fatal("audio counted towards movie retention")
	}
}
func TestJianweiRetentionPaidExemptionAndAdminAdjustmentUseSameWindow(t *testing.T) {
	s, u, now := retentionFixture(t)
	_, e := s.UpdateUser(u.UID, func(v *User) error { v.ExpiredAt = now + 60*retention.Day; return nil })
	if e != nil {
		t.Fatal(e)
	}
	v, _ := s.RetentionView(u.UID, now)
	if v.Status != "paid_exempt" || v.RequiresRetention || v.AdminAdjustable || v.Selectable {
		t.Fatal("paid user forced into retention", v)
	}
	if s.AdminRetentionMode(u.UID, "B", now) != retention.ErrUnavailable {
		t.Fatal("admin bypassed paid exemption")
	}
	later := now + 31*retention.Day
	if err := s.AdminRetentionMode(u.UID, "B", later); err != nil {
		t.Fatal(err)
	}
	v, _ = s.RetentionView(u.UID, later)
	if !v.RequiresRetention || !v.AdminAdjustable || v.Selectable || !v.ChoiceLocked || v.Status != "participating" {
		t.Fatal("locked window mislabeled exempt", v)
	}
	_, e = s.UpdateUser(u.UID, func(v *User) error { v.ExpiredAt += 90 * retention.Day; return nil })
	if e != nil {
		t.Fatal(e)
	}
	v, _ = s.RetentionView(u.UID, later)
	if v.RequiresRetention || v.Member.Member.Participation || v.Member.Member.Mode != "" {
		t.Fatal("renewal retained old authorization", v)
	}
}
