package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"
)

// Called only after the original gateway permit and route/library scope have
// passed. A 302 must not create viewing events or bypass native item policy.
func (a *App) tryMediaResolver(w http.ResponseWriter, r *http.Request, uri *url.URL, uid string, scopes ...*mediaRouteScope) bool {
	endpoint := os.Getenv("JW_MEDIA_RESOLVER_URL")
	secret := os.Getenv("JW_MEDIA_RESOLVER_SECRET")
	if uid == "" || (r.Method != "GET" && r.Method != "HEAD") {
		return false
	}
	itemID := mediaDirectItem(uri)
	if itemID == "" {
		return false
	}
	token, _, _ := mediaAuthFields(r, uri)
	native, e := a.validatedEmbyEndpoint("/Users/" + url.PathEscape(uid) + "/Items/" + url.PathEscape(itemID))
	if e != nil {
		return false
	}
	var item map[string]any
	if getJSON(r.Context(), native, map[string]string{"X-Emby-Token": token}, &item) != nil || asString(item["Id"]) != itemID {
		return false
	}
	managed := companionSourcePath(asString(item["Path"]))
	if sources, ok := item["MediaSources"].([]any); ok {
		for _, entry := range sources {
			if source, ok := entry.(map[string]any); ok && companionSourcePath(asString(source["Path"])) {
				managed = true
			}
		}
	}
	// A managed cloud failure must not proxy bytes through Emby or bypass the
	// account pool via its private probe URL. Native local media keeps its path.
	unavailable := func() bool {
		if managed {
			fail(w, 503, "网盘调度暂不可用，请稍后重试")
			return true
		}
		return false
	}
	if endpoint == "" || len(secret) < 32 {
		return unavailable()
	}
	sourceID := mediaQuery(uri.Query(), "MediaSourceId")
	sourceItemID := ""
	if managed && sourceID != "" {
		var selected map[string]any
		if sources, ok := item["MediaSources"].([]any); ok {
			for _, entry := range sources {
				if source, ok := entry.(map[string]any); ok && asString(source["Id"]) == sourceID {
					selected = source
					break
				}
			}
		}
		if selected == nil {
			fail(w, http.StatusConflict, "所选版本已变化，请刷新影片资料并重新选择")
			return true
		}
		owner := asString(selected["ItemId"])
		if owner != "" && owner != itemID {
			if !mediaID(owner) || !companionSourcePath(asString(selected["Path"])) {
				return unavailable()
			}
			// ItemId is native Emby's declared owner, never parsed from a
			// client-supplied source ID. Recheck both user and route scope.
			target, err := a.validatedEmbyEndpoint("/Users/" + url.PathEscape(uid) + "/Items/" + url.PathEscape(owner))
			var owned map[string]any
			if err != nil || getJSON(r.Context(), target, map[string]string{"X-Emby-Token": token}, &owned) != nil || asString(owned["Id"]) != owner {
				fail(w, http.StatusForbidden, "此版本不可访问")
				return true
			}
			for _, scope := range scopes {
				if scope != nil && !scope.allowed(r.Context(), owner, asString(owned["ParentId"])) {
					fail(w, http.StatusForbidden, "此线路不可访问该版本")
					return true
				}
			}
			confirmed := false
			if sources, ok := owned["MediaSources"].([]any); ok {
				for _, entry := range sources {
					if source, ok := entry.(map[string]any); ok && asString(source["Id"]) == sourceID && asString(source["Path"]) == asString(selected["Path"]) {
						confirmed = true
						break
					}
				}
			}
			if !confirmed {
				fail(w, http.StatusConflict, "版本来源已变化，请刷新影片资料")
				return true
			}
			sourceItemID = owner
		}
	}
	// Keep the original item as the lease/event subject. Only the resource
	// lookup uses the separately verified alternate-version owner.
	raw, _ := json.Marshal(map[string]string{"emby_item_id": itemID, "source_item_id": sourceItemID, "ua": r.UserAgent(), "ip": r.Header.Get("X-JW-Client-IP"), "method": r.Method, "viewer": a.companionViewer(r, uri, uid), "media_source_id": sourceID})
	budget := 20 * time.Second
	if managed && r.Method == http.MethodGet {
		budget = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), budget)
	defer cancel()
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := requestMediaResolution(ctx, client, endpoint, secret, raw, managed && r.Method == http.MethodGet)
	if e != nil {
		return unavailable()
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", mediaResolverRetryAfter(resp.Header.Get("Retry-After")))
		fail(w, http.StatusTooManyRequests, "共享播放槽位繁忙，后台下载会按播放优先让出，请稍后重试")
		return true
	}
	if managed && (resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusGatewayTimeout) {
		w.Header().Set("Retry-After", mediaResolverRetryAfter(resp.Header.Get("Retry-After")))
		fail(w, http.StatusServiceUnavailable, "网盘直链签发暂慢，已停止本轮等待，请稍后重试或选择健康副本")
		return true
	}
	if managed && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusConflict) {
		fail(w, http.StatusConflict, "所选版本当前不可用，请刷新影片资料或在媒体管家重新定位；未使用VPS视频代理")
		return true
	}
	if managed && resp.StatusCode == http.StatusFailedDependency {
		fail(w, http.StatusFailedDependency, "网盘拒绝此资源的原文件直链权限，请检查会员、授权或可用副本；未使用VPS视频代理")
		return true
	}
	if resp.StatusCode != 200 {
		return unavailable()
	}
	var answer struct {
		URL         string `json:"url"`
		Mode        string `json:"mode"`
		Ticket      string `json:"ticket"`
		Size        int64  `json:"size"`
		ContentType string `json:"content_type"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&answer) != nil {
		return unavailable()
	}
	if answer.Mode == "metadata" {
		if r.Method != http.MethodHead || !managed || answer.Size <= 0 {
			return unavailable()
		}
		kind, _, err := mime.ParseMediaType(answer.ContentType)
		if err != nil {
			kind = "application/octet-stream"
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Content-Length", strconv.FormatInt(answer.Size, 10))
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-JW-Delivery", "cloud-head-metadata")
		w.WriteHeader(http.StatusOK)
		return true
	}
	if answer.Mode == "proxy" {
		if len(answer.Ticket) < 30 || len(answer.Ticket) > 12000 {
			return unavailable()
		}
		a.serveManagedStreamProxy(w, r, endpoint, answer.Ticket, uid, uri)
		return true
	}
	target, e := url.Parse(answer.URL)
	if e != nil || target.Scheme != "https" || target.Hostname() == "" || target.User != nil || companionSourcePath(answer.URL) {
		return unavailable()
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-JW-Delivery", "cloud-redirect")
	http.Redirect(w, r, answer.URL, http.StatusFound)
	return true
}

// A trusted, media-scoped pending-copy hint permits one retry with the same
// subject. Ordinary capacity, authorization and provider bans never retry.
func requestMediaResolution(ctx context.Context, client *http.Client, endpoint, secret string, raw []byte, allowRetry bool) (*http.Response, error) {
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-JW-Resolver", secret)
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		delay, parseErr := strconv.Atoi(resp.Header.Get("Retry-After"))
		if !allowRetry || attempt != 0 || resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("X-JW-Replica-Pending") != "1" || parseErr != nil || delay < 1 || delay > 2 {
			return resp, nil
		}
		_, _ = io.CopyN(io.Discard, resp.Body, 16384)
		resp.Body.Close()
		timer := time.NewTimer(time.Duration(delay) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return nil, context.DeadlineExceeded
}

func mediaResolverRetryAfter(raw string) string {
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds < 1 || seconds > 30 {
		return "10"
	}
	return strconv.Itoa(seconds)
}
