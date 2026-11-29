package store

import "fmt"

func (s *Store) restoreServiceQualificationLocked(u *User, now int64) {
	if u.EmbyID != "" || !u.MainMembershipMissing {
		return
	}
	u.PendingEmby = false
	u.PendingEmbyDays = nil
	u.PendingServiceID = ""
	for _, v := range s.state.Services.Items {
		if v.Enabled && s.state.Services.Grants[u.UID][v.ID] > now {
			u.PendingEmby = true
			zero := 0
			u.PendingEmbyDays = &zero
			u.PendingServiceID = v.ID
			u.RegistrationSource = "service-restored"
			u.RegistrationCode = ""
			u.EmbyGrantLocked = true
			break
		}
	}
}

// A manual service adjustment changes exactly one independent grant. Days=0
// revokes that identity; administrator/whitelist roles are never assigned here.
func (s *Store) SetServiceIdentity(uid, actor int64, id string, days int, revision, now int64, capacity ...int) error {
	if days < 0 || days > 3650 {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		if s.state.Services.GrantRevision != revision {
			return ErrConflict
		}
		v, found := s.serviceLocked(id)
		u, exists := s.state.Users[uid]
		if !found || !exists || !u.Active || FullMediaAccess(u, now) || days > 0 && !v.Enabled {
			return ErrInvalid
		}
		if s.state.Services.Grants == nil {
			s.state.Services.Grants = map[int64]map[string]int64{}
		}
		if s.state.Services.Grants[uid] == nil {
			s.state.Services.Grants[uid] = map[string]int64{}
		}
		old := s.state.Services.Grants[uid][id]
		next := now
		if days > 0 {
			next = max(old, now) + int64(days)*86400
		}
		if next > now+30*365*86400 {
			return ErrInvalid
		}
		s.state.Services.Grants[uid][id] = next
		s.state.Services.GrantRevision++
		if days > 0 && u.EmbyID == "" && !u.PendingEmby {
			if len(capacity) > 0 && capacity[0] > 0 && s.embyOccupancyLocked(EmbyOccupancyOptions{ExcludeUID: uid, CountActiveUsers: len(capacity) > 1 && capacity[1] == 1}) >= capacity[0] {
				return ErrEmbyCapacityReached
			}
			u.MainMembershipMissing = true
			u.PendingServiceID = id
			u.PendingEmby = true
			zero := 0
			u.PendingEmbyDays = &zero
			u.PendingEmbyGrantedAt = now
			u.ExpiredAt = now
			u.RegistrationSource = "service-admin"
			u.EmbyGrantLocked = true
		}
		if days == 0 && u.MainMembershipMissing && u.EmbyID == "" {
			anyActive := false
			for _, end := range s.state.Services.Grants[uid] {
				anyActive = anyActive || end > now
			}
			if !anyActive {
				u.PendingEmby = false
				u.PendingEmbyDays = nil
				u.PendingServiceID = ""
			}
		}
		s.state.Users[uid] = u
		s.state.Finance.ensure()
		s.state.Finance.Revision++
		source := fmt.Sprintf("admin-service:%d:%d:%d", actor, uid, s.state.Finance.Revision)
		s.state.Finance.Sources[source] = EntitlementSource{ID: source, UID: uid, Kind: "admin_service", ServiceID: id, Before: old, After: next, At: now, Sequence: s.state.Finance.Revision}
		return nil
	})
}
