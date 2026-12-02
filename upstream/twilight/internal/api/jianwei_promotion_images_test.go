package api

import (
	"bytes"
	"github.com/prejudice-studio/twilight/internal/store"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestJianweiPromotionImagesUseLocalAssetsUnderExistingCSP(t *testing.T) {
	a := newTestApp(t)
	a.cfg().UploadDir = t.TempDir()
	a.cfg().CommerceStoreURL = "https://shop.example.test/shop"
	source := image.NewRGBA(image.Rect(0, 0, 120, 40))
	source.Set(1, 1, color.RGBA{10, 90, 200, 255})
	var data bytes.Buffer
	if err := png.Encode(&data, source); err != nil {
		t.Fatal(err)
	}
	published, err := a.savePromotionImage(data.Bytes(), "https://shop.example.test")
	if err != nil {
		t.Fatal(err)
	}
	again, err := a.importPromotionImage(t.Context(), published)
	if err != nil || again != published {
		t.Fatal("local image was unnecessarily fetched", err)
	}
	settings := store.PromotionSettings{Enabled: true, ShowLink: true, Interval: 8, BotInterval: 60, Items: []store.Promotion{{ID: "local", Image: published, URL: "https://example.test/offer", Text: "fixture", Enabled: true, ShowLink: true}}}
	if err = a.store().SavePromotions(settings); err != nil {
		t.Fatal(err)
	}
	u, err := a.store().CreateUser(store.User{Username: "local-promotion-viewer", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	cards := a.memberAccount(u)["promotions"].([]store.Promotion)
	if len(cards) != 1 || !strings.HasPrefix(cards[0].Image, "/api/v2/miniapp/promotion-assets/") {
		t.Fatal("Mini App exposes external image blocked by CSP", cards)
	}
	req := httptest.NewRequest("GET", cards[0].Image, nil)
	w := httptest.NewRecorder()
	a.handleCommerceImage(w, req, Params{"filename": filepath.Base(cards[0].Image)})
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), data.Bytes()) {
		t.Fatal("same-origin promotion image did not return uploaded content", w.Code)
	}
	if _, err = a.savePromotionImage([]byte(`<html>image hosting page</html>`), "https://shop.example.test"); err == nil {
		t.Fatal("HTML hosting page accepted as image")
	}
	for _, raw := range []string{"https://127.0.0.1/private.png", "https://169.254.169.254/latest/meta-data", "http://example.test/image.png"} {
		if _, err = a.importPromotionImage(t.Context(), raw); err == nil {
			t.Fatal("unsafe import allowed", raw)
		}
	}
	parsed, _ := url.Parse(published)
	if !strings.HasPrefix(parsed.Path, "/api/v2/commerce/assets/") {
		t.Fatal("Bot image lost public HTTPS asset URL")
	}
}
