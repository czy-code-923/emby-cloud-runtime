package api

import (
	"github.com/prejudice-studio/twilight/internal/security"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"strings"
	"time"
)

func (a *App) handleWhitelistIdentityCards(w http.ResponseWriter, r *http.Request, b map[string]any) {
	kind, days, count := intValue(b, "type", 0), intValue(b, "days", 0), intValue(b, "count", 1)
	if kind != 1 && kind != 2 || days != -1 && (days < 1 || days > 3650) || count < 1 || count > 20 {
		fail(w, 400, "请选择白名单注册或续期用途，天数1至3650或永久，数量1至20")
		return
	}
	if !a.allowRate(r.Context(), rateKey("service-card-admin:", current(r).User.UID), 5, time.Minute) {
		fail(w, 429, "请稍后再生成")
		return
	}
	action, label := "register", "REG"
	if kind == 2 {
		action, label = "renew", "REN"
	}
	now := time.Now().Unix()
	codes := []string{}
	batch := []store.RegCode{}
	for i := 0; i < count; i++ {
		random, e := security.RandomHex(10)
		if e != nil {
			fail(w, 503, "暂不可生成")
			return
		}
		code := "JW-W-" + label + "-" + strings.ToUpper(random)
		codes = append(codes, code)
		batch = append(batch, store.RegCode{Code: code, Type: 3, WhitelistAction: action, Days: int(days), UseCountLimit: 1, Active: true, CreatedAt: now, CreatedTime: now, ValidityTime: 720, Source: "admin", CreatorUID: current(r).User.UID, Note: "白名单用户专属" + label})
	}
	if statusFromError(w, a.store().UpsertRegCodes(batch)) {
		return
	}
	a.audit(r, "whitelist_identity_cards_created", "regcode", 0, map[string]any{"action": action, "days": days, "count": count})
	ok(w, "白名单专属单次码已生成，30天内兑换", map[string]any{"codes": codes})
}
