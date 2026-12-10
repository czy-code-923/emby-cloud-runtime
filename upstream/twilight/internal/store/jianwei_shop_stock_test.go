package store

import (
	"testing"
	"time"
)

func TestShopAvailabilityMatchesAtomicReservations(t *testing.T) {
	s, u, cfg := shopFixture(t, 1)
	if v := s.ShopAvailability(time.Now().Unix())["registration"]; v.Unlimited || v.Remaining != 1 {
		t.Fatalf("initial %v", v)
	}
	order, err := s.CreateShopOrder(u.UID, "stock-display-order", "registration", "stock-display-key", cfg.Revision, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	v := s.ShopAvailability(time.Now().Unix())["registration"]
	if v.Remaining != 0 || v.Reserved != 1 || v.Sold != 0 {
		t.Fatalf("reserved %v", v)
	}
	if _, err = s.CreateShopOrder(u.UID, "stock-overflow-order", "registration", "stock-overflow-key", cfg.Revision, 0, false); err == nil {
		t.Fatal("oversold stock")
	}
	if v = s.ShopAvailability(order.PayBefore + 1)["registration"]; v.Remaining != 1 || v.Reserved != 0 {
		t.Fatalf("expired reservation %v", v)
	}
}
