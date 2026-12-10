package store

type ShopStock struct {
	Unlimited bool `json:"unlimited"`
	Remaining int  `json:"remaining"`
	Reserved  int  `json:"reserved"`
	Sold      int  `json:"sold"`
}

// The read projection uses the same reservation and delivered-order predicates
// as purchase admission. Counts never include another member's order details.
func (s *Store) ShopAvailability(now int64) map[string]ShopStock {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := map[string]ShopStock{}
	for _, p := range s.state.Shop.Products {
		v := ShopStock{Unlimited: p.Stock < 0}
		for _, o := range s.state.ShopOrders {
			if stockProductID(o.Product) != p.ID {
				continue
			}
			if o.CodeKey != "" && o.Status != "refunded" {
				v.Sold++
			} else if orderReserves(o, now) {
				v.Reserved++
			}
		}
		if !v.Unlimited {
			v.Remaining = max(0, p.Stock-v.Sold-v.Reserved)
		}
		result[p.ID] = v
	}
	return result
}
