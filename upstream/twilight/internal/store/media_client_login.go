package store

import (
	"sort"
	"strings"
	"time"
)

type MediaClientLogin struct {
	EmbyID    string `json:"emby_id"`
	DeviceID  string `json:"device_id"`
	ExpiresAt int64  `json:"expires_at"`
}

// AdmitMediaClientLogin is called only after Emby has verified the password.
// A released ID is an import/old-session tombstone, not a permanent device ban.
// Re-admission, quota checking and token persistence share one CAS transaction.
func (s *Store) AdmitMediaClientLogin(uid int64, hash, embyID string, device MediaDevice, limitFor func(User) int) error {
	if len(hash) != 64 || embyID == "" || len(embyID) > 128 || len(device.ID) > 200 || len(device.Name) > 200 || len(device.Client) > 100 || len(device.ClientVersion) > 50 {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		u, found := s.state.Users[uid]
		if !found || !u.Active || u.EmbyDisabled || u.EmbyID != embyID {
			return ErrNotFound
		}
		limit := limitFor(u)
		if device.ID == "" && limit > 0 {
			return ErrInvalid
		}
		if device.ID != "" {
			index := -1
			for i, d := range u.MediaDevices {
				if d.ID == device.ID {
					index = i
					break
				}
			}
			if (index >= 0 && limit > 0 && index >= limit) || (index < 0 && ((limit > 0 && len(u.MediaDevices) >= limit) || len(u.MediaDevices) >= 1000)) {
				return ErrConflict
			}
			device.Name = strings.TrimSpace(device.Name)
			u.MediaDevices = append([]MediaDevice{}, u.MediaDevices...)
			if index < 0 {
				u.MediaDevices = append(u.MediaDevices, device)
			} else {
				previous := u.MediaDevices[index]
				if device.Name != "" {
					previous.Name = device.Name
				}
				if device.Client != "" {
					previous.Client = device.Client
				}
				if device.ClientVersion != "" {
					previous.ClientVersion = device.ClientVersion
				}
				u.MediaDevices[index] = previous
			}
			tombstones := make([]string, 0, len(u.MediaRevokedDevices))
			for _, id := range u.MediaRevokedDevices {
				if id != device.ID {
					tombstones = append(tombstones, id)
				}
			}
			u.MediaRevokedDevices = tombstones
		}
		now := time.Now().Unix()
		if s.state.MediaClientLogins == nil {
			s.state.MediaClientLogins = map[string]MediaClientLogin{}
		}
		for k, v := range s.state.MediaClientLogins {
			if v.ExpiresAt <= now {
				delete(s.state.MediaClientLogins, k)
			}
		}
		if _, exists := s.state.MediaClientLogins[hash]; !exists && len(s.state.MediaClientLogins) >= 4096 {
			return ErrConflict
		}
		s.state.MediaClientLogins[hash] = MediaClientLogin{EmbyID: embyID, DeviceID: device.ID, ExpiresAt: now + 90*86400}
		s.state.Users[uid] = u
		return nil
	})
}

func (s *Store) RememberMediaClientLogin(hash, id, device string) error {
	if len(hash) != 64 || id == "" || len(id) > 128 || len(device) > 200 {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		now := time.Now().Unix()
		if s.state.MediaClientLogins == nil {
			s.state.MediaClientLogins = map[string]MediaClientLogin{}
		}
		for k, v := range s.state.MediaClientLogins {
			if v.ExpiresAt <= now {
				delete(s.state.MediaClientLogins, k)
			}
		}
		if len(s.state.MediaClientLogins) >= 4096 {
			return ErrConflict
		}
		s.state.MediaClientLogins[hash] = MediaClientLogin{EmbyID: id, DeviceID: device, ExpiresAt: now + 90*86400}
		return nil
	})
}
func (s *Store) MediaClientLogin(hash string) (MediaClientLogin, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.state.MediaClientLogins[hash]
	return v, ok && v.ExpiresAt > time.Now().Unix()
}

// Internal opaque identifiers only; callers must verify the native user and
// device are active. No raw credential is needed to renew an existing lease.
func (s *Store) MediaClientLoginHashes(embyID, device string, now int64) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	hashes := []string{}
	for hash, login := range s.state.MediaClientLogins {
		if embyID != "" && device != "" && login.EmbyID == embyID && login.DeviceID == device && login.ExpiresAt > now {
			hashes = append(hashes, hash)
		}
	}
	sort.Strings(hashes)
	return hashes[:min(8, len(hashes))]
}
