package api

import (
	"context"
	"net/http"
	"time"
)

func (a *App) playbackPolicyInfo(ctx context.Context) (map[string]any, error) {
	snapshot, e := a.configEditSnapshot()
	if e != nil {
		return nil, e
	}
	var encoding map[string]any
	if e = a.embyGet(ctx, "/System/Configuration/encoding", &encoding); e != nil {
		return nil, e
	}
	var codecs []map[string]any
	_ = a.embyGet(ctx, "/Encoding/CodecInformation/Video", &codecs)
	hardware := false
	for _, codec := range codecs {
		if boolish(codec["IsHardwareCodec"]) {
			hardware = true
		}
	}
	cfg := a.cfg()
	return map[string]any{"video": cfg.MediaVideoTranscoding, "audio": cfg.MediaAudioTranscoding, "remux": cfg.MediaPlaybackRemux, "hardware": cfg.MediaHardwareEncoding, "native_hardware_enabled": boolish(encoding["EnableHardwareEncoding"]), "hardware_available": hardware, "revision": snapshot.revision, "note": "默认全部关闭。流式代理只转发字节，转码/remux由Emby按客户端能力决定；硬件编码需要Emby识别到可用硬件和所需授权。"}, nil
}

func (a *App) handleMediaPlaybackPolicy(w http.ResponseWriter, r *http.Request, _ Params) {
	if !a.mediaWorkerAuthorized(w, r) {
		return
	}
	if r.Method == http.MethodGet {
		data, e := a.playbackPolicyInfo(r.Context())
		if e != nil {
			fail(w, 503, "无法读取服务器播放配置")
			return
		}
		ok(w, "OK", data)
		return
	}
	body := decodeMap(r)
	if !a.twoFactorPassword(w, r, body) {
		return
	}
	for _, key := range []string{"video", "audio", "remux", "hardware"} {
		if _, ok := body[key].(bool); !ok {
			fail(w, 400, "播放开关必须为明确布尔值")
			return
		}
	}
	info, e := a.playbackPolicyInfo(r.Context())
	if e != nil {
		fail(w, 503, "无法核验当前服务器状态")
		return
	}
	if stringValue(body, "revision") == "" || stringValue(body, "revision") != asString(info["revision"]) {
		fail(w, 409, "配置已更新，请重新打开设置")
		return
	}
	if boolish(body["hardware"]) && (!boolish(body["video"]) || !boolish(info["hardware_available"])) {
		fail(w, 409, "硬件编码需要先启用视频转码，且Emby识别到可用硬件")
		return
	}
	var encoding map[string]any
	var users []map[string]any
	if a.embyGet(r.Context(), "/System/Configuration/encoding", &encoding) != nil || a.embyGet(r.Context(), "/Users", &users) != nil {
		fail(w, 503, "无法读取Emby策略，未修改配置")
		return
	}
	previousEncoding := map[string]any{}
	for k, v := range encoding {
		previousEncoding[k] = v
	}
	previous := map[string]map[string]any{}
	rollback := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = a.embyPost(ctx, "/System/Configuration/encoding", previousEncoding, nil)
		for id, p := range previous {
			_ = a.embyPost(ctx, "/Users/"+urlPathEscape(id)+"/Policy", p, nil)
		}
	}
	encoding["EnableHardwareEncoding"] = body["hardware"]
	if e = a.embyPost(r.Context(), "/System/Configuration/encoding", encoding, nil); e != nil {
		rollback()
		fail(w, 503, "Emby编码设置未完成，已尝试恢复")
		return
	}
	for _, user := range users {
		id := asString(user["Id"])
		policy, valid := user["Policy"].(map[string]any)
		if id == "" || !valid {
			continue
		}
		old := map[string]any{}
		for k, v := range policy {
			old[k] = v
		}
		previous[id] = old
		policy["EnableVideoPlaybackTranscoding"] = body["video"]
		policy["EnableAudioPlaybackTranscoding"] = body["audio"]
		policy["EnablePlaybackRemuxing"] = body["remux"]
		if a.embyPost(r.Context(), "/Users/"+urlPathEscape(id)+"/Policy", policy, nil) != nil {
			rollback()
			fail(w, 503, "部分用户策略未完成，已尝试恢复")
			return
		}
	}
	_, status, message := a.patchConfigSections(asString(info["revision"]), map[string]any{"Playback": map[string]any{"video_transcoding": body["video"], "audio_transcoding": body["audio"], "remux": body["remux"], "hardware_encoding": body["hardware"]}})
	if status != 200 {
		rollback()
		fail(w, status, message)
		return
	}
	a.audit(r, "server_playback_policy", "security", current(r).User.UID, map[string]any{"video": body["video"], "audio": body["audio"], "remux": body["remux"], "hardware": body["hardware"]})
	data, e := a.playbackPolicyInfo(r.Context())
	if e != nil {
		ok(w, "配置已保存，请重新读取状态", map[string]any{"saved": true})
		return
	}
	ok(w, "服务器播放策略已同步", data)
}
