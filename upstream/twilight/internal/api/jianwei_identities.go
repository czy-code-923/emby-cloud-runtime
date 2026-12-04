package api

import (
	"context"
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

func (a *App) memberExpiry(u store.User) int64 {
	now := time.Now().Unix()
	if store.FullMediaAccess(u, now) {
		return store.MembershipExpiry(u, now)
	}
	end := store.MembershipExpiry(u, now)
	if u.MainMembershipMissing {
		end = u.WhitelistUntil
	}
	if end < 0 && !u.MainMembershipMissing {
		return end
	}
	grants := a.store().ServiceGrants(u.UID)
	for _, service := range a.store().Services().Items {
		if !service.Enabled {
			continue
		}
		if until := grants[service.ID]; until < 0 {
			return -1
		} else if until > end {
			end = until
		}
	}
	return end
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
	if !u.Active || u.MembershipRestricted || u.EmbyID == "" || u.RebindingInProgress || u.EmbyDisabled && !u.EmbyAutoDisabled {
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
		countActive := 0
		if a.cfg().EmbyDirectRegisterEnabled {
			countActive = 1
		}
		if statusFromError(w, a.store().SetServiceIdentity(uid, current(r).User.UID, body.ServiceID, body.Days, body.Revision, time.Now().Unix(), a.cfg().EmbyUserLimit, countActive)) {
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

func (a *App) telegramIdentities(ctx context.Context, c telegramCommandCtx) {
	u, found := a.store().FindUserByTelegramID(c.FromID)
	if !found || !u.Active {
		return
	}
	u = effectiveMember(u)
	now := time.Now().Unix()
	grants := a.store().ServiceGrants(u.UID)
	full := store.FullMediaAccess(u, now)
	items := []store.MemberService{}
	for _, v := range a.store().Services().Items {
		if v.Enabled || grants[v.ID] != 0 || full && len(v.Lines) > 0 {
			items = append(items, v)
		}
	}
	page := 1
	if len(c.Args) > 0 {
		page, _ = strconv.Atoi(c.Args[0])
	}
	pages := max(1, (len(items)+3)/4)
	page = clamp(page, 1, pages)
	text := "见微 · 身份与权益\n\n· 🏷 当前称号 | " + a.memberTitleLabel(u)
	if full {
		text += "\n· ♾ 观影范围 | 所有线路 · 所有媒体库"
	} else if !u.MainMembershipMissing && u.EmbyID != "" {
		text += "\n· 🎬 普通影视 | " + telegramExpiryTimeLabel(u.ExpiredAt)
	}
	for _, v := range items[(page-1)*4 : min(page*4, len(items))] {
		text += "\n\n· " + store.ServiceTitle(v) + " | "
		if store.ServiceAccess(u, v, grants[v.ID], now) {
			if full {
				text += "全部权益已包含"
			} else {
				text += telegramExpiryTimeLabel(grants[v.ID])
			}
			text += fmt.Sprintf("\n  %d 条线路 · %d 个媒体库", len(v.Lines), len(v.LibraryIDs))
		} else if grants[v.ID] != 0 {
			text += "已到期或停用，使用对应续期码"
		} else {
			text += "尚未开通，使用对应注册码"
		}
	}
	if len(items) == 0 {
		text += "\n\n当前尚未开放独立分区，现有影视权益不变。"
	}
	rows := [][]map[string]any{}
	nav := []map[string]any{}
	if page > 1 {
		nav = append(nav, memberButton("上一页", fmt.Sprintf("/services %d", page-1)))
	}
	if page < pages {
		nav = append(nav, memberButton("下一页", fmt.Sprintf("/services %d", page+1)))
	}
	if len(nav) > 0 {
		rows = append(rows, nav)
	}
	rows = append(rows, []map[string]any{memberButton("使用对应身份卡码", "/redeem"), memberButton("积分商店", "/points")}, []map[string]any{memberButton("查看账号与全部可用线路", "/lines")})
	a.memberSendButtons(ctx, c.ChatID, text, rows)
}
