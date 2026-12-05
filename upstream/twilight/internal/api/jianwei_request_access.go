package api

import (
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"time"
)

// Use the existing entitlement clock: expired whitelist and service-only
// grants do not acquire this permission. Existing requests remain readable.
func (a *App) mediaRequestAllowed(user store.User) bool {
	return a.cfg().MediaRequestEnabled && user.Active && (!a.cfg().MediaRequestWhitelistOnly || store.FullMediaAccess(user, time.Now().Unix()))
}

func (a *App) mediaRequestAllowedTelegram(id int64) bool {
	user, ok := a.store().FindUserByTelegramID(id)
	return ok && a.mediaRequestAllowed(user)
}

func (a *App) requireMediaRequestAccess(w http.ResponseWriter, r *http.Request) bool {
	if a.requireMediaRequestEnabled(w) {
		return true
	}
	if !a.mediaRequestAllowed(current(r).User) {
		failWithCode(w, http.StatusForbidden, ErrMediaRequestAccessDenied, "求片仅对管理员与有效白名单用户开放；已有请求仍会继续处理")
		return true
	}
	return false
}
