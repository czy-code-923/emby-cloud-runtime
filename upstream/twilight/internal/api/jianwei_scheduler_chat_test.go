package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prejudice-studio/twilight/internal/store"
)

func TestJianweiSchedulerThirtySecondCadenceDisabledAndInterruptedRetry(t *testing.T) {
	a := newTestApp(t)
	a.cfg().SchedulerEnabled = true
	a.cfg().SchedulerTickIntervalSeconds = 30
	now := time.Now()
	spec := map[string]any{"type": "interval", "seconds": 30}
	snap := store.SchedulerRunSnapshot{HasLatestAuto: true, LatestAuto: store.SchedulerRun{Status: "success", StartedAt: now.Add(-30 * time.Second).Unix()}}
	if !schedulerJobDueFromSnapshot(spec, now, snap) || schedulerNextRunAtFromSnapshot(spec, now, snap) > now.Unix() {
		t.Fatal("30 seconds silently raised to a minute")
	}
	if a.schedulerPollSeconds() != 10 {
		t.Fatal("polling cannot resolve a thirty-second sample")
	}
	if !schedulerTriggerDisabled(map[string]any{"type": "disabled"}) || schedulerNextRunAtFromSnapshot(map[string]any{"type": "disabled"}, now, snap) != 0 {
		t.Fatal("disabled task advertised an automatic run")
	}
	r := schedulerFinishedRun("fixture", "auto", "scheduler", now.Unix()+1, nil, nil, nil)
	if r.FinishedAt < r.StartedAt {
		t.Fatal("negative duration")
	}
	a.cfg().SchedulerRetryFailedAfterMinutes = 15
	due := time.Date(2026, 11, 29, 3, 0, 0, 0, time.UTC)
	daily := map[string]any{"type": "cron_daily", "hour": 3, "minute": 0}
	snap.LatestAuto = store.SchedulerRun{Status: "interrupted", Trigger: "scheduler", StartedAt: due.Unix(), FinishedAt: due.Add(time.Minute).Unix()}
	if !a.schedulerRetryDue("check_expired", daily, due.Add(time.Hour), snap) {
		t.Fatal("safe interrupted daily task was lost until tomorrow")
	}
	if a.schedulerRetryDue("expiry_reminders", daily, due.Add(time.Hour), snap) {
		t.Fatal("message-sending task may not auto replay")
	}
	if schedulerExecutionTimeout("retention_watch") >= 30*time.Second || schedulerExecutionTimeout("telegram_chat_health") > 2*time.Minute {
		t.Fatal("unbounded high-frequency execution")
	}
}

func TestJianweiTelegramRestrictedPresenceAndUnknownStatus(t *testing.T) {
	for _, raw := range []struct {
		body           string
		present, known bool
	}{
		{`{"status":"restricted","is_member":true}`, true, true}, {`{"status":"restricted","is_member":false}`, false, true}, {`{"status":"restricted"}`, false, false}, {`{"status":"unknown"}`, false, false}, {`{"status":"member"}`, true, true},
	} {
		var m telegramChatMember
		if e := json.Unmarshal([]byte(raw.body), &m); e != nil {
			t.Fatal(e)
		}
		p, k := telegramMemberPresence(m)
		if p != raw.present || k != raw.known {
			t.Fatal(raw.body, p, k)
		}
	}
}

func TestJianweiTelegramChannelEnforcementAndBotRightsAreFailClosed(t *testing.T) {
	for _, permission := range []bool{false, true} {
		t.Run(fmt.Sprint(permission), func(t *testing.T) {
			a := newTestApp(t)
			a.cfg().TelegramMode = true
			a.cfg().TelegramBotToken = "fixture-chat"
			a.cfg().TelegramRequireMembership = true
			a.cfg().TelegramForceBindChannel = true
			a.cfg().TelegramGroupIDs = []string{"-1001"}
			a.cfg().TelegramChannelIDs = []string{"-1002"}
			u, e := a.store().CreateUser(store.User{Username: "channel-user", Active: true, Role: store.RoleNormal, TelegramID: 444, EmbyID: "channel-viewer", ExpiredAt: time.Now().Add(time.Hour).Unix()})
			if e != nil {
				t.Fatal(e)
			}
			checked := map[string]bool{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/getMe") {
					w.Write([]byte(`{"ok":true,"result":{"id":999,"is_bot":true}}`))
					return
				}
				var b map[string]any
				_ = json.NewDecoder(r.Body).Decode(&b)
				chat := asString(b["chat_id"])
				if numeric(b["user_id"]) == 999 {
					status := "member"
					if permission {
						status = "administrator"
					}
					fmt.Fprintf(w, `{"ok":true,"result":{"status":%q,"user":{"id":999,"is_bot":true}}}`, status)
					return
				}
				checked[chat] = true
				status := "member"
				if chat == "-1002" {
					status = "left"
				}
				fmt.Fprintf(w, `{"ok":true,"result":{"status":%q,"user":{"id":444}}}`, status)
			}))
			defer server.Close()
			a.cfg().TelegramAPIURL = server.URL
			result, _, e := a.enforceTelegramMembershipWithOptions(context.Background(), telegramMembershipOptions{DryRun: true})
			current, _ := a.store().User(u.UID)
			if !current.Active {
				t.Fatal("read-only check changed user")
			}
			if !permission {
				if e == nil || len(checked) > 0 || result["aborted"] != true {
					t.Fatal("bad bot rights allowed user decisions", result)
				}
			} else {
				if e != nil || !checked["-1001"] || !checked["-1002"] || numeric(result["would_disable"]) != 1 {
					t.Fatal("channel subscription not enforced", result, e)
				}
			}
		})
	}
}

func TestJianweiTelegramChatHealthReadsTargetsWithoutSending(t *testing.T) {
	a := newTestApp(t)
	a.cfg().TelegramMode = true
	a.cfg().TelegramBotToken = "fixture-health"
	a.cfg().TelegramGroupIDs = []string{"-1001"}
	a.cfg().TelegramChannelIDs = []string{"-1002"}
	a.cfg().PlayRankPublishEnabled = true
	a.cfg().PlayRankPublishTarget = "-1002"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if method == "getMe" {
			w.Write([]byte(`{"ok":true,"result":{"id":999,"is_bot":true}}`))
			return
		}
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		switch method {
		case "getChat":
			kind := "supergroup"
			if asString(b["chat_id"]) == "-1002" || numeric(b["chat_id"]) == -1002 {
				kind = "channel"
			}
			fmt.Fprintf(w, `{"ok":true,"result":{"id":1,"type":%q,"title":"fixture"}}`, kind)
		case "getChatMember":
			w.Write([]byte(`{"ok":true,"result":{"status":"administrator","can_post_messages":true,"can_restrict_members":true,"user":{"id":999,"is_bot":true}}}`))
		default:
			t.Errorf("health task sent a mutation %s", method)
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	a.cfg().TelegramAPIURL = server.URL
	result, _, e := a.runTelegramChatHealth(context.Background())
	if e != nil || result["success"] != true || result["read_only"] != true || len(result["items"].([]telegramChatHealth)) != 2 {
		t.Fatal(result, e)
	}
}

func TestJianweiSchedulerExpiredIndependentIdentityKeepsRenewalAccount(t *testing.T) {
	a := newTestApp(t)
	u, e := a.store().CreateUser(store.User{Username: "expired-listener", Active: true, Role: store.RoleNormal, EmbyID: "expired-native", ExpiredAt: time.Now().Add(-time.Hour).Unix(), MainMembershipMissing: true})
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Write([]byte(`{"Id":"expired-native","Policy":{"IsAdministrator":false,"IsDisabled":false}}`))
		} else {
			w.WriteHeader(204)
		}
	}))
	defer server.Close()
	a.cfg().EmbyURL = server.URL
	a.cfg().EmbyToken = "fixture"
	r := httptest.NewRequest("POST", "/scheduler", nil)
	_, _, e = a.runSchedulerJob(r, "check_expired")
	if e != nil {
		t.Fatal(e)
	}
	u, _ = a.store().User(u.UID)
	if !u.Active || !u.MainMembershipMissing {
		t.Fatal("expired class destroyed the account needed for renewal")
	}
}

func TestJianweiSchedulerRemindersFollowEachIdentityAndWhitelist(t *testing.T) {
	a := newTestApp(t)
	now := time.Now().Unix()
	u, e := a.store().CreateUser(store.User{Username: "multi-reminder", Role: store.RoleNormal, Active: true, EmbyID: "multi", ExpiredAt: now + 60*86400})
	if e != nil {
		t.Fatal(e)
	}
	items := a.store().Services().Items
	items[0].Enabled, items[0].LibraryIDs, items[0].Lines = true, []string{"music"}, []string{"https://music.test"}
	if e = a.store().SaveServices(items, 0); e != nil {
		t.Fatal(e)
	}
	if e = a.store().SetServiceIdentity(u.UID, 1, "music", 2, 0, now); e != nil {
		t.Fatal(e)
	}
	periods := a.expiringMediaIdentities(u, now, now+3*86400)
	if len(periods) != 1 || periods[0].ID != "music" {
		t.Fatal("primary date masked independent expiry", periods)
	}
	u.Role, u.WhitelistUntil = store.RoleWhitelist, now+86400
	periods = a.expiringMediaIdentities(u, now, now+3*86400)
	if len(periods) != 1 || periods[0].ID != "whitelist" {
		t.Fatal("white got redundant lower identity reminder", periods)
	}
	u.WhitelistUntil = 0
	if len(a.expiringMediaIdentities(u, now, now+3*86400)) != 0 {
		t.Fatal("permanent white reminder")
	}
	u.Role = store.RoleAdmin
	if len(a.expiringMediaIdentities(u, now, now+100*86400)) != 0 {
		t.Fatal("admin expiry reminder")
	}
}

func TestJianweiSchedulerFiniteWhitelistExpiryDoesNotRemainProtected(t *testing.T) {
	a := newTestApp(t)
	now := time.Now().Unix()
	u, e := a.store().CreateUser(store.User{Username: "finite-white-expired", Role: store.RoleWhitelist, Active: true, ExpiredAt: now - 3600, WhitelistUntil: now - 3600})
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = a.runSchedulerJob(httptest.NewRequest("POST", "/scheduler", nil), "check_expired"); e != nil {
		t.Fatal(e)
	}
	after, _ := a.store().User(u.UID)
	if !after.Active || after.ExpiredAt > now || after.WhitelistUntil > now {
		t.Fatal("expired finite whitelist must retain Web without renewed media entitlement")
	}
}
