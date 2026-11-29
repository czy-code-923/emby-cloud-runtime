package api

import (
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type memberIdentity struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Active   bool   `json:"active"`
	Until    int64  `json:"until"`
	Included bool   `json:"included"`
}

func (a *App) memberIdentities(u store.User) []memberIdentity {
	now := time.Now().Unix()
	u = effectiveMember(u)
	if store.FullMediaAccess(u, now) {
		title, id := "管理员", "admin"
		if u.Role == store.RoleWhitelist {
			title, id = "白名单用户", "whitelist"
		}
		until := u.WhitelistUntil
		if u.Role == store.RoleAdmin || until == 0 {
			until = -1
		}
		return []memberIdentity{{id, title, true, until, true}}
	}
	out := []memberIdentity{}
	if !u.MainMembershipMissing && (u.EmbyID != "" || u.PendingEmby) {
		out = append(out, memberIdentity{"normal", "普通用户", !embyAccessExpired(u), publicExpiryUnix(u.ExpiredAt), false})
	}
	grants := a.store().ServiceGrants(u.UID)
	for _, v := range a.store().Services().Items {
		if end := grants[v.ID]; end != 0 {
			out = append(out, memberIdentity{v.ID, store.ServiceTitle(v), v.Enabled && end > now, end, false})
		}
	}
	return out
}
func (a *App) memberTitles(u store.User) []string {
	out := []string{}
	for _, v := range a.memberIdentities(u) {
		title := v.Title
		if !v.Active {
			title += "（已到期或停用）"
		}
		out = append(out, title)
	}
	if len(out) == 0 {
		out = append(out, "待开通")
	}
	return out
}
func (a *App) mainLibraryScope() ([]string, bool) {
	hosts := map[string]bool{}
	for _, raw := range append([]string{a.cfg().EmbyPublicURL}, lineURLs(a.cfg().EmbyURLList)...) {
		if u, e := url.Parse(raw); e == nil && u.Hostname() != "" {
			hosts[normalizedPlaybackHost(u)] = true
		}
	}
	selected := map[string]bool{}
	scoped := len(hosts) > 0
	rules := a.store().PlaybackRoutes().Items
	for host := range hosts {
		found := false
		for _, rule := range rules {
			if rule.Host == host && rule.Restricted {
				found = true
				for _, id := range rule.LibraryIDs {
					selected[id] = true
				}
			}
		}
		if !found {
			scoped = false
		}
	}
	out := []string{}
	for id := range selected {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, scoped
}
func (a *App) memberPlaybackLines(u store.User) ([]map[string]string, []map[string]string) {
	lines, white := []map[string]string{}, []map[string]string{}
	if !u.Active || u.EmbyID == "" || u.RebindingInProgress || u.EmbyDisabled && !u.EmbyAutoDisabled {
		return lines, white
	}
	all := store.FullMediaAccess(u, time.Now().Unix())
	seen := map[string]bool{}
	add := func(target *[]map[string]string, name, raw, identity string) {
		parsed, e := url.Parse(raw)
		if e != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Scheme != "https" && parsed.Scheme != "http" || seen[normalizedPlaybackHost(parsed)] {
			return
		}
		seen[normalizedPlaybackHost(parsed)] = true
		*target = append(*target, map[string]string{"name": name, "url": raw, "identity_id": identity})
	}
	if all || !embyAccessExpired(u) {
		for _, line := range a.cfg().EmbyURLList {
			add(&lines, line.Name, line.URL, "normal")
		}
		add(&lines, "普通播放入口", a.cfg().EmbyPublicURL, "normal")
	}
	if all {
		for _, line := range a.cfg().EmbyWhitelistURLList {
			add(&white, line.Name, line.URL, "whitelist")
		}
		add(&white, "白名单播放入口", a.cfg().EmbyWhitelistURL, "whitelist")
	}
	grants := a.store().ServiceGrants(u.UID)
	for _, v := range a.store().Services().Items {
		if !store.ServiceAccess(u, v, grants[v.ID], time.Now().Unix()) {
			continue
		}
		for i, line := range v.Lines {
			add(&lines, fmt.Sprintf("%s · %d", store.ServiceTitle(v), i+1), line, v.ID)
		}
	}
	return lines, white
}
func (a *App) handleUserIdentities(w http.ResponseWriter, r *http.Request, p Params) {
	if requireAdmin(w, r) {
		return
	}
	uid, e := strconv.ParseInt(p["uid"], 10, 64)
	if e != nil {
		fail(w, 400, "用户无效")
		return
	}
	u, exists := a.store().User(uid)
	if !exists {
		fail(w, 404, "用户不存在")
		return
	}
	if r.Method == http.MethodPut {
		if !requireWebUIIntent(w, r, "member-identities") {
			return
		}
		var body struct {
			ServiceID string `json:"service_id"`
			Days      int    `json:"days"`
			Revision  int64  `json:"revision"`
		}
		if decodeJSON(r, &body) != nil {
			fail(w, 400, "身份调整无效")
			return
		}
		if statusFromError(w, a.store().SetServiceIdentity(uid, current(r).User.UID, body.ServiceID, body.Days, body.Revision, time.Now().Unix())) {
			return
		}
		u, _ = a.store().User(uid)
		pending := false
		if u.EmbyID != "" {
			pending = a.applyMediaStreamLimit(r.Context(), u) != nil
			if u.EmbyAutoDisabled {
				_ = a.embyApplyEnabledState(r.Context(), u.UID, u.EmbyID, a.embyShouldEnableUser(u))
			}
		}
		a.audit(r, "member_identity_adjusted", "emby", uid, map[string]any{"service_id": body.ServiceID, "days": body.Days})
		ok(w, "身份已调整，其他身份权益保持不变", map[string]any{"policy_sync_pending": pending})
		return
	}
	ok(w, "OK", map[string]any{"revision": a.store().Services().GrantRevision, "identities": a.memberIdentities(u), "grants": a.store().ServiceGrants(uid), "services": a.store().Services().Items, "full_access": store.FullMediaAccess(u, time.Now().Unix()), "main_membership_missing": u.MainMembershipMissing})
}

// Keep joined labels for older clients; new clients render separate badges.
func (a *App) memberTitleLabel(u store.User) string { return strings.Join(a.memberTitles(u), " · ") }
