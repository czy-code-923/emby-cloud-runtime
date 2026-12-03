package store

import (
	"errors"
	"testing"
)

func TestJianweiAccountDeletionAllowsRegistrationUnlessPermanentlyBanned(t *testing.T) {
	s, _, _ := shopFixture(t, -1)
	u, err := s.CreateUser(User{Username: "reuse-user", TelegramID: 456789, Email: "reuse@example.test", Role: RoleNormal})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteUser(u.UID); err != nil {
		t.Fatal(err)
	}
	u, err = s.CreateUser(User{Username: "reuse-user", TelegramID: 456789, Email: "reuse@example.test", Role: RoleNormal})
	if err != nil {
		t.Fatalf("deleted identity cannot register: %v", err)
	}
	if _, err = s.SetUserActiveAtomic(u.UID, false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateUser(u.UID, func(v *User) error { v.Active = true; return nil }); err == nil {
		t.Fatal("generic renewal bypassed administrator permanent ban")
	}
	if err = s.DeleteUser(u.UID); err != nil {
		t.Fatal(err)
	}
	for _, input := range []User{{Username: "reuse-user"}, {Username: "different-user", TelegramID: 456789}, {Username: "another-user", Email: "REUSE@example.test"}} {
		if _, err = s.CreateUser(input); !errors.Is(err, ErrPermanentUserBan) {
			t.Fatalf("permanent identity ban bypass: %v", err)
		}
	}
	if len(s.PermanentUserBans()) != 1 {
		t.Fatal("deletion erased permanent ban")
	}
	if err = s.RemovePermanentUserBan(u.UID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateUser(User{Username: "reuse-user", TelegramID: 456789, Email: "reuse@example.test"}); err != nil {
		t.Fatal(err)
	}
}

func TestJianweiMembershipCheckPreservesWebAndNeverCreatesPermanentBan(t *testing.T) {
	s, _, _ := shopFixture(t, -1)
	u, err := s.CreateUser(User{Username: "membership-web", Role: RoleNormal, TelegramID: 987654})
	if err != nil {
		t.Fatal(err)
	}
	u, changed, _, err := s.DisableUserForTelegramMembership(u.UID)
	if err != nil || !changed || !u.Active || !u.MembershipRestricted {
		t.Fatalf("automatic check changed Web access: %+v %v", u, err)
	}
	if len(s.PermanentUserBans()) != 0 {
		t.Fatal("automatic group restriction became permanent ban")
	}
	if err = s.DeleteUser(u.UID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateUser(User{Username: "membership-web", TelegramID: 987654}); err != nil {
		t.Fatal(err)
	}
}

func TestJianweiEmbyUnbindClearsNativeStateAndAllowsNewEnrollment(t *testing.T) {
	s, _, _ := shopFixture(t, -1)
	u, err := s.CreateUser(User{Username: "native-rejoin", Role: RoleNormal, EmbyID: "old-native", EmbyDisabled: true})
	if err != nil {
		t.Fatal(err)
	}
	u, err = s.UpdateUser(u.UID, func(u *User) error { u.EmbyID = ""; u.EmbyUsername = ""; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if !u.Active || !u.PendingEmby || u.EmbyDisabled || u.EmbyAutoDisabled || u.EmbyUnboundAt == 0 {
		t.Fatalf("stale native enrollment: %+v", u)
	}
}
