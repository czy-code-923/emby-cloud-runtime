package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prejudice-studio/twilight/internal/store"
)

func TestJianweiReleasedDeviceCanAuthenticateAgainWithinQuota(t *testing.T) {
	a := newTestApp(t)
	u, err := a.store().CreateUser(store.User{Username: "release-login", TelegramID: 903173, EmbyID: "viewer", Active: true, Role: store.RoleNormal, ExpiredAt: time.Now().Add(time.Hour).Unix(), MediaRevokedDevices: []string{"legacy-phone"}})
	if err != nil {
		t.Fatal(err)
	}
	a.cfg().BotInternalSecret = strings.Repeat("s", 32)
	a.cfg().MediaLimitsEnabled = true
	a.cfg().MediaNormalDevices = 1
	serial := 0
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/Users/AuthenticateByName":
			if r.Header.Get("X-Emby-Device-Name") == "wrong-password" {
				w.WriteHeader(401)
				return
			}
			serial++
			fmt.Fprintf(w, `{"AccessToken":"login-%d","User":{"Id":"viewer","Policy":{"IsAdministrator":false}},"SessionInfo":{"DeviceId":%q,"Client":"Yamby"}}`, serial, r.Header.Get("X-Emby-Device-Id"))
		case "/Sessions":
			w.Write([]byte(`[]`))
		case "/Users/viewer":
			w.Write([]byte(`{"Id":"viewer","Policy":{"IsAdministrator":false}}`))
		case "/Users/viewer/Policy":
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	a.cfg().EmbyToken = "server-token"
	login := func(device, name string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/v2/internal/emby-login", strings.NewReader(`{"Username":"release-login","Pw":"fixture"}`))
		r.Header.Set("X-JW-Gateway", a.cfg().BotInternalSecret)
		r.Header.Set("X-Emby-Device-Id", device)
		r.Header.Set("X-Emby-Device-Name", name)
		w := httptest.NewRecorder()
		a.handleMediaClientLogin(w, r, nil)
		return w
	}
	if w := login("legacy-phone", "wrong-password"); w.Code != 401 {
		t.Fatal(w.Code, w.Body)
	}
	if current, _ := a.store().User(u.UID); !mediaDeviceRevoked(current, "legacy-phone") {
		t.Fatal("bad credentials cleared release")
	}
	if w := login("legacy-phone", "phone"); w.Code != 200 {
		t.Fatal("legacy release blocked password login", w.Code, w.Body)
	}
	if w := login("legacy-phone", "phone"); w.Code != 200 {
		t.Fatal("same device counted twice", w.Code, w.Body)
	}
	if w := login("second-phone", "phone"); w.Code != 403 {
		t.Fatal("quota bypass", w.Code, w.Body)
	}
	if _, found := a.store().MediaClientLogin(a.mediaTokenHash("login-3")); found {
		t.Fatal("over-quota token admitted")
	}
	u, _ = a.store().User(u.UID)
	if len(u.MediaDevices) != 1 || mediaDeviceRevoked(u, "legacy-phone") {
		t.Fatal(u.MediaDevices, u.MediaRevokedDevices)
	}
	if good, message, _ := a.invokeMember(context.Background(), u, a.handleMemberSecurityCode, map[string]any{"new_code": "123456"}); !good {
		t.Fatal(message)
	}
	u, _ = a.store().User(u.UID)
	if good, message, _ := a.invokeMember(context.Background(), u, a.handleMemberReleaseDevice, map[string]any{"device_id": "legacy-phone", "security_code": "123456"}); !good {
		t.Fatal(message)
	}
	for _, token := range []string{"login-1", "login-2"} {
		if _, found := a.store().MediaClientLogin(a.mediaTokenHash(token)); found {
			t.Fatal("old token still admitted", token)
		}
	}
	if e := a.store().ClaimMediaDevice(u.UID, "legacy-phone", "old-import", func(store.User) int { return 1 }); e == nil {
		t.Fatal("import silently restored release")
	}
	if w := login("second-phone", "phone"); w.Code != 200 {
		t.Fatal("slot not freed", w.Code, w.Body)
	}
	if w := login("legacy-phone", "phone"); w.Code != 403 {
		t.Fatal("relogin bypassed full quota", w.Code, w.Body)
	}
	if e := a.store().RemoveMediaDevice(u.UID, "second-phone"); e != nil {
		t.Fatal(e)
	}
	if w := login("legacy-phone", "phone"); w.Code != 200 {
		t.Fatal("released device permanently blocked", w.Code, w.Body)
	}
	if current, _ := a.store().User(u.UID); len(current.MediaDevices) != 1 || current.MediaDevices[0].ID != "legacy-phone" {
		t.Fatal(current.MediaDevices)
	}
}
