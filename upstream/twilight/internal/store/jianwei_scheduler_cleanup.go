package store

type automaticUserCleanup struct {
	before           int64
	preserveTelegram bool
}

func (s *Store) AutomaticUserCleanupEligible(uid, before int64, preserveTelegram bool) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.automaticUserCleanupEligibleLocked(uid, automaticUserCleanup{before, preserveTelegram})
}

func (s *Store) automaticUserCleanupEligibleLocked(uid int64, opts automaticUserCleanup) bool {
	u, ok := s.state.Users[uid]
	if !ok || u.Role == RoleAdmin || u.Role == RoleWhitelist || u.EmbyID != "" || u.PendingEmby || u.RebindingInProgress || opts.preserveTelegram && u.TelegramID != 0 {
		return false
	}
	if s.state.Signin[uid].Points != 0 || len(s.state.Services.Grants[uid]) > 0 || s.financialLiabilityLocked(uid) {
		return false
	}
	for _, o := range s.state.ShopOrders {
		if o.UID == uid && (o.Status == "pending" || o.Status == "review" || o.Status == "hold") {
			return false
		}
	}
	last := u.RegisterTime
	if u.CreatedAt > last {
		last = u.CreatedAt
	}
	if u.EmbyUnboundAt > last {
		last = u.EmbyUnboundAt
	}
	return opts.before > 0 && last <= opts.before
}
