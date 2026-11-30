package store

import (
	"reflect"
	"strings"
	"testing"
)

func TestJianweiUnifiedCatalogKeepsCashHistoryAndUsesSharedPointsStock(t *testing.T) {
	s, u, now := retentionFixture(t)
	if e := s.AdjustWallet(u.UID, 1, 0, "unify-credit-existing", "credit", "fixture", 3000); e != nil {
		t.Fatal(e)
	}
	old, e := s.CreatePointsOrder(u.UID, "unify-old-order001", "month", "unify-old-request001", strings.Repeat("a", 64), "fixture", now, 300)
	if e != nil {
		t.Fatal(e)
	}
	cfg := s.ShopConfiguration()
	cfg.Products[1].PriceCents = 1999
	cfg.Products[1].Enabled = true
	if e = s.SaveShopConfiguration(cfg, cfg.Revision); e != nil {
		t.Fatal(e)
	}
	before := s.ShopConfiguration()
	policy := s.RetentionPolicy()
	if e = s.UnifyCommerceCatalog(); e != nil {
		t.Fatal(e)
	}
	cfg = s.ShopConfiguration()
	if !cfg.CatalogUnified || len(cfg.Products) != len(before.Products) || len(cfg.LegacyAliases) != 3 {
		t.Fatal(cfg)
	}
	if cfg.Products[1].PriceCents != 1999 || !cfg.Products[1].Enabled || !reflect.DeepEqual(policy, s.RetentionPolicy()) {
		t.Fatal("cash price or retention changed")
	}
	points := 0
	for _, p := range cfg.Products {
		if p.PointsEnabled {
			points++
		}
	}
	if points != 6 {
		t.Fatal("registration and renewal not paired", points)
	}
	rev := cfg.Revision
	if e = s.UnifyCommerceCatalog(); e != nil || s.ShopConfiguration().Revision != rev {
		t.Fatal("migration repeated", e)
	}
	renewed, e := s.CreatePointsOrder(u.UID, "unify-new-order001", "catalog-"+cfg.LegacyAliases["month"], "unify-new-request001", strings.Repeat("b", 64), "fixture", now, 300, 30, int(rev))
	if e != nil || renewed.Product.CatalogID != cfg.LegacyAliases["month"] {
		t.Fatal(renewed, e)
	}
	for i := range cfg.Products {
		if cfg.Products[i].ID == cfg.LegacyAliases["month"] {
			cfg.Products[i].PointsPrice = 375
			cfg.Products[i].Days = 45
		}
	}
	if e = s.SaveShopConfiguration(cfg, cfg.Revision); e != nil {
		t.Fatal(e)
	}
	cfg = s.ShopConfiguration()
	if _, e = s.CreatePointsOrder(u.UID, "unify-stale-order01", "month", "unify-stale-request1", strings.Repeat("c", 64), "fixture", now, 300, 30, int(rev)); e != ErrConflict {
		t.Fatal("old alias bypassed price revision", e)
	}
	aliased, e := s.CreatePointsOrder(u.UID, "unify-alias-order01", "month", "unify-alias-request1", strings.Repeat("d", 64), "fixture", now, 375, 45, int(cfg.Revision))
	if e != nil || aliased.Product.CatalogID != cfg.LegacyAliases["month"] || aliased.Product.Days != 45 {
		t.Fatal(aliased, e)
	}
	snapshot, _ := s.ShopOrder(old.ID)
	if !reflect.DeepEqual(snapshot, old) {
		t.Fatal("historical order rewritten")
	}
	if _, e = s.RetentionPreview(u.UID, "month", "unify-direct-retention", now); e == nil {
		t.Fatal("retired direct purchase bypassed shared catalog")
	}
	fresh, e := s.CreateUser(User{Username: "unify-new-member", Active: true, Role: RoleNormal, ExpiredAt: -1})
	if e != nil {
		t.Fatal(e)
	}
	financeRevision, _, _, _, _ := s.FinanceOverview()
	if e = s.AdjustWallet(fresh.UID, 1, financeRevision, "unify-credit-newmember", "credit", "fixture", 500); e != nil {
		t.Fatal(e)
	}
	var registration ShopProduct
	for _, p := range cfg.Products {
		if p.ServiceID == "" && p.Kind == 1 && p.Days == 30 {
			registration = p
			break
		}
	}
	opening, e := s.CreatePointsOrder(fresh.UID, "unify-open-order01", "catalog-"+registration.ID, "unify-open-request01", strings.Repeat("e", 64), "fixture", now, registration.PointsPrice, registration.Days, int(cfg.Revision))
	if e != nil || opening.Product.Kind != 1 || opening.Product.ServiceID != "" {
		t.Fatal("registration got renewal rights", opening, e)
	}
	code, _ := s.RegCode(strings.Repeat("e", 64))
	if code.Type != 1 || code.Days != 30 || code.TargetUID != fresh.UID {
		t.Fatal(code)
	}
}
