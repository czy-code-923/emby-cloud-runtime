package store

func (s *Store) permanentWhitelistRefundableLocked(o ShopOrder, source EntitlementSource, u User) bool {
	if o.Product.Kind != 3 || o.Product.Days != -1 || source.Kind != "code_whitelist" || source.RoleAfter != RoleWhitelist || u.Role != RoleWhitelist || u.WhitelistUntil != 0 || u.ExpiredAt != source.After {
		return false
	}
	for _, v := range s.state.Finance.Sources {
		if v.UID == u.UID && v.ServiceID == "" && v.RevokedAt == 0 && v.Sequence > source.Sequence {
			return false
		}
	}
	return true
}
