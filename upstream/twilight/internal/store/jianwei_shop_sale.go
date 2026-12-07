package store

import "errors"

// Cash promotions never change point prices or an existing order's snapshot.
type ShopSale struct {
	Enabled    bool   `json:"enabled"`
	Label      string `json:"label"`
	PriceCents int64  `json:"price_cents"`
	StartsAt   int64  `json:"starts_at"`
	EndsAt     int64  `json:"ends_at"`
}

var ErrShopPriceChanged = errors.New("shop price changed")

func validShopSale(p ShopProduct) bool {
	if p.SaleActive || p.OriginalPriceCents != 0 {
		return false
	}
	s := p.Sale
	if len(s.Label) > 120 || s.StartsAt < 0 || s.EndsAt < 0 || s.PriceCents < 0 || s.PriceCents > 10000000 {
		return false
	}
	return !s.Enabled || s.PriceCents >= 1 && s.PriceCents < p.PriceCents && s.StartsAt > 0 && s.EndsAt > s.StartsAt
}

// Evaluate at the transaction's clock, with an inclusive start/exclusive end.
func PriceShopProduct(p ShopProduct, now int64) ShopProduct {
	p.SaleActive = false
	p.OriginalPriceCents = 0
	if p.Sale.Enabled && now >= p.Sale.StartsAt && now < p.Sale.EndsAt && p.Sale.PriceCents > 0 && p.Sale.PriceCents < p.PriceCents {
		p.OriginalPriceCents = p.PriceCents
		p.PriceCents = p.Sale.PriceCents
		p.SaleActive = true
	}
	return p
}

func ShopSaleBoundary(p ShopProduct, now int64) int64 {
	if !p.Sale.Enabled {
		return 0
	}
	if p.Sale.StartsAt > now {
		return p.Sale.StartsAt
	}
	if p.Sale.EndsAt > now {
		return p.Sale.EndsAt
	}
	return 0
}
