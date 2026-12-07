package store

import (
	"testing"
	"time"
)

func TestJianweiShopSaleBoundaries(t *testing.T) {
	p := ShopProduct{PriceCents: 1000, Sale: ShopSale{Enabled: true, PriceCents: 600, StartsAt: 100, EndsAt: 200}}
	if !validShopSale(p) {
		t.Fatal("valid promotion refused")
	}
	for _, test := range []struct {
		now, price int64
		active     bool
	}{{99, 1000, false}, {100, 600, true}, {199, 600, true}, {200, 1000, false}} {
		got := PriceShopProduct(p, test.now)
		if got.PriceCents != test.price || got.SaleActive != test.active {
			t.Fatalf("boundary %d: %+v", test.now, got)
		}
	}
	if p.PriceCents != 1000 || p.OriginalPriceCents != 0 {
		t.Fatal("pricing mutated catalog")
	}
	for _, sale := range []ShopSale{{Enabled: true, PriceCents: 0, StartsAt: 1, EndsAt: 2}, {Enabled: true, PriceCents: 1000, StartsAt: 1, EndsAt: 2}, {Enabled: true, PriceCents: 100, StartsAt: 2, EndsAt: 1}} {
		p.Sale = sale
		if validShopSale(p) {
			t.Fatal("invalid promotion accepted")
		}
	}
}

func TestJianweiShopSaleQuoteAndOrderSnapshot(t *testing.T) {
	s, u, cfg := shopFixture(t, -1)
	now := time.Now().Unix()
	cfg.Products[0].Sale = ShopSale{Enabled: true, Label: "限时特惠", PriceCents: 600, StartsAt: now - 30, EndsAt: now + 60}
	if err := s.SaveShopConfiguration(cfg, cfg.Revision); err != nil {
		t.Fatal(err)
	}
	cfg = s.ShopConfiguration()
	wrong := int64(1000)
	if _, err := s.CreateShopOrderQuoted(u.UID, "sale-order-wrong-0001", "registration", "sale-wrong-request-0001", cfg.Revision, 0, false, "", &wrong); err != ErrShopPriceChanged {
		t.Fatal("stale quote created order", err)
	}
	if len(s.ShopOrders(u.UID, false)) != 0 {
		t.Fatal("stale quote reserved stock")
	}
	price := int64(600)
	o, err := s.CreateShopOrderQuoted(u.UID, "sale-order-right-0001", "registration", "sale-right-request-0001", cfg.Revision, 0, false, "", &price)
	if err != nil || o.Product.PriceCents != 600 || o.Product.OriginalPriceCents != 1000 || !o.Product.SaleActive {
		t.Fatal("wrong discounted snapshot", o, err)
	}
	cfg.Products[0].Sale.EndsAt = now - 1
	cfg.Products[0].Sale.StartsAt = now - 60
	if err = s.SaveShopConfiguration(cfg, cfg.Revision); err != nil {
		t.Fatal(err)
	}
	cfg = s.ShopConfiguration()
	replay, err := s.CreateShopOrderQuoted(u.UID, "sale-replay-id-0001", "registration", o.RequestKey, cfg.Revision, 0, false, "", &wrong)
	if err != nil || replay.ID != o.ID || replay.Product.PriceCents != 600 {
		t.Fatal("retry repriced locked order", replay, err)
	}
	if _, err = s.CreateShopOrderQuoted(u.UID, "sale-expired-id-0001", "registration", "sale-expired-request-0001", cfg.Revision, 0, false, "", &price); err != ErrShopPriceChanged {
		t.Fatal("expired sale honored stale quote", err)
	}
}
