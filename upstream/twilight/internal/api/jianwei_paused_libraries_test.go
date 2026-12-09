package api

import (
	"context"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestJianweiPausedLibrariesAlsoRestrictFullAccessWithoutChangingNativeOwner(t *testing.T) {
	a := newTestApp(t)
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"ItemId":"11","Guid":"guid-video","Name":"影视"},{"ItemId":"52","Guid":"guid-music","Name":"音乐"}]`)
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	a.cfg().EmbyToken = "fixture-native-admin-token"
	a.cfg().EmbyDisabledLibraryIDs = []string{"52"}
	user := store.User{Role: store.RoleAdmin, ExpiredAt: time.Now().Add(time.Hour).Unix()}
	policy := map[string]any{"IsAdministrator": false, "EnableAllFolders": true}
	before := a.servicePolicyStamp(user)
	if err := a.applyServiceLibraryPolicy(context.Background(), user, policy); err != nil {
		t.Fatal(err)
	}
	if policy["EnableAllFolders"] != false || fmt.Sprint(policy["EnabledFolders"]) != "[guid-video]" {
		t.Fatal("paused library remained accessible", policy)
	}
	a.cfg().EmbyDisabledLibraryIDs = nil
	if before == a.servicePolicyStamp(user) {
		t.Fatal("library pause did not invalidate policy stamp")
	}
	a.cfg().EmbyDisabledLibraryIDs = []string{"52"}
	policy["IsAdministrator"] = true
	if err := a.applyServiceLibraryPolicy(context.Background(), user, policy); err != nil || policy["EnableAllFolders"] != true {
		t.Fatal("private native owner lost management access")
	}
}

func TestJianweiPublicUserDiscoveryReturnsEmptyListAfterGatewayPermit(t *testing.T) {
	a := newTestApp(t)
	a.cfg().BotInternalSecret = strings.Repeat("fixture-secret", 4)
	r := httptest.NewRequest("GET", "/api/v2/internal/emby-proxy", nil)
	r.Header.Set("X-JW-Host", "play.example")
	r.Header.Set("X-JW-URI", "/Users/Public")
	r.Header.Set("X-JW-Method", "GET")
	permit := httptest.NewRecorder()
	a.writeMediaPermit(permit, r, 0)
	r.Header.Set("X-JW-Permit", permit.Header().Get("X-JW-Permit"))
	r.Header.Set("X-JW-Gateway", a.cfg().BotInternalSecret)
	w := httptest.NewRecorder()
	a.handleScopedMediaProxy(w, r, nil)
	if w.Code != 200 || w.Body.String() != "[]" {
		t.Fatal("discovery either blocked the client or exposed accounts", w.Code, w.Body.String())
	}
}
