package store

import (
	"strings"
	"testing"
)

func TestJianweiLegacyPointsPlansEditableWithoutChangingRetentionOrOldCodes(t *testing.T) {
	s, u, now := retentionFixture(t)
	if e := s.AdjustWallet(u.UID, 1, 0, "plans-fixture-credit1", "credit", "fixture", 2000); e != nil {
		t.Fatal(e)
	}
	q, e := s.RetentionPreview(u.UID, "month", "old-plan-quote", now)
	if e != nil || q.Selection.Cost != 300 {
		t.Fatal(q, e)
	}
	cfg := s.ShopConfiguration()
	if len(cfg.LegacyPointsPlans) != 3 {
		t.Fatal("missing original plans")
	}
	cfg.LegacyPointsPlans[0].Name = "自定义普通续期"
	cfg.LegacyPointsPlans[0].Days = 45
	cfg.LegacyPointsPlans[0].Points = 350
	if e = s.SaveShopConfiguration(cfg, cfg.Revision); e != nil {
		t.Fatal(e)
	}
	if s.RetentionPolicy().Cost != 300 || s.RetentionPolicy().MonthPoints != 300 {
		t.Fatal("editing shop price changed A rules")
	}
	if e = s.RetentionConfirm(u.UID, "old-plan-quote", true, false, 0, now, true); e == nil {
		t.Fatal("stale direct purchase used old pricing")
	}
	q, e = s.RetentionPreview(u.UID, "month", "new-plan-quote", now)
	if e != nil || q.Selection.Cost != 350 || q.CardSeconds != 45*86400 {
		t.Fatal("old entry bypassed edited plan", q, e)
	}
	if _, e = s.CreatePointsOrder(u.UID, "plans-order-stale000", "month", "plans-stale-request1", strings.Repeat("e", 64), "fixture", now, 350); e != ErrConflict {
		t.Fatal("old preview bypassed duration revision", e)
	}
	cfg = s.ShopConfiguration()
	o, e := s.CreatePointsOrder(u.UID, "plans-order-valid000", "month", "plans-valid-request1", strings.Repeat("f", 64), "fixture", now, 350, 45, int(cfg.Revision))
	if e != nil || o.PointsCost != 350 || o.Product.Days != 45 || o.Product.Kind != 2 || o.Product.Name != "自定义普通续期" {
		t.Fatal(o, e)
	}
	// An older settings client omits this field; it must preserve custom plans.
	cfg.LegacyPointsPlans = nil
	if e = s.SaveShopConfiguration(cfg, cfg.Revision); e != nil {
		t.Fatal(e)
	}
	cfg = s.ShopConfiguration()
	if cfg.LegacyPointsPlans[0].Points != 350 {
		t.Fatal("older settings client erased plans")
	}
	cfg.LegacyPointsPlans[0].Enabled = false
	if e = s.SaveShopConfiguration(cfg, cfg.Revision); e != nil {
		t.Fatal(e)
	}
	if _, e = s.RetentionPreview(u.UID, "month", "unlisted-quote", now); e == nil {
		t.Fatal("unlisted plan still available through old entry")
	}
	old, _ := s.ShopOrder(o.ID)
	if old.Product.Days != 45 || old.PointsCost != 350 {
		t.Fatal("listing edit rewrote historical code")
	}
	if _, e = s.UpdateUser(u.UID, func(v *User) error { v.Role = RoleWhitelist; v.WhitelistUntil = now + 86400; return nil }); e != nil {
		t.Fatal(e)
	}
	if _, e = s.CreatePointsOrder(u.UID, "white-points-order01", "quarter", "white-points-request", strings.Repeat("d", 64), "fixture", now, 850, 90, int(s.ShopConfiguration().Revision)); e != ErrEmbyRequired {
		t.Fatal("whitelist bypassed read-only points catalog", e)
	}
}
