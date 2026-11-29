package codexhost

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/creeper-crew/codex2api-model-attribution/internal/detector"
)

type fixture struct {
	external bool
	enabled  bool
	rawKey   string
	echo     string
	disabled bool
	removed  bool
	noModel  bool
	calls    atomic.Int32
	stream   func(http.ResponseWriter)
}

func newFixture(t *testing.T) (*Host, *fixture) {
	t.Helper()
	f := &fixture{external: true, enabled: true, rawKey: "test-execution-key", echo: "33"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/admin/") {
			if r.Header.Get("Authorization") != "Bearer test-admin-key" {
				http.Error(w, "no", 401)
				return
			}
			w.Header().Set("Content-Type", "application/json")
		}
		switch r.URL.Path {
		case "/api/admin/accounts":
			rows := []any{map[string]any{"id": 34, "name": "B", "enabled": true, "account_type": "oauth"}}
			if !f.removed {
				rows = append(rows, map[string]any{"id": 33, "name": "A", "enabled": !f.disabled, "account_type": "oauth", "access_token": "provider-private-value", "refresh_token": "another-private-value"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"accounts": rows})
		case "/api/admin/accounts/33/quality-test/options":
			models := []string{"model-a"}
			if f.noModel {
				models = nil
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"models": models})
		case "/api/admin/accounts/34/quality-test/options":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []string{"model-b"}})
		case "/api/admin/keys":
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"id": 101, "key": "masked", "raw_key": f.rawKey, "enabled": f.enabled, "limits": map[string]any{"external_scheduler": f.external}}}})
		case "/v1/responses":
			f.calls.Add(1)
			if r.Header.Get(PinHeader) != "33" {
				t.Error("wrong account header")
			}
			if r.Header.Get("Authorization") != "Bearer test-execution-key" {
				t.Error("wrong execution credential")
			}
			var payload map[string]any
			if json.NewDecoder(r.Body).Decode(&payload) != nil {
				t.Error("bad payload")
			}
			if payload["model"] != "model-a" || payload["stream"] != true || payload["store"] != false {
				t.Errorf("bad request shape: model=%v", payload["model"])
			}
			if strings.Contains(fmt.Sprint(payload), "Return a complete, self-contained HTML") {
				t.Error("quality-test prompt contaminated attribution")
			}
			if f.echo != "" {
				w.Header().Set(PinHeader, f.echo)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			if f.stream != nil {
				f.stream(w)
				return
			}
			fmt.Fprint(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"response-test\",\"model\":\"reported-model\"}}\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(15 * time.Millisecond)
			fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"1 2 \"}\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(20 * time.Millisecond)
			fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"3 4\"}\n\n")
			fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"response-test\",\"model\":\"reported-model\",\"status\":\"completed\",\"usage\":{\"output_tokens\":8,\"output_tokens_details\":{\"reasoning_tokens\":3}}}}\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	h, err := New(Config{BaseURL: srv.URL, AdminKey: "test-admin-key", ExecutionKey: "test-execution-key", ExecutionKeyID: 101})
	if err != nil {
		t.Fatal(err)
	}
	return h, f
}

func testCall() detector.Call {
	return detector.Call{Source: detector.Source{ID: "33", Provider: "codex"}, Model: "model-a", Prompt: "Return the integers requested by this challenge.", Timeout: 3 * time.Second, Session: "independent-session"}
}

func TestCatalogIsAccountSpecificAndCredentialsAreNotProjected(t *testing.T) {
	h, _ := newFixture(t)
	rows, err := h.Sources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rows)
	if strings.Contains(string(b), "private-value") || len(rows) != 2 {
		t.Fatal("provider secret projected")
	}
	for _, s := range rows {
		models, err := h.Models(context.Background(), s)
		if err != nil {
			t.Fatal(err)
		}
		wanted := "model-a"
		if s.ID == "34" {
			wanted = "model-b"
		}
		if len(models) != 1 || models[0].ID != wanted {
			t.Fatal("cross-account catalog")
		}
	}
}

func TestPinnedRawRequestAndVisibleTokenMetrics(t *testing.T) {
	h, f := newFixture(t)
	r, err := h.Execute(context.Background(), testCall())
	if err != nil {
		t.Fatal(err)
	}
	if f.calls.Load() != 1 || r.PinnedAuthID != "33" || r.Text != "1 2 3 4" || r.ResponseModel != "reported-model" {
		t.Fatalf("wrong evidence: %+v", r)
	}
	if r.FirstTokenMS == nil || *r.FirstTokenMS < 10 || r.GenerationMS == nil || *r.GenerationMS < 10 || r.TokensPerSecond == nil || r.TextOutputTokens == nil || *r.TextOutputTokens != 5 || r.TokenCountScope != "visible_output" {
		t.Fatalf("missing timing or token evidence: %+v", r)
	}
}

func TestStopBeforeInferenceWhenPinningOrAccountIsInvalid(t *testing.T) {
	for _, name := range []string{"ordinary-key", "disabled-key", "changed-key", "disabled-account", "removed-account", "removed-model", "invalid-id"} {
		t.Run(name, func(t *testing.T) {
			h, f := newFixture(t)
			c := testCall()
			switch name {
			case "ordinary-key":
				f.external = false
			case "disabled-key":
				f.enabled = false
			case "changed-key":
				f.rawKey = "different-key"
			case "disabled-account":
				f.disabled = true
			case "removed-account":
				f.removed = true
			case "removed-model":
				f.noModel = true
			case "invalid-id":
				c.Source.ID = "33/../34"
			}
			if _, err := h.Execute(context.Background(), c); err == nil {
				t.Fatal("invalid pin accepted")
			}
			if f.calls.Load() != 0 {
				t.Fatal("request escaped validation")
			}
		})
	}
}

func TestMissingOrWrongAccountEchoCannotProduceAttribution(t *testing.T) {
	for _, echo := range []string{"", "34"} {
		t.Run("echo-"+echo, func(t *testing.T) {
			h, f := newFixture(t)
			f.echo = echo
			r, err := h.Execute(context.Background(), testCall())
			if err == nil || r.Text != "" || f.calls.Load() != 1 {
				t.Fatal("unverified account evidence accepted")
			}
		})
	}
}

func TestIncompleteStreamRetainsEvidenceButDoesNotSucceed(t *testing.T) {
	h, f := newFixture(t)
	f.stream = func(w http.ResponseWriter) {
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial answer\"}\n\ndata: {\"type\":\"response.incomplete\"}\n\n")
	}
	r, err := h.Execute(context.Background(), testCall())
	if err == nil || r.Text != "partial answer" || r.PinnedAuthID != "33" {
		t.Fatal("incomplete sample accepted or evidence lost")
	}
}

func TestAdminKeysNeverChangeThroughPageRequests(t *testing.T) {
	h, _ := newFixture(t)
	h.RememberKey("untrusted-input")
	if !h.Authorized("test-admin-key") || h.Authorized("") || h.Authorized("untrusted-input") {
		t.Fatal("authentication weakened")
	}
	for _, base := range []string{"https://example.com", "http://127.0.0.1/other", "http://user:password@127.0.0.1", "http://127.0.0.1?key=x"} {
		if _, err := New(Config{BaseURL: base, AdminKey: "a", ExecutionKey: "b", ExecutionKeyID: 1}); err == nil {
			t.Fatal("non-loopback root accepted")
		}
	}
}
