package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prejudice-studio/twilight/internal/store"
)

func TestJianweiPromotionIsSeparatePinnedCardAndDoesNotReplaceHero(t *testing.T) {
	a := newTestApp(t)
	a.cfg().TelegramMode = true
	a.cfg().TelegramBotToken = "fixture"
	a.cfg().TelegramBannerEnabled = true
	a.cfg().TelegramBannerText = "推荐测试"
	a.cfg().TelegramBannerURL = "https://example.test/promotion"
	a.cfg().TelegramBannerImageURL = "https://example.test/ad.png"
	a.cfg().TelegramPanelImageEnabled = true
	a.cfg().TelegramPanelImageURL = "https://example.test/hero.png"
	requests := []struct {
		method string
		body   map[string]any
	}{}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		requests = append(requests, struct {
			method string
			body   map[string]any
		}{r.URL.Path, body})
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "sendPhoto") || strings.HasSuffix(r.URL.Path, "sendMessage") {
			w.Write([]byte(`{"ok":true,"result":{"message_id":401}}`))
		} else {
			w.Write([]byte(`{"ok":true,"result":true}`))
		}
	}))
	defer remote.Close()
	a.cfg().TelegramAPIURL = remote.URL
	u, err := a.store().CreateUser(store.User{Username: "promotion-viewer", Active: true, TelegramID: 90019})
	if err != nil {
		t.Fatal(err)
	}
	a.telegramMemberPanel(context.Background(), u.TelegramID, u)
	ad, hero, pin := false, false, false
	for _, r := range requests {
		if r.body["photo"] == a.cfg().TelegramBannerImageURL {
			ad = true
			if !strings.Contains(asString(r.body["caption"]), "推广") {
				t.Fatal("ad unlabeled")
			}
		}
		if r.body["photo"] == a.cfg().TelegramPanelImageURL {
			hero = true
			if strings.Contains(asString(r.body["caption"]), "推荐测试") {
				t.Fatal("ad replaced home")
			}
		}
		if strings.HasSuffix(r.method, "pinChatMessage") {
			pin = true
		}
	}
	if !ad || !hero || !pin {
		t.Fatal("separate promotion missing", ad, hero, pin)
	}
	count := len(requests)
	if err = a.syncMemberPromotion(context.Background(), u, false); err != nil || len(requests) != count {
		t.Fatal("duplicate promotion on refresh", err)
	}
	a.cfg().TelegramBannerEnabled = false
	if err = a.syncMemberPromotion(context.Background(), u, false); err != nil {
		t.Fatal(err)
	}
	after, _ := a.store().User(u.UID)
	if after.TelegramPromotionID != 0 {
		t.Fatal("disabled ad tracked")
	}
	last := requests[len(requests)-1]
	if !strings.HasSuffix(last.method, "deleteMessage") || last.body["message_id"] != float64(401) {
		t.Fatal("disable did not remove only promotion", last)
	}
}

func TestJianweiSettingsIndexDoesNotReturnValues(t *testing.T) {
	a := newTestApp(t)
	a.cfg().TelegramBotToken = "never-index-this-secret"
	w := httptest.NewRecorder()
	a.handleSettingsIndex(w, httptest.NewRequest("GET", "/api/v2/admin/settings-index", nil), nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "never-index-this-secret") || !strings.Contains(w.Body.String(), "emby_user_limit") || !strings.Contains(w.Body.String(), "registration") {
		t.Fatal(w.Code, w.Body)
	}
}
