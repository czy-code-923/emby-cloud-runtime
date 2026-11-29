package store

import "strings"

// Catalog products can be listed in either shop independently. A point order
// snapshots its source ID so both channels share stock without changing legacy IDs.
func stockProductID(p ShopProduct) string {
	if p.CatalogID != "" {
		return p.CatalogID
	}
	return p.ID
}
func validProductCommerce(p ShopProduct) bool {
	return p.PointsPrice >= 0 && p.PointsPrice <= 10000000 && (!p.PointsEnabled || p.PointsPrice > 0) && ValidWhitelistAction(RegCode{Type: p.Kind, ServiceID: p.ServiceID, Days: p.Days, WhitelistAction: p.WhitelistAction})
}
func (s *Store) catalogEligibleLocked(u User, p ShopProduct, now int64) bool {
	if !u.Active || u.Role == RoleAdmin || u.RebindingInProgress || u.EmbyDisabled && !u.EmbyAutoDisabled {
		return false
	}
	if p.ServiceID != "" {
		return s.serviceShopEligibleLocked(u, p, now)
	}
	if p.Kind == 1 {
		return u.MainMembershipMissing || u.EmbyID == "" && !u.PendingEmby && !u.EmbyGrantLocked
	}
	if p.Kind == 2 {
		return !u.MainMembershipMissing && u.EmbyID != "" && !ShopPurchaseProtected(u)
	}
	if p.Kind != 3 || ShopPurchaseProtected(u) {
		return false
	}
	history := u.Role == RoleWhitelist || u.WhitelistUntil > 0
	return p.WhitelistAction == "" || p.WhitelistAction == "register" && !history || p.WhitelistAction == "renew" && history && u.EmbyID != ""
}
func (s *Store) catalogStockAvailableLocked(p ShopProduct, now int64) bool {
	if p.Stock < 0 {
		return true
	}
	used := 0
	for _, o := range s.state.ShopOrders {
		if stockProductID(o.Product) == stockProductID(p) && (orderReserves(o, now) || o.CodeKey != "" && o.Status != "refunded") {
			used++
		}
	}
	return used < p.Stock
}
func (s *Store) catalogPointsProductLocked(u User, sku string, now int64) (ShopProduct, int, error) {
	id := strings.TrimPrefix(sku, "catalog-")
	for _, p := range s.state.Shop.Products {
		if p.ID == id && p.PointsEnabled && validProductCommerce(p) && s.catalogEligibleLocked(u, p, now) && s.catalogStockAvailableLocked(p, now) {
			p.CatalogID = p.ID
			p.ID = "points-" + sku
			p.Enabled = true
			return p, p.PointsPrice, nil
		}
	}
	return ShopProduct{}, 0, ErrInvalid
}
func (s *Store) CatalogPointsProduct(u User, sku string, now int64) (ShopProduct, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.catalogPointsProductLocked(u, sku, now)
}
