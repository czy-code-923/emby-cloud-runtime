package api

import (
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestJianweiRestrictedRequestsFollowEffectiveWhitelistClock(t *testing.T) {
	a := newTestApp(t)
	a.cfg().MediaRequestWhitelistOnly = true
	for _, tc := range []struct {
		role         int
		until        int64
		active, want bool
	}{
		{store.RoleAdmin, 0, true, true},
		{store.RoleWhitelist, 0, true, true},
		{store.RoleWhitelist, time.Now().Unix() + 3600, true, true},
		{store.RoleWhitelist, time.Now().Unix() - 1, true, false},
		{store.RoleNormal, 0, true, false},
		{store.RoleNormal, time.Now().Unix() + 3600, true, false},
		{store.RoleAdmin, 0, false, false},
	} {
		u := store.User{UID: 1, Role: tc.role, WhitelistUntil: tc.until, Active: tc.active}
		if a.mediaRequestAllowed(u) != tc.want {
			t.Fatalf("policy mismatch %+v", tc)
		}
	}
	a.cfg().MediaRequestWhitelistOnly = false
	if !a.mediaRequestAllowed(store.User{Active: true, Role: store.RoleNormal}) {
		t.Fatal("legacy ordinary policy changed")
	}
	a.cfg().MediaRequestEnabled = false
	if a.mediaRequestAllowed(store.User{Active: true, Role: store.RoleAdmin}) {
		t.Fatal("global disable bypassed")
	}
}

func TestJianweiRestrictedRequestRoutesDenyBeforeInventoryOrPayloadParsing(t *testing.T) {
	a := newTestApp(t)
	_ = registerAndLogin(t, a, "admin", "Admin123456")
	cookies := mediaRequesterForTest(t, a, "restricted-member", 91234)
	a.cfg().MediaRequestWhitelistOnly = true
	for _, path := range []string{"/api/v2/media/requests", "/api/v1/media/request"} {
		rr := doJSON(a, http.MethodPost, path, `{"title":"must not create","media_id":123}`, cookies)
		if rr.Code != 403 {
			t.Fatalf("%s returned %d %s", path, rr.Code, rr.Body)
		}
	}
	for _, path := range []string{"/api/v2/media/search?q=fixture", "/api/v1/media/search?q=fixture"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("%s returned %d", path, w.Code)
		}
	}
	u, _ := a.store().FindUserByUsername("restricted-member")
	if a.memberAccount(u)["requests_enabled"] != false {
		t.Fatal("Mini App exposed restricted action")
	}
	if len(a.store().ListMediaRequests(u.UID, false)) != 0 {
		t.Fatal("denied request persisted")
	}
	_, err := a.store().UpdateUser(u.UID, func(v *store.User) error {
		v.Role = store.RoleWhitelist
		v.WhitelistUntil = time.Now().Unix() + 3600
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Empty search performs no remote lookup. Same session immediately gains
	// access; no login/session reset or permission copy is needed.
	r := httptest.NewRequest(http.MethodGet, "/api/v2/media/search?q=", strings.NewReader(""))
	for _, cookie := range cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("valid whitelist not applied %d %s", w.Code, w.Body)
	}
}
