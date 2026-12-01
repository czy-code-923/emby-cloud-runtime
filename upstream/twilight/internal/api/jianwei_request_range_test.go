package api

import (
	"github.com/prejudice-studio/twilight/internal/store"
	"testing"
)

func TestMediaRequestEpisodeRangeWorkerAndUserDTO(t *testing.T) {
	request := store.MediaRequest{Season: 2, EpisodeStart: 3, EpisodeEnd: 5, MediaID: 99, Source: "tmdb", MediaType: "tv"}
	worker := mediaWorkerRequestDTO(request)
	if worker["episode_start"] != 3 || worker["episode_end"] != 5 || worker["season"] != 2 {
		t.Fatal("worker lost range", worker)
	}
	user := mediaRequestUserDTO(request)
	if numeric(user["episode_start"]) != 3 || numeric(user["episode_end"]) != 5 {
		t.Fatal("user lost range", user)
	}
	if !miniMediaOperationAllowed("POST", "/api/jobs/job/resolve") || !miniMediaOperationAllowed("POST", "/api/resources/bulk-organize") {
		t.Fatal("daily operations unavailable")
	}
	if miniMediaOperationAllowed("POST", "/api/cloud/auth/115/start") || miniMediaOperationAllowed("POST", "/api/connectors/id/delete") {
		t.Fatal("credentials exposed to mini workspace")
	}
}
