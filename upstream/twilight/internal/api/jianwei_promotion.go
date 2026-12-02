package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"html"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/prejudice-studio/twilight/internal/store"
)

var memberPromotionMu sync.Mutex

// A bot-owned pinned message is separate from Telegram's sponsored action bar
// and from the branded main-panel photo. Never broadcast on config saves.
func (a *App) syncMemberPromotion(ctx context.Context, user store.User, example bool) error {
	if user.TelegramID <= 0 || !user.Active || !a.telegramAvailable() {
		return nil
	}
	memberPromotionMu.Lock()
	defer memberPromotionMu.Unlock()
	u, exists := a.store().User(user.UID)
	if !exists {
		return store.ErrNotFound
	}
	cfg := a.cfg()
	text, target, image := strings.TrimSpace(cfg.TelegramBannerText), publicHTTPSURL(cfg.TelegramBannerURL), publicHTTPSURL(cfg.TelegramBannerImageURL)
	enabled := cfg.TelegramBannerEnabled && text != ""
	if example {
		enabled = true
		text = "见微 Emby · 服务导航示例\n打开见微 Mini App，查询账户、签到与播放线路。此为管理员自定义推广示例，可在后台关闭。"
		target = a.jianweiMiniURL()
		image = ""
	}
	old := u.TelegramPromotionID
	// Message identifiers belong to one chat, including after Telegram rebind.
	if u.TelegramPromotionChat != u.TelegramID {
		old = 0
	}
	remove := func(id int64) {
		if id > 0 {
			_, _ = telegramPostResult[telegramDiscardResult](a, ctx, "unpinChatMessage", map[string]any{"chat_id": u.TelegramID, "message_id": id}, 5*time.Second)
			_, _ = telegramPostResult[telegramDiscardResult](a, ctx, "deleteMessage", map[string]any{"chat_id": u.TelegramID, "message_id": id}, 5*time.Second)
		}
	}
	if !enabled {
		if u.TelegramPromotionID > 0 {
			remove(old)
			_, err := a.store().UpdateUser(u.UID, func(v *store.User) error {
				v.TelegramPromotionChat = 0
				v.TelegramPromotionID = 0
				v.TelegramPromotionHash = ""
				return nil
			})
			return err
		}
		return nil
	}
	digest := sha256.Sum256([]byte(text + "\x00" + target + "\x00" + image))
	hash := fmt.Sprintf("%x", digest)
	if old > 0 && u.TelegramPromotionHash == hash {
		return nil
	}
	caption := "<b>推广 · 管理员推荐</b>\n\n" + html.EscapeString(truncateString(text, 400))
	if target != "" {
		caption += "\n\n<a href=\"" + html.EscapeString(target) + "\">打开推荐内容 ↗</a>"
	}
	rows := [][]map[string]any{}
	if target != "" {
		rows = append(rows, []map[string]any{{"text": "打开推荐内容 ↗", "url": target}})
	}
	body := map[string]any{"chat_id": u.TelegramID, "text": caption, "parse_mode": "HTML", "disable_web_page_preview": true, "disable_notification": true, "reply_markup": map[string]any{"inline_keyboard": rows}}
	method := "sendMessage"
	if image != "" {
		method = "sendPhoto"
		delete(body, "text")
		body["photo"] = image
		body["caption"] = caption
	}
	sent, err := telegramPostResult[struct {
		ID int64 `json:"message_id"`
	}](a, ctx, method, body, 8*time.Second)
	if err != nil {
		return err
	}
	if sent.ID <= 0 {
		return fmt.Errorf("promotion receipt missing")
	}
	if _, err = a.store().UpdateUser(u.UID, func(v *store.User) error {
		if v.TelegramID != u.TelegramID {
			return store.ErrConflict
		}
		v.TelegramPromotionChat = u.TelegramID
		v.TelegramPromotionID = sent.ID
		v.TelegramPromotionHash = hash
		return nil
	}); err != nil {
		remove(sent.ID)
		return err
	}
	remove(old)
	_, _ = telegramPostResult[telegramDiscardResult](a, ctx, "pinChatMessage", map[string]any{"chat_id": u.TelegramID, "message_id": sent.ID, "disable_notification": true}, 5*time.Second)
	return nil
}

func (a *App) handlePromotionExample(w http.ResponseWriter, r *http.Request, _ Params) {
	if requireAdmin(w, r) || !requireWebUIIntent(w, r, "promotion-example") {
		return
	}
	if !a.allowRate(r.Context(), rateKey("promotion-example:", current(r).User.UID), 2, time.Minute) {
		fail(w, 429, "请稍后再试")
		return
	}
	if current(r).User.TelegramID <= 0 {
		fail(w, 409, "请先绑定管理员Telegram")
		return
	}
	if err := a.syncMemberPromotion(r.Context(), current(r).User, true); err != nil {
		fail(w, 502, "示例未发送，请先在机器人私聊启动后重试")
		return
	}
	a.audit(r, "promotion_example_sent", "system", current(r).User.UID, nil)
	ok(w, "示例已发到你的机器人私聊，未修改全局推广开关", nil)
}

// Updating existing cards never creates promotional messages for untouched chats.
func (a *App) refreshExistingPromotions() {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if a.store().Refresh() != nil {
		return
	}
	for _, u := range a.store().ListUsers() {
		if ctx.Err() != nil {
			return
		}
		if u.TelegramPromotionID > 0 {
			_ = a.syncMemberPromotion(ctx, u, false)
		}
	}
}
