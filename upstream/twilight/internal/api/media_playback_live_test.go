package api

import (
	"github.com/prejudice-studio/twilight/internal/store"
	"testing"
	"time"
)

func TestJianweiLiveDevicesMergeRealReportsAndNeverRedirectReservations(t *testing.T) {
	a := newTestApp(t)
	u, e := a.store().CreateUser(store.User{Username: "live-fixture", Active: true, EmbyID: "live-native", MediaDevices: []store.MediaDevice{{ID: "phone", Name: "Fixture Phone", Client: "CapyPlayer"}}, ExpiredAt: time.Now().Add(86400 * time.Second).Unix()})
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().Unix()
	if e = a.store().ClaimMediaPlayback(u.UID, "phone", "film", now, func(store.User) int { return 1 }); e != nil {
		t.Fatal(e)
	}
	if len(a.mergeReportedMediaSessions(nil)) != 0 {
		t.Fatal("pending redirect displayed as viewing")
	}
	if e = a.store().ObserveMediaPlayback(store.PlaybackReport{UID: u.UID, Device: "phone", Item: "film", Kind: "movie", Session: "session"}, now); e != nil {
		t.Fatal(e)
	}
	native := []map[string]any{{"DeviceId": "phone", "UserId": "live-native", "Client": "CapyPlayer"}}
	sessions := a.mergeReportedMediaSessions(native)
	if len(sessions) != 1 || asString(sessions[0]["DeviceName"]) != "Fixture Phone" {
		t.Fatal(sessions)
	}
	item, watching := embySessionNowPlaying(sessions[0])
	if !watching || asString(item["Id"]) != "film" || !memberSessionFresh(sessions[0], time.Now()) {
		t.Fatal(sessions)
	}
}
