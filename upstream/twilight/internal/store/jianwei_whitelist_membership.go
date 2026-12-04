package store

const PermanentMembershipExpiry int64 = 253402214400

func OrdinaryMembershipPermanent(u User) bool {
	return !u.MainMembershipMissing && (u.EmbyID != "" || u.PendingEmby) && (u.ExpiredAt < 0 || u.ExpiredAt >= PermanentMembershipExpiry)
}

// WhitePurchaseProtected concerns the higher tier only. A permanent ordinary
// membership must not prevent acquiring a finite whitelist entitlement.
func WhitePurchaseProtected(u User) bool {
	return u.Role == RoleAdmin || u.Role == RoleWhitelist && u.WhitelistUntil == 0
}

// MembershipExpiry is a presentation projection. ExpiredAt remains the
// independent ordinary membership clock; a current whitelist takes precedence.
func MembershipExpiry(u User, now int64) int64 {
	if u.Role == RoleAdmin {
		return -1
	}
	if FullMediaAccess(u, now) {
		if u.WhitelistUntil == 0 {
			return -1
		}
		return u.WhitelistUntil
	}
	if u.MainMembershipMissing && u.WhitelistUntil > 0 {
		return u.WhitelistUntil
	}
	return u.ExpiredAt
}

func (s *Store) HasWhitelistHistory(uid int64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.whitelistHistoryLocked(s.state.Users[uid])
}

func (s *Store) whitelistHistoryLocked(u User) bool {
	if u.Role == RoleWhitelist || u.WhitelistUntil > 0 {
		return true
	}
	// Older releases cleared WhitelistUntil on expiry. Keep their verified
	// entitlement lineage eligible for renewal without replaying a registration.
	for _, source := range s.state.Finance.Sources {
		if source.UID == u.UID && source.Kind == "code_whitelist" && source.RevokedAt == 0 {
			return true
		}
	}
	return false
}
