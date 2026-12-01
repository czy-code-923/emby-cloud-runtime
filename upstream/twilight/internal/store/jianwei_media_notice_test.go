package store

import "testing"

func TestMediaRequestNoticeTargetsRequesterInsteadOfAdministrator(t *testing.T) {
	s, user, _ := retentionFixture(t)
	admin, err := s.CreateUser(User{Username: "notice-administrator", Role: RoleAdmin, Active: true, TelegramID: 998812})
	if err != nil {
		t.Fatal(err)
	}
	request, err := s.CreateMediaRequestWithOptions(MediaRequest{UID: user.UID, Title: "fixture", Source: "tmdb", MediaID: 123}, MediaRequestCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.UpdateMediaRequestStatus(request.ID, "completed", "fixture imported", true)
	if err != nil {
		t.Fatal(err)
	}
	claimed, telegram, found, err := s.ClaimMediaRequestNotice()
	if err != nil || !found || claimed.UID != user.UID || telegram != user.TelegramID || telegram == admin.TelegramID {
		t.Fatal("notice escaped requester", err)
	}
	if _, _, found, err := s.ClaimMediaRequestNotice(); err != nil || found {
		t.Fatal("duplicate notice lease", err)
	}
}
