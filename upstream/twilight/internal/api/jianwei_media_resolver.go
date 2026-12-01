package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Called only after the original gateway permit and route/library scope have
// passed. A 302 must not create viewing events or bypass native item policy.
func (a *App) tryMediaResolver(w http.ResponseWriter, r *http.Request, uri *url.URL, uid string) bool {
	endpoint := os.Getenv("JW_MEDIA_RESOLVER_URL")
	secret := os.Getenv("JW_MEDIA_RESOLVER_SECRET")
	if endpoint == "" || len(secret) < 32 || uid == "" || (r.Method != "GET" && r.Method != "HEAD") {
		return false
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(uri.Path, "/emby"), "/"), "/")
	if len(parts) != 3 || !strings.EqualFold(parts[0], "Videos") || !mediaID(parts[1]) || (!strings.EqualFold(parts[2], "stream") && !strings.EqualFold(parts[2], "stream.mkv") && !strings.EqualFold(parts[2], "stream.mp4")) {
		return false
	}
	token, _, _ := mediaAuthFields(r, uri)
	native, e := a.validatedEmbyEndpoint("/Users/" + url.PathEscape(uid) + "/Items/" + url.PathEscape(parts[1]))
	if e != nil {
		return false
	}
	var item map[string]any
	if getJSON(r.Context(), native, map[string]string{"X-Emby-Token": token}, &item) != nil || asString(item["Id"]) != parts[1] {
		return false
	}
	raw, _ := json.Marshal(map[string]string{"emby_item_id": parts[1], "ua": r.UserAgent(), "ip": r.Header.Get("X-JW-Client-IP"), "method": r.Method, "viewer": a.companionViewer(r, uri, uid), "media_source_id": mediaQuery(uri.Query(), "MediaSourceId")})
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(raw))
	if e != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-JW-Resolver", secret)
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", "10")
		fail(w, http.StatusTooManyRequests, "健康网盘的播放槽位已满，请稍后重试")
		return true
	}
	if resp.StatusCode != 200 {
		return false
	}
	var answer struct {
		URL string `json:"url"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&answer) != nil {
		return false
	}
	target, e := url.Parse(answer.URL)
	if e != nil || (target.Scheme != "https" && target.Scheme != "http") || target.Hostname() == "" || target.User != nil {
		return false
	}
	w.Header().Set("Cache-Control", "private, no-store")
	http.Redirect(w, r, answer.URL, http.StatusFound)
	return true
}
