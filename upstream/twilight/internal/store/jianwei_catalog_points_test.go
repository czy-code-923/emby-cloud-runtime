package store

import (
	"strings"
	"testing"
	"time"
)

func TestJianweiCatalogIdentityPointsListingAndPurpose(t *testing.T) {
	s, u, cfg := shopFixture(t, -1)
	now := time.Now().Unix()
	items := s.Services().Items
	items[0].Enabled = true
	items[0].RegisterEnabled = true
	items[0].RenewEnabled = true
	items[0].LibraryIDs = []string{"music"}
	items[0].Lines = []string{"https://music.test"}
	if e := s.SaveServices(items, 0); e != nil {
		t.Fatal(e)
	}
	reg := ShopProduct{ID: "music-open", ServiceID: "music", Name: "音乐注册月卡", Kind: 1, Days: 30, Stock: -1, PointsEnabled: true, PointsPrice: 100}
	ren := reg
	ren.ID = "music-renew"
	ren.Name = "音乐续期季卡"
	ren.Kind = 2
	ren.Days = 90
	ren.PointsPrice = 250
	white := ShopProduct{ID: "white-permanent", Name: "永久白名单注册码", Kind: 3, WhitelistAction: "register", Days: -1, Stock: -1, PointsEnabled: true, PointsPrice: 999}
	cfg.Products = append(cfg.Products, reg, ren, white)
	if e := s.SaveShopConfiguration(cfg, cfg.Revision); e != nil {
		t.Fatal(e)
	}
	if e := s.AdjustWallet(u.UID, 1, 0, "catalog-initial-credit", "credit", "fixture", 2000); e != nil {
		t.Fatal(e)
	}
	if _, _, e := s.CatalogPointsProduct(u, "catalog-music-renew", now); e == nil {
		t.Fatal("renewal listed to a new identity")
	}
	key := strings.Repeat("A", 64)
	previewRevision := s.ShopConfiguration().Revision
	changed := s.ShopConfiguration()
	if e := s.SaveShopConfiguration(changed, changed.Revision); e != nil {
		t.Fatal(e)
	}
	balanceBefore := s.Wallet(u.UID).Available
	if _, e := s.CreatePointsOrderWithCapacity(u.UID, "catalog-stale-preview", "catalog-music-open", "catalog-stale-request", strings.Repeat("Z", 64), "cipher", now, 10, false, 100, 30, int(previewRevision)); e == nil || s.Wallet(u.UID).Available != balanceBefore {
		t.Fatal("stale identity preview accepted or debited")
	}

	o, e := s.CreatePointsOrderWithCapacity(u.UID, "catalog-open-order1", "catalog-music-open", "catalog-request-key1", key, "fixture-cipher", now, 10, false, 100, 30, int(s.ShopConfiguration().Revision))
	if e != nil {
		t.Fatal(e)
	}
	rc, _ := s.RegCode(key)
	if o.Product.Kind != 1 || o.Product.ServiceID != "music" || o.Product.CatalogID != "music-open" || rc.ServiceID != "music" || rc.TargetUID != u.UID || s.Wallet(u.UID).Available != 1900 {
		t.Fatal("wrong identity/card/wallet")
	}
	u, e = s.ConsumeServiceCode(u.UID, u.TelegramID, key, now)
	if e != nil {
		t.Fatal(e)
	}
	if !u.MainMembershipMissing || s.ServiceGrants(u.UID)["music"] != now+30*86400 {
		t.Fatal("music card granted ordinary membership")
	}
	u, _, e = s.BindUserEmbyAtomicWithUpdate(u.UID, "catalog-listener", "listener", false, func(v *User, _ User) error { v.PendingEmby = false; v.PendingServiceID = ""; return nil })
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.CatalogPointsProduct(u, "catalog-music-open", now); e == nil {
		t.Fatal("initial card listed to an existing identity")
	}
	o, e = s.CreatePointsOrderWithCapacity(u.UID, "catalog-renew-order1", "catalog-music-renew", "catalog-request-key2", strings.Repeat("B", 64), "fixture-cipher", now, 10, false, 250, 90, int(s.ShopConfiguration().Revision))
	if e != nil {
		t.Fatal(e)
	}
	if o.Product.Kind != 2 || o.Product.Days != 90 {
		t.Fatal("renewal product lost purpose")
	}
	cfg = s.ShopConfiguration()
	for i := range cfg.Products {
		if cfg.Products[i].ID == "music-renew" {
			cfg.Products[i].PointsEnabled = false
		}
	}
	if e = s.SaveShopConfiguration(cfg, cfg.Revision); e != nil {
		t.Fatal(e)
	}
	balance := s.Wallet(u.UID).Available
	if _, e = s.CreatePointsOrderWithCapacity(u.UID, "catalog-renew-order2", "catalog-music-renew", "catalog-request-key3", strings.Repeat("C", 64), "fixture-cipher", now, 10, false, 250, 90, int(s.ShopConfiguration().Revision)); e == nil || s.Wallet(u.UID).Available != balance {
		t.Fatal("unlisted points card was sold or debited")
	}
	o, e = s.CreatePointsOrderWithCapacity(u.UID, "catalog-white-order1", "catalog-white-permanent", "catalog-white-key11", strings.Repeat("D", 64), "fixture-cipher", now, 10, false, 999, -1, int(s.ShopConfiguration().Revision))
	if e != nil {
		t.Fatal(e)
	}
	rc, _ = s.RegCode(o.CodeKey)
	if rc.Type != 3 || rc.WhitelistAction != "register" || rc.Days != -1 || rc.ServiceID != "" {
		t.Fatal("white code lost permanent or purpose boundary")
	}
	_, _, e = s.ConsumeRegCodeAndUpdateUser(o.CodeKey, u.UID, u.TelegramID, func(v *User, _ RegCode) error { v.Role = RoleWhitelist; v.WhitelistUntil = 0; return nil })
	if e != nil {
		t.Fatal(e)
	}
	u, _ = s.User(u.UID)
	if _, _, e = s.CatalogPointsProduct(u, "catalog-white-permanent", now); e == nil {
		t.Fatal("permanent white bought itself again")
	}
	if s.ServiceGrants(u.UID)["music"] != now+30*86400 {
		t.Fatal("other identity changed")
	}
}

func TestJianweiCatalogCashAndPointsShareInventory(t *testing.T) {
	for _, cashFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "points-first", true: "cash-first"}[cashFirst], func(t *testing.T) {
			s, u, cfg := shopFixture(t, 1)
			now := time.Now().Unix()
			cfg.Products[0].PointsEnabled = true
			cfg.Products[0].PointsPrice = 100
			if e := s.SaveShopConfiguration(cfg, cfg.Revision); e != nil {
				t.Fatal(e)
			}
			cfg = s.ShopConfiguration()
			if e := s.AdjustWallet(u.UID, 1, 0, "catalog-stock-credit", "credit", "fixture", 1000); e != nil {
				t.Fatal(e)
			}
			cash := func() error {
				_, e := s.CreateShopOrder(u.UID, "catalog-cash-stock1", "registration", "catalog-cash-request1", cfg.Revision, 10, false)
				return e
			}
			points := func() error {
				_, e := s.CreatePointsOrderWithCapacity(u.UID, "catalog-points-stock1", "catalog-registration", "catalog-point-request1", strings.Repeat("S", 64), "cipher", now, 10, false, 100, 30, int(s.ShopConfiguration().Revision))
				return e
			}
			first, second := points, cash
			if cashFirst {
				first, second = cash, points
			}
			if e := first(); e != nil {
				t.Fatal(e)
			}
			before := s.Wallet(u.UID).Available
			if e := second(); e == nil {
				t.Fatal("cross-channel stock oversold")
			}
			if s.Wallet(u.UID).Available != before {
				t.Fatal("failed purchase changed wallet")
			}
		})
	}
}
