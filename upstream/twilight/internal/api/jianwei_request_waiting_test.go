package api

import (
	"github.com/prejudice-studio/twilight/internal/store"
	"testing"
)

func TestJianweiMediaRequestWaitingAndCancellationAreNotFailures(t *testing.T) {
	a := newTestApp(t)
	user, err := a.store().CreateUser(store.User{Username: "waiting-member", Role: store.RoleNormal, Active: true, TelegramID: 98765})
	if err != nil {
		t.Fatal(err)
	}
	request, err := a.store().CreateMediaRequest(store.MediaRequest{UID: user.UID, Title: "Waiting fixture", Source: "tmdb", MediaID: 432, MediaType: "movie"})
	if err != nil {
		t.Fatal(err)
	}
	request, err = a.store().UpdateMediaRequestStatusByKey(request.RequireKey, "accepted", "reviewed", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	update := store.MediaRequestWorkerUpdate{JobID: "fixture-job", EventID: "waiting-event-001", Sequence: 1, Stage: "waiting", Progress: 0, Note: "等待管理员分派；尚未下载"}
	request, err = a.store().UpdateMediaRequestFromWorker(request.RequireKey, update, request.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if request.Status != store.MediaRequestStatusAccepted || request.NotificationPending {
		t.Fatal("waiting must remain accepted without a failure notice")
	}
	if mediaRequestUserDTO(request)["status_text"] != "等待操作（尚未下载）" {
		t.Fatal("waiting display mismatch")
	}
	update.Stage = "cancelled"
	update.EventID = "cancel-event-001"
	update.Sequence = 2
	update.Note = "管理员已取消执行；文件保留"
	request, err = a.store().UpdateMediaRequestFromWorker(request.RequireKey, update, request.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if store.MediaRequestExecutionText(request) != "已取消执行" {
		t.Fatal("cancelled request must not say failed")
	}
}
