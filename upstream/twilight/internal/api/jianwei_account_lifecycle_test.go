package api

import (
	"github.com/prejudice-studio/twilight/internal/store"
	"testing"
	"time"
)

func TestJianweiReenrollmentKeepsOriginalExpiryWithoutFreeTime(t *testing.T) {
	a := newTestApp(t)
	end := time.Now().Add(48 * time.Hour).Unix()
	before := store.User{Active: true, EmbyReenrollment: true, PendingEmby: true, ExpiredAt: end, Role: store.RoleNormal}
	after := before
	after.EmbyID = "new-native"
	a.consumePendingEmbyEntitlementOnBind(&after, before, 0)
	if after.ExpiredAt != end {
		t.Fatal("recreating native account extended entitlement")
	}
	if !registrationReentryKeepsEntitlement(before) {
		t.Fatal("existing entitlement was not preserved")
	}
	before.ExpiredAt = time.Now().Add(-time.Hour).Unix()
	if registrationReentryKeepsEntitlement(before) {
		t.Fatal("expired reentry blocks a new valid registration code")
	}
	probe := before
	probe.EmbyID = "pending-reentry"
	if a.embyShouldEnableUser(probe) {
		t.Fatal("expired reentry granted playback")
	}
	probe.ExpiredAt = end
	probe.MembershipRestricted = true
	if a.embyShouldEnableUser(probe) {
		t.Fatal("retained Web access bypassed media restriction")
	}
}
