package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const mediaManagerPrivatePrefix = "/api/v2/admin/media-manager"
const mediaManagerMiniPrefix = "/api/v2/miniapp/admin/media-manager"

func (a *App) registerMediaManagerRoutes() {
	for _, mini := range []bool{false, true} {
		prefix := mediaManagerPrivatePrefix
		if mini {
			prefix = mediaManagerMiniPrefix
		}
		handler := a.handlePrivateMediaManager
		auth := AuthAdmin
		if mini {
			handler = a.miniMember(a.handleMiniMediaManager)
			auth = AuthMiniAdmin
		}
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			a.add(method, prefix, auth, handler)
			a.add(method, prefix+"/static/:filename", auth, handler)
		}
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete} {
			path := prefix + "/api"
			for depth := 0; depth < 4; depth++ {
				path += "/:part" + strconv.Itoa(depth)
				a.add(method, path, auth, handler)
			}
		}
	}
}

func (a *App) handlePrivateMediaManager(w http.ResponseWriter, r *http.Request, _ Params) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !requireWebUIIntent(w, r, "media-manager-action") {
		return
	}
	a.serveMediaManager(w, r, false)
}

func (a *App) handleMiniMediaManager(w http.ResponseWriter, r *http.Request, _ Params) {
	if current(r).User.Role != store.RoleAdmin {
		fail(w, http.StatusForbidden, "仅管理员可管理媒体工作流")
		return
	}
	a.serveMediaManager(w, r, true)
}

func miniMediaOperationAllowed(method, path string) bool {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 2 || parts[0] != "api" {
		return false
	}
	section := parts[1]
	if method == http.MethodGet {
		if section == "metadata" {
			return len(parts) == 3 && parts[2] == "policy"
		}
		switch section {
		case "overview", "jobs", "requests", "resources", "subscriptions", "feeds", "operations", "connectors", "search", "libraries", "sources", "automation":
			return true
		case "sync":
			return len(parts) == 3 && parts[2] == "status"
		case "cloud":
			return len(parts) == 3 && parts[2] == "browse"
		case "shares":
			return len(parts) == 3 && parts[2] == "accounts"
		}
		return false
	}
	if method == http.MethodPut {
		if section == "metadata" {
			return len(parts) == 3 && parts[2] == "policy"
		}
		if section == "automation" && len(parts) == 2 {
			return true
		}
		return (section == "subscriptions" || section == "feeds") && len(parts) == 3
	}
	if method != http.MethodPost {
		return false
	}
	switch section {
	case "shares":
		return len(parts) == 2 || len(parts) == 4 && parts[3] == "resolve"
	case "batch":
		return len(parts) == 3 && (parts[2] == "jobs" || parts[2] == "subscriptions" || parts[2] == "operations")
	case "search":
		return len(parts) == 3 && (parts[2] == "resources" || parts[2] == "execute" || parts[2] == "resolve")
	case "jobs":
		return len(parts) == 2 || len(parts) == 4 && (parts[3] == "attention" || parts[3] == "resolve" || parts[3] == "execute" || parts[3] == "attach" || parts[3] == "cancel" || parts[3] == "retry" || parts[3] == "archive" || parts[3] == "restore")
	case "requests":
		return len(parts) == 4 && (parts[3] == "execute" || parts[3] == "archive" || parts[3] == "restore")
	case "resources":
		if len(parts) == 3 && (parts[2] == "bulk-organize" || parts[2] == "auto-organize" || parts[2] == "scan") {
			return true
		}
		return len(parts) == 4 && (parts[3] == "organize" || parts[3] == "match")
	case "metadata":
		return len(parts) == 3 && parts[2] == "rescrape"
	case "subscriptions":
		return len(parts) == 4 && (parts[3] == "check" || parts[3] == "pause" || parts[3] == "resume" || parts[3] == "archive" || parts[3] == "restore")
	case "sync":
		return len(parts) == 3 && parts[2] == "pull"
	case "feeds":
		return len(parts) == 5 && parts[2] == "entries" && parts[4] == "execute" || len(parts) == 3 && parts[2] == "identify" || len(parts) == 4 && parts[3] == "check"
	case "operations":
		return len(parts) == 4 && (parts[3] == "archive" || parts[3] == "restore")
	}
	return false
}

func (a *App) serveMediaManager(w http.ResponseWriter, r *http.Request, mini bool) {
	base := os.Getenv("JW_MEDIA_ADMIN_URL")
	endpoint, err := url.Parse(base)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.User != nil {
		fail(w, 503, "媒体管家尚未连接")
		return
	}
	prefix := mediaManagerPrivatePrefix
	if mini {
		prefix = mediaManagerMiniPrefix
	}
	tail := strings.TrimPrefix(r.URL.Path, prefix)
	if tail == "" {
		tail = "/"
	}
	if strings.ContainsAny(tail, "\\%") || len(tail) > 2048 {
		fail(w, 400, "无效媒体管家路径")
		return
	}
	for _, part := range strings.Split(tail, "/") {
		if part == "." || part == ".." {
			fail(w, 400, "无效媒体管家路径")
			return
		}
	}
	static := strings.HasPrefix(tail, "/static/")
	if static && (r.Method != http.MethodGet && r.Method != http.MethodHead || strings.Count(tail, "/") != 2) {
		fail(w, 400, "无效静态资源")
		return
	}
	if tail != "/" && !static && (!strings.HasPrefix(tail, "/api/") || mini && !miniMediaOperationAllowed(r.Method, tail)) {
		fail(w, 403, "该操作仅开放于内网网页总控")
		return
	}
	raw := []byte{}
	if r.Body != nil {
		raw, err = io.ReadAll(io.LimitReader(r.Body, 131073))
	}
	if err != nil || len(raw) > 131072 {
		fail(w, 413, "请求过大")
		return
	}
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + tail
	endpoint.RawQuery = r.URL.RawQuery
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, r.Method, endpoint.String(), bytes.NewReader(raw))
	if err != nil {
		fail(w, 503, "媒体管家连接失败")
		return
	}
	req.Header.Set("Content-Type", r.Header.Get("Content-Type"))
	req.Header.Set("X-JW-Intent", "admin")
	if mini && strings.HasPrefix(tail, "/api/") {
		secret := os.Getenv("JW_MEDIA_ADMIN_SECRET")
		if len(secret) < 32 {
			fail(w, 503, "媒体管家管理桥尚未配置")
			return
		}
		nonce := make([]byte, 16)
		if _, err = rand.Read(nonce); err != nil {
			fail(w, 503, "暂时无法签发管理操作")
			return
		}
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		nonceText := hex.EncodeToString(nonce)
		uid := strconv.FormatInt(current(r).User.UID, 10)
		bodyHash := sha256.Sum256(raw)
		signed := strings.Join([]string{stamp, nonceText, uid, r.Method, endpoint.RequestURI(), hex.EncodeToString(bodyHash[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(signed))
		req.Header.Set("X-JW-Admin-Id", uid)
		req.Header.Set("X-JW-Admin-Time", stamp)
		req.Header.Set("X-JW-Admin-Nonce", nonceText)
		req.Header.Set("X-JW-Admin-Signature", hex.EncodeToString(mac.Sum(nil)))
	} else if cookie, err := r.Cookie("jw_admin"); err == nil {
		req.AddCookie(cookie)
	}
	client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		fail(w, 503, "媒体管家暂不可用")
		return
	}
	defer resp.Body.Close()
	content, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20+1))
	if err != nil || len(content) > 4<<20 {
		fail(w, 502, "媒体管家响应超出限制")
		return
	}
	if tail == "/" && resp.StatusCode == 200 {
		content = bytes.Replace(content, []byte("<head>"), []byte("<head><base href=\""+prefix+"/\">"), 1)
		if mini {
			content = bytes.Replace(content, []byte("<body>"), []byte("<body data-mini=\"true\">"), 1)
		}
	}
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	ancestor := "'none'"
	if mini {
		w.Header().Del("X-Frame-Options")
		ancestor = "'self' https://web.telegram.org https://*.telegram.org https://t.me https://webogram.org"
	} else {
		w.Header().Set("X-Frame-Options", "DENY")
	}
	w.Header().Set("Content-Security-Policy", fmt.Sprintf("default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'self'; frame-ancestors %s; form-action 'self'", ancestor))
	if !mini {
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "jw_admin" {
				http.SetCookie(w, cookie)
			}
		}
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		a.audit(r, "media_manager_operation", "admin", current(r).User.UID, map[string]any{"path": tail, "miniapp": mini})
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = w.Write(content)
	}
}
