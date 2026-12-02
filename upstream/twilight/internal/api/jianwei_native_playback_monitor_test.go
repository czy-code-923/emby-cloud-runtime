package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prejudice-studio/twilight/internal/store"
)

func TestJianweiNativePlaybackRenewsLimitsAndCloudWithoutRanking(t *testing.T) {
	a := newTestApp(t)
	a.cfg().PlayRankEnabled = false
	a.cfg().MediaLimitsEnabled = true
	a.cfg().MediaNormalStreams = 1
	policy := a.store().RetentionPolicy()
	if policy.Enabled {
		if err := a.store().SetRetentionEnabled(false, policy.Revision); err != nil {
			t.Fatal(err)
		}
	}
	u, err := a.store().CreateUser(store.User{Username: "ws-user", EmbyID: "ws-native", Active: true, Role: store.RoleNormal})
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	if err := a.store().RememberMediaClientLogin(hash, u.EmbyID, "ws-device"); err != nil {
		t.Fatal(err)
	}
	if err := a.store().RememberMediaClientLogin(strings.Repeat("b", 64), "foreign-native", "ws-device"); err != nil {
		t.Fatal(err)
	}
	events := make(chan map[string]string, 4)
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/playback" || r.Header.Get("X-JW-Resolver") != strings.Repeat("s", 32) {
			t.Error("unexpected cloud call")
		}
		var event map[string]string
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			t.Error(err)
		}
		events <- event
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer cloud.Close()
	t.Setenv("JW_MEDIA_RESOLVER_URL", cloud.URL)
	t.Setenv("JW_MEDIA_RESOLVER_SECRET", strings.Repeat("s", 32))
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `[{"Id":"ws-session","UserId":"ws-native","DeviceId":"ws-device","LastActivityDate":%q,"NowPlayingItem":{"Id":"film-a","Type":"Movie"},"PlayState":{"PositionTicks":300000000,"IsPaused":false}}]`, time.Now().UTC().Format(time.RFC3339))
	}))
	defer native.Close()
	a.cfg().EmbyURL, a.cfg().EmbyToken = native.URL, "fixture-native"
	if _, _, err := a.runRetention(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-events:
		if event["viewer"] != companionViewerHash(u.EmbyID, hash) || event["item_id"] != "film-a" || event["event"] != "progress" {
			t.Fatal("wrong viewer or cloud lease", event)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("native session did not renew cloud lease")
	}
	if err := a.store().ClaimMediaPlayback(u.UID, "new-device", "film-b", time.Now().Unix(), func(user store.User) int { _, n := mediaLimits(a.cfg(), user); return n }); !errors.Is(err, store.ErrConflict) {
		t.Fatal("native playback failed to occupy global concurrent slot", err)
	}
	if rows := a.store().PlaybackRecords(u.UID, 0, 10); len(rows) != 0 {
		t.Fatal("lease monitoring invented viewing statistics", rows)
	}
	select {
	case event := <-events:
		t.Fatal("foreign token received a lease renewal", event)
	default:
	}
}
