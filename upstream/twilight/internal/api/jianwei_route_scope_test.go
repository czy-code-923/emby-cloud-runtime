package api

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestJianweiPlaybackRouteScopesPermitIsolationAndRange(t *testing.T) {
	a := newTestApp(t)
	a.cfg().BotInternalSecret = strings.Repeat("route-secret", 4)
	user, e := a.store().CreateUser(store.User{Username: "route-viewer", EmbyID: "viewer", Role: store.RoleNormal, Active: true, ExpiredAt: time.Now().Unix() + 86400})
	if e != nil {
		t.Fatal(e)
	}
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Emby-Token") != "viewer-token" {
			t.Error("controller token or missing user token reached scoped media", r.URL.Path)
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("X-JW-Gateway") != "" || r.Header.Get("X-JW-Permit") != "" {
			t.Error("internal secret leaked upstream")
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/Views"):
			fmt.Fprint(w, `{"Items":[{"Id":"movies","Name":"电影"},{"Id":"tv","Name":"剧集"},{"Id":"music","Name":"音乐"}],"TotalRecordCount":3}`)
		case strings.Contains(r.URL.Path, "/Ancestors"):
			root := "music"
			if strings.Contains(r.URL.Path, "FilmA") {
				root = "movies"
			}
			if strings.Contains(r.URL.Path, "ShowB") {
				root = "tv"
			}
			fmt.Fprintf(w, `[{"Id":%q}]`, root)
		case strings.HasPrefix(r.URL.Path, "/Videos/FilmA"):
			if r.Header.Get("Range") != "bytes=0-3" {
				t.Error("Range lost")
			}
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Range", "bytes 0-3/8")
			w.WriteHeader(206)
			fmt.Fprint(w, "film")
		case r.URL.Path == "/Items":
			root := r.URL.Query().Get("ParentId")
			if root == "movies" {
				fmt.Fprint(w, `{"Items":[{"Id":"FilmA","ParentId":"movies","SortName":"A"}],"TotalRecordCount":10}`)
			} else if root == "tv" {
				fmt.Fprint(w, `{"Items":[{"Id":"ShowB","ParentId":"tv","SortName":"B"}],"TotalRecordCount":20}`)
			} else {
				t.Error("global collection was not scoped to a root")
				w.WriteHeader(500)
			}
		default:
			fmt.Fprint(w, `{"Type":"Movie"}`)
		}
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	rules := []store.PlaybackRoute{{Host: "one.example.test", Restricted: true, LibraryIDs: []string{"movies", "tv"}}, {Host: "two.example.test", Restricted: true, LibraryIDs: []string{"movies"}}, {Host: "empty.example.test", Restricted: true, LibraryIDs: []string{}}}
	if e = a.store().SavePlaybackRoutes(rules, 0); e != nil {
		t.Fatal(e)
	}
	call := func(host, path string, mutate func(*http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/v2/internal/emby-proxy", nil)
		r.Header.Set("X-JW-Gateway", a.cfg().BotInternalSecret)
		r.Header.Set("X-JW-Host", host)
		r.Header.Set("X-JW-URI", path)
		r.Header.Set("X-JW-Method", "GET")
		r.Header.Set("X-Emby-Token", "viewer-token")
		r.Header.Set("Range", "bytes=0-3")
		permit := httptest.NewRecorder()
		a.writeMediaPermit(permit, r, user.UID)
		r.Header.Set("X-JW-Permit", permit.Header().Get("X-JW-Permit"))
		if mutate != nil {
			mutate(r)
		}
		w := httptest.NewRecorder()
		a.handleScopedMediaProxy(w, r, nil)
		return w
	}
	for _, host := range []string{"one.example.test", "two.example.test"} {
		w := call(host, "/Videos/FilmA/stream.mp4", nil)
		if w.Code != 206 || w.Body.String() != "film" || w.Header().Get("Content-Range") == "" {
			t.Fatal("shared library/range failed", host, w.Code, w.Body)
		}
	}
	for _, path := range []string{"/Videos/MusicX/stream.mp4", "/Items/MusicX/Images/Primary", "/Items/MusicX/Download", "/Items?ParentId=music", "/Items?parentid=music"} {
		if w := call("one.example.test", path, nil); w.Code != 403 {
			t.Fatal("off-route item escaped", path, w.Code, w.Body)
		}
	}
	if w := call("two.example.test", "/Items/ShowB", nil); w.Code != 403 {
		t.Fatal("other line's library escaped", w.Code)
	}
	w := call("one.example.test", "/Users/viewer/Views", nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), `"music"`) || !strings.Contains(w.Body.String(), `"tv"`) {
		t.Fatal("views", w.Code, w.Body)
	}
	w = call("one.example.test", "/Items?StartIndex=1&Limit=1&SortBy=SortName", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"ShowB"`) || !strings.Contains(w.Body.String(), `"TotalRecordCount":30`) {
		t.Fatal("merged pagination lost permitted records or count", w.Code, w.Body)
	}
	if w = call("empty.example.test", "/Items", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"Items":[]`) {
		t.Fatal("empty scope exposed items", w.Code, w.Body)
	}
	for _, mutate := range []func(*http.Request){func(r *http.Request) { r.Header.Set("X-JW-Host", "other.test") }, func(r *http.Request) { r.Header.Set("X-JW-URI", "/Items?Ids=MusicX") }, func(r *http.Request) { r.Header.Set("X-Emby-Token", "other-token") }, func(r *http.Request) { r.Method = "POST" }, func(r *http.Request) { r.Header.Set("X-JW-Permit", "forged") }, func(r *http.Request) { r.Header.Set("X-JW-Gateway", "wrong") }} {
		if w = call("one.example.test", "/Items", mutate); w.Code != 403 {
			t.Fatal("permit replay crossed identity/host/path/method", w.Code)
		}
	}
	// Metadata pagination with an already allowed ParentId retains native totals.
	scope := mediaRouteScope{a: a, uid: "viewer", token: "viewer-token", roots: map[string]bool{"movies": true}, memo: map[string]bool{}}
	var page any
	json.Unmarshal([]byte(`{"Items":[{"Id":"FilmA","ParentId":"movies"}],"TotalRecordCount":99}`), &page)
	filtered, _ := scope.filterJSON(context.Background(), page, true)
	raw, _ := json.Marshal(filtered)
	if !strings.Contains(string(raw), `"TotalRecordCount":99`) {
		t.Fatal("native page count was truncated", string(raw))
	}
}

func TestJianweiPlaybackRouteAdminDiscoversLibrariesAndDraftEntries(t *testing.T) {
	a := newTestApp(t)
	a.cfg().EmbyPublicURL = "https://ordinary.test"
	a.cfg().EmbyWhitelistURL = "https://white.test"
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `[{"ItemId":"movies","Name":"电影","CollectionType":"movies"},{"ItemId":"tv","Name":"剧集","CollectionType":"tvshows"}]`)
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	a.cfg().EmbyToken = "controller-fixture"
	services := a.store().Services().Items
	services[0].Lines = []string{"https://music.test"}
	if e := a.store().SaveServices(services, 0); e != nil {
		t.Fatal(e)
	}
	found := false
	for _, entry := range a.playbackRouteEntries() {
		if entry.Kind == "music" && entry.Profile != "" && !entry.Enabled {
			found = true
		}
	}
	if !found {
		t.Fatal("draft service missing certificate entry")
	}
	if len(a.configuredIngressOrigins()) != 5 {
		t.Fatal("draft certificate origin not listed", a.configuredIngressOrigins())
	}
	request := func(role int, method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v2/admin/playback-routes", strings.NewReader(body))
		r.Header.Set("X-Twilight-Client", "webui")
		r.Header.Set("X-Twilight-Intent", "playback-routes")
		r = r.WithContext(context.WithValue(r.Context(), principalKey, principal{User: store.User{UID: 1, Role: role}}))
		w := httptest.NewRecorder()
		a.handleAdminPlaybackRoutes(w, r, nil)
		return w
	}
	if w := request(store.RoleNormal, "GET", ""); w.Code != 403 {
		t.Fatal("ordinary user read route settings", w.Code)
	}
	w := request(store.RoleAdmin, "GET", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "电影") {
		t.Fatal(w.Code, w.Body)
	}
	for _, body := range []string{`{"revision":0,"items":[{"host":"unknown.test","restricted":true,"library_ids":["movies"]}]}`, `{"revision":0,"items":[{"host":"ordinary.test","restricted":true,"library_ids":["absent"]}]}`} {
		if w := request(store.RoleAdmin, "PUT", body); w.Code != 400 {
			t.Fatal("unconfigured route/library accepted", w.Code, w.Body)
		}
	}
	body := `{"revision":0,"items":[{"host":"ordinary.test","restricted":true,"library_ids":["movies"]},{"host":"white.test","restricted":true,"library_ids":["movies"]}]}`
	if w := request(store.RoleAdmin, "PUT", body); w.Code != 200 {
		t.Fatal("same library on multiple lines rejected", w.Code, w.Body)
	}
	if w := request(store.RoleAdmin, "PUT", body); w.Code != 409 {
		t.Fatal("stale save accepted", w.Code)
	}
	// Explicit route selection can narrow a service, never escape its own root.
	items := a.store().PlaybackRoutes().Items
	items = append(items, store.PlaybackRoute{Host: "music.test", Restricted: true, LibraryIDs: []string{"movies"}})
	if e := a.store().SavePlaybackRoutes(items, 1); e != nil {
		t.Fatal(e)
	}
	if ids, restricted := a.playbackRouteScope("music.test"); !restricted || len(ids) != 0 {
		t.Fatal("service route selection expanded service library permissions", ids)
	}
}
