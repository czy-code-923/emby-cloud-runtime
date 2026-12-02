package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prejudice-studio/twilight/internal/store"
)

var memberPromotionMu sync.Mutex

func promotionMessageMissing(err error) bool {
	text := strings.ToLower(err.Error())
	for _, known := range []string{"message to edit not found", "message_id_invalid", "message can't be edited", "there is no text in the message", "there is no media in the message"} {
		if strings.Contains(text, known) {
			return true
		}
	}
	return false
}

func (a *App) deferPromotion(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return err
	}
	wait := 15 * time.Second
	if retry, limited := telegramRetryAfterFromError(err); limited {
		wait = retry + time.Second
	} else if strings.Contains(strings.ToLower(err.Error()), "too many requests") || strings.Contains(err.Error(), "429") {
		wait = time.Minute
	}
	if saveErr := a.store().DelayPromotions(time.Now().Add(wait).Unix()); saveErr != nil {
		return fmt.Errorf("promotion backoff persistence: %w", saveErr)
	}
	return err
}

// Telegram's pinned header only exposes an inline action for a single-button
// keyboard. Keep navigation in the caption, leaving that action for the URL.
func (a *App) promotionNavigation(ctx context.Context, index, count int) string {
	link, _ := a.telegramDeepLink(ctx, "promo_")
	if link == "" {
		return fmt.Sprintf("\n\n%d / %d · 自动切换", index+1, count)
	}
	return fmt.Sprintf("\n\n<a href=\"%s%d\">‹ 上一条</a>　%d / %d　<a href=\"%s%d\">下一条 ›</a>", html.EscapeString(link), (index+count-1)%count, index+1, count, html.EscapeString(link), (index+1)%count)
}

func (a *App) handlePromotionNavigation(ctx context.Context, from telegramUser, chatID int64, payload string) bool {
	if !strings.HasPrefix(payload, "promo_") {
		return false
	}
	index, err := strconv.Atoi(strings.TrimPrefix(payload, "promo_"))
	u, exists := a.store().FindUserByTelegramID(from.ID)
	if from.IsBot || from.ID <= 0 || chatID != from.ID || !exists || !u.Active || err != nil || index < 0 || index >= len(activePromotions(a.promotionSettings())) || !a.allowRate(ctx, rateKey("promotion-flip:", u.UID), 20, time.Minute) {
		return true
	}
	_ = a.syncMemberPromotionAt(ctx, u, false, index)
	return true
}

// A bot-owned pinned message is separate from Telegram's sponsored action bar
// and from the branded main-panel photo. Never broadcast on config saves.
func (a *App) syncMemberPromotion(ctx context.Context, user store.User, example bool) error {
	return a.syncMemberPromotionAt(ctx, user, example, -1)
}
func (a *App) syncMemberPromotionAt(ctx context.Context, user store.User, example bool, index int, restart ...bool) error {
	fresh := len(restart) > 0 && restart[0]
	manual := index >= 0 && !fresh && !example
	if user.TelegramID <= 0 || !a.telegramAvailable() {
		return nil
	}
	memberPromotionMu.Lock()
	defer memberPromotionMu.Unlock()
	now := time.Now().Unix()
	u, exists := a.store().User(user.UID)
	if !exists {
		return store.ErrNotFound
	}
	settings := a.promotionSettings()
	cards := activePromotions(settings)
	text, target, image := "", "", ""
	enabled := u.Active && len(cards) > 0
	if enabled {
		if index < 0 {
			index = int(now/int64(max(5, settings.BotInterval))) % len(cards)
			if !fresh && u.TelegramPromotionHoldUntil > now {
				for i, p := range cards {
					if p.ID == u.TelegramPromotionSelected {
						index = i
						break
					}
				}
			}
		}
		index = (index%len(cards) + len(cards)) % len(cards)
		p := cards[index]
		text, target, image = p.Text, p.URL, p.Image
	}
	if example {
		enabled = true
		text = "见微 Emby · 服务导航示例\n打开见微 Mini App，查询账户、签到与播放线路。此为管理员自定义推广示例，可在后台关闭。"
		target = a.jianweiMiniURL()
		image = ""
	}
	old := u.TelegramPromotionID
	receiptCurrent := func(v *store.User) bool {
		return v.TelegramID == u.TelegramID && v.TelegramPromotionID == u.TelegramPromotionID && v.TelegramPromotionChat == u.TelegramPromotionChat && v.TelegramPromotionHash == u.TelegramPromotionHash && v.TelegramPromotionSelected == u.TelegramPromotionSelected && v.TelegramPromotionHoldUntil == u.TelegramPromotionHoldUntil
	}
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
				if !receiptCurrent(v) {
					return store.ErrConflict
				}
				v.TelegramPromotionChat = 0
				v.TelegramPromotionID = 0
				v.TelegramPromotionHash = ""
				v.TelegramPromotionSelected = ""
				v.TelegramPromotionHoldUntil = 0
				return nil
			})
			return err
		}
		return nil
	}
	if a.store().PromotionRetryAt() > now {
		if manual || fresh || example {
			return fmt.Errorf("promotion updates temporarily paused by Telegram retry policy")
		}
		return nil
	}
	navigation := ""
	if len(cards) > 1 && !example {
		navigation = a.promotionNavigation(ctx, index, len(cards))
	}
	digest := sha256.Sum256([]byte("single-action-v2\x00" + text + "\x00" + target + "\x00" + image + navigation + fmt.Sprint(index, len(cards))))
	hash := fmt.Sprintf("%x", digest)
	if old > 0 && u.TelegramPromotionHash == hash && !fresh && !manual {
		return nil
	}
	caption := "<b>推广 · 管理员推荐</b>\n\n" + html.EscapeString(truncateString(text, 400))
	if target != "" {
		caption += "\n\n<a href=\"" + html.EscapeString(target) + "\">打开推荐内容 ↗</a>"
	}
	caption += navigation
	rows := [][]map[string]any{}
	if target != "" {
		rows = append(rows, []map[string]any{{"text": "打开推荐内容 ↗", "url": target}})
	}
	selection := func(v *store.User) {
		v.TelegramPromotionSelected = ""
		v.TelegramPromotionHoldUntil = 0
		if manual {
			v.TelegramPromotionSelected = cards[index].ID
			v.TelegramPromotionHoldUntil = now + int64(max(15, settings.BotInterval))
		} else if !fresh && !example && u.TelegramPromotionHoldUntil > now && cards[index].ID == u.TelegramPromotionSelected {
			v.TelegramPromotionSelected = u.TelegramPromotionSelected
			v.TelegramPromotionHoldUntil = u.TelegramPromotionHoldUntil
		}
	}
	// Edit the same pinned card so rotation does not fill the user's history.
	if old > 0 && !example && !fresh {
		edit := map[string]any{"chat_id": u.TelegramID, "message_id": old, "reply_markup": map[string]any{"inline_keyboard": rows}}
		method := "editMessageText"
		if image != "" {
			method = "editMessageMedia"
			edit["media"] = map[string]any{"type": "photo", "media": image, "caption": caption, "parse_mode": "HTML"}
		} else {
			edit["text"] = caption
			edit["parse_mode"] = "HTML"
			edit["disable_web_page_preview"] = true
		}
		if _, e := telegramPostResult[json.RawMessage](a, ctx, method, edit, 8*time.Second); e == nil {
			_, e = a.store().UpdateUser(u.UID, func(v *store.User) error {
				if !receiptCurrent(v) {
					return store.ErrConflict
				}
				v.TelegramPromotionHash = hash
				selection(v)
				return nil
			})
			return e
		} else if !promotionMessageMissing(e) {
			// An unavailable API or flood wait does not mean the pin vanished.
			// Re-sending here would fill history and intensify the rate limit.
			return a.deferPromotion(ctx, e)
		}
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
		return a.deferPromotion(ctx, err)
	}
	if sent.ID <= 0 {
		return fmt.Errorf("promotion receipt missing")
	}
	if _, err = a.store().UpdateUser(u.UID, func(v *store.User) error {
		if !receiptCurrent(v) {
			return store.ErrConflict
		}
		v.TelegramPromotionChat = u.TelegramID
		v.TelegramPromotionID = sent.ID
		v.TelegramPromotionHash = hash
		selection(v)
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
	_ = a.rotateExistingPromotions(ctx)
}
func (a *App) rotateExistingPromotions(ctx context.Context) error {
	users := []store.User{}
	for _, u := range a.store().ListUsers() {
		if u.TelegramPromotionID > 0 {
			users = append(users, u)
		}
	}
	sort.Slice(users, func(i, j int) bool { return users[i].UID < users[j].UID })
	if len(users) > 100 {
		batch := int(time.Now().Unix()/int64(max(5, a.promotionSettings().BotInterval))) % ((len(users) + 99) / 100)
		start := batch * 100
		users = users[start:min(start+100, len(users))]
	}
	for _, u := range users {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if u.TelegramPromotionID > 0 {
			if err := a.syncMemberPromotion(ctx, u, false); err != nil && !errors.Is(err, store.ErrConflict) {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return nil
}
