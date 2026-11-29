package api

import (
	"github.com/prejudice-studio/twilight/internal/store"
	"time"
)

func (a *App) pointsUnavailableReason(u store.User, item map[string]any) string {
	if !u.Active || u.RebindingInProgress || u.EmbyDisabled && !u.EmbyAutoDisabled {
		return "account_unavailable"
	}
	if store.FullMediaAccess(u, time.Now().Unix()) || asString(item["service_id"]) == "" && store.ShopPurchaseProtected(u) {
		return "included"
	}
	if numeric(item["kind"]) == 2 {
		if id := asString(item["service_id"]); id != "" && a.store().ServiceGrants(u.UID)[id] == 0 {
			return "needs_identity"
		}
		if u.EmbyID == "" {
			return "needs_account"
		}
	} else if numeric(item["kind"]) == 1 {
		if id := asString(item["service_id"]); id != "" && a.store().ServiceGrants(u.UID)[id] != 0 {
			return "use_renewal"
		}
		if asString(item["service_id"]) == "" && u.EmbyID != "" && !u.MainMembershipMissing {
			return "use_renewal"
		}
	}
	return "unavailable"
}

func pointsUnavailableText(reason string) string {
	switch reason {
	case "included":
		return "当前管理员／白名单或永久权益已包含，无需兑换"
	case "needs_identity":
		return "请先使用同身份开通卡，再兑换续期卡"
	case "needs_account":
		return "请先开通 Emby 账号，再使用续期卡"
	case "use_renewal":
		return "此身份已有开通记录，请选择对应续期卡"
	case "account_unavailable":
		return "账号停用或换绑处理中，暂不可兑换"
	}
	return "商品当前不可兑换：请检查库存、身份及上架状态"
}
