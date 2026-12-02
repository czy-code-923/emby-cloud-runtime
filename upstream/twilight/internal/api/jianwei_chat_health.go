package api

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type telegramChatHealth struct {
	ID              string `json:"id"`
	Kind            string `json:"kind"`
	Title           string `json:"title,omitempty"`
	Status          string `json:"status"`
	Reason          string `json:"reason,omitempty"`
	BotStatus       string `json:"bot_status,omitempty"`
	CanCheckMembers bool   `json:"can_check_members"`
	CanPost         bool   `json:"can_post"`
	CanRestrict     bool   `json:"can_restrict"`
}

// Continuous enforcement keeps its existing master switch. Channels that are
// explicitly required at binding participate in the same recurring check.
func (a *App) telegramEnforcementChats() []string {
	chats := append([]string{}, a.cfg().TelegramGroupIDs...)
	if a.cfg().TelegramForceBindChannel {
		chats = append(chats, a.cfg().TelegramChannelIDs...)
	}
	return telegramChatIDs(chats)
}

func telegramMemberPresence(m telegramChatMember) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(m.Status)) {
	case "creator", "administrator", "member":
		return true, true
	case "left", "kicked":
		return false, true
	case "restricted":
		if m.IsMember != nil {
			return *m.IsMember, true
		}
	}
	return false, false
}

// Verify the bot's own rights first. Telegram only guarantees other users'
// getChatMember results for chat administrators. Failure never disables a user.
func (a *App) telegramMembershipPreflight(ctx context.Context, chats []string) error {
	me, err := a.telegramGetMe(ctx)
	if err != nil || me.ID <= 0 {
		return fmt.Errorf("Telegram 机器人身份暂时无法验证")
	}
	for _, chat := range chats {
		m, e := a.telegramGetChatMember(ctx, chat, me.ID)
		if e != nil {
			return &telegramChatLevelError{ChatID: chat, Err: fmt.Errorf("机器人无法访问要求的群组或频道，请检查绑定及管理员权限")}
		}
		if m.Status != "administrator" && m.Status != "creator" {
			return &telegramChatLevelError{ChatID: chat, Err: fmt.Errorf("机器人必须是要求的群组或频道管理员，已停止巡检且未调整任何用户")}
		}
	}
	return nil
}

func (a *App) runTelegramChatHealth(ctx context.Context) (map[string]any, []string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	rows := []telegramChatHealth{}
	result := map[string]any{"success": true, "checked_at": time.Now().Unix(), "items": rows, "read_only": true}
	if !a.telegramAvailable() {
		result["skipped"] = true
		result["reason"] = "机器人未启用"
		return result, nil, nil
	}
	groups, channels := telegramChatIDs(a.cfg().TelegramGroupIDs), telegramChatIDs(a.cfg().TelegramChannelIDs)
	if len(groups)+len(channels) == 0 {
		result["skipped"] = true
		result["reason"] = "尚未配置群组或频道"
		return result, nil, nil
	}
	if len(groups)+len(channels) > 64 {
		result["success"] = false
		return result, nil, fmt.Errorf("群组与频道检查上限为64个，请检查配置")
	}
	me, err := a.telegramGetMe(ctx)
	if err != nil || me.ID <= 0 {
		result["success"] = false
		return result, nil, fmt.Errorf("Telegram 机器人身份验证失败，请检查 Token 或网络")
	}
	failed := 0
	for _, target := range []struct {
		kind string
		ids  []string
	}{{"group", groups}, {"channel", channels}} {
		for _, id := range target.ids {
			row := telegramChatHealth{ID: id, Kind: target.kind, Status: "ok"}
			chat, e := a.telegramGetChat(ctx, telegramChatIDValue(id))
			if e != nil {
				row.Status = "unavailable"
				row.Reason = "无法读取：请确认群组或频道 ID 正确，机器人已加入并设为管理员"
			} else {
				row.Title = chat.Title
				if target.kind == "channel" && chat.Type != "channel" || target.kind == "group" && chat.Type != "group" && chat.Type != "supergroup" {
					row.Status = "type_mismatch"
					row.Reason = "绑定类型不匹配，请核对群组与频道配置"
				}
				m, e := a.telegramGetChatMember(ctx, id, me.ID)
				if e != nil {
					row.Status = "unavailable"
					row.Reason = "无法核验机器人权限，请检查管理员设置"
				} else {
					row.BotStatus = m.Status
					row.CanCheckMembers = m.Status == "administrator" || m.Status == "creator"
					row.CanPost = m.Status == "creator" || m.CanPostMessages
					row.CanRestrict = m.Status == "creator" || m.CanRestrictMembers
					if !row.CanCheckMembers {
						row.Status = "permission_missing"
						row.Reason = "机器人尚未成为管理员，不能可靠核验成员"
					}
					if target.kind == "group" && a.cfg().TelegramBanOnLeave && !row.CanRestrict {
						row.Status = "permission_missing"
						row.Reason = "已开启退群封禁，但机器人缺少封禁成员权限"
					}
					if target.kind == "channel" && a.cfg().PlayRankPublishEnabled && strings.TrimSpace(a.cfg().PlayRankPublishTarget) == id && !row.CanPost {
						row.Status = "permission_missing"
						row.Reason = "排行发布目标缺少频道发消息权限"
					}
				}
			}
			if row.Status != "ok" {
				failed++
			}
			rows = append(rows, row)
		}
	}
	result["items"] = rows
	result["failed"] = failed
	result["success"] = failed == 0
	if failed > 0 {
		return result, []string{"群组／频道巡检发现访问或权限问题；本任务只读，不调整用户"}, fmt.Errorf("%d 个群组／频道配置或权限异常，请在机器人管理查看巡检结果", failed)
	}
	return result, []string{"群组与频道访问、类型及机器人权限检查通过；未发送消息或调整成员"}, nil
}

func schedulerExecutionTimeout(job string) time.Duration {
	switch job {
	case "retention_watch":
		return 25 * time.Second
	case "telegram_chat_health", "sync_emby_activity_logs":
		return 2 * time.Minute
	}
	return 30 * time.Minute
}

// A high-frequency sample needs due checks more often than its own interval;
// otherwise a one-second claim delay turns a 30-second schedule into 60 seconds.
func (a *App) schedulerPollSeconds() int {
	seconds := clamp(a.cfg().SchedulerTickIntervalSeconds, 10, 300)
	if a.cfg().SchedulerEnabled && len(activePromotions(a.promotionSettings())) > 1 {
		promotion := a.schedulerTriggerSpec("promotion_rotation")
		if asString(promotion["type"]) == "interval" && numeric(promotion["seconds"]) < 30 {
			seconds = 1
		}
	}
	spec := a.schedulerTriggerSpec("retention_watch")
	if a.cfg().SchedulerEnabled && asString(spec["type"]) == "interval" && numeric(spec["seconds"]) <= 30 {
		seconds = min(seconds, 10)
	}
	return seconds
}

func schedulerIntervalFloor(jobID string) int {
	if jobID == "promotion_rotation" {
		return 5
	}
	return 30
}

func schedulerIntervalSeconds(spec map[string]any, jobID ...string) int {
	id := ""
	if len(jobID) > 0 {
		id = jobID[0]
	}
	return clamp(int(numeric(spec["seconds"])), schedulerIntervalFloor(id), 604800)
}
