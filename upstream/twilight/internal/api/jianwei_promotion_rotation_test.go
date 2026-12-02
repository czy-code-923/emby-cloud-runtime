package api

import (
	"context"
	"encoding/json"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJianweiPromotionMultipleCardsEditSameMessageAndRespectLinkSwitch(t *testing.T) {
	a := newTestApp(t)
	a.cfg().TelegramMode = true
	a.cfg().TelegramBotToken = "fixture"
	var sends, edits int
	var last map[string]any
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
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
	settings := store.PromotionSettings{Enabled: true, ShowLink: true, Interval: 5, BotInterval: 60, Items: []store.Promotion{{ID: "a", Text: "A", Image: "https://example.test/a.jpg", URL: "https://example.test/a", Enabled: true, ShowLink: true}, {ID: "b", Text: "B", Image: "https://example.test/b.jpg", URL: "https://example.test/b", Enabled: true, ShowLink: true}}}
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
}
