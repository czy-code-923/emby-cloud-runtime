package api

import (
	"context"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"html"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"
)

var memberHTMLTag = regexp.MustCompile(`<[^>]*>`)

// Telegram owns pixel sizing. Keep a bounded caption and balance fewer
// secondary rows with more information space instead of sending new panels.
func memberPanelCaption(text string, rows int, htmlText bool) string {
	if htmlText {
		text = html.UnescapeString(memberHTMLTag.ReplaceAllString(text, ""))
	}
	text = strings.TrimSpace(text)
	lines := strings.Split(text, "\n")
	if len(lines) > 16 {
		lines = append(lines[:14], "…更多内容可在Mini App查看")
	}
	text = strings.Join(lines, "\n")
	var out strings.Builder
	units := 0
	for _, r := range text {
		n := utf16.RuneLen(r)
		if n < 1 {
			n = 1
		}
		if units+n > 920 {
			out.WriteString("…")
			break
		}
		units += n
		out.WriteRune(r)
	}
	text = out.String()
	target := 18 - rows*2
	if target < 5 {
		target = 5
	}
	if target > 12 {
		target = 12
	}
	for strings.Count(text, "\n")+1 < target {
		text += "\n\u2063"
	}
	return text
}

func (a *App) telegramMemberAccountInfo(ctx context.Context, c telegramCommandCtx) {
	user, found := a.store().FindUserByTelegramID(c.FromID)
	if !found || !user.Active {
		return
	}
	user = effectiveMember(user)
	status := "未注册"
	if user.EmbyID != "" {
		status = "已开通"
		if user.EmbyDisabled || !a.embyShouldEnableUser(user) {
			status = "播放已停用"
		}
	}
	text := fmt.Sprintf("见微 · 我的 Emby\n\n· 📊 当前状态 | %s\n· 💠 Emby账号 | %s\n· 🏷 账户类别 | %s\n· 🍒 可用积分 | %d", status, firstNonEmpty(user.EmbyUsername, "尚未开通"), a.memberTitleLabel(user), a.store().Wallet(user.UID).Available)
	if user.EmbyID != "" {
		if store.FullMediaAccess(user, time.Now().Unix()) {
			text += "\n· 🌐 观影范围 | 所有线路 · 所有媒体库"
		} else if user.MainMembershipMissing {
			text += "\n· 🎬 普通影视 | 尚未开通"
		} else {
			text += "\n· 🗓 影视有效期 | " + telegramExpiryTimeLabel(user.ExpiredAt)
		}
	}
	if user.EmbyID != "" && user.SecurityCodeHash == "" {
		text += "\n· 🔐 安全码 | 尚未设置"
	}
	viewing := a.memberViewing(user.UID)
	watch, last := "暂无有效记录", "暂无记录"
	if !viewing.Available {
		watch, last = "暂不可用", "暂不可用"
	} else {
		if viewing.HasWindowRecords {
			watch = memberViewingDuration(viewing.Seconds)
		}
		if viewing.LastWatchedAt > 0 {
			last = time.Unix(viewing.LastWatchedAt, 0).In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02 15:04:05")
		}
	}
	text += "\n· 🎬 近30天观影 | " + watch + "\n· 🕒 最后观影 | " + last + "（北京时间）"
	if viewing.Quality == "stale" {
		text += "\n采集暂未更新，仅显示已确认记录"
	} else if viewing.Quality == "disabled" {
		text += "\n观影采集已关闭，仅显示已确认记录"
	} else if viewing.Quality == "waiting" {
		text += "\n等待服务器采样，不推算观影时长"
	}
	rows := [][]map[string]any{{memberButton("账号与线路", "/lines"), memberButton("设备管理", "/devices")}, {memberButton("身份与权益", "/services"), memberButton("账户安全", "/account_security")}, {memberButton("签到与保号", "/retention"), memberButton("积分商店", "/points")}}
	a.memberSendButtons(ctx, c.ChatID, text, rows)
}

func memberViewingDuration(seconds int64) string {
	if seconds < 0 {
		return "暂不可用"
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%d小时%d分%d秒", seconds/3600, seconds%3600/60, seconds%60)
	}
	if seconds >= 60 {
		return fmt.Sprintf("%d分%d秒", seconds/60, seconds%60)
	}
	return fmt.Sprintf("%d秒", seconds)
}

func (a *App) telegramMemberMore(ctx context.Context, c telegramCommandCtx) {
	rows := [][]map[string]any{}
	for _, v := range a.store().Services().Items {
		if v.Enabled {
			rows = append(rows, []map[string]any{memberButton("身份与独立权益", "/services")})
			break
		}
	}
	if a.mediaRequestAllowedTelegram(c.FromID) {
		rows = append(rows, []map[string]any{memberButton("求片与进度", "/request")})
	}
	if a.cfg().InviteEnabled {
		rows = append(rows, []map[string]any{memberButton("邀请中心", "/invite")})
	}
	if a.cfg().TelegramShopEnabled {
		rows = append(rows, []map[string]any{memberButton("商店登录码", "/shopcode")})
	}
	rows = append(rows, []map[string]any{memberButton("使用帮助", "/member_help")})
	a.memberSendButtons(ctx, c.ChatID, "见微 · 更多服务\n\n观影之外的小事，也在这里。\n公告、收藏、媒体库与播放排行\n可在Mini App的「发现」里查看。\n\n不支持Mini App的客户端\n仍可通过 / 快捷命令操作。", rows)
}

func (a *App) telegramMemberHelp(ctx context.Context, c telegramCommandCtx) {
	text := "见微 · 使用指引\n\n/account 查询账户 · /lines 播放线路\n/devices 设备与软件 · /service 在线状态\n/retention 签到保号 · /points 积分商店\n/redeem 使用卡码 · /security 安全码\n/password 修改密码 · /shopcode 商店登录\n/request 求片进度\n\n普通播放器使用已开通的媒体账号。\nEmby原生管理员仅通过安全入口管理。\n新密码只在创建时显示，请及时备份。"
	a.memberSendButtons(ctx, c.ChatID, text, [][]map[string]any{{memberButton("查询我的账户", "/account"), memberButton("账户安全", "/account_security")}})
}

func init() {
	for _, item := range []struct {
		name, description string
		handler           func(*App, context.Context, telegramCommandCtx)
	}{{"account", "查询我的账户信息", (*App).telegramMemberAccountInfo}, {"more", "更多服务", (*App).telegramMemberMore}, {"member_help", "会员使用指引", (*App).telegramMemberHelp}} {
		handler := item.handler
		telegramCommandRegistry["/"+item.name] = telegramCommandSpec{name: item.name, label: "/" + item.name, description: item.description, category: "user", private: true, order: 47, handler: handler}
	}
}
