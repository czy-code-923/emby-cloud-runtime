package api

import (
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestJianweiPlaybackReportAcceptedAcrossHostsAndCloudRedirectWithoutInventingTime(t *testing.T) {
	a := newTestApp(t)
	a.cfg().BotInternalSecret = strings.Repeat("report-fixture", 3)
	u, e := a.store().CreateUser(store.User{Username: "reporting-viewer", Role: store.RoleNormal, Active: true, EmbyID: "native-report", ExpiredAt: time.Now().Add(24 * time.Hour).Unix()})
	if e != nil {
		t.Fatal(e)
	}
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Items" {
			fmt.Fprint(w, `{"Items":[{"Id":"film","Type":"Movie"}]}`)
			return
		}
		if strings.Contains(r.URL.Path, "/stream") {
			w.Header().Set("Location", "https://cloud.example.test/file")
			w.WriteHeader(302)
			return
		}
		w.WriteHeader(204)
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	a.cfg().EmbyToken = "fixture"
	request := func(host, path, body string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/v2/internal/emby-proxy", strings.NewReader(body))
		r.Header.Set("X-JW-URI", path)
		r.Header.Set("X-JW-Method", "POST")
		r.Header.Set("X-JW-Host", host)
		r.Header.Set("X-Emby-Device-Id", "same-device")
		r.Header.Set("X-Emby-Token", "fixture")
		p := httptest.NewRecorder()
		a.writeMediaPermit(p, r, u.UID)
		r.Header.Set("X-JW-Permit", p.Header().Get("X-JW-Permit"))
		r.Header.Set("X-JW-Gateway", a.cfg().BotInternalSecret)
		w := httptest.NewRecorder()
		a.handleScopedMediaProxy(w, r, nil)
		if w.Code != 204 {
			t.Fatal(host, w.Code, w.Body.String())
		}
	}
	request("first.test", "/Sessions/Playing", `{"ItemId":"film","PlaySessionId":"same","PositionTicks":0}`)
	request("added.test", "/emby/Sessions/Playing/Progress", `{"ItemId":"film","PlaySessionId":"same","PositionTicks":10000000}`)
	request("renamed.test", "/Sessions/Playing/Stopped", `{"ItemId":"film","PlaySessionId":"same","PositionTicks":10000000}`)
	v, _ := a.store().MemberViewing(u.UID, time.Now().Unix())
	if v.Seconds != 0 || v.LastWatchedAt != 0 {
		t.Fatal("rapid reports fabricated elapsed viewing", v)
	}
	if v.Quality != "gateway_and_server_samples" {
		t.Fatal("accepted non-default host report was ignored", v)
	}
}
