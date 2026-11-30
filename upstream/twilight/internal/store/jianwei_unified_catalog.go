package store

import "fmt"

// UnifyCommerceCatalog is a once-only CAS transaction. Order/code snapshots,
// cash prices, existing channel switches and A/B retention policy stay intact.
func (s *Store) UnifyCommerceCatalog() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		if s.state.Shop.CatalogUnified {
			return errNoChange
		}
		shop := s.state.Shop
		shop.Products = cloneSlice(shop.Products)
		if len(shop.Products) == 0 && shop.Revision == 0 && !shop.Enabled {
			for _, days := range []int{30, 90, 365} {
				for _, kind := range []int{1, 2, 3} {
					shop.Products = append(shop.Products, ShopProduct{ID: fmt.Sprintf("card-%d-%d", kind, days), Name: map[int]string{1: "注册卡", 2: "续期卡", 3: "限期白名单卡"}[kind] + fmt.Sprintf(" · %d天", days), Kind: kind, Days: days, Stock: -1})
				}
			}
		}
		shop.LegacyAliases = map[string]string{}
		used := map[string]bool{}
		uniqueID := func(want string) string {
			for suffix := 0; ; suffix++ {
				id := want
				if suffix > 0 {
					id = fmt.Sprintf("%s-%d", want, suffix)
				}
				found := false
				for _, p := range shop.Products {
					if p.ID == id {
						found = true
						break
					}
				}
				if !found {
					return id
				}
			}
		}
		for _, plan := range s.legacyPointsPlansLocked() {
			for _, kind := range []int{1, 2} {
				index := -1
				for i, p := range shop.Products {
					if !used[p.ID] && p.ServiceID == "" && p.Kind == kind && p.Days == plan.Days {
						index = i
						break
					}
				}
				if index < 0 {
					id := uniqueID(fmt.Sprintf("unified-%s-%d", plan.ID, kind))
					shop.Products = append(shop.Products, ShopProduct{ID: id, Name: plan.Name + map[int]string{1: " · 注册", 2: " · 续期"}[kind], Kind: kind, Days: plan.Days, Stock: -1})
					index = len(shop.Products) - 1
				}
				p := &shop.Products[index]
				used[p.ID] = true
				if p.PointsPrice == 0 {
					p.PointsPrice = plan.Points
					p.PointsEnabled = plan.Enabled
				}
				if kind == 2 {
					shop.LegacyAliases[plan.ID] = p.ID
				}
			}
		}
		// Old simple per-identity listings become ordinary catalogue products.
		for _, v := range s.state.Services.Items {
			if !v.Enabled || !v.PointsEnabled {
				continue
			}
			for _, kind := range []int{1, 2} {
				if kind == 1 && !v.RegisterEnabled || kind == 2 && !v.RenewEnabled {
					continue
				}
				found := false
				for _, p := range shop.Products {
					if p.ServiceID == v.ID && p.Kind == kind && p.Days == v.Days && p.PointsEnabled {
						found = true
					}
				}
				if !found {
					shop.Products = append(shop.Products, ShopProduct{ID: uniqueID(fmt.Sprintf("unified-s%02d-%d", len(shop.Products), kind)), ServiceID: v.ID, Name: ServiceTitle(v) + map[int]string{1: " · 注册", 2: " · 续期"}[kind], Kind: kind, Days: v.Days, Stock: -1, PointsEnabled: true, PointsPrice: v.Points})
				}
			}
		}
		if len(shop.Products) > 128 {
			return ErrInvalid
		}
		shop.CatalogUnified = true
		shop.Revision++
		s.state.Shop = shop
		return nil
	})
}
