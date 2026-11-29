package api

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestJianwei302RedirectKeepsClientTransferAndNativeViewingReports(t *testing.T) {
	a := newTestApp(t)
	a.cfg().BotInternalSecret = strings.Repeat("redirect-fixture", 3)
	u, e := a.store().CreateUser(store.User{Username: "direct-viewer", Role: store.RoleNormal, Active: true, EmbyID: "direct-native", ExpiredAt: time.Now().Add(24 * time.Hour).Unix()})
	if e != nil {
		t.Fatal(e)
	}
	if e = a.store().SetRetentionEnabled(true, 1); e != nil {
		t.Fatal(e)
	}
	var cdnHits atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { cdnHits.Add(1); w.Write([]byte("fixture-media")) }))
	defer cdn.Close()
	var paused atomic.Bool
	var ticks atomic.Int64
	ticks.Store(500000000)
	var nativeSessionHits atomic.Int32
	var policy map[string]any
	location := cdn.URL + "/signed-file?ticket=fixture-only"
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/Videos/"):
			w.Header().Set("Location", location)
			w.WriteHeader(http.StatusFound)
		case r.URL.Path == "/Sessions":
			nativeSessionHits.Add(1)
			fmt.Fprintf(w, `[{"Id":"direct-session","UserId":"direct-native","NowPlayingItem":{"Id":"direct-film","Type":"Movie"},"PlayState":{"PositionTicks":%d,"IsPaused":%t}}]`, ticks.Load(), paused.Load())
		case strings.HasSuffix(r.URL.Path, "/Policy"):
			json.NewDecoder(r.Body).Decode(&policy)
			w.WriteHeader(204)
		default:
			fmt.Fprint(w, `{"Id":"direct-native","Policy":{"IsAdministrator":false,"EnableAllFolders":true,"EnableVideoPlaybackTranscoding":true,"EnableAudioPlaybackTranscoding":true,"EnablePlaybackRemuxing":true}}`)
		}
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	a.cfg().EmbyToken = "native-fixture"
	if e = a.applyMediaStreamLimit(context.Background(), u); e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{"EnableVideoPlaybackTranscoding", "EnableAudioPlaybackTranscoding", "EnablePlaybackRemuxing"} {
		if policy[key] != false {
			t.Fatal("local processing permission remained enabled", key)
		}
	}
	r := httptest.NewRequest("GET", "/api/v2/internal/emby-proxy", nil)
	r.Header.Set("X-JW-URI", "/Videos/direct-film/stream.mp4?Static=true")
	r.Header.Set("X-JW-Method", "GET")
	r.Header.Set("X-JW-Host", "media.example.test")
	r.Header.Set("X-Emby-Token", "viewer-fixture")
	permit := httptest.NewRecorder()
	a.writeMediaPermit(permit, r, u.UID)
	r.Header.Set("X-JW-Permit", permit.Header().Get("X-JW-Permit"))
	r.Header.Set("X-JW-Gateway", a.cfg().BotInternalSecret)
	w := httptest.NewRecorder()
	a.handleScopedMediaProxy(w, r, nil)
	if w.Code != 302 || w.Header().Get("Location") != location || cdnHits.Load() != 0 {
		t.Fatal("gateway followed or rewrote a direct link", w.Code, cdnHits.Load())
	}
	// No media bytes passed through the controller. Only actual native session
	// observations can advance the confirmed interval.
	now := time.Now().Unix()
	if e = a.store().ObserveRetention([]store.RetentionObservation{{UID: u.UID, Session: "direct-session", Item: "direct-film", Position: 20, Playing: true}}, now-31); e != nil {
		t.Fatal(e)
	}
	if _, _, e = a.runRetention(context.Background()); e != nil {
		t.Fatal(e)
	}
	before, _ := a.store().RetentionView(u.UID, time.Now().Unix())
	if before.Seconds < 29 || before.Seconds > 32 || nativeSessionHits.Load() != 1 {
		t.Fatal("302 lost native viewing reports", before.Seconds)
	}
	paused.Store(true)
	ticks.Store(510000000)
	time.Sleep(1100 * time.Millisecond)
	if _, _, e = a.runRetention(context.Background()); e != nil {
		t.Fatal(e)
	}
	after, _ := a.store().RetentionView(u.UID, time.Now().Unix())
	if after.Seconds != before.Seconds {
		t.Fatal("paused redirected playback earned time")
	}
}
