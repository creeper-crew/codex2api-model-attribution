package main

import (
	"net/http/httptest"
	"testing"

	"github.com/creeper-crew/codex2api-model-attribution/internal/codexhost"
)

func TestPrivateAttributionAPIsRequireCurrentAdminCredential(t *testing.T) {
	h, err := codexhost.New(codexhost.Config{BaseURL: "http://127.0.0.1:3007", AdminKey: "private-admin", ExecutionKey: "private-test", ExecutionKeyID: 5})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"state", "sources", "models", "runs", "run", "schedules", "start", "cancel", "schedule", "schedule-delete", "schedule-restore", "library-update", "settings"} {
		for _, key := range []string{"", "Bearer invalid"} {
			req := httptest.NewRequest("GET", "/api/admin/model-attribution/"+path, nil)
			req.Header.Set("Authorization", key)
			rec := httptest.NewRecorder()
			handler(nil, h).ServeHTTP(rec, req)
			if rec.Code != 401 {
				t.Fatalf("%s unauthenticated status=%d", path, rec.Code)
			}
		}
	}
}
