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

func TestJianweiPointsListedCardsRemainVisibleToAdminAndWrongPurpose(t *testing.T) {
	a := newTestApp(t)
	a.cfg().TelegramMode = true
	a.cfg().TelegramBotToken = "fixture-visible"
	items := a.store().Services().Items
	items[2].Enabled = true
	items[2].RegisterEnabled = true
	items[2].RenewEnabled = true
	items[2].LibraryIDs = []string{"movies"}
	items[2].Lines = []string{"https://special.test"}
	if e := a.store().SaveServices(items, 0); e != nil {
		t.Fatal(e)
	}
	cfg := a.store().ShopConfiguration()
	cfg.Products = []store.ShopProduct{{ID: "special-open", Name: "专属影视开通卡", ServiceID: "white-cinema", Kind: 1, Days: 30, Stock: -1, PointsEnabled: true, PointsPrice: 199}, {ID: "special-renew", Name: "专属影视续期卡", ServiceID: "white-cinema", Kind: 2, Days: 30, Stock: -1, PointsEnabled: true, PointsPrice: 199}}
	if e := a.store().SaveShopConfiguration(cfg, 0); e != nil {
		t.Fatal(e)
	}
	admin, e := a.store().CreateUser(store.User{Username: "catalog-admin", Role: store.RoleAdmin, Active: true, TelegramID: 903001, EmbyID: "viewer-admin", ExpiredAt: -1})
	if e != nil {
		t.Fatal(e)
	}
	normal, e := a.store().CreateUser(store.User{Username: "catalog-normal", Role: store.RoleNormal, Active: true, EmbyID: "viewer", ExpiredAt: time.Now().Add(time.Hour).Unix()})
	if e != nil {
		t.Fatal(e)
	}
	white, e := a.store().CreateUser(store.User{Username: "catalog-finite-white", Role: store.RoleWhitelist, Active: true, EmbyID: "finite-white", ExpiredAt: time.Now().Add(time.Hour).Unix(), WhitelistUntil: time.Now().Add(time.Hour).Unix()})
	if e != nil {
		t.Fatal(e)
	}
	permanent, e := a.store().CreateUser(store.User{Username: "catalog-permanent-normal", Role: store.RoleNormal, Active: true, EmbyID: "permanent-normal", ExpiredAt: -1})
	if e != nil {
		t.Fatal(e)
	}
	for _, u := range []store.User{admin, normal, white, permanent} {
		listed := a.memberPointsItems(u)
		found := 0
		for _, item := range listed {
			if u.UID == white.UID && (item["can_purchase"] != false || item["unavailable_reason"] != "included") {
				t.Fatal("finite whitelist was offered a redundant purchase", item)
			}
			if asString(item["service_id"]) != "white-cinema" {
				continue
			}
			found++
			if u.Role == store.RoleAdmin || u.UID == white.UID {
				if item["can_purchase"] != false || item["unavailable_reason"] != "included" {
					t.Fatal(item)
				}
			} else if numeric(item["kind"]) == 2 && item["unavailable_reason"] != "needs_identity" {
				t.Fatal("renewal incorrectly activated an absent identity", item)
			} else if numeric(item["kind"]) == 1 && item["can_purchase"] != true {
				t.Fatal("ordinary membership blocked a new independent identity", item)
			}
		}
		if found != 2 {
			t.Fatal("listed identity cards were hidden", listed)
		}
	}
	req := httptest.NewRequest("GET", "/api/v2/miniapp/member-services", nil)
	req = req.WithContext(context.WithValue(req.Context(), principalKey, principal{User: normal}))
	response := httptest.NewRecorder()
	a.handleMemberServices(response, req, nil)
	var serviceResponse struct {
		Data struct {
			Items []struct {
				ID     string   `json:"id"`
				Points bool     `json:"points_enabled"`
				Lines  []string `json:"lines"`
			} `json:"items"`
		} `json:"data"`
	}
	if e = json.Unmarshal(response.Body.Bytes(), &serviceResponse); e != nil {
		t.Fatal(e)
	}
	visibleLink := false
	for _, v := range serviceResponse.Data.Items {
		if v.ID == "white-cinema" {
			visibleLink = v.Points
			if len(v.Lines) > 0 {
				t.Fatal("unowned identity disclosed lines")
			}
		}
	}
	if !visibleLink {
		t.Fatal("Mini App omitted catalog-backed points entry")
	}
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&body)
		w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer server.Close()
	a.cfg().TelegramAPIURL = server.URL
	ctx := context.WithValue(context.Background(), memberPanelContextKey{}, memberPanelTarget{ChatID: admin.TelegramID, MessageID: 51})
	a.telegramPoints(ctx, telegramCommandCtx{FromID: admin.TelegramID, ChatID: admin.TelegramID})
	encoded, _ := json.Marshal(body)
	if !strings.Contains(string(encoded), "专属影视开通卡") || !strings.Contains(string(encoded), "专属影视续期卡") || body["message_id"] != float64(51) {
		t.Fatal("admin catalog missing or separate panel", string(encoded))
	}
	a.telegramPoints(ctx, telegramCommandCtx{FromID: admin.TelegramID, ChatID: admin.TelegramID, Args: []string{pointsButtonRef("catalog-special-open", a.store().ShopConfiguration().Revision)}})
	encoded, _ = json.Marshal(body)
	if strings.Contains(string(encoded), "确认扣分并发码") || !strings.Contains(string(encoded), "无需兑换") {
		t.Fatal("admin got an exchange action", string(encoded))
	}
	if len(a.store().ShopOrders(admin.UID, false)) != 0 {
		t.Fatal("browsing minted a card")
	}
}

func TestJianweiBatchIdentityBoundariesAndStaleRetry(t *testing.T) {
	a := newTestApp(t)
	items := a.store().Services().Items
	items[0].Enabled = true
	items[0].LibraryIDs = []string{"music"}
	items[0].Lines = []string{"https://music.test"}
	if e := a.store().SaveServices(items, 0); e != nil {
		t.Fatal(e)
	}
	admin, _ := a.store().CreateUser(store.User{Username: "batch-admin", Role: store.RoleAdmin, Active: true, ExpiredAt: -1})
	normal, _ := a.store().CreateUser(store.User{Username: "batch-normal", Role: store.RoleNormal, Active: true, ExpiredAt: time.Now().Add(time.Hour).Unix()})
	white, _ := a.store().CreateUser(store.User{Username: "batch-white", Role: store.RoleWhitelist, Active: true, ExpiredAt: -1})
	call := func(user store.User, id string, rev int64) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]any{"uids": []int64{normal.UID, admin.UID, white.UID}, "service_id": id, "days": 30, "revision": rev, "confirm": "BATCH_SERVICE_IDENTITIES"})
		r := httptest.NewRequest("POST", "/api/v2/admin/users/batch/identities", strings.NewReader(string(b)))
		r.Header.Set("X-Twilight-Client", "webui")
		r.Header.Set("X-Twilight-Intent", "member-identities-batch")
		r = r.WithContext(context.WithValue(r.Context(), principalKey, principal{User: user}))
		w := httptest.NewRecorder()
		a.handleBatchServiceIdentities(w, r, nil)
		return w
	}
	if w := call(normal, "music", 0); w.Code != 403 {
		t.Fatal("ordinary user changed others", w.Code)
	}
	if w := call(admin, "admin", 0); w.Code != 400 {
		t.Fatal("batch granted administrator", w.Code)
	}
	if w := call(admin, "music", 0); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	end := a.store().ServiceGrants(normal.UID)["music"]
	if end < time.Now().Add(29*24*time.Hour).Unix() || len(a.store().ServiceGrants(admin.UID)) != 0 || len(a.store().ServiceGrants(white.UID)) != 0 {
		t.Fatal("wrong role boundary")
	}
	if w := call(admin, "music", 0); w.Code != 409 {
		t.Fatal("duplicate batch extended twice", w.Code)
	}
	if a.store().ServiceGrants(normal.UID)["music"] != end {
		t.Fatal("stale batch repeated a grant")
	}
}
