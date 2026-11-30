package api

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestJianweiNativeLibraryGuidAndSharedLineUserData(t *testing.T) {
	a := newTestApp(t)
	var policy map[string]any
	favorite := false
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/Library/VirtualFolders":
			fmt.Fprint(w, `[{"ItemId":"3","Guid":"guid-movies"},{"ItemId":"5","Guid":"guid-shows"},{"ItemId":"7","Guid":"guid-music"}]`)
		case strings.HasSuffix(r.URL.Path, "/Policy"):
			json.NewDecoder(r.Body).Decode(&policy)
			w.WriteHeader(204)
		case r.URL.Path == "/Users/viewer/FavoriteItems/8":
			if r.URL.Query().Get("UserId") != "viewer" {
				t.Error("write changed account")
			}
			favorite = r.Method == "POST"
			fmt.Fprint(w, `{}`)
		case r.URL.Path == "/Users/viewer/Views":
			if !strings.Contains(fmt.Sprint(policy["EnabledFolders"]), "guid-movies") {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `{"Items":[{"Id":"3"},{"Id":"5"}],"TotalRecordCount":2}`)
		case r.URL.Path == "/Items/8/Ancestors":
			fmt.Fprint(w, `[{"Id":"3"}]`)
		case r.URL.Path == "/Items/8":
			if r.URL.Query().Get("UserId") != "viewer" || r.URL.Query().Get("EnableUserData") != "true" {
				t.Error("generic item lost shared account context")
			}
			fmt.Fprintf(w, `{"Id":"8","ParentId":"3","UserData":{"IsFavorite":%t,"PlaybackPositionTicks":400000000}}`, favorite)
		default:
			fmt.Fprint(w, `{"Id":"viewer","Policy":{"EnableAllFolders":false,"EnabledFolders":["guid-movies"],"IsAdministrator":false}}`)
		}
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	a.cfg().EmbyToken = "admin-fixture"
	a.cfg().EmbyPublicURL = "https://one.test"
	a.cfg().BotInternalSecret = strings.Repeat("repair-scope", 3)
	u, e := a.store().CreateUser(store.User{Username: "guid-viewer", EmbyID: "viewer", Active: true, Role: store.RoleNormal, ExpiredAt: time.Now().Add(time.Hour).Unix()})
	if e != nil {
		t.Fatal(e)
	}
	if e = a.store().SavePlaybackRoutes([]store.PlaybackRoute{{Host: "one.test", Restricted: true, LibraryIDs: []string{"3", "5"}}, {Host: "two.test", Restricted: true, LibraryIDs: []string{"3", "5"}}}, 0); e != nil {
		t.Fatal(e)
	}
	if e = a.applyMediaStreamLimit(context.Background(), u); e != nil {
		t.Fatal(e)
	}
	if fmt.Sprint(policy["EnabledFolders"]) != "[guid-movies]" {
		t.Fatal("manual GUID baseline broadened or numeric IDs used", policy)
	}
	call := func(host, path, method string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v2/internal/emby-proxy", nil)
		r.Header.Set("X-JW-Gateway", a.cfg().BotInternalSecret)
		r.Header.Set("X-JW-Host", host)
		r.Header.Set("X-JW-URI", path)
		r.Header.Set("X-JW-Method", method)
		r.Header.Set("X-Emby-Token", "member-fixture")
		permit := httptest.NewRecorder()
		a.writeMediaPermit(permit, r, u.UID)
		r.Header.Set("X-JW-Permit", permit.Header().Get("X-JW-Permit"))
		w := httptest.NewRecorder()
		a.handleScopedMediaProxy(w, r, nil)
		return w
	}
	for _, host := range []string{"one.test", "two.test"} {
		if w := call(host, "/Users/viewer/Views", "GET"); w.Code != 200 {
			t.Fatal(host, w.Code, w.Body)
		}
	}
	if w := call("one.test", "/Users/viewer/FavoriteItems/8", "POST"); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	for _, host := range []string{"one.test", "two.test"} {
		w := call(host, "/Items/8", "GET")
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"IsFavorite":true`) || !strings.Contains(w.Body.String(), `400000000`) || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("cross-line state differs", host, w.Code, w.Body)
		}
	}
}

func TestJianweiDeviceRegistryOnlyCurrentPlayingAndBoundToken(t *testing.T) {
	a := newTestApp(t)
	now := time.Now()
	u, e := a.store().CreateUser(store.User{Username: "registry-viewer", TelegramID: 903171, EmbyID: "viewer", Active: true, Role: store.RoleNormal, ExpiredAt: now.Add(time.Hour).Unix(), MediaRevokedDevices: []string{"revoked"}})
	if e != nil {
		t.Fatal(e)
	}
	stopCommand := ""
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/Playing/Stop") {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			stopCommand = asString(body["Command"])
			w.WriteHeader(204)
			return
		}
		fmt.Fprintf(w, `[{"Id":"fresh-session","UserId":"viewer","DeviceId":"fresh","LastActivityDate":%q,"NowPlayingItem":{"Id":"8"}},{"UserId":"viewer","DeviceId":"revoked","LastActivityDate":%q,"NowPlayingItem":{"Id":"8"}},{"UserId":"viewer","DeviceId":"stale","LastActivityDate":%q,"NowPlayingItem":{"Id":"8"}},{"UserId":"other","DeviceId":"foreign","LastActivityDate":%q,"NowPlayingItem":{"Id":"8"}}]`, now.Format(time.RFC3339), now.Format(time.RFC3339), now.Add(-5*time.Minute).Format(time.RFC3339), now.Format(time.RFC3339))
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	a.cfg().EmbyToken = "registry-fixture"
	ok, _, data := a.invokeMember(context.Background(), u, a.handleMemberDeviceRegistry, nil)
	if !ok {
		t.Fatal(data)
	}
	raw, _ := json.Marshal(data)
	if !strings.Contains(string(raw), `"playing_streams":1`) || strings.Contains(string(raw), `"device_id":"revoked"`) || strings.Contains(string(raw), `"device_id":"stale"`) {
		t.Fatal(string(raw))
	}
	hash := a.mediaTokenHash("fixture-bound")
	if e = a.store().RememberMediaClientLogin(hash, u.EmbyID, "fresh"); e != nil {
		t.Fatal(e)
	}
	a.cfg().BotInternalSecret = strings.Repeat("device-repair", 3)
	r := httptest.NewRequest("GET", "/api/v2/internal/emby-access", nil)
	r.Header.Set("X-JW-Gateway", a.cfg().BotInternalSecret)
	r.Header.Set("X-JW-URI", "/Items")
	r.Header.Set("X-Emby-Token", "fixture-bound")
	r.Header.Set("X-Emby-Device-Id", "forged")
	w := httptest.NewRecorder()
	a.handleMediaGatewayAccess(w, r, nil)
	if w.Code != 403 {
		t.Fatal("token device spoof accepted", w.Code)
	}
	if e = a.store().ClaimMediaDevice(u.UID, "fresh", "phone", func(store.User) int { return 3 }); e != nil {
		t.Fatal(e)
	}
	if good, _, _ := a.invokeMember(context.Background(), u, a.handleMemberSecurityCode, map[string]any{"new_code": "123456"}); !good {
		t.Fatal("fixture security code")
	}
	u, _ = a.store().User(u.UID)
	if good, message, _ := a.invokeMember(context.Background(), u, a.handleMemberReleaseDevice, map[string]any{"device_id": "fresh", "security_code": "123456"}); !good {
		t.Fatal(message)
	}
	if stopCommand != "Stop" {
		t.Fatal("release did not send native stop command", stopCommand)
	}
	if _, found := a.store().MediaClientLogin(hash); found {
		t.Fatal("revocation left token usable")
	}
}

func TestJianweiIdentityCodeFilterAndMemberSearch(t *testing.T) {
	u := store.User{UID: 2, Username: "tg_899", EmbyUsername: "cc", TelegramUsername: "jwmember"}
	for _, q := range []string{"cc", "@jwmember", "tg_899 cc", "2"} {
		if !adminUserMatchesSearch(u, q) {
			t.Fatal("search missed", q)
		}
	}
	codes := []store.RegCode{{Type: 1}, {Type: 3}, {Type: 2, ServiceID: "music"}}
	for i, id := range []string{"normal", "whitelist", "music"} {
		f := regcodeListFilterFromQuery(url.Values{"service_id": {id}})
		g := regcodeListFilterFromPayload(map[string]any{"filter": map[string]any{"service_id": id}})
		for j, c := range codes {
			if f.matches(c) != (i == j) || g.matches(c) != f.matches(c) {
				t.Fatal("list/batch identity scope mismatch", id, c)
			}
		}
	}
}
