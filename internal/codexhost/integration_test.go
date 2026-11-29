package codexhost

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/creeper-crew/codex2api-model-attribution/internal/app"
	"github.com/creeper-crew/codex2api-model-attribution/internal/detector"
)

func TestFullAccountWorkflowPersistsRealFingerprintAndSchedules(t *testing.T) {
	bank := os.Getenv("CPA_DETECTOR_TEST_DATA")
	if bank == "" {
		t.Skip("offline upstream fixture required")
	}
	b, err := os.ReadFile(filepath.Join(bank, "fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var outputs []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(b, &outputs) != nil || len(outputs) == 0 {
		t.Fatal("missing fixture")
	}
	h, f := newFixture(t)
	f.stream = func(w http.ResponseWriter) {
		text := outputs[0].Text
		if f.calls.Load() == 1 {
			text = "Ciallo～(∠・ω< )⌒☆"
		}
		delta, _ := json.Marshal(map[string]any{"type": "response.output_text.delta", "delta": text})
		fmt.Fprintf(w, "data: %s\n\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n", delta)
	}
	cfg := app.Config{DataDir: t.TempDir(), BankDir: bank}
	a, err := app.NewWithHost(cfg, h)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			a.Close()
		}
	}()
	wait := func(id, status string) detector.Run {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			r, err := a.Store.Run(id)
			if err != nil {
				t.Fatal(err)
			}
			if r.Status == status {
				return r
			}
			if r.Status == "failed" || r.Status == "interrupted" {
				t.Fatal(r.Error)
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("workflow timeout")
		return detector.Run{}
	}
	run, err := a.Engine.Start(context.Background(), detector.RunConfig{SourceID: "33", Model: "model-a", Count: 1}, "manual")
	if err != nil {
		t.Fatal(err)
	}
	r := wait(run.ID, "waiting")
	if remaining := time.Until(r.ResumeAt); remaining < 299*time.Second || remaining > 301*time.Second {
		t.Fatal("production wait is not 300 seconds", remaining)
	}
	if f.calls.Load() != 1 || r.Prescreen.PinnedAuthID != "33" {
		t.Fatal("wrong prescreen account")
	}
	// Only advance a temporary fixture database; the product's five minute delay
	// remains fixed. This exercises the real HTTP adapter and actual scorer.
	r.ResumeAt = time.Now().Add(-time.Second)
	if err = a.Store.SaveRun(r); err != nil {
		t.Fatal(err)
	}
	a.Engine.Tick()
	r = wait(run.ID, "completed")
	if len(r.Samples) != 1 || r.Samples[0].Reply.PinnedAuthID != "33" || f.calls.Load() != 2 {
		t.Fatal("wrong sample routing")
	}
	var analysis struct {
		Decision    string   `json:"decision"`
		Probability *float64 `json:"probability"`
		Results     []any    `json:"results"`
	}
	if json.Unmarshal(r.Analyses[0], &analysis) != nil || analysis.Decision != "partial" || analysis.Probability != nil || len(analysis.Results) != 77 {
		t.Fatal("invalid real fingerprint result")
	}
	s, err := a.Engine.PutSchedule(detector.Schedule{Name: "mock-only", Config: r.Config, Mode: "daily", DailyTime: "09:00", Timezone: "Asia/Shanghai", Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Engine.DeleteSchedule(s.ID); err != nil {
		t.Fatal(err)
	}
	rows, err := a.Store.Schedules()
	if err != nil || len(rows) != 0 {
		t.Fatal("deleted plan still listed")
	}
	restored, err := a.Engine.RestoreSchedule(s.ID)
	if err != nil || restored.Enabled || restored.Config.SourceID != "33" {
		t.Fatal("restored plan can run unexpectedly")
	}
	if _, err = a.Store.Run(r.ID); err != nil {
		t.Fatal("deletion lost history")
	}
	a.Close()
	closed = true
	a, err = app.NewWithHost(cfg, h)
	if err != nil {
		t.Fatal(err)
	}
	closed = false
	stored, err := a.Store.Run(run.ID)
	if err != nil || stored.Status != "completed" || stored.Samples[0].Reply.Text != outputs[0].Text || f.calls.Load() != 2 {
		t.Fatal("history lost or replayed on restart")
	}
}
