package store

// Only independent whitelist grants use this projection. Historical mixed
// ordinary/whitelist sources retain their existing, conservative refund path.
func (s *Store) whitelistRefundProjectionLocked(o ShopOrder, source EntitlementSource, u User, now int64) (int64, bool) {
	if !source.IndependentWhitelist || source.Kind != "code_whitelist" || o.Product.Days <= 0 || u.Role == RoleAdmin || u.WhitelistUntil == 0 {
		return 0, false
	}
	if u.EmbyID == "" && u.PendingEmby && u.RegistrationCode == o.CodeKey && !source.MainMissingAfter {
		// A pre-existing ordinary pending grant needs its own proven lineage.
		return 0, false
	}
	latest := source
	for _, v := range s.state.Finance.Sources {
		if v.UID == u.UID && v.Kind == "code_whitelist" && v.RevokedAt == 0 && v.Sequence > latest.Sequence {
			latest = v
		}
	}
	if !latest.IndependentWhitelist || latest.WhitelistAfter-latest.Offset != u.WhitelistUntil {
		return 0, false
	}
	start := max(source.WhitelistBefore-source.Offset, source.At)
	remaining := max(int64(0), source.WhitelistAfter-source.Offset-max(start, now))
	return remaining, remaining <= int64(o.Product.Days)*86400
}

func (s *Store) refundIndependentWhitelistLocked(o *ShopOrder, source EntitlementSource, now int64) error {
	u := s.state.Users[o.UID]
	remaining, proven := s.whitelistRefundProjectionLocked(*o, source, u, now)
	if !proven {
		return ErrConflict
	}
	before := u
	for id, other := range s.state.Finance.Sources {
		if other.UID == u.UID && other.Kind == "code_whitelist" && other.IndependentWhitelist && other.RevokedAt == 0 && other.Sequence > source.Sequence {
			other.Offset += remaining
			s.state.Finance.Sources[id] = other
		}
	}
	u.WhitelistUntil -= min(remaining, max(int64(0), u.WhitelistUntil-now))
	if u.WhitelistUntil <= now && u.Role == RoleWhitelist {
		u.Role = RoleNormal
	}
	if u.EmbyID == "" && u.PendingEmby && u.RegistrationCode == o.CodeKey {
		u.PendingEmby = false
		u.PendingEmbyDays = nil
		u.EmbyGrantLocked = false
		u.RegistrationSource, u.RegistrationCode = "", ""
		u.MainMembershipMissing = source.MainMissingBefore
		u.Role, u.WhitelistUntil = source.RoleBefore, source.WhitelistBefore
		s.restoreServiceQualificationLocked(&u, now)
	}
	source.RevokedAt, source.RefundSeconds = now, remaining
	s.state.Finance.Sources[source.ID] = source
	s.recordEntitlementLocked("refund:"+o.ID, "refund", before, u, now)
	s.state.Users[u.UID] = u
	s.reconcileRetentionEntitlementsLocked()
	return nil
}
