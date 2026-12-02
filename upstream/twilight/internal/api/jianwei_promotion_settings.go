package api

import (
	"context"
	"encoding/json"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"strings"
	"time"
)

func promotionURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "https:") && !strings.HasPrefix(raw, "https://") {
		raw = "https://" + strings.TrimLeft(strings.TrimPrefix(raw, "https:"), "/")
	}
	return publicHTTPSURL(raw)
}
func (a *App) promotionSettings() store.PromotionSettings {
	v := a.store().Promotions()
	if v.Revision > 0 {
		return v
	}
	c := a.cfg()
	v.Enabled = c.TelegramBannerEnabled
	v.ShowLink = true
	v.Interval = 8
	v.BotInterval = 60
	if strings.TrimSpace(c.TelegramBannerText) != "" || c.TelegramBannerImageURL != "" {
		v.Items = []store.Promotion{{ID: "legacy", Text: c.TelegramBannerText, Image: promotionURL(c.TelegramBannerImageURL), URL: promotionURL(c.TelegramBannerURL), Enabled: true, ShowLink: true}}
	}
	return v
}
func activePromotions(v store.PromotionSettings) []store.Promotion {
	out := []store.Promotion{}
	if !v.Enabled {
		return out
	}
	for _, item := range v.Items {
		if item.Enabled && (item.Text != "" || item.Image != "") {
			if !v.ShowLink || !item.ShowLink {
				item.URL = ""
			}
			out = append(out, item)
		}
	}
	return out
}
func (a *App) handlePromotions(w http.ResponseWriter, r *http.Request, _ Params) {
	if requireAdmin(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		ok(w, "OK", a.promotionSettings())
		return
	}
	if !requireWebUIIntent(w, r, "promotion-admin") {
		return
	}
	var v store.PromotionSettings
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&v) != nil || len(v.Items) > 8 {
		fail(w, 400, "最多配置8条推广，请检查内容")
		return
	}
	seen := map[string]bool{}
	for i := range v.Items {
		p := &v.Items[i]
		p.ID = strings.TrimSpace(p.ID)
		p.Text = strings.TrimSpace(p.Text)
		if len(p.ID) < 1 || len(p.ID) > 48 || seen[p.ID] || len([]rune(p.Text)) > 400 || (p.Text == "" && p.Image == "") {
			fail(w, 400, "推广标识不可重复，内容最长400字，图片与正文至少填写一项")
			return
		}
		seen[p.ID] = true
		for _, value := range []*string{&p.URL, &p.Image} {
			raw := strings.TrimSpace(*value)
			clean := promotionURL(raw)
			if raw != "" && clean == "" {
				fail(w, 400, "推广链接和图片必须为完整的HTTPS地址")
				return
			}
			*value = clean
		}
		if v.Enabled && p.Enabled && p.ShowLink && p.URL == "" {
			fail(w, 400, "开启跳转按钮前请填写该条推广的目标链接")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	for i := range v.Items {
		if !v.Enabled || !v.Items[i].Enabled {
			continue
		}
		image, err := a.importPromotionImage(ctx, v.Items[i].Image)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		v.Items[i].Image = image
	}
	if err := a.store().SavePromotions(v); err != nil {
		if err == store.ErrConflict {
			fail(w, 409, "推广配置已更新，请刷新后重试")
		} else {
			fail(w, 400, "请检查切换间隔：Mini App 5–60秒，Bot 30–3600秒")
		}
		return
	}
	a.audit(r, "promotions_updated", "telegram", 0, map[string]any{"count": len(v.Items), "enabled": v.Enabled, "show_link": v.ShowLink})
	go a.refreshExistingPromotions()
	ok(w, "推广已保存，现有推广卡会同步更新；新访客在打开机器人时显示", a.promotionSettings())
}
