package store

import (
	"net/url"
	"strings"
)

type PlaybackRoute struct {
	Host       string   `json:"host"`
	Restricted bool     `json:"restricted"`
	LibraryIDs []string `json:"library_ids"`
}
type PlaybackRouteState struct {
	Revision int64           `json:"revision"`
	Items    []PlaybackRoute `json:"items"`
}

func ValidatePlaybackRoutes(v PlaybackRouteState) error {
	if v.Revision < 0 || len(v.Items) > 64 {
		return ErrInvalid
	}
	hosts := map[string]bool{}
	for _, r := range v.Items {
		u, e := url.Parse("https://" + r.Host)
		if e != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || r.Host != strings.ToLower(r.Host) || hosts[r.Host] || len(r.LibraryIDs) > 64 {
			return ErrInvalid
		}
		hosts[r.Host] = true
		ids := map[string]bool{}
		for _, id := range r.LibraryIDs {
			if id == "" || len(id) > 128 || strings.ContainsAny(id, "/\\ \t\r\n") || ids[id] {
				return ErrInvalid
			}
			ids[id] = true
		}
	}
	return nil
}
func (s *Store) PlaybackRoutes() PlaybackRouteState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v := s.state.PlaybackRoutes
	v.Items = append([]PlaybackRoute{}, v.Items...)
	for i := range v.Items {
		v.Items[i].LibraryIDs = append([]string{}, v.Items[i].LibraryIDs...)
	}
	return v
}
func (s *Store) SavePlaybackRoutes(items []PlaybackRoute, revision int64) error {
	if e := ValidatePlaybackRoutes(PlaybackRouteState{Revision: revision, Items: items}); e != nil {
		return e
	}
	copyItems := append([]PlaybackRoute{}, items...)
	for i := range copyItems {
		copyItems[i].LibraryIDs = append([]string{}, copyItems[i].LibraryIDs...)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		if s.state.PlaybackRoutes.Revision != revision {
			return ErrConflict
		}
		s.state.PlaybackRoutes = PlaybackRouteState{Revision: revision + 1, Items: copyItems}
		return nil
	})
}
