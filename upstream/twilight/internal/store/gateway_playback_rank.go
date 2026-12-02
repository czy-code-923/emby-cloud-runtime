package store

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

const PlaybackSourceGateway = "gateway_report"

func (s *Store) ObserveGatewayPlayback(v PlaybackReport, now int64) error {
	if v.UID <= 0 || v.Device == "" || v.Item == "" || now <= 0 || v.Position < 0 || (v.Kind != "movie" && v.Kind != "episode") {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		u, ok := s.state.Users[v.UID]
		if !ok || !u.Active || u.EmbyID == "" || u.EmbyDisabled {
			return ErrInvalid
		}
		s.observeGatewayRankingLocked(v, now)
		return nil
	})
}

type GatewayPlaybackSample struct {
	UID      int64  `json:"uid"`
	Item     string `json:"item"`
	Session  string `json:"session"`
	Key      string `json:"key"`
	Started  int64  `json:"started"`
	At       int64  `json:"at"`
	Position int64  `json:"position"`
	Duration int64  `json:"duration"`
	Paused   bool   `json:"paused"`
}

// Called within the authenticated report's existing CAS transaction. Only
// observed position advancement earns time; redirect reservations never enter.
func (s *Store) observeGatewayRankingLocked(v PlaybackReport, now int64) {
	if s.state.GatewayRankingSince == 0 {
		s.state.GatewayRankingSince = now
	}
	if s.state.GatewayPlaybackSamples == nil {
		s.state.GatewayPlaybackSamples = map[string]GatewayPlaybackSample{}
	}
	samples := s.state.GatewayPlaybackSamples
	for k, p := range samples {
		if now-p.At > 90 {
			delete(samples, k)
		}
	}
	key := mediaPlaybackKey(v.UID, v.Device)
	p, found := samples[key]
	if v.Stopped && (!found || p.Item != v.Item || p.Session != "" && v.Session != "" && p.Session != v.Session) {
		return
	}
	if !found || p.Item != v.Item || (v.Started && p.Session != "" && v.Session != "" && p.Session != v.Session) {
		if len(samples) >= 2000 {
			return
		}
		p = GatewayPlaybackSample{UID: v.UID, Item: v.Item, Session: v.Session, Started: now, At: now, Position: v.Position}
		p.Key = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d", key, v.Item, v.Session, now))))
		found = false
	}
	if found && p.Session == "" && v.Session != "" {
		p.Session = v.Session
	}
	dt, dp := now-p.At, v.Position-p.Position
	if found && dt <= 0 {
		return
	}
	if found && dt < 5 && !v.Paused && !v.Stopped && !v.Started {
		return
	}
	if found && !p.Paused && !v.Started && dt > 0 && dt <= 90 && dp > 0 && dp <= dt+5 && dp >= max(int64(1), dt-10) {
		p.Duration += min(dt, dp)
	}
	if p.Duration > 0 {
		title := strings.TrimSpace(v.Title)
		if title == "" {
			title = v.Item
		}
		record := PlaybackRecord{UID: v.UID, ItemID: v.Item, Title: title, SeriesName: v.SeriesName, MediaType: v.Kind, PlayedAt: p.Started, Duration: p.Duration, Source: PlaybackSourceGateway, GatewayKey: p.Key}
		hit := -1
		for i, r := range s.state.PlaybackRecords {
			if r.GatewayKey == p.Key {
				hit = i
				break
			}
		}
		if hit >= 0 {
			if v.Title == "" {
				record.Title = s.state.PlaybackRecords[hit].Title
			}
			if v.SeriesName == "" {
				record.SeriesName = s.state.PlaybackRecords[hit].SeriesName
			}
			s.state.PlaybackRecords[hit] = record
		} else {
			s.state.PlaybackRecords = prependBoundedHead(s.state.PlaybackRecords, record, maxStoredPlaybackRecords)
		}
	}
	p.At = now
	p.Position = v.Position
	p.Paused = v.Paused
	if v.Stopped {
		delete(samples, key)
	} else {
		samples[key] = p
	}
}

func (s *Store) rankRecordVisibleLocked(r PlaybackRecord) bool {
	return r.Source == PlaybackSourceGateway || s.state.GatewayRankingSince == 0 || r.PlayedAt < s.state.GatewayRankingSince
}

// Legacy logs remain intact. After the first real gateway event, new rankings
// use position-verified gateway records, avoiding double counts and paid plugins.
// Gateway records stay in the same durable state transaction as observations;
// reading that projection also preserves two devices starting in the same second.
const gatewayPlaybackProjection = `(SELECT uid,item_id,title,series_name,media_type,index_number,duration,played_at,source
 FROM twilight_playback_records
 WHERE played_at < COALESCE((SELECT NULLIF(NULLIF(state->>'gateway_ranking_since','')::bigint,0) FROM twilight_state WHERE id=1),9223372036854775807)
 UNION ALL
 SELECT r.uid,r.item_id,COALESCE(r.title,''),COALESCE(r.series_name,''),COALESCE(r.media_type,''),COALESCE(r.index_number,0),r.duration,r.played_at,r.source
 FROM twilight_state t CROSS JOIN LATERAL jsonb_to_recordset(COALESCE(NULLIF(t.state->'playback_records','null'::jsonb),'[]'::jsonb))
 AS r(uid bigint,item_id text,title text,series_name text,media_type text,index_number integer,duration bigint,played_at bigint,source text)
 WHERE t.id=1 AND r.source='gateway_report') AS effective_playback_records`

func withGatewayPlayback(query string) string {
	return strings.ReplaceAll(query, "FROM twilight_playback_records", "FROM "+gatewayPlaybackProjection)
}
