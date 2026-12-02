package store

import (
	"reflect"
	"testing"
)

func TestJianweiGatewayRankingSharesNativeSamplingAndHTTPReports(t *testing.T) {
	s, u, now := retentionFixture(t)
	v := PlaybackReport{UID: u.UID, Device: "phone", Item: "episode", Kind: "episode", Title: "Episode", SeriesName: "Series"}
	if e := s.ObserveGatewayPlayback(v, now); e != nil {
		t.Fatal(e)
	}
	v.Session = "http-session"
	v.Started = true
	if e := s.ObservePlaybackReport(v, now+1); e != nil {
		t.Fatal(e)
	}
	v.Started = false
	v.Position = 30
	if e := s.ObservePlaybackReport(v, now+30); e != nil {
		t.Fatal(e)
	}
	v.Session = ""
	v.Title = ""
	v.SeriesName = ""
	v.Position = 60
	if e := s.ObserveGatewayPlayback(v, now+60); e != nil {
		t.Fatal(e)
	}
	rows := s.PlaybackRecords(u.UID, now, 100)
	if len(rows) != 1 || rows[0].Duration != 59 || rows[0].Title != "Episode" || rows[0].SeriesName != "Series" {
		t.Fatal(rows)
	}
}

func TestJianweiGatewayRankingNeedsNoPluginAndRejectsDuplicatePauseSeekAndGap(t *testing.T) {
	s, u, now := retentionFixture(t)
	report := PlaybackReport{UID: u.UID, Device: "phone", Item: "episode", Kind: "episode", Title: "Episode", SeriesName: "Series", Session: "actual-session"}
	send := func(at, pos int64, paused bool) {
		t.Helper()
		report.Position = pos
		report.Paused = paused
		if e := s.ObservePlaybackReport(report, now+at); e != nil {
			t.Fatal(e)
		}
	}
	send(0, 0, false)
	send(30, 30, false)
	send(30, 30, false)
	send(40, 40, true)
	send(60, 40, false)
	send(90, 70, false)
	send(120, 99999, false)
	send(220, 100099, false)
	records := s.PlaybackRecords(u.UID, now, 100)
	if len(records) != 1 || records[0].Duration != 70 || records[0].Source != PlaybackSourceGateway || records[0].SeriesName != "Series" {
		t.Fatal(records)
	}
	// An activity-log import cannot count the same post-cutover playback again.
	if _, e := s.AddPlaybackRecordsIdempotent([]PlaybackRecord{{UID: u.UID, ItemID: "episode", Title: "Episode", MediaType: "episode", PlayedAt: now + 40, Duration: 999}}); e != nil {
		t.Fatal(e)
	}
	opts := PlaybackRankOptions{Since: now, Limit: 10, GroupBy: "series"}
	pgm, pgu, e := s.PlaybackRank(opts)
	if e != nil {
		t.Fatal(e)
	}
	mm, mu, e := s.playbackRankFromMemory(opts)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(pgm, mm) || !reflect.DeepEqual(pgu, mu) || len(pgm) != 1 || pgm[0].Duration != 70 || pgm[0].Plays != 1 {
		t.Fatal(pgm, mm, pgu, mu)
	}
}

func TestJianweiGatewayRankingKeepsDevicesAndUsersSeparateWithSameSecondStart(t *testing.T) {
	s, u, now := retentionFixture(t)
	for _, device := range []string{"a", "b"} {
		v := PlaybackReport{UID: u.UID, Device: device, Item: "film", Title: "Film", Kind: "movie", Session: "same"}
		if e := s.ObservePlaybackReport(v, now); e != nil {
			t.Fatal(e)
		}
		v.Position = 30
		if e := s.ObservePlaybackReport(v, now+30); e != nil {
			t.Fatal(e)
		}
	}
	rows := s.PlaybackRecords(u.UID, now, 100)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	total, _, _, e := s.PlaybackRecordCoverage()
	if e != nil || total != 2 {
		t.Fatal(total, e)
	}
	media, users, e := s.PlaybackRank(PlaybackRankOptions{Limit: 10})
	if e != nil || len(media) != 1 || media[0].Plays != 2 || media[0].Duration != 60 || len(users) != 1 {
		t.Fatal(media, users, e)
	}
}
