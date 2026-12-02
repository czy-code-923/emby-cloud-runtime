package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"image"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Admin-configured images are imported once, never fetched through an arbitrary
// public proxy. Dial-time IP validation also prevents DNS rebinding and bypasses
// environment proxies. No caller cookies or service credentials are forwarded.
var promotionImageClient = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 3 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil || developerJSPrivateIP(net.ParseIP(host)) {
		return fmt.Errorf("image host unavailable")
	}
	return nil
}}).DialContext, TLSHandshakeTimeout: 3 * time.Second, MaxResponseHeaderBytes: 64 << 10, MaxIdleConns: 8, IdleConnTimeout: 30 * time.Second}}

func (a *App) promotionAssetName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme+"://"+u.Host != shopSiteOrigin(a.cfg().CommerceStoreURL) || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	const prefix = "/api/v2/commerce/assets/"
	if !strings.HasPrefix(u.Path, prefix) {
		return ""
	}
	name := strings.TrimPrefix(u.Path, prefix)
	if !uploadFilenamePattern.MatchString(name) {
		return ""
	}
	if _, err = ResolveLeafFile(filepath.Join(a.cfg().UploadDir, "commerce"), name, ""); err != nil {
		return ""
	}
	return name
}
func (a *App) importPromotionImage(ctx context.Context, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if name := a.promotionAssetName(raw); name != "" {
		return raw, nil
	}
	if publicHTTPSURL(raw) == "" {
		return "", fmt.Errorf("请选择HTTPS图片直链")
	}
	origin := shopSiteOrigin(a.cfg().CommerceStoreURL)
	if origin == "" {
		return "", fmt.Errorf("请先配置商店HTTPS入口以发布推广图片")
	}
	u, _ := url.Parse(raw)
	if err := developerJSValidateFetchHost(ctx, u.Hostname()); err != nil {
		return "", fmt.Errorf("推广图片必须位于可访问的公网HTTPS地址")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "", fmt.Errorf("图片地址无效")
	}
	req.Header.Set("Accept", "image/png,image/jpeg")
	req.Header.Set("User-Agent", "Jianwei-Promotion-Image/1")
	resp, err := promotionImageClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("无法获取推广图片，请直接上传PNG或JPEG")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("推广图片不是可直接读取的图片，请改用上传")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if err != nil || len(data) > 2<<20 {
		return "", fmt.Errorf("推广图片不能超过2MB")
	}
	return a.savePromotionImage(data, origin)
}
func (a *App) savePromotionImage(data []byte, origin string) (string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 32 || cfg.Height < 32 || cfg.Width > 4096 || cfg.Height > 4096 || (format != "png" && format != "jpeg") {
		return "", fmt.Errorf("请使用32–4096像素的PNG或JPEG图片，图床网页不能作为图片")
	}
	if len(data) > 2<<20 {
		return "", fmt.Errorf("推广图片不能超过2MB")
	}
	ext := "png"
	if format == "jpeg" {
		ext = "jpg"
	}
	digest := sha256.Sum256(data)
	name := fmt.Sprintf("%x.%s", digest[:8], ext)
	dir := filepath.Join(a.cfg().UploadDir, "commerce")
	if os.MkdirAll(dir, 0700) != nil || store.WriteFileAtomicSync(filepath.Join(dir, name), data, 0600) != nil {
		return "", fmt.Errorf("推广图片保存失败")
	}
	return origin + "/api/v2/commerce/assets/" + name, nil
}
