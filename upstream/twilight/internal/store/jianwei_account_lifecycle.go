package store

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"
)

var ErrPermanentUserBan = errors.New("identity permanently disabled by administrator")

// Explicit administrator bans survive account deletion. Automatic entitlement
// expiry and group checks never create one of these records.
type PermanentUserBan struct {
	UID        int64  `json:"uid"`
	Username   string `json:"username"`
	Email      string `json:"email,omitempty"`
	TelegramID int64  `json:"telegram_id,omitempty"`
	CreatedAt  int64  `json:"created_at"`
}

func (s *Store) permanentlyBannedLocked(u User) bool {
	for _, ban := range s.state.PermanentUserBans {
		if u.UID > 0 && u.UID == ban.UID {
			continue
		}
		if strings.TrimSpace(u.Username) != "" && normalizeUsernameKey(u.Username) == normalizeUsernameKey(ban.Username) || u.Email != "" && normalizeEmailKey(u.Email) == normalizeEmailKey(ban.Email) || u.TelegramID > 0 && u.TelegramID == ban.TelegramID {
			return true
		}
	}
	return false
}

func (s *Store) markPermanentUserBanLocked(u User, active bool) {
	if s.state.PermanentUserBans == nil {
		s.state.PermanentUserBans = map[string]PermanentUserBan{}
	}
	key := strconv.FormatInt(u.UID, 10)
	if active {
		delete(s.state.PermanentUserBans, key)
		return
	}
	s.state.PermanentUserBans[key] = PermanentUserBan{UID: u.UID, Username: u.Username, Email: u.Email, TelegramID: u.TelegramID, CreatedAt: time.Now().Unix()}
}

func (s *Store) PermanentUserBans() []PermanentUserBan {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows := make([]PermanentUserBan, 0, len(s.state.PermanentUserBans))
	for _, r := range s.state.PermanentUserBans {
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].CreatedAt > rows[j].CreatedAt })
	return rows
}

func (s *Store) RemovePermanentUserBan(uid int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		if _, exists := s.state.PermanentUserBans[strconv.FormatInt(uid, 10)]; !exists {
			return ErrNotFound
		}
		// Existing disabled accounts must be explicitly enabled through the ordinary
		// guarded lifecycle action, which also reconciles Emby and sessions.
		if _, exists := s.state.Users[uid]; exists {
			return ErrConflict
		}
		delete(s.state.PermanentUserBans, strconv.FormatInt(uid, 10))
		return nil
	})
}
