package api

import (
	"context"
	"github.com/prejudice-studio/twilight/internal/security"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http/httptest"
	"testing"
)

func TestJianweiSecondConfirmationUsesCurrentPasswordWithStalePrincipal(t *testing.T) {
	a := newTestApp(t)
	oldHash, _ := security.HashPassword("rotation-old-fixture")
	user, err := a.store().CreateUser(store.User{Username: "rotation-admin", PasswordHash: oldHash, Role: store.RoleAdmin, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	newHash, _ := security.HashPassword("rotation-new-fixture")
	if _, err = a.store().UpdateUser(user.UID, func(u *store.User) error { u.PasswordHash = newHash; return nil }); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/api/v2/admin/confirmation", nil)
	request = request.WithContext(context.WithValue(request.Context(), principalKey, principal{User: user}))
	for _, tc := range []struct {
		password string
		ok       bool
	}{{"rotation-old-fixture", false}, {"rotation-new-fixture", true}} {
		w := httptest.NewRecorder()
		if got := a.twoFactorPassword(w, request, map[string]any{"password": tc.password}); got != tc.ok {
			t.Fatalf("current-password confirmation mismatch: %t", got)
		}
	}
}
