package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prejudice-studio/twilight/internal/store"
)

func (a *App) handleUseCode(w http.ResponseWriter, r *http.Request, _ Params) {
	a.queueMemberHTTP(w, r, nil, "redeem", a.handleUseCodeNow)
}
func (a *App) handleUseCodeNow(w http.ResponseWriter, r *http.Request, _ Params) {
	if a.memberCooldown(w, r, "redeem-code", 5) {
		return
	}
	p := current(r)
	if p.User.Role == store.RoleAdmin {
		fail(w, 403, "管理员不能使用注册或续期码，请在后台直接管理媒体账号")
		return
	}
	if a.requireEmailVerified(w, p.User) {
		return
	}
	// 限速必须在任何 preview / 消费之前、且对 check_only 同样生效：否则
	// check_only=true 会把 /users/me/use-code 变成一个不消费的"卡码有效性 + 类型 +
	// 天数"预言机，吞吐量是全局 IP 桶（最高 1200/min）而非 regcode-check/invite-check
	// 专用的 10~20/min，等于绕过了那两个端点刻意设置的枚举防护。
	// 双桶：per-IP 挡单机扫描与"多账号并发刷同一码空间"，per-UID 挡单账号轮换 IP。
	if (r.Context().Value(memberBotContext{}) != true && !a.allowRate(r.Context(), rateKey("use-code:ip:", a.clientIP(r)), 60, time.Minute)) ||
		!a.allowRate(r.Context(), rateKey("use-code:uid:", strconv.FormatInt(p.User.UID, 10)), 20, time.Minute) {
		w.Header().Set("Retry-After", "60")
		failWithCodeData(w, http.StatusTooManyRequests, ErrRateLimited, "卡码尝试过于频繁，每分钟最多20次，请60秒后重试", map[string]any{"retry_after_seconds": 60})
		return
	}
	payload := decodeMap(r)
	code := firstNonEmpty(stringValue(payload, "reg_code"), stringValue(payload, "code"))
	if strings.HasPrefix(strings.ToUpper(code), "JW-P-") {
		var err error
		code, err = a.shopDigest("code", strings.ToUpper(code))
		if err != nil {
			fail(w, 503, "卡码验证暂不可用")
			return
		}
	} else if stored, exists := a.store().RegCode(code); exists && stored.Source == "commerce" {
		// An internal digest returned to administrators is not a bearer code.
		failWithCode(w, http.StatusBadRequest, ErrCodeInvalid, "请使用订单页面交付的完整卡码")
		return
	}
	if code == "" {
		failWithCode(w, http.StatusBadRequest, ErrCodeEmpty, "卡码不能为空")
		return
	}
	if user, ok := a.refreshCurrentUserForRequest(w, r); ok {
		p.User = user
	} else {
		return
	}
	if p.User.Role == store.RoleAdmin {
		fail(w, 403, "管理员不能使用注册或续期码，请在后台直接管理媒体账号")
		return
	}
	if serviceCode, exists := a.store().RegCode(code); exists && serviceCode.ServiceID != "" {
		a.handleServiceCode(w, r, p.User, serviceCode, payload)
		return
	}
	preview, source, okPreview := a.previewCode(r.Context(), code, p.User)
	if !okPreview {
		failWithCode(w, http.StatusBadRequest, ErrCodeInvalid, "卡码无效或已过期")
		return
	}
	days := 30
	if _, ok := preview["days"]; ok {
		days = int(numeric(preview["days"]))
	}
	codeType := int(numeric(preview["type"]))
	paidReg, _ := a.store().RegCode(code)
	if codeType == 3 && store.WhitePurchaseProtected(p.User) {
		fail(w, 409, "已是永久白名单，无需重复兑换")
		return
	}
	if !store.ValidWhitelistAction(paidReg) {
		fail(w, 400, "卡码身份用途无效")
		return
	}
	if paidReg.WhitelistAction != "" {
		history := a.store().HasWhitelistHistory(p.User.UID)
		if p.User.Role == store.RoleWhitelist && p.User.WhitelistUntil == 0 {
			fail(w, 409, "已是永久白名单，无需重复兑换")
			return
		}
		if paidReg.WhitelistAction == "register" && history {
			fail(w, 409, "已有白名单开通记录，请使用白名单续期码")
			return
		}
		if paidReg.WhitelistAction == "renew" && (!history || p.User.EmbyID == "" && !p.User.PendingEmby) {
			fail(w, 409, "请先使用白名单注册码开通，再使用白名单续期码")
			return
		}
	}
	mainActivation := source == "regcode" && codeType == 1 && p.User.EmbyID != "" && p.User.MainMembershipMissing
	grantsEmby := codeGrantsEmbyRegistration(source, codeType) && !(codeType == 3 && p.User.EmbyID != "") && !mainActivation
	if codeType == 2 && p.User.MainMembershipMissing {
		fail(w, 409, "尚未开通普通影视身份，请使用普通影视注册码")
		return
	}
	if codeType == 2 && store.OrdinaryMembershipPermanent(p.User) {
		fail(w, 409, "普通影视已为永久权益，无需兑换普通续期码；升级白名单请使用白名单码")
		return
	}
	if source == "regcode" && codeType == 2 && rejectSelfServiceRenewalWithoutEmby(w, p.User) {
		return
	}
	if grantsEmby && p.User.EmbyID != "" {
		failWithCode(w, http.StatusBadRequest, ErrCodeAlreadyEmbyBound, "当前账号已绑定 Emby，请使用续期码")
		return
	}
	if grantsEmby && a.requireMemberTelegramEligibility(w, r, p.User) {
		return
	}
	if grantsEmby && p.User.EmbyID == "" && (!p.User.PendingEmby || registrationReentryKeepsEntitlement(p.User)) && a.userHasEmbyGrantHistory(p.User) {
		failWithCode(w, http.StatusBadRequest, ErrCodeRegistrationGrantAlreadyUsed, "当前账号已经使用过 Emby 注册资格，不能重复使用注册码或邀请码")
		return
	}
	if boolValue(payload, "check_only", false) {
		ok(w, "OK", preview)
		return
	}
	if source == "regcode" && a.rejectRegcodeWriteIfStorageMismatch(w) {
		return
	}
	replacesPendingEntitlement := source == "regcode" && p.User.EmbyID == "" && p.User.PendingEmby && codeGrantsEmbyRegistration(source, codeType)
	var inviteForUse store.InviteCode
	var inviterForUse store.User
	if grantsEmby && p.User.EmbyID == "" && !replacesPendingEntitlement {
		excludeRegCode := ""
		excludeInviteCode := ""
		if source == "regcode" {
			excludeRegCode = code
		} else if source == "invite" {
			excludeInviteCode = code
		}
		if reached, current, limit := a.embyCapacityReachedExcluding(p.User.UID, excludeRegCode, excludeInviteCode); reached {
			failWithCode(w, http.StatusConflict, ErrEmbyCapacityReached, "Emby 用户数量已达上限 "+strconv.Itoa(current)+"/"+strconv.Itoa(limit))
			return
		}
	}

	if source == "invite" {
		if a.requireInviteEnabled(w) {
			return
		}
		invite, okInvite := a.store().InviteCode(code)
		if !okInvite || !invite.Active || (invite.ExpiredAt > 0 && invite.ExpiredAt <= time.Now().Unix()) {
			failWithCode(w, http.StatusNotFound, ErrInviteNotFound, "邀请码无效或已停用")
			return
		}
		inviteForUse = invite
		if inviteForUse.InviterUID == p.User.UID {
			failWithCode(w, http.StatusBadRequest, ErrInviteSelfGenerate, "不能使用自己生成的邀请码")
			return
		}
		if _, hasParent := a.store().ParentOf(p.User.UID); hasParent {
			failWithCode(w, http.StatusBadRequest, ErrInviteAlreadyHasParent, "当前账号已存在邀请上级，不能重复加入邀请树")
			return
		}
		if inviteForUse.TargetUsername != "" && !strings.EqualFold(inviteForUse.TargetUsername, p.User.Username) {
			failWithCode(w, http.StatusForbidden, ErrInviteTargetMismatch, "此邀请码仅限指定用户使用")
			return
		}
		inviter, okInviter := a.store().User(inviteForUse.InviterUID)
		if !okInviter || !inviter.Active {
			failWithCode(w, http.StatusForbidden, ErrInviterUnavailable, "邀请人状态不可用")
			return
		}
		inviterForUse = inviter
		if inviterForUse.Role == store.RoleWhitelist {
			inviterForUse.ExpiredAt = store.MembershipExpiry(inviterForUse, time.Now().Unix())
		}
		if a.inviteDepth(inviterForUse.UID) >= a.cfg().InviteMaxDepth {
			failWithCode(w, http.StatusForbidden, ErrInviteDepthExceeded, "邀请树层级已达上限")
			return
		}
		if a.cfg().InviteRootUserLimit > 0 {
			rootUID := a.inviteRootUID(inviterForUse.UID)
			if a.inviteDescendantCount(rootUID) >= a.cfg().InviteRootUserLimit {
				failWithCode(w, http.StatusForbidden, ErrInviteRootFull, "邀请树人数已达上限")
				return
			}
		}
		maxDays, reason := a.maxCodeDays(inviterForUse)
		if maxDays <= 0 {
			failWithCode(w, http.StatusForbidden, ErrInviterDaysShort, firstNonEmpty(reason, "邀请人有效期不足"))
			return
		}
		if days <= 0 || days > maxDays {
			days = maxDays
		}
	}
	var expiredBefore int64
	updateUser := func(u *store.User, reg store.RegCode) error {
		// Revalidate the preview under the transactional lock: administrative edits
		// must not change a code's identity or duration between preview and consume.
		if source == "regcode" && (reg.Type != paidReg.Type || reg.Days != paidReg.Days || reg.ServiceID != paidReg.ServiceID || reg.WhitelistAction != paidReg.WhitelistAction || reg.Source != paidReg.Source) {
			return store.ErrConflict
		}
		expiredBefore = u.ExpiredAt
		hadMainMembership := !u.MainMembershipMissing && (u.EmbyID != "" || u.PendingEmby)
		// Pending ordinary activation and pending whitelist duration are separate
		// clocks too. Redeeming another code must not discard prepaid white days.
		pendingWhiteDays := u.PendingEmbyDays
		hadPendingWhite := u.EmbyID == "" && u.PendingEmby && u.Role == store.RoleWhitelist && pendingWhiteDays != nil
		if source == "regcode" && reg.Type == 2 {
			if err := validateSelfServiceRenewalTarget(*u); err != nil {
				return err
			}
		}
		currentReplacesPendingEntitlement := source == "regcode" && u.EmbyID == "" && u.PendingEmby && codeGrantsEmbyRegistration(source, codeType)
		if grantsEmby && u.EmbyID != "" {
			return store.ErrConflict
		}
		if grantsEmby && u.EmbyID == "" && u.EmbyGrantLocked && (!u.PendingEmby || registrationReentryKeepsEntitlement(*u)) {
			return store.ErrGrantLocked
		}
		// 锁内复核 Emby 名额（锁外预检与消费之间有 TOCTOU，无限次码尤甚）。
		// 替换已有待开通资格的不新增占用，跳过。
		if grantsEmby && u.EmbyID == "" && !u.PendingEmby {
			if err := a.embyCapacityExceededHeldLock(u.UID, reg.Code); err != nil {
				return err
			}
		}
		if currentReplacesPendingEntitlement {
			u.PendingEmby = false
			u.PendingEmbyDays = nil
		}
		if source == "regcode" {
			// 只提升"更低"的角色，不改写管理员（及 type1 下的白名单）：旧实现无条件
			// 改写 Role，未绑 Emby 的唯一管理员兑换一张注册码就被降为普通用户，
			// 绕过 SetUserRoleAtomic 的 last-admin 保护。
			switch reg.Type {
			case 1:
				u.MainMembershipMissing = false
				u.PendingServiceID = ""
				if u.Role == store.RoleUnrecognized {
					u.Role = store.RoleNormal
				}
				u.PendingEmby = u.EmbyID == ""
				if u.PendingEmby {
					if hadPendingWhite {
						u.PendingEmbyDays = pendingWhiteDays
					} else {
						u.PendingEmbyDays = &days
					}
				} else {
					u.PendingEmbyDays = nil
				}
			case 3:
				// A white-only newcomer must not acquire ordinary membership after
				// the white entitlement expires. Preserve pre-existing ordinary rights.
				if u.EmbyID == "" && !hadMainMembership {
					u.MainMembershipMissing = true
				}
				u.PendingServiceID = ""
				if store.WhitePurchaseProtected(*u) {
					return store.ErrConflict
				}
				whiteBase := time.Now().Unix()
				if u.Role == store.RoleWhitelist && u.WhitelistUntil > whiteBase {
					whiteBase = u.WhitelistUntil
				}
				u.Role = store.RoleWhitelist
				if days == -1 {
					u.WhitelistUntil = 0
				} else {
					u.WhitelistUntil = whiteBase + int64(days)*86400
				}
				if u.EmbyID == "" {
					pendingDays := days
					if hadPendingWhite && days > 0 && *pendingWhiteDays > 0 {
						pendingDays += *pendingWhiteDays
					}
					u.PendingEmby = true
					u.PendingEmbyDays = &pendingDays
				}
			}
		}
		if source == "invite" || (source == "regcode" && reg.Type == 1) {
			u.EmbyUsername = firstNonEmpty(stringValue(payload, "emby_username"), u.Username)
			if u.EmbyID == "" {
				u.PendingEmby = true
				if hadPendingWhite {
					u.PendingEmbyDays = pendingWhiteDays
				} else {
					u.PendingEmbyDays = &days
				}
			}
		}
		if source == "invite" {
			markRegistrationGrant(u, registrationSourceInvite, code)
		} else if source == "regcode" && (reg.Type == 1 || reg.Type == 3) && u.EmbyID == "" {
			markRegistrationGrant(u, registrationSourceRegCode, reg.Code)
		}
		if source == "invite" {
			// invite 续期：上限 = 邀请人剩余天数。统一走 renewExpiryAndReactivate
			// 让"过期 invitee 重新使用 invite 码"路径自动重新激活账号。
			renewExpiryAndReactivate(u, boundedInviteExpiry(addDaysToExpiry(u.ExpiredAt, days, time.Now()), inviterForUse.ExpiredAt))
		} else if source == "regcode" && (reg.Type == 1 || reg.Type == 2) {
			// 管理员保持原到期（通常为永久），不因兑换卡码被改成有限期。
			renewExpiryAndReactivate(u, addDaysToExpiry(u.ExpiredAt, days, time.Now()))
		}
		return nil
	}
	var u store.User
	var err error
	if source == "invite" {
		u, inviteForUse, err = a.store().ConsumeInviteCodeAndUpdateUser(code, p.User.UID, a.cfg().InviteMaxDepth, a.cfg().InviteRootUserLimit, func(u *store.User, _ store.InviteCode) error {
			return updateUser(u, store.RegCode{})
		})
	} else {
		u, _, err = a.store().ConsumeRegCodeAndUpdateUser(code, p.User.UID, p.User.TelegramID, updateUser)
	}
	if errors.Is(err, store.ErrGrantLocked) {
		failWithCode(w, http.StatusBadRequest, ErrCodeRegistrationGrantAlreadyUsed, "当前账号已经使用过 Emby 注册资格，不能重复使用注册码或邀请码")
		return
	}
	if errors.Is(err, store.ErrEmbyCapacityReached) {
		failWithCode(w, http.StatusConflict, ErrEmbyCapacityReached, "Emby 用户数量已达上限")
		return
	}
	if errors.Is(err, store.ErrRegCodeAlreadyUsedByUser) {
		failWithCode(w, http.StatusConflict, ErrCodeAlreadyUsedByUser, "你已经使用过这张卡码，不能重复使用")
		return
	}
	if errors.Is(err, store.ErrEmbyRequired) {
		failWithCode(w, http.StatusConflict, ErrRenewRequiresEmby, "请先绑定或开通 Emby 账号，再使用续期码")
		return
	}
	if errors.Is(err, store.ErrConflict) && grantsEmby {
		if latest, ok := a.store().User(p.User.UID); ok && latest.EmbyID != "" {
			failWithCode(w, http.StatusBadRequest, ErrCodeAlreadyEmbyBound, "当前账号已绑定 Emby，请使用续期码")
			return
		}
	}
	if statusFromError(w, err) {
		return
	}
	data := preview
	// Entitlements are committed once. Remote reconciliation failure must not
	// ask the member to redeem again or consume another code.
	if u.EmbyID != "" && (mainActivation || codeType == 3 || u.Role != p.User.Role || (u.EmbyDisabled && u.EmbyAutoDisabled)) {
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		pending := false
		if u.EmbyDisabled && u.EmbyAutoDisabled && a.embyShouldEnableUser(u) {
			pending = a.embyApplyEnabledState(ctx, u.UID, u.EmbyID, true) != nil
		}
		if a.cfg().MediaLimitsEnabled || u.MediaPolicyManaged {
			pending = a.applyMediaStreamLimit(ctx, u) != nil || pending
		}
		cancel()
		data["media_sync_pending"] = pending
		if latest, found := a.store().User(u.UID); found {
			u = latest
		}
	}
	if view, err := a.store().RetentionView(u.UID, time.Now().Unix()); err == nil {
		data["retention_selectable_at"] = view.SelectableAt
		data["retention_choice_locked"] = view.ChoiceLocked
	}
	data["whitelist_until"] = u.WhitelistUntil
	data["pending"] = u.PendingEmby && u.EmbyID == ""
	data["user"] = publicUser(u)
	data["expire_status"] = expireStatus(store.MembershipExpiry(u, time.Now().Unix()))
	data["expired_at"] = publicExpiryUnix(store.MembershipExpiry(u, time.Now().Unix()))
	data["role"] = u.Role
	data["role_name"] = roleName(u.Role)
	detail := map[string]any{
		"code_hint": regcodeAuditHint(code), "source": source, "type": codeType, "days": days,
		"pending_emby":      u.PendingEmby && u.EmbyID == "",
		"expired_at_before": publicExpiryUnix(expiredBefore), "expired_at_after": publicExpiryUnix(u.ExpiredAt),
	}
	if source == "invite" {
		detail["inviter_uid"] = inviteForUse.InviterUID
	}
	a.audit(r, "use_code", "user", 0, detail)
	message := "使用成功"
	if pending, _ := data["media_sync_pending"].(bool); pending {
		message = "卡码已生效，播放权限同步中，请稍后刷新；无需重复兑换"
	}
	ok(w, message, data)
}

func codeGrantsEmbyRegistration(source string, codeType int) bool {
	return source == "invite" || codeType == 1 || codeType == 3
}

func codePreview(source string, codeType int, days int, inviter string) map[string]any {
	typeName := map[int]string{1: "注册码", 2: "续期码", 3: "白名单码"}[codeType]
	if source == "invite" {
		typeName = "邀请码"
	}
	duration := "永久"
	if days > 0 {
		duration = strconv.Itoa(days) + " 天"
	}
	return map[string]any{"source": source, "type": codeType, "type_name": typeName, "days": days, "valid": true, "inviter": inviter, "requires_emby_credentials": source == "invite" || codeType == 1 || codeType == 3, "confirm_title": "确认使用" + typeName, "description": "使用后将获得 " + duration + " 权益", "duration_label": duration, "submit_label": "确认使用"}
}

func (a *App) handleRegcodeCheck(w http.ResponseWriter, r *http.Request, _ Params) {
	if !a.allowRate(r.Context(), rateKey("regcode-check:", a.clientIP(r)), 20, time.Minute) {
		failWithCode(w, http.StatusTooManyRequests, ErrRateLimited, "请求过于频繁，请稍后再试")
		return
	}
	code := strings.TrimSpace(firstNonEmpty(r.URL.Query().Get("reg_code"), r.URL.Query().Get("code")))
	if code == "" {
		payload := decodeMap(r)
		code = stringValue(payload, "reg_code")
	}
	if a.refreshStoreForRequest(w, r) {
		return
	}
	if code != "" {
		if reg, okReg := a.store().RegCode(code); okReg {
			if reg.IsDecoy || reg.TargetUsername != "" || reg.TargetTelegramUsername != "" || reg.TargetTelegramID != 0 || reg.TargetUID != 0 {
				failWithCode(w, http.StatusNotFound, ErrRegcodeNotFound, "注册码不存在")
				return
			}
			status := regcodeStatus(reg)
			ok(w, "OK", map[string]any{"type": reg.Type, "type_name": regcodeTypeName(reg.Type), "days": normalizeRegCodeDays(reg.Days), "valid": status == "available"})
			return
		}
	}
	failWithCode(w, http.StatusNotFound, ErrRegcodeNotFound, "注册码不存在")
}
