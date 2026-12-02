package api

import (
	"context"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJianweiPromotionStaleProcessCannotOverwriteNewStartupReceipt(t *testing.T) {
	a := newTestApp(t)
	a.cfg().TelegramMode = true
	a.cfg().TelegramBotToken = "fixture"
	a.cfg().TelegramBannerEnabled = true
	a.cfg().TelegramBannerText = "receipt fixture"
	u, err := a.store().CreateUser(store.User{Username: "receipt-race", Active: true, TelegramID: 90024, TelegramPromotionChat: 90024, TelegramPromotionID: 11, TelegramPromotionHash: "before"})
	if err != nil {
		t.Fatal(err)
	}
	var removed int
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "sendMessage") {
			// Another worker completes /start while this worker's send is in flight.
			if _, e := a.store().UpdateUser(u.UID, func(v *store.User) error {
				v.TelegramPromotionID = 99
				v.TelegramPromotionHash = "newer-startup"
				return nil
			}); e != nil {
				t.Error(e)
			}
			w.Write([]byte(`{"ok":true,"result":{"message_id":12}}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "deleteMessage") {
			removed++
		}
		w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer remote.Close()
	a.cfg().TelegramAPIURL = remote.URL
	if err = a.syncMemberPromotionAt(context.Background(), u, false, -1, true); err != store.ErrConflict {
		t.Fatal("stale receipt accepted", err)
	}
	current, _ := a.store().User(u.UID)
	if current.TelegramPromotionID != 99 || current.TelegramPromotionHash != "newer-startup" || removed != 1 {
		t.Fatal("new startup receipt lost or stale message left behind", current.TelegramPromotionID, removed)
	}
}
