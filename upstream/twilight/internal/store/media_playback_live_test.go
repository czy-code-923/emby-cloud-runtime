package store

import (
	"testing"
	"time"
)

func TestJianweiMediaPlaybackLimitsAreSharedByDeviceAndUserAcrossRoutes(t *testing.T) {
	s, u, _ := retentionFixture(t)
	var err error
	now := time.Now().Unix()
	limit := 2
	quota := func(User) int { return limit }
	if err = s.ClaimMediaPlayback(u.UID, "phone", "film", now, quota); err != nil {
		t.Fatal(err)
	}
	if len(s.LiveMediaPlayback(u.UID, now)) != 0 {
		t.Fatal("redirect reservation must not appear as viewing")
	}
	// The API has no hostname argument: another route cannot acquire another pool.
	if err = s.ClaimMediaPlayback(u.UID, "phone", "film", now+1, quota); err != nil {
		t.Fatal(err)
	}
	if err = s.ClaimMediaPlayback(u.UID, "tv", "film", now+1, quota); err != nil {
		t.Fatal(err)
	}
	if err = s.ClaimMediaPlayback(u.UID, "tablet", "film", now+2, quota); err != ErrConflict {
		t.Fatal("quota", err)
	}
	if err = s.ObserveMediaPlayback(PlaybackReport{UID: u.UID, Device: "phone", Item: "film", Session: "play1", Kind: "movie", Started: true}, now+2); err != nil {
		t.Fatal(err)
	}
	if len(s.LiveMediaPlayback(u.UID, now+3)) != 1 {
		t.Fatal("real report missing")
	}
	limit = 1
	if err = s.ClaimMediaPlayback(u.UID, "tv", "film", now+4, quota); err != ErrConflict {
		t.Fatal("lowered limit", err)
	}
	if err = s.ClaimMediaPlayback(u.UID, "phone", "film", now+4, quota); err != nil {
		t.Fatal("oldest device kept", err)
	}
	limit = 3
	if err = s.ClaimMediaPlayback(u.UID, "tablet", "film", now+5, quota); err != nil {
		t.Fatal("raised limit", err)
	}
	if err = s.ObserveMediaPlayback(PlaybackReport{UID: u.UID, Device: "phone", Item: "film", Session: "stale-other", Stopped: true}, now+6); err != nil {
		t.Fatal(err)
	}
	if len(s.LiveMediaPlayback(u.UID, now+6)) != 1 {
		t.Fatal("stale stop removed current playback")
	}
	if err = s.ObserveMediaPlayback(PlaybackReport{UID: u.UID, Device: "phone", Item: "film", Session: "play1", Stopped: true}, now+7); err != nil {
		t.Fatal(err)
	}
	if len(s.LiveMediaPlayback(u.UID, now+7)) != 0 {
		t.Fatal("stop not reflected")
	}
	limit = 1
	if err = s.ClaimMediaPlayback(u.UID, "new", "film", now+100, quota); err != nil {
		t.Fatal("expired leases", err)
	}
}
