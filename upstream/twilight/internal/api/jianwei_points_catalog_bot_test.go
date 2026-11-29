package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prejudice-studio/twilight/internal/store"
)

func TestJianweiCatalogBotCompactCallbackAndSamePanelPurchase(t *testing.T) {
	a := newTestApp(t)
	a.cfg().TelegramMode = true
	a.cfg().TelegramBotToken = "fixture-catalog-bot"
	t.Setenv("TWILIGHT_TWO_FACTOR_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("p", 32))))
	u, _, e := a.store().EnsureTelegramProfile(783001, "buyer", "fixture", -1)
	if e != nil {
		t.Fatal(e)
	}
	p := store.ShopProduct{ID: strings.Repeat("x", 40), Name: "普通注册积分月卡", Kind: 1, Days: 30, Stock: -1, PointsEnabled: true, PointsPrice: 100}
	if e = a.store().SaveShopConfiguration(store.ShopSettings{Products: []store.ShopProduct{p}}, 0); e != nil {
		t.Fatal(e)
	}
	if e = a.store().AdjustWallet(u.UID, 1, 0, "bot-catalog-credit1", "credit", "fixture", 1000); e != nil {
		t.Fatal(e)
	}
	var requests []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		requests = append(requests, b)
		w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer server.Close()
	a.cfg().TelegramAPIURL = server.URL
	ctx := context.WithValue(context.Background(), memberPanelContextKey{}, memberPanelTarget{ChatID: u.TelegramID, MessageID: 88})
	c := telegramCommandCtx{FromID: u.TelegramID, ChatID: u.TelegramID, Args: []string{pointsButtonRef("catalog-"+p.ID, a.store().ShopConfiguration().Revision)}}
	a.telegramPoints(ctx, c)
	if len(requests) != 1 {
		t.Fatal("missing product preview")
	}
	rows := requests[0]["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	callback := rows[0].([]any)[0].(map[string]any)["callback_data"].(string)
	if len(callback) > 64 || requests[0]["message_id"] != float64(88) {
		t.Fatal("callback too long or panel changed", len(callback))
	}
	c.Args = strings.Fields(strings.TrimPrefix(callback, "jw:"))[1:]
	a.telegramPoints(ctx, c)
	orders := a.store().ShopOrders(u.UID, false)
	if len(orders) != 1 || orders[0].Product.Kind != 1 || orders[0].Product.CatalogID != p.ID || a.store().Wallet(u.UID).Available != 900 {
		t.Fatal("button flow failed to issue expected identity", orders)
	}
	if requests[len(requests)-1]["message_id"] != float64(88) {
		t.Fatal("purchase created a separate panel")
	}
	if orders[0].CreatedAt < time.Now().Unix()-60 {
		t.Fatal("wrong order time")
	}
}
