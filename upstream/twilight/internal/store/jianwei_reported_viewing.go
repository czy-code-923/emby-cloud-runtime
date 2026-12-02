package store

import (
	"crypto/sha256"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/retention"
)

// PlaybackReport is supplied only after an authenticated playback gateway
// request is accepted by Emby. Timestamps and elapsed durations are server owned.
type PlaybackReport struct {
	UID                         int64
	Device, Item, Session, Kind string
	Title, SeriesName           string
	Position                    int64
	Paused, Stopped, Started    bool
}

func (s *Store) ObservePlaybackReport(v PlaybackReport, now int64) error {
	if now <= 0 || v.UID <= 0 || v.Device == "" || v.Item == "" || v.Position < 0 || (v.Kind != "movie" && v.Kind != "episode") {
		return ErrInvalid
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s\x00%s", v.UID, v.Device, v.Item, v.Session))))
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		s.state.Retention.ensure()
		r := &s.state.Retention
		u, ok := s.state.Users[v.UID]
		if !ok || !u.Active || u.EmbyID == "" || u.EmbyDisabled {
			return ErrInvalid
		}
		s.observeGatewayRankingLocked(v, now)
		if r.ReportSamples == nil {
			r.ReportSamples = map[string]RetentionSample{}
		}
		prev, found := r.ReportSamples[key]
		dt, dp := now-prev.At, v.Position-prev.Position
		if found && dt <= 0 {
			return errNoChange
		}
		if found && dt < 5 && !v.Paused && !v.Stopped && !v.Started {
			return errNoChange
		}
		if found && !v.Started && dt > 0 && dt <= 90 && dp > 0 && dp <= dt+5 && dp >= max(int64(1), dt-10) {
			interval := RetentionInterval{Start: now - min(dt, dp), End: now}
			r.Watches[v.UID] = append(r.Watches[v.UID], interval)
			r.ViewingWatches[v.UID] = append(r.ViewingWatches[v.UID], interval)
			r.LastWatchAt[v.UID] = max(r.LastWatchAt[v.UID], now)
			r.Watches[v.UID], _ = unionRetentionIntervals(r.Watches[v.UID], now-37*retention.Day, now)
			r.ViewingWatches[v.UID], _ = unionRetentionIntervals(r.ViewingWatches[v.UID], now-37*retention.Day, now)
		}
		for k, p := range r.ReportSamples {
			if now-p.At > 90 {
				delete(r.ReportSamples, k)
			}
		}
		if v.Paused || v.Stopped {
			delete(r.ReportSamples, key)
		} else if len(r.ReportSamples) < 2000 || found {
			r.ReportSamples[key] = RetentionSample{UID: v.UID, Item: v.Item, At: now, Position: v.Position, Start: now}
		}
		r.LastReport = max(r.LastReport, now)
		if r.Policy.Enabled {
			s.evaluateRetentionLocked(v.UID, false, now)
		}
		return nil
	})
}
