package api

import (
	"net/http"
	"testing"
)

func TestJianweiMiniMediaAutomationAllowed(t *testing.T) {
	if !miniMediaOperationAllowed(http.MethodGet, "/api/metadata/policy") || !miniMediaOperationAllowed(http.MethodPut, "/api/metadata/policy") || miniMediaOperationAllowed(http.MethodPut, "/api/metadata/secrets") {
		t.Fatal("metadata priority permissions are incorrect")
	}
	if !miniMediaOperationAllowed(http.MethodPut, "/api/automation") || !miniMediaOperationAllowed(http.MethodGet, "/api/automation") {
		t.Fatal("bounded automation controls denied")
	}
	if miniMediaOperationAllowed(http.MethodPut, "/api/automation/secret") {
		t.Fatal("unregistered automation setting exposed")
	}
	for _, path := range []string{"/api/batch/jobs", "/api/batch/operations", "/api/batch/subscriptions", "/api/resources/auto-organize", "/api/search/resolve", "/api/subscriptions/fixture/archive", "/api/subscriptions/fixture/restore"} {
		if !miniMediaOperationAllowed(http.MethodPost, path) {
			t.Fatalf("authorized workflow action denied: %s", path)
		}
	}
	for _, path := range []string{"/api/settings", "/api/system/action", "/api/security/account", "/api/batch/system", "/api/sources/fixture"} {
		if miniMediaOperationAllowed(http.MethodPost, path) {
			t.Fatalf("private setting exposed: %s", path)
		}
	}
	if !miniMediaOperationAllowed(http.MethodGet, "/api/search/providers") || !miniMediaOperationAllowed(http.MethodGet, "/api/resources/automation") {
		t.Fatal("safe automation reads denied")
	}
	if miniMediaOperationAllowed(http.MethodGet, "/api/settings") {
		t.Fatal("full settings must remain private")
	}
}
