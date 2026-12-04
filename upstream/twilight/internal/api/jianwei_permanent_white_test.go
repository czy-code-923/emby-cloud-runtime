package api

import (
	"context"
	"encoding/base64"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestJianweiPermanentWhitelistOrderRedeemRefund(t *testing.T) {
	t.Setenv("TWILIGHT_TWO_FACTOR_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	for _, bound := range []bool{false, true} {
		t.Run(fmt.Sprint(bound), func(t *testing.T) {
			a := newTestApp(t)
			buyer, _, e := a.store().EnsureTelegramProfile(99901234, "permanent-buyer", "fixture", -1)
			if e != nil {
				t.Fatal(e)
			}
			if bound {
				buyer, e = a.store().UpdateUser(buyer.UID, func(u *store.User) error {
					u.EmbyID = "prior-member"
					u.Role = store.RoleWhitelist
					u.WhitelistUntil = time.Now().Unix() + 10*86400
					u.ExpiredAt = time.Now().Unix() + 40*86400
					return nil
				})
				if e != nil {
					t.Fatal(e)
				}
			}
			before := buyer
			settings := store.ShopSettings{Enabled: true, Instructions: "isolated test only", ReceivingAccount: "fixture", Channel: "fixture", Products: []store.ShopProduct{{ID: "permanent", Name: "永久白名单", Kind: 3, Days: -1, PriceCents: 1999, Stock: -1, Enabled: true}}}
			if e = a.store().SaveShopConfiguration(settings, 0); e != nil {
				t.Fatal("permanent product save", e)
			}
			order, e := a.store().CreateShopOrder(buyer.UID, "permanent-order-fixture", "permanent", "permanent-request-fixture", 1, 0, false)
			if e != nil {
				t.Fatal(e)
			}
			order, e = a.store().SubmitShopPayment(buyer.UID, order.ID, "isolated simulated receipt", false)
			if e != nil {
				t.Fatal(e)
			}
			code := "JW-P-" + strings.Repeat("F", 32)
			key, e := a.shopDigest("code", code)
			if e != nil {
				t.Fatal(e)
			}
			sealed, e := a.shopCipher(order.ID, code, false)
			if e != nil {
				t.Fatal(e)
			}
			order, e = a.store().ConfirmShopPayment(order.ID, order.Revision, 1, 1999, time.Now().Unix(), strings.Repeat("a", 64), key, sealed, "", 0, false)
			if e != nil {
				t.Fatal("review", e)
			}
			rc, ok := a.store().RegCode(key)
			if !ok || rc.Days != -1 || rc.Type != 3 || rc.TargetUID != buyer.UID {
				t.Fatal("permanent card delivery lost scope", rc)
			}
			req := httptest.NewRequest("POST", "/redeem", strings.NewReader(fmt.Sprintf(`{"code":%q}`, code)))
			req = req.WithContext(context.WithValue(req.Context(), principalKey, principal{User: buyer}))
			w := httptest.NewRecorder()
			a.handleUseCode(w, req, nil)
			if w.Code != 200 {
				t.Fatal("redeem", w.Code, w.Body)
			}
			after, _ := a.store().User(buyer.UID)
			if after.Role != store.RoleWhitelist || after.WhitelistUntil != 0 || after.ExpiredAt != before.ExpiredAt || a.memberExpiry(after) != -1 {
				t.Fatal("permanence not applied", after.Role, after.ExpiredAt, after.WhitelistUntil)
			}
			if !bound && (!after.PendingEmby || after.PendingEmbyDays == nil || *after.PendingEmbyDays != -1) {
				t.Fatal("new account lost permanent registration")
			}
			if _, e = a.store().CreateShopOrder(buyer.UID, "duplicate-permanent-order", "permanent", "duplicate-permanent-request", 1, 0, false); e == nil {
				t.Fatal("already permanent user allowed duplicate purchase")
			}
			if view := a.store().ShopRefundPreview(order.ID); view["proven"] != true {
				t.Fatal("refund cannot prove permanent source", view)
			}
			order, _ = a.store().ShopOrder(order.ID)
			order, e = a.store().ReviewShopOrder(order.ID, "refund_pending", "fixture refund", "", order.Revision, 1)
			if e != nil {
				t.Fatal(e)
			}
			_, e = a.store().ReviewShopOrder(order.ID, "refund_complete", "fixture completed refund", "fixture-transfer", order.Revision, 1)
			if e != nil {
				t.Fatal("permanent refund", e)
			}
			restored, _ := a.store().User(buyer.UID)
			if restored.Role != before.Role || restored.ExpiredAt != before.ExpiredAt || restored.WhitelistUntil != before.WhitelistUntil || restored.PendingEmby {
				t.Fatal("refund damaged prior rights", restored.Role, restored.ExpiredAt, restored.WhitelistUntil)
			}
		})
	}
}
