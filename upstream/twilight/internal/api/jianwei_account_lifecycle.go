package api

import (
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"time"
)

func registrationReentryKeepsEntitlement(u store.User) bool {
	return u.EmbyReenrollment && (u.ExpiredAt <= 0 || expiryIsPermanent(u.ExpiredAt) || u.ExpiredAt > time.Now().Unix() || u.RetentionAccessUntil > time.Now().Unix())
}

func (a *App) registerAccountLifecycleRoutes() {
	a.add(http.MethodGet, "/api/v2/admin/account-bans", AuthAdmin, func(w http.ResponseWriter, r *http.Request, _ Params) {
		ok(w, "OK", a.store().PermanentUserBans())
	})
	a.add(http.MethodPost, "/api/v2/admin/account-bans/:uid/remove", AuthAdmin, func(w http.ResponseWriter, r *http.Request, p Params) {
		if !requireWebUIIntent(w, r, "remove-account-ban") || !a.twoFactorPassword(w, r, decodeMap(r)) {
			return
		}
		uid, _ := int64Param(p, "uid")
		if statusFromError(w, a.store().RemovePermanentUserBan(uid)) {
			return
		}
		a.audit(r, "remove_permanent_user_ban", "admin", uid, nil)
		ok(w, "已解除永久禁用，该身份可按现有规则重新注册", nil)
	})
}
