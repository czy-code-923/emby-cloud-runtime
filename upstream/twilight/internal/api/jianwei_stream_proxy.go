package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"
)

// This is called only after the same identity/library/device checks as 302.
// The client never receives a private gateway URL or upstream credentials.
func (a *App) serveManagedStreamProxy(w http.ResponseWriter, r *http.Request, resolver string, ticket string, uid string, uri *url.URL) {
	target, e := url.Parse(resolver)
	if e != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") || target.User != nil {
		fail(w, 503, "流式代理未配置")
		return
	}
	target.Path = "/internal/proxy"
	target.RawQuery = ""
	target.Fragment = ""
	raw, _ := json.Marshal(map[string]string{"ticket": ticket, "method": r.Method, "range": r.Header.Get("Range"), "if_range": r.Header.Get("If-Range"), "viewer": a.companionViewer(r, uri, uid), "ua": r.UserAgent(), "ip": r.Header.Get("X-JW-Client-IP")})
	req, e := http.NewRequestWithContext(r.Context(), http.MethodPost, target.String(), bytes.NewReader(raw))
	if e != nil {
		fail(w, 503, "流式代理暂不可用")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-JW-Resolver", os.Getenv("JW_MEDIA_RESOLVER_SECRET"))
	transport := sharedHTTPTransport.Clone()
	transport.ResponseHeaderTimeout = 25 * time.Second
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		fail(w, 503, "流式代理连接失败")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 206 && resp.StatusCode != 416 {
		status := 503
		if resp.StatusCode == 429 {
			status = 429
			w.Header().Set("Retry-After", "10")
		}
		fail(w, status, "网盘流式代理暂不可用，请稍后重试")
		return
	}
	for _, k := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	if r.Method == http.MethodHead && resp.Header.Get("X-JW-Source-Length") != "" {
		w.Header().Set("Content-Length", resp.Header.Get("X-JW-Source-Length"))
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-JW-Delivery", "cloud-proxy")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(resp.StatusCode)
	if r.Method != "HEAD" && resp.StatusCode != 416 {
		_, _ = io.CopyBuffer(w, resp.Body, make([]byte, 64*1024))
	}
}
