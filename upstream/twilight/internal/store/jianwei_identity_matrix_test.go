package store

import (
	"strings"
	"testing"
	"time"
)

func TestJianweiDynamicIdentityRegistrationAndRenewalBoundaries(t *testing.T) {
	s, u, _ := shopFixture(t, -1)
	now := time.Now().Unix()
	items := s.Services().Items
	for i := range items {
		items[i].Enabled = true
		items[i].RegisterEnabled = true
		items[i].RenewEnabled = true
		items[i].LibraryIDs = []string{items[i].ID + "-library"}
		items[i].Lines = []string{"https://" + items[i].ID + ".test"}
	}
	items = append(items, MemberService{ID: "anime", Name: "动画分区", Title: "动画用户", Enabled: true, LibraryIDs: []string{"music-library"}, Lines: []string{"https://anime.test", "https://anime2.test"}, RegisterEnabled: true, RenewEnabled: true, Days: 30})
	if e := s.SaveServices(items, 0); e != nil {
		t.Fatal("custom class/shared library rejected", e)
	}
	card := func(key, id string, kind int) {
		t.Helper()
		if e := s.UpsertRegCode(RegCode{Code: key, ServiceID: id, Type: kind, Days: 30, Active: true, UseCountLimit: 1, CreatedAt: now, ValidityTime: 720}); e != nil {
			t.Fatal(e)
		}
	}
	card("music-register", "music", 1)
	card("music-renew", "music", 2)
	card("anime-renew", "anime", 2)
	if _, e := s.ConsumeServiceCode(u.UID, u.TelegramID, "music-renew", now); e == nil {
		t.Fatal("renewal created initial identity")
	}
	after, e := s.ConsumeServiceCodeWithCapacity(u.UID, u.TelegramID, "music-register", now, 1, false)
	if e != nil {
		t.Fatal("service-only registration failed", e)
	}
	if !after.MainMembershipMissing || !after.PendingEmby || after.PendingServiceID != "music" || after.ExpiredAt > now {
		t.Fatal("service registration granted ordinary movies", after.MainMembershipMissing, after.ExpiredAt)
	}
	if s.ServiceGrants(u.UID)["anime"] != 0 {
		t.Fatal("shared library silently granted another identity")
	}
	if view, _ := s.RetentionView(u.UID, now); !view.Member.Member.Permanent {
		t.Fatal("service-only account entered movie retention")
	}
	after, _, e = s.BindUserEmbyAtomicWithUpdate(u.UID, "service-only", "listener", false, func(x *User, before User) error { x.PendingServiceID = ""; return nil })
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ConsumeServiceCode(u.UID, u.TelegramID, "anime-renew", now); e == nil {
		t.Fatal("music identity accepted anime renewal")
	}
	if _, e = s.ConsumeServiceCode(u.UID, u.TelegramID, "music-renew", now); e != nil {
		t.Fatal(e)
	}
	if s.ServiceGrants(u.UID)["music"] != now+60*86400 {
		t.Fatal("renewal discarded remaining time")
	}
	card("second-registration", "music", 1)
	if _, e = s.ConsumeServiceCode(u.UID, u.TelegramID, "second-registration", now+100*86400); e == nil {
		t.Fatal("expired identity accepted registration instead of renewal")
	}
	changed, _ := s.RegCode("second-registration")
	changed.ServiceID = "anime"
	if s.UpsertRegCode(changed) != ErrConflict {
		t.Fatal("card identity could be repurposed")
	}
	if e = s.SetServiceIdentity(u.UID, 1, "anime", 30, s.Services().GrantRevision, now); e != nil {
		t.Fatal(e)
	}
	if len(s.ServiceGrants(u.UID)) != 2 {
		t.Fatal("manual addition replaced another identity")
	}
	if e = s.SetServiceIdentity(u.UID, 1, "anime", 0, s.Services().GrantRevision, now); e != nil {
		t.Fatal(e)
	}
	if s.ServiceGrants(u.UID)["music"] != now+60*86400 {
		t.Fatal("removing anime affected music")
	}
	if e = s.SaveServices(items[:3], 1); e == nil {
		t.Fatal("identity with history was deleted")
	}
	snap, e := s.Snapshot()
	if e != nil {
		t.Fatal(e)
	}
	if e = s.LoadSnapshot(snap); e != nil {
		t.Fatal("new identities were not migration compatible", e)
	}
	_ = after
}

func TestJianweiIdentityAdministratorCannotRedeemAnyMediaCard(t *testing.T) {
	s, u, _ := shopFixture(t, -1)
	u, e := s.UpdateUser(u.UID, func(x *User) error { x.Role = RoleAdmin; return nil })
	if e != nil {
		t.Fatal(e)
	}
	for _, kind := range []int{1, 2, 3} {
		key := strings.Repeat("x", kind+3)
		s.UpsertRegCode(RegCode{Code: key, Type: kind, Days: 30, Active: true, UseCountLimit: 1})
		if _, _, e := s.ConsumeRegCodeAndUpdateUser(key, u.UID, u.TelegramID, nil); e == nil {
			t.Fatal("administrator redeemed media card", kind)
		}
		r, _ := s.RegCode(key)
		if r.UseCount != 0 {
			t.Fatal("rejected code was consumed")
		}
	}
}

func TestJianweiWhitelistPurposeRecheckedInsideTransaction(t *testing.T) {
	s, u, _ := shopFixture(t, -1)
	now := time.Now().Unix()
	for _, code := range []string{"first-white", "stale-white-register"} {
		if e := s.UpsertRegCode(RegCode{Code: code, Type: 3, WhitelistAction: "register", Days: 30, Active: true, UseCountLimit: 1}); e != nil {
			t.Fatal(e)
		}
	}
	_, _, e := s.ConsumeRegCodeAndUpdateUser("first-white", u.UID, u.TelegramID, func(v *User, _ RegCode) error {
		v.Role, v.WhitelistUntil = RoleWhitelist, now+30*86400
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.ConsumeRegCodeAndUpdateUser("stale-white-register", u.UID, u.TelegramID, nil); e == nil {
		t.Fatal("a stale registration preview bypassed current whitelist history")
	}
	r, _ := s.RegCode("stale-white-register")
	if r.UseCount != 0 {
		t.Fatal("rejected registration consumed the card")
	}
}

func TestJianweiIncidentCannotCreateOrdinaryRightsForServiceOnlyUser(t *testing.T) {
	s, u, now := retentionFixture(t)
	_, e := s.UpdateUser(u.UID, func(v *User) error { v.MainMembershipMissing = true; return nil })
	if e != nil {
		t.Fatal(e)
	}
	v := ServiceIncident{ID: "service-only-incident", Title: "fixture", Reason: "scope boundary", UIDs: []int64{u.UID}, Start: now - 60, End: now, HoldUntil: now + 3600, Days: 1}
	revision, _, _, _, _ := s.FinanceOverview()
	if e = s.CreateIncident(v, revision); e == nil {
		t.Fatal("ordinary compensation enrolled a service-only member")
	}
}
