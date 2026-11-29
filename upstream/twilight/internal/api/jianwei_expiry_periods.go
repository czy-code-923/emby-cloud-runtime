package api

import (
	"github.com/prejudice-studio/twilight/internal/store"
)

// One reminder groups only the identities that are actually expiring; the
// primary account date is not a substitute for a music/book/whitelist date.
func (a *App) expiringMediaIdentities(u store.User, now, deadline int64) []memberIdentity {
	out := []memberIdentity{}
	u = effectiveMember(u)
	if !u.Active || u.Role == store.RoleAdmin || a.userIsProtected(u) && u.Role != store.RoleWhitelist {
		return out
	}
	if store.FullMediaAccess(u, now) {
		if u.WhitelistUntil > now && u.WhitelistUntil <= deadline {
			return []memberIdentity{{ID: "whitelist", Title: "白名单用户", Active: true, Until: u.WhitelistUntil, Included: true}}
		}
		return out
	}
	if !u.MainMembershipMissing && u.ExpiredAt > now && u.ExpiredAt <= deadline {
		out = append(out, memberIdentity{ID: "normal", Title: "普通用户", Active: true, Until: u.ExpiredAt})
	}
	grants := a.store().ServiceGrants(u.UID)
	for _, v := range a.store().Services().Items {
		if until := grants[v.ID]; v.Enabled && until > now && until <= deadline {
			out = append(out, memberIdentity{ID: v.ID, Title: store.ServiceTitle(v), Active: true, Until: until})
		}
	}
	return out
}
