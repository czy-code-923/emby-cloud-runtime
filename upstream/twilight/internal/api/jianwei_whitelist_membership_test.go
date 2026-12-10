package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prejudice-studio/twilight/internal/store"
)

func redeemWhiteFixture(t *testing.T, a *App, u store.User, code string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", "/redeem", strings.NewReader(fmt.Sprintf(`{"code":%q}`, code)))
	r = r.WithContext(context.WithValue(r.Context(), principalKey, principal{User: u}))
	w := httptest.NewRecorder()
	a.handleUseCode(w, r, nil)
	return w
}

func TestJianweiWhitelistPendingRenewalKeepsBothPrepaidClocks(t *testing.T) {
	a := newTestApp(t)
	a.cfg().RateLimitEnabled = false
	u, err := a.store().CreateUser(store.User{Username: "white-pending-clocks", Role: store.RoleNormal, Active: true, ExpiredAt: -1})
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []store.RegCode{
		{Code: "white-pending-open", Type: 3, WhitelistAction: "register", Days: 30, Active: true, UseCountLimit: 1},
		{Code: "white-pending-renew", Type: 3, WhitelistAction: "renew", Days: 20, Active: true, UseCountLimit: 1},
		{Code: "white-pending-main", Type: 1, Days: 90, Active: true, UseCountLimit: 1},
	} {
		if err := a.store().UpsertRegCode(code); err != nil {
			t.Fatal(err)
		}
		if w := redeemWhiteFixture(t, a, u, code.Code); w.Code != 200 {
			t.Fatal(code.Code, w.Code, w.Body)
		}
		u, _ = a.store().User(u.UID)
	}
	if !u.PendingEmby || u.PendingEmbyDays == nil || *u.PendingEmbyDays != 50 || u.MainMembershipMissing {
		t.Fatal("pending code replacement lost white or ordinary rights")
	}
	ordinaryEnd := u.ExpiredAt
	bound := u
	bound.EmbyID = "white-pending-native"
	bound.PendingEmby = false
	bound.PendingEmbyDays = nil
	a.consumePendingEmbyEntitlementOnBind(&bound, u, 0)
	if bound.ExpiredAt != ordinaryEnd || bound.WhitelistUntil < time.Now().Unix()+50*86400-3 || bound.WhitelistUntil > time.Now().Unix()+50*86400+3 {
		t.Fatal("native activation mixed the two prepaid clocks")
	}
}

func TestJianweiWhitelistOrdinaryPermanentDoesNotConsumeOrdinaryRenewal(t *testing.T) {
	a := newTestApp(t)
	a.cfg().RateLimitEnabled = false
	u, err := a.store().CreateUser(store.User{Username: "ordinary-permanent-renew-guard", Role: store.RoleNormal, Active: true, EmbyID: "permanent-native", ExpiredAt: -1})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.store().UpsertRegCode(store.RegCode{Code: "permanent-ordinary-renew", Type: 2, Days: 30, Active: true, UseCountLimit: 1}); err != nil {
		t.Fatal(err)
	}
	if w := redeemWhiteFixture(t, a, u, "permanent-ordinary-renew"); w.Code != 409 {
		t.Fatal(w.Code, w.Body)
	}
	after, _ := a.store().User(u.UID)
	code, _ := a.store().RegCode("permanent-ordinary-renew")
	if after.ExpiredAt != -1 || code.UseCount != 0 {
		t.Fatal("permanent membership or unused code changed")
	}
}

func TestJianweiWhitelistNativeAccountStartsWithoutOrdinaryGrant(t *testing.T) {
	a := newTestApp(t)
	a.cfg().RateLimitEnabled = false
	var policies []map[string]any
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/Users" && r.Method == "GET":
			fmt.Fprint(w, `[]`)
		case r.URL.Path == "/Library/VirtualFolders":
			fmt.Fprint(w, `[{"ItemId":"movies","Name":"电影"}]`)
		case r.URL.Path == "/Users/New":
			fmt.Fprint(w, `{"Id":"white-new-native","Name":"white-viewer"}`)
		case strings.HasSuffix(r.URL.Path, "/Policy"):
			var p map[string]any
			_ = json.NewDecoder(r.Body).Decode(&p)
			policies = append(policies, p)
			w.WriteHeader(204)
		case r.Method == "POST":
			w.WriteHeader(204)
		default:
			fmt.Fprint(w, `{"Id":"white-new-native","Name":"white-viewer","Policy":{"IsAdministrator":false,"IsDisabled":false,"EnableAllFolders":true}}`)
		}
	}))
	defer remote.Close()
	a.cfg().EmbyURL = remote.URL
	a.cfg().EmbyToken = "fixture"
	a.cfg().MediaLimitsEnabled = true
	now := time.Now().Unix()
	u, err := a.store().CreateUser(store.User{Username: "white-first-native", Role: store.RoleNormal, Active: true, ExpiredAt: -1})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.store().UpsertRegCode(store.RegCode{Code: "white-first-native-code", Type: 3, WhitelistAction: "register", Days: 30, Active: true, UseCountLimit: 1, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if w := redeemWhiteFixture(t, a, u, "white-first-native-code"); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	u, _ = a.store().User(u.UID)
	r := httptest.NewRequest("POST", "/register", strings.NewReader(`{"emby_username":"white-viewer","emby_password":"Fixture-password-123!"}`))
	r = r.WithContext(context.WithValue(r.Context(), principalKey, principal{User: u}))
	w := httptest.NewRecorder()
	a.handleRegisterEmby(w, r, nil)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	u, _ = a.store().User(u.UID)
	if u.EmbyID != "white-new-native" || u.PendingEmby || !u.MainMembershipMissing || u.ExpiredAt != -1 || u.Role != store.RoleWhitelist || len(policies) == 0 {
		t.Fatal("native registration lost qualification or gifted ordinary rights")
	}
	for _, p := range policies {
		if boolish(p["IsAdministrator"]) {
			t.Fatal("white became native admin")
		}
	}
	u, err = a.store().UpdateUser(u.UID, func(v *store.User) error { v.WhitelistUntil = now - 1; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if !embyAccessExpired(u) || store.FullMediaAccess(u, now) {
		t.Fatal("white-only expiry became permanent ordinary access")
	}
}

func TestJianweiWhitelistCashRefundsKeepOtherTier(t *testing.T) {
	for _, refundTier := range []string{"white", "ordinary"} {
		t.Run(refundTier, func(t *testing.T) {
			a := newTestApp(t)
			a.cfg().RateLimitEnabled = false
			t.Setenv("TWILIGHT_TWO_FACTOR_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32))))
			now := time.Now().Unix()
			u, err := a.store().CreateUser(store.User{Username: "white-refund-clock", TelegramID: 490013, Role: store.RoleNormal, Active: true, EmbyID: "refund-native", ExpiredAt: now + 10*86400})
			if err != nil {
				t.Fatal(err)
			}
			products := []store.ShopProduct{{ID: "white", Name: "白名单开通", Kind: 3, WhitelistAction: "register", Days: 30, PriceCents: 1999, Enabled: true, Stock: -1}, {ID: "ordinary", Name: "影视续期", Kind: 2, Days: 30, PriceCents: 1999, Enabled: true, Stock: -1}}
			if err = a.store().SaveShopConfiguration(store.ShopSettings{Enabled: true, Channel: "fixture", ReceivingAccount: "fixture", Instructions: "test only", Products: products}, 0); err != nil {
				t.Fatal(err)
			}
			orders := map[string]store.ShopOrder{}
			for i, id := range []string{"white", "ordinary"} {
				o, e := a.store().CreateShopOrder(u.UID, "tier-order-fixture-"+id, id, "tier-request-fixture-"+id, 1, 0, false)
				if e != nil {
					t.Fatal(e)
				}
				o, e = a.store().SubmitShopPayment(u.UID, o.ID, "isolated receipt", false)
				if e != nil {
					t.Fatal(e)
				}
				code := "JW-P-" + strings.Repeat(fmt.Sprintf("%X", i+10), 32)
				key, e := a.shopDigest("code", code)
				if e != nil {
					t.Fatal(e)
				}
				cipher, e := a.shopCipher(o.ID, code, false)
				if e != nil {
					t.Fatal(e)
				}
				o, e = a.store().ConfirmShopPayment(o.ID, o.Revision, 1, 1999, time.Now().Unix(), strings.Repeat(fmt.Sprintf("%x", i+10), 64), key, cipher, "", 0, false)
				if e != nil {
					t.Fatal(e)
				}
				if response := redeemWhiteFixture(t, a, u, code); response.Code != 200 {
					t.Fatal(response.Code, response.Body)
				}
				u, _ = a.store().User(u.UID)
				orders[id] = o
			}
			before := u
			o, _ := a.store().ShopOrder(orders[refundTier].ID)
			if view := a.store().ShopRefundPreview(o.ID); view["proven"] != true {
				t.Fatal("independent refund cannot prove source", view)
			}
			o, err = a.store().ReviewShopOrder(o.ID, "refund_pending", "fixture refund", "", o.Revision, 1)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = a.store().ReviewShopOrder(o.ID, "refund_complete", "fixture complete", "fixture-transfer", o.Revision, 1); err != nil {
				t.Fatal(err)
			}
			u, _ = a.store().User(u.UID)
			if refundTier == "white" && (u.ExpiredAt != before.ExpiredAt || store.FullMediaAccess(u, time.Now().Unix())) {
				t.Fatal("white refund removed ordinary time or kept high access")
			}
			if refundTier == "ordinary" && (u.WhitelistUntil != before.WhitelistUntil || u.ExpiredAt >= before.ExpiredAt || !store.FullMediaAccess(u, time.Now().Unix())) {
				t.Fatal("ordinary refund changed white time")
			}
		})
	}
}

func TestJianweiWhitelistInitialRegistrationAndExistingUpgradeKeepIndependentClocks(t *testing.T) {
	for _, tc := range []struct {
		name, action        string
		bound, missing      bool
		mainDays, whiteDays int
	}{
		{"new-finite", "register", false, true, -1, 30},
		{"new-permanent", "register", false, true, -1, -1},
		{"registered-upgrade", "register", true, false, 90, 30},
		{"main-shorter", "register", true, false, 3, 30},
		{"ordinary-permanent", "register", true, false, -1, 30},
		{"legacy-finite", "", true, false, 90, 30},
		{"legacy-permanent", "", true, false, 90, -1},
		{"service-only", "register", true, true, -1, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp(t)
			a.cfg().RateLimitEnabled = false
			now := time.Now().Unix()
			mainEnd := int64(-1)
			if tc.mainDays > 0 {
				mainEnd = now + int64(tc.mainDays)*86400
			}
			input := store.User{Username: "white-tier-fixture", Role: store.RoleNormal, Active: true, ExpiredAt: mainEnd, MainMembershipMissing: tc.missing}
			if tc.bound {
				input.EmbyID, input.EmbyUsername = "native-tier", "original-name"
			}
			u, err := a.store().CreateUser(input)
			if err != nil {
				t.Fatal(err)
			}
			code := "JW-W-AUDIT-" + strings.ToUpper(tc.name)
			if err = a.store().UpsertRegCode(store.RegCode{Code: code, Type: 3, WhitelistAction: tc.action, Days: tc.whiteDays, Active: true, UseCountLimit: 1, CreatedAt: now}); err != nil {
				t.Fatal(err)
			}
			response := redeemWhiteFixture(t, a, u, code)
			if response.Code != 200 {
				t.Fatal(response.Code, response.Body)
			}
			after, _ := a.store().User(u.UID)
			if after.Role != store.RoleWhitelist || after.ExpiredAt != mainEnd || !store.FullMediaAccess(after, time.Now().Unix()) || after.EmbyID != input.EmbyID || after.MainMembershipMissing != tc.missing {
				t.Fatal("white changed lower membership, native account or role", after.Role, after.ExpiredAt, after.MainMembershipMissing)
			}
			if tc.whiteDays < 0 {
				if after.WhitelistUntil != 0 || a.memberExpiry(after) != -1 {
					t.Fatal("permanent white not primary")
				}
			} else if after.WhitelistUntil < now+30*86400 || after.WhitelistUntil > time.Now().Unix()+30*86400 || a.memberExpiry(after) != after.WhitelistUntil {
				t.Fatal("white deadline added onto lower tier", after.WhitelistUntil, a.memberExpiry(after))
			}
			if !tc.bound {
				if !after.PendingEmby || after.PendingEmbyDays == nil || *after.PendingEmbyDays != tc.whiteDays || !after.EmbyGrantLocked {
					t.Fatal("white missing registration qualification")
				}
				bound := after
				bound.EmbyID = "new-native"
				bound.PendingEmby = false
				bound.PendingEmbyDays = nil
				a.consumePendingEmbyEntitlementOnBind(&bound, after, 0)
				if bound.ExpiredAt != mainEnd || !bound.MainMembershipMissing {
					t.Fatal("activation gifted an ordinary membership")
				}
			}
			used, _ := a.store().RegCode(code)
			if used.UseCount != 1 {
				t.Fatal("code did not consume exactly once")
			}
			again := redeemWhiteFixture(t, a, after, code)
			if again.Code == 200 {
				t.Fatal("replayed code accepted")
			}
		})
	}
}

func TestJianweiWhitelistRenewalHistoryAndPeerIdentitiesSurviveExpiry(t *testing.T) {
	a := newTestApp(t)
	a.cfg().RateLimitEnabled = false
	now := time.Now().Unix()
	u, err := a.store().CreateUser(store.User{Username: "white-clock-union", Role: store.RoleNormal, Active: true, EmbyID: "clock-native", ExpiredAt: now + 90*86400})
	if err != nil {
		t.Fatal(err)
	}
	items := a.store().Services().Items
	for i := 0; i < 2; i++ {
		items[i].Enabled = true
		items[i].RegisterEnabled = true
		items[i].RenewEnabled = true
		items[i].LibraryIDs = []string{fmt.Sprintf("lib-%d", i)}
		items[i].Lines = []string{fmt.Sprintf("https://identity-%d.example.test", i)}
	}
	if err = a.store().SaveServices(items, 0); err != nil {
		t.Fatal(err)
	}
	for i, days := range []int{20, 60} {
		if err = a.store().SetServiceIdentity(u.UID, 1, items[i].ID, days, int64(i), now); err != nil {
			t.Fatal(err)
		}
	}
	grants := a.store().ServiceGrants(u.UID)
	if err = a.store().UpsertRegCode(store.RegCode{Code: "tier-white-first", Type: 3, Days: 30, WhitelistAction: "register", Active: true, UseCountLimit: 1, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if w := redeemWhiteFixture(t, a, u, "tier-white-first"); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	u, _ = a.store().User(u.UID)
	mainEnd, whiteEnd := u.ExpiredAt, u.WhitelistUntil
	if !strings.Contains(fmt.Sprint(a.memberTitles(u)), "白名单") || a.memberExpiry(u) != whiteEnd {
		t.Fatal("primary title or deadline wrong")
	}
	if err = a.store().UpsertRegCode(store.RegCode{Code: "tier-main-renew", Type: 2, Days: 30, Active: true, UseCountLimit: 1, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if w := redeemWhiteFixture(t, a, u, "tier-main-renew"); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	u, _ = a.store().User(u.UID)
	if u.WhitelistUntil != whiteEnd || u.ExpiredAt != mainEnd+30*86400 {
		t.Fatal("ordinary renewal changed higher tier")
	}
	u, err = a.store().UpdateUser(u.UID, func(v *store.User) error { v.WhitelistUntil = now - 1; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if store.FullMediaAccess(u, now) || a.memberExpiry(u) != u.ExpiredAt {
		t.Fatal("expired white retained higher access")
	}
	identities := a.memberIdentities(u)
	if len(identities) != 3 {
		t.Fatal("peers missing after downgrade", identities)
	}
	for _, item := range items[:2] {
		if a.store().ServiceGrants(u.UID)[item.ID] != grants[item.ID] {
			t.Fatal("white modified peer clock")
		}
	}
	if err = a.store().UpsertRegCode(store.RegCode{Code: "tier-white-renew", Type: 3, Days: 30, WhitelistAction: "renew", Active: true, UseCountLimit: 1, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if w := redeemWhiteFixture(t, a, u, "tier-white-renew"); w.Code != 200 {
		t.Fatal("expired white could not renew", w.Code, w.Body)
	}
	u, _ = a.store().User(u.UID)
	if u.Role != store.RoleWhitelist || u.ExpiredAt != mainEnd+30*86400 || u.WhitelistUntil < now+30*86400 {
		t.Fatal("renewal clocks wrong")
	}
}

func TestJianweiWhitelistRedeemDeepLinkUpgradesRegisteredUser(t *testing.T) {
	a := newTestApp(t)
	a.cfg().TelegramMode = true
	a.cfg().TelegramBotToken = "fixture"
	a.cfg().RateLimitEnabled = false
	var messages []string
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Text string `json:"text"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		messages = append(messages, body.Text)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":18}}`)
	}))
	defer remote.Close()
	a.cfg().TelegramAPIURL = remote.URL
	now := time.Now().Unix()
	u, err := a.store().CreateUser(store.User{Username: "white-link-user", Role: store.RoleNormal, Active: true, TelegramID: 490012, EmbyID: "existing-native", ExpiredAt: now + 86400})
	if err != nil {
		t.Fatal(err)
	}
	code := "JW-W-REG-ABCDEF1234567890ABC0"
	if err = a.store().UpsertRegCode(store.RegCode{Code: code, Type: 3, WhitelistAction: "register", Days: 30, UseCountLimit: 1, Active: true, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	a.telegramRedeemLink(context.Background(), telegramCommandCtx{FromID: u.TelegramID, ChatID: u.TelegramID}, code)
	a.memberWork.mu.Lock()
	pending := a.memberWork.active[u.UID]
	a.memberWork.mu.Unlock()
	if pending != nil {
		select {
		case <-pending.done:
		case <-time.After(5 * time.Second):
			t.Fatal("queued bot redemption did not finish")
		}
	}
	after, _ := a.store().User(u.UID)
	if after.Role != store.RoleWhitelist || after.EmbyID != u.EmbyID || after.ExpiredAt != u.ExpiredAt {
		t.Fatal("registered deep link did not grant white", messages)
	}
}

func TestJianweiWhitelistExpiredLegacyHistoryStillRenews(t *testing.T) {
	a := newTestApp(t)
	a.cfg().RateLimitEnabled = false
	now := time.Now().Unix()
	u, err := a.store().CreateUser(store.User{Username: "legacy-white-history", Role: store.RoleNormal, Active: true, EmbyID: "legacy-native", ExpiredAt: now + 86400})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.store().UpsertRegCode(store.RegCode{Code: "legacy-white-history-code", Type: 3, WhitelistAction: "register", Days: 1, Active: true, UseCountLimit: 1, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if w := redeemWhiteFixture(t, a, u, "legacy-white-history-code"); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	u, err = a.store().UpdateUser(u.UID, func(v *store.User) error { v.Role = store.RoleNormal; v.WhitelistUntil = 0; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if !a.store().HasWhitelistHistory(u.UID) {
		t.Fatal("verified legacy lineage lost")
	}
	if err = a.store().UpsertRegCode(store.RegCode{Code: "legacy-white-renewal-code", Type: 3, WhitelistAction: "renew", Days: 30, Active: true, UseCountLimit: 1, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if w := redeemWhiteFixture(t, a, u, "legacy-white-renewal-code"); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
}

func TestJianweiWhitelistPrimaryExpiryOverridesExpiredOrdinaryForEligibility(t *testing.T) {
	now := time.Now().Unix()
	u := store.User{Role: store.RoleWhitelist, Active: true, EmbyID: "native", ExpiredAt: now - 86400, WhitelistUntil: now + 86400}
	if !userEntitlementOK(u) || userExpiredOnly(u) || store.MembershipExpiry(u, now) != u.WhitelistUntil {
		t.Fatal("expired lower tier hid active white")
	}
	u.WhitelistUntil = now - 1
	if userEntitlementOK(u) || !userExpiredOnly(u) {
		t.Fatal("fully expired white retained entitlement")
	}
}
