package store

import "encoding/json"

type Promotion struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Image    string `json:"image"`
	URL      string `json:"url"`
	Enabled  bool   `json:"enabled"`
	ShowLink bool   `json:"show_link"`
}
type PromotionSettings struct {
	Revision    int64       `json:"revision"`
	Enabled     bool        `json:"enabled"`
	ShowLink    bool        `json:"show_link"`
	Interval    int         `json:"interval_seconds"`
	BotInterval int         `json:"bot_interval_seconds"`
	Items       []Promotion `json:"items"`
}

func (s *Store) Promotions() PromotionSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v := s.state.Promotions
	v.Items = append([]Promotion{}, v.Items...)
	return v
}
func (s *Store) SavePromotions(v PromotionSettings) error {
	if len(v.Items) > 8 || v.Interval < 5 || v.Interval > 60 || v.BotInterval < 5 || v.BotInterval > 3600 {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// A serialized clone prevents a caller from mutating an already committed snapshot.
	raw, _ := json.Marshal(v)
	return s.mutateAndSaveLocked(func() error {
		var next PromotionSettings
		_ = json.Unmarshal(raw, &next)
		if next.Revision != s.state.Promotions.Revision {
			return ErrConflict
		}
		next.Revision++
		s.state.Promotions = next
		return nil
	})
}

// A flood wait is operational state, shared by api, scheduler and bot workers.
// Never bump the administrator's promotion configuration revision for a retry.
func (s *Store) PromotionRetryAt() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.PromotionRetryAt
}

func (s *Store) DelayPromotions(until int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		if until > s.state.PromotionRetryAt {
			s.state.PromotionRetryAt = until
		}
		return nil
	})
}
