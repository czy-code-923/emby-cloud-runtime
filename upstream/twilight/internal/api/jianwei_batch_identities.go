package api

import (
	"context"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"time"
)

func (a *App) handleBatchServiceIdentities(w http.ResponseWriter, r *http.Request, _ Params) {
	if requireAdmin(w, r) || !requireWebUIIntent(w, r, "member-identities-batch") {
		return
	}
	b := decodeMap(r)
	if stringValue(b, "confirm") != "BATCH_SERVICE_IDENTITIES" {
		fail(w, 400, "请确认批量身份操作")
		return
	}
	uids, valid := a.batchUserUIDsFromPayload(w, b, 200, 200, "独立身份批量操作最多200人")
	if !valid {
		return
	}
	days, valid := shopInteger(w, b, "days")
	if !valid {
		return
	}
	revision, valid := shopInteger(w, b, "revision")
	if !valid {
		return
	}
	id := stringValue(b, "service_id")
	cfg := a.store().Services()
	found := false
	for _, v := range cfg.Items {
		if v.ID == id && (v.Enabled || days == 0) {
			found = true
		}
	}
	if !found || days < 0 || days > 3650 {
		fail(w, 400, "请选择独立身份，天数1至3650；0表示结束该身份")
		return
	}
	if cfg.GrantRevision != revision {
		fail(w, 409, "身份授权已变化，请刷新后重试；本次未修改用户")
		return
	}
	updated := []int64{}
	skipped := []map[string]any{}
	failed := []map[string]any{}
	for i, uid := range uids {
		if r.Context().Err() != nil {
			for _, pending := range uids[i:] {
				failed = append(failed, map[string]any{"uid": pending, "reason": "任务已中止，未处理"})
			}
			break
		}
		u, exists := a.store().User(uid)
		if !exists {
			failed = append(failed, map[string]any{"uid": uid, "reason": "用户不存在"})
			continue
		}
		if a.userIsProtected(effectiveMember(u)) || !u.Active || days == 0 && a.store().ServiceGrants(uid)[id] == 0 {
			skipped = append(skipped, map[string]any{"uid": uid, "reason": "受保护、已停用或无此身份"})
			continue
		}
		err := a.store().SetServiceIdentity(uid, current(r).User.UID, id, int(days), revision, time.Now().Unix(), a.cfg().EmbyUserLimit, boolInt(a.cfg().EmbyDirectRegisterEnabled))
		if err == store.ErrConflict {
			for _, pending := range uids[i:] {
				failed = append(failed, map[string]any{"uid": pending, "reason": "授权已变化，请刷新；未处理"})
			}
			break
		}
		if err != nil {
			failed = append(failed, map[string]any{"uid": uid, "reason": "资格或容量不符合条件，未修改"})
			continue
		}
		revision++
		updated = append(updated, uid)
	}
	pending := 0
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	for _, uid := range updated {
		u, _ := a.store().User(uid)
		if u.EmbyID == "" {
			continue
		}
		if ctx.Err() != nil {
			pending++
			continue
		}
		if a.applyMediaStreamLimit(ctx, u) != nil {
			pending++
			continue
		}
		if u.EmbyAutoDisabled && a.embyApplyEnabledState(ctx, u.UID, u.EmbyID, a.embyShouldEnableUser(u)) != nil {
			pending++
		}
	}
	a.audit(r, "batch_service_identities", "emby", 0, map[string]any{"service_id": id, "days": days, "updated": updated, "skipped": skipped, "failed": failed, "policy_sync_pending": pending})
	ok(w, "批量身份调整已完成，请核对逐项结果", map[string]any{"updated": updated, "skipped": skipped, "failed": failed, "policy_sync_pending": pending, "revision": revision})
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
