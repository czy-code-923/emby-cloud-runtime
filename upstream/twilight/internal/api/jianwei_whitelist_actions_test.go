package api

import (
	"context"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestJianweiWhitelistExplicitRegistrationRenewalAndAdminBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, action string
		role         int
		until        int64
		want         int
	}{{"open", "register", store.RoleNormal, 0, 200}, {"renew-missing", "renew", store.RoleNormal, 0, 409}, {"register-existing", "register", store.RoleWhitelist, 86400, 409}, {"renew-existing", "renew", store.RoleWhitelist, 86400, 200}, {"admin", "register", store.RoleAdmin, 0, 403}} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp(t)
			now := time.Now().Unix()
			until := tc.until
			if until > 0 {
				until += now
			}
			u, e := a.store().CreateUser(store.User{Username: "white-action", Active: true, Role: tc.role, EmbyID: "white-member", ExpiredAt: now + 2*86400, WhitelistUntil: until})
			if e != nil {
				t.Fatal(e)
			}
			code := "JW-W-FIXTURE-" + tc.name
			if e = a.store().UpsertRegCode(store.RegCode{Code: code, Type: 3, WhitelistAction: tc.action, Days: 30, Active: true, UseCountLimit: 1, CreatedAt: now}); e != nil {
				t.Fatal(e)
			}
			r := httptest.NewRequest("POST", "/redeem", strings.NewReader(fmt.Sprintf(`{"code":%q}`, code)))
			r = r.WithContext(context.WithValue(r.Context(), principalKey, principal{User: u}))
			w := httptest.NewRecorder()
			a.handleUseCode(w, r, nil)
			if w.Code != tc.want {
				t.Fatal(w.Code, w.Body)
			}
			used, _ := a.store().RegCode(code)
			updated, _ := a.store().User(u.UID)
			if tc.want == 200 {
				if used.UseCount != 1 || updated.Role != store.RoleWhitelist || updated.WhitelistUntil < now+30*86400 || updated.WhitelistUntil > now+32*86400 {
					t.Fatal("whitelist finite code silently became permanent or wrong role", updated.Role, updated.WhitelistUntil)
				}
			} else if used.UseCount != 0 || updated.Role != u.Role || updated.ExpiredAt != u.ExpiredAt {
				t.Fatal("rejected purpose consumed a card or changed rights")
			}
		})
	}
}
