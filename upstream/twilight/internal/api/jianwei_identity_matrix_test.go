package api

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/config"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestJianweiIdentityUnionTitlesLinesAndFirstTierAllLibraries(t *testing.T) {
	a := newTestApp(t)
	now := time.Now().Unix()
	a.cfg().EmbyPublicURL = "https://movies.test"
	a.cfg().EmbyURLList = []config.Line{{Name: "第二普通线路", URL: "https://movies2.test"}}
	a.cfg().EmbyWhitelistURL = "https://white.test"
	a.cfg().BotInternalSecret = strings.Repeat("identity-scope", 3)
	var policy map[string]any
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/Library/VirtualFolders":
			fmt.Fprint(w, `[{"ItemId":"movies","Name":"电影"},{"ItemId":"music","Name":"音乐"},{"ItemId":"books","Name":"小说"}]`)
		case strings.HasSuffix(r.URL.Path, "/Policy"):
			json.NewDecoder(r.Body).Decode(&policy)
			w.WriteHeader(204)
		case strings.HasSuffix(r.URL.Path, "/Views"):
			fmt.Fprint(w, `{"Items":[{"Id":"movies"},{"Id":"music"},{"Id":"books"}],"TotalRecordCount":3}`)
		default:
			fmt.Fprint(w, `{"Id":"mixed","Policy":{"IsAdministrator":false,"IsDisabled":false,"EnableAllFolders":true}}`)
		}
	}))
	defer remote.Close()
	a.cfg().EmbyURL = remote.URL
	a.cfg().EmbyToken = "controller-fixture"
	cfg := a.store().Services().Items
	cfg[0].Enabled = true
	cfg[0].LibraryIDs = []string{"music"}
	cfg[0].Lines = []string{"https://music.test", "https://music2.test"}
	cfg[0].RegisterEnabled = true
	cfg[0].RenewEnabled = true
	cfg[1].LibraryIDs = []string{"books"}
	if e := a.store().SaveServices(cfg, 0); e != nil {
		t.Fatal(e)
	}
	if e := a.store().SavePlaybackRoutes([]store.PlaybackRoute{{Host: "movies.test", Restricted: true, LibraryIDs: []string{"movies"}}, {Host: "movies2.test", Restricted: true, LibraryIDs: []string{"movies"}}}, 0); e != nil {
		t.Fatal(e)
	}
	u, e := a.store().CreateUser(store.User{Username: "mixed", Role: store.RoleNormal, Active: true, EmbyID: "mixed", TelegramID: 888123, ExpiredAt: now + 86400})
	if e != nil {
		t.Fatal(e)
	}
	a.store().UpsertRegCode(store.RegCode{Code: "mixed-music", ServiceID: "music", Type: 1, Days: 30, Active: true, UseCountLimit: 1, CreatedAt: now, ValidityTime: 720})
	u, e = a.store().ConsumeServiceCode(u.UID, u.TelegramID, "mixed-music", now)
	if e != nil {
		t.Fatal(e)
	}
	titles := a.memberTitles(u)
	if strings.Join(titles, "/") != "普通用户/音乐用户" {
		t.Fatal("multiple titles", titles)
	}
	lines, white := a.memberPlaybackLines(u)
	if len(lines) != 4 || len(white) != 0 {
		t.Fatal("multi-route union", lines, white)
	}
	if _, allowed := a.serviceHostAccess(u, "music2.test"); !allowed {
		t.Fatal("second music route denied")
	}
	if e = a.applyMediaStreamLimit(context.Background(), u); e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(policy["EnabledFolders"])
	if string(b) != `["movies","music"]` || policy["EnableAllFolders"] != false {
		t.Fatal("library union expanded unowned books", policy)
	}
	u, e = a.store().UpdateUser(u.UID, func(v *store.User) error { v.MainMembershipMissing = true; return nil })
	if e != nil {
		t.Fatal(e)
	}
	if strings.Join(a.memberTitles(u), "/") != "音乐用户" {
		t.Fatal("service-only user inherited normal title")
	}
	lines, _ = a.memberPlaybackLines(u)
	if len(lines) != 2 {
		t.Fatal("service-only user saw ordinary routes", lines)
	}
	if e = a.applyMediaStreamLimit(context.Background(), u); e != nil {
		t.Fatal(e)
	}
	b, _ = json.Marshal(policy["EnabledFolders"])
	if string(b) != `["music"]` {
		t.Fatal("service-only movies leak", policy)
	}
	u, e = a.store().UpdateUser(u.UID, func(v *store.User) error { v.Role = store.RoleWhitelist; v.WhitelistUntil = now + 120; return nil })
	if e != nil {
		t.Fatal(e)
	}
	if e = a.applyMediaStreamLimit(context.Background(), u); e != nil {
		t.Fatal(e)
	}
	if policy["EnableAllFolders"] != true || policy["IsAdministrator"] != false {
		t.Fatal("first tier lacks all libraries or obtained native admin", policy)
	}
	lines, white = a.memberPlaybackLines(u)
	if len(lines) != 4 || len(white) != 1 {
		t.Fatal("first tier routes", lines, white)
	}
	r := httptest.NewRequest("GET", "/api/v2/internal/emby-proxy", nil)
	r.Header.Set("X-JW-Gateway", a.cfg().BotInternalSecret)
	r.Header.Set("X-JW-Host", "movies.test")
	r.Header.Set("X-JW-URI", "/Users/mixed/Views")
	r.Header.Set("X-JW-Method", "GET")
	r.Header.Set("X-Emby-Token", "fixture")
	p := httptest.NewRecorder()
	a.writeMediaPermit(p, r, u.UID)
	r.Header.Set("X-JW-Permit", p.Header().Get("X-JW-Permit"))
	w := httptest.NewRecorder()
	a.handleScopedMediaProxy(w, r, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"books"`) {
		t.Fatal("line filter restricted first tier", w.Code, w.Body)
	}
	u, e = a.store().UpdateUser(u.UID, func(v *store.User) error { v.WhitelistUntil = now - 1; return nil })
	if e != nil {
		t.Fatal(e)
	}
	lines, white = a.memberPlaybackLines(effectiveMember(u))
	if len(white) != 0 || len(lines) != 2 {
		t.Fatal("expired whitelist retained routes", lines, white)
	}
	if e = a.applyMediaStreamLimit(context.Background(), u); e != nil {
		t.Fatal(e)
	}
	b, _ = json.Marshal(policy["EnabledFolders"])
	if string(b) != `["music"]` {
		t.Fatal("expired first tier retained all libraries", policy)
	}
}

func TestJianweiServiceOnlyBindDoesNotGrantMovieMonth(t *testing.T) {
	a := newTestApp(t)
	now := time.Now().Unix()
	zero := 0
	before := store.User{UID: 10, Role: store.RoleNormal, Active: true, ExpiredAt: now, PendingEmby: true, PendingEmbyDays: &zero, MainMembershipMissing: true, PendingServiceID: "music"}
	after := before
	after.EmbyID = "listener"
	after.PendingEmby = false
	after.PendingEmbyDays = nil
	a.consumePendingEmbyEntitlementOnBind(&after, before, 0)
	if after.ExpiredAt != now || after.PendingServiceID != "" || !after.MainMembershipMissing || !embyAccessExpired(after) {
		t.Fatal("binding music silently granted movies", after.ExpiredAt)
	}
	u, e := a.store().CreateUser(after)
	if e != nil {
		t.Fatal(e)
	}
	a.store().UpsertRegCode(store.RegCode{Code: "main-registration", Type: 1, Days: 30, UseCountLimit: 1, Active: true, CreatedAt: now})
	req := httptest.NewRequest("POST", "/redeem", strings.NewReader(`{"code":"main-registration"}`))
	req = req.WithContext(context.WithValue(req.Context(), principalKey, principal{User: u}))
	w := httptest.NewRecorder()
	a.handleUseCode(w, req, nil)
	if w.Code != 200 {
		t.Fatal("existing listener could not add ordinary identity", w.Code, w.Body)
	}
	u, _ = a.store().User(u.UID)
	if u.MainMembershipMissing || u.EmbyID != "listener" || u.ExpiredAt < now+29*86400 {
		t.Fatal("activation did not reuse account with independent movie duration", u.MainMembershipMissing, u.ExpiredAt)
	}
}
