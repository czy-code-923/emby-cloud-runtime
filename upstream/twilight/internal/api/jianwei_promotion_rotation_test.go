package api

import (
	"context"
	"encoding/json"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestJianweiPromotionMultipleCardsEditSameMessageAndRespectLinkSwitch(t *testing.T) {
	a := newTestApp(t)
	a.cfg().TelegramMode = true
	a.cfg().TelegramBotToken = "fixture"
	var sends, edits int
	var last map[string]any
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "getMe") {
			w.Write([]byte(`{"ok":true,"result":{"id":42,"is_bot":true,"username":"fixture_bot"}}`))
			return
		}
		json.NewDecoder(r.Body).Decode(&last)
		if strings.HasSuffix(r.URL.Path, "sendPhoto") {
			sends++
			w.Write([]byte(`{"ok":true,"result":{"message_id":82}}`))
		} else if strings.HasSuffix(r.URL.Path, "editMessageMedia") {
			edits++
			w.Write([]byte(`{"ok":true,"result":{"message_id":82}}`))
		} else {
			w.Write([]byte(`{"ok":true,"result":true}`))
		}
	}))
	defer remote.Close()
	a.cfg().TelegramAPIURL = remote.URL
	settings := store.PromotionSettings{Enabled: true, ShowLink: true, Interval: 5, BotInterval: 30, Items: []store.Promotion{{ID: "a", Text: "A", Image: "https://example.test/a.jpg", URL: "https://example.test/a", Enabled: true, ShowLink: true}, {ID: "b", Text: "B", Image: "https://example.test/b.jpg", URL: "https://example.test/b", Enabled: true, ShowLink: true}}}
	if e := a.store().SavePromotions(settings); e != nil {
		t.Fatal(e)
	}
	u, e := a.store().CreateUser(store.User{Username: "carousel-user", Active: true, TelegramID: 90020})
	if e != nil {
		t.Fatal(e)
	}
	if e = a.syncMemberPromotionAt(context.Background(), u, false, 0); e != nil {
		t.Fatal(e)
	}
	if e = a.syncMemberPromotionAt(context.Background(), u, false, 1); e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(last)
	if sends != 1 || edits != 1 || last["message_id"] != float64(82) || !strings.Contains(string(raw), "https://example.test/b") {
		t.Fatal("rotation did not edit matching link on same message", sends, edits, string(raw))
	}
	rows := last["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	if len(rows) != 1 || len(rows[0].([]any)) != 1 || !strings.Contains(string(raw), "start=promo_0") || !strings.Contains(string(raw), "2 / 2") {
		t.Fatal("multi-card pin lost single action or manual navigation", string(raw))
	}
	// Select a different card through a real /start payload. It edits the pin,
	// without recreating it or appending a main panel; periodic jobs respect it.
	start := &telegramUpdate{Message: &telegramMessage{MessageID: 500, Text: "/start promo_0", Chat: telegramChat{ID: u.TelegramID, Type: "private"}, From: telegramUser{ID: u.TelegramID}}}
	a.handleTelegramUpdate(context.Background(), start)
	held, _ := a.store().User(u.UID)
	if sends != 1 || edits != 2 || held.TelegramPromotionSelected != "a" || held.TelegramPromotionHoldUntil < time.Now().Unix()+25 {
		t.Fatal("manual selection failed or recreated panel", sends, edits, held.TelegramPromotionSelected)
	}
	if e = a.syncMemberPromotion(context.Background(), held, false); e != nil || edits != 2 {
		t.Fatal("scheduler overrode a manual selection before its interval", e, edits)
	}
	// Group, invalid/out-of-range and bot-authored links cannot move this pin.
	for _, payload := range []string{"promo_-1", "promo_8", "promo_bad"} {
		start.Message.Text = "/start " + payload
		a.handleTelegramUpdate(context.Background(), start)
	}
	start.Message.Text = "/start promo_1"
	start.Message.Chat.ID = -100
	if !a.handlePromotionNavigation(context.Background(), start.Message.From, -100, "promo_1") || edits != 2 {
		t.Fatal("invalid navigation changed private promotion")
	}
	settings = a.store().Promotions()
	settings.ShowLink = false
	if e = a.store().SavePromotions(settings); e != nil {
		t.Fatal(e)
	}
	if e = a.syncMemberPromotionAt(context.Background(), u, false, 1); e != nil {
		t.Fatal(e)
	}
	raw, _ = json.Marshal(last)
	if strings.Contains(string(raw), `"url"`) {
		t.Fatal("hidden link still exposed", string(raw))
	}
	account := a.memberAccount(u)
	items := account["promotions"].([]store.Promotion)
	if len(items) != 2 || items[0].URL != "" {
		t.Fatal("Mini App disagrees with bot")
	}
	settings = a.store().Promotions()
	settings.Enabled = false
	if e = a.store().SavePromotions(settings); e != nil {
		t.Fatal(e)
	}
	if len(a.memberAccount(u)["promotions"].([]store.Promotion)) != 0 {
		t.Fatal("disabled promotions remained in Mini App")
	}
	if e = a.syncMemberPromotion(context.Background(), u, false); e != nil {
		t.Fatal(e)
	}
	disabled, _ := a.store().User(u.UID)
	if disabled.TelegramPromotionHoldUntil != 0 || disabled.TelegramPromotionSelected != "" {
		t.Fatal("disabled promotion retained manual selection")
	}
}
