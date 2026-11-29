package api

import (
	"context"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"sync"
	"time"
)

var memberScopeCache = struct {
	sync.Mutex
	entries map[string]time.Time
}{entries: map[string]time.Time{}}

// Discovery and favorites use Emby's user-scoped APIs too. Refresh native ACLs
// at an entitlement boundary before an administrative API token is used there.
func (a *App) memberMediaScope(w http.ResponseWriter, r *http.Request, u store.User) bool {
	u = effectiveMember(u)
	if !u.Active || u.EmbyID == "" || u.RebindingInProgress || u.EmbyDisabled && !u.EmbyAutoDisabled || !a.embyShouldEnableUser(u) {
		fail(w, 403, "当前身份没有可用媒体权益，请查看身份与权益")
		return false
	}
	if a.store().Services().Revision == 0 && a.store().PlaybackRoutes().Revision == 0 && !u.MainMembershipMissing {
		return true
	}
	key := fmt.Sprintf("%s:%s:%s:%t", a.cfg().EmbyURL, u.EmbyID, a.servicePolicyStamp(u), embyAccessExpired(u))
	memberScopeCache.Lock()
	until := memberScopeCache.entries[key]
	memberScopeCache.Unlock()
	if time.Now().Before(until) {
		return true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	if a.applyMediaStreamLimit(ctx, u) != nil {
		fail(w, 503, "媒体权限正在同步，请稍后重试")
		return false
	}
	memberScopeCache.Lock()
	if len(memberScopeCache.entries) > 4096 {
		memberScopeCache.entries = map[string]time.Time{}
	}
	memberScopeCache.entries[key] = time.Now().Add(15 * time.Second)
	memberScopeCache.Unlock()
	return true
}
