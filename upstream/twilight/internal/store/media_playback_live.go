package store

import (
	"crypto/sha256"
	"fmt"
	"sort"
)

// Admission and observed playback are separate. A pending redirect never proves
// viewing, and neither the host nor a cloud account grants another user slot.
type MediaPlaybackLive struct {
	UID      int64  `json:"uid"`
	Device   string `json:"device"`
	Item     string `json:"item"`
	Session  string `json:"session,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Position int64  `json:"position"`
	Since    int64  `json:"since"`
	At       int64  `json:"at"`
	Playing  bool   `json:"playing"`
	Paused   bool   `json:"paused,omitempty"`
}

func mediaPlaybackKey(uid int64, device string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s", uid, device))))
}

func (s *Store) ClaimMediaPlayback(uid int64, device, item string, now int64, limitFor func(User) int) error {
	if uid <= 0 || device == "" || item == "" || now <= 0 {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		u, ok := s.state.Users[uid]
		if !ok || !u.Active {
			return ErrInvalid
		}
		if s.state.MediaPlaybackLive == nil {
			s.state.MediaPlaybackLive = map[string]MediaPlaybackLive{}
		}
		rows := s.state.MediaPlaybackLive
		key := mediaPlaybackKey(uid, device)
		count := 0
		for k, v := range rows {
			if now-v.At > 90 || v.At > now+60 {
				delete(rows, k)
				continue
			}
			if v.UID == uid && k != key {
				count++
			}
		}
		old, exists := rows[key]
		limit := limitFor(u)
		if limit > 0 && count >= limit {
			if !exists {
				return ErrConflict
			}
			before := 0
			for k, v := range rows {
				if k != key && v.UID == uid && (v.Since < old.Since || v.Since == old.Since && v.Device < device) {
					before++
				}
			}
			if before >= limit {
				return ErrConflict
			}
		}
		if exists && old.Item == item && now-old.At < 20 {
			return errNoChange
		}
		if len(rows) >= 4000 && !exists {
			return ErrConflict
		}
		if !exists || old.Item != item {
			old = MediaPlaybackLive{UID: uid, Device: device, Item: item, Since: now}
		}
		old.At = now
		rows[key] = old
		return nil
	})
}

func (s *Store) ObserveMediaPlayback(v PlaybackReport, now int64) error {
	if v.UID <= 0 || v.Device == "" || v.Item == "" || now <= 0 {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		if s.state.MediaPlaybackLive == nil {
			s.state.MediaPlaybackLive = map[string]MediaPlaybackLive{}
		}
		key := mediaPlaybackKey(v.UID, v.Device)
		old, exists := s.state.MediaPlaybackLive[key]
		if v.Stopped {
			if !exists || old.Item != v.Item || old.Session != "" && v.Session != "" && old.Session != v.Session {
				return errNoChange
			}
			delete(s.state.MediaPlaybackLive, key)
			return nil
		}
		if len(s.state.MediaPlaybackLive) >= 4000 && !exists {
			return ErrConflict
		}
		since := old.Since
		if since == 0 {
			since = now
		}
		s.state.MediaPlaybackLive[key] = MediaPlaybackLive{UID: v.UID, Device: v.Device, Item: v.Item, Session: v.Session, Kind: v.Kind, Position: v.Position, Since: since, At: now, Playing: true, Paused: v.Paused}
		return nil
	})
}
func (s *Store) LiveMediaPlayback(uid, now int64) []MediaPlaybackLive {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []MediaPlaybackLive{}
	for _, v := range s.state.MediaPlaybackLive {
		if (uid == 0 || v.UID == uid) && v.Playing && now-v.At <= 90 && v.At <= now+60 {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Device < out[j].Device })
	return out
}
