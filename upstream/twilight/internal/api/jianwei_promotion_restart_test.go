package api

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJianweiPromotionStartRestoresClearedHistoryWithoutDuplicatingRefresh(t *testing.T) {
	a := newTestApp(t)
	a.cfg().TelegramMode = true
	a.cfg().TelegramBotToken = "fixture"
	a.cfg().TelegramAutoProvision = true
	a.cfg().TelegramBannerEnabled = true
	a.cfg().TelegramBannerText = "restart fixture ad"
	a.cfg().TelegramBannerURL = "https://example.test/start"
	a.cfg().TelegramBannerImageURL = "https://example.test/ad.png"
	var ads, pins, edits int
	var id int64 = 300
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if strings.HasPrefix(method, "editMessage") {
			edits++
		}
		if method == "pinChatMessage" {
			pins++
		}
		if method == "sendMessage" || method == "sendPhoto" {
			id++
			if strings.Contains(asString(body["caption"])+asString(body["text"]), "restart fixture ad") {
				ads++
			}
			fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d}}`, id)
			return
		}
		w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer remote.Close()
	a.cfg().TelegramAPIURL = remote.URL
	u, e := a.store().CreateUser(store.User{Username: "promotion-history", TelegramID: 90023, Role: store.RoleNormal, Active: true})
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	if e = a.syncMemberPromotion(ctx, u, false); e != nil {
		t.Fatal(e)
	}
	old, _ := a.store().User(u.UID)
	// Telegram does not tell the bot when the viewer clears their private history.
	// Keep the matching old receipt, exactly as a locally-cleared conversation does.
	start := &telegramUpdate{Message: &telegramMessage{MessageID: 500, Text: "/start", Chat: telegramChat{ID: u.TelegramID, Type: "private"}, From: telegramUser{ID: u.TelegramID}}}
	a.handleTelegramUpdate(ctx, start)
	fresh, _ := a.store().User(u.UID)
	if ads != 2 || pins != 2 || edits != 0 || fresh.TelegramPromotionID <= old.TelegramPromotionID {
		t.Fatal("startup reused a hidden/deleted message", ads, pins, edits, fresh.TelegramPromotionID)
	}
	if e = a.syncMemberPromotion(ctx, fresh, false); e != nil || ads != 2 {
		t.Fatal("ordinary refresh duplicated restored card", e, ads)
	}
	a.cfg().TelegramBannerEnabled = false
	a.handleTelegramUpdate(ctx, start)
	disabled, _ := a.store().User(u.UID)
	if ads != 2 || disabled.TelegramPromotionID != 0 {
		t.Fatal("restart ignored promotion off switch", ads, disabled.TelegramPromotionID)
	}
	a.cfg().TelegramBannerEnabled = true
	start.Message.Chat = telegramChat{ID: -100, Type: "supergroup"}
	a.handleTelegramUpdate(ctx, start)
	if ads != 2 {
		t.Fatal("private ad sent to group on startup")
	}
}
