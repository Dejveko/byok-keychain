package appserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestParseOrchestratorPlan(t *testing.T) {
	fenced := "Here is the plan:\n```json\n{\"summary\":\"Build API\",\"recommendedBots\":10,\"roles\":[{\"id\":\"r1\",\"role\":\"Design\",\"task\":\"Design endpoints\"},{\"id\":\"r2\",\"role\":\"Tests\",\"task\":\"Write tests\"}]}\n```"
	plan := ParseOrchestratorPlan(fenced)
	if len(plan.Roles) != 2 {
		t.Fatalf("expected 2 roles, got %d", len(plan.Roles))
	}
	if plan.RecommendedBots != 2 {
		t.Fatalf("expected recommendedBots clamped to role count (2), got %d", plan.RecommendedBots)
	}

	fallback := ParseOrchestratorPlan("Just handle it step by step.")
	if len(fallback.Roles) != 2 || fallback.RecommendedBots != 2 {
		t.Fatalf("expected 2-role fallback plan, got %+v", fallback)
	}
}

func TestOrchestratorApprovalAndAutoApprove(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		text := string(body)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)

		var reply string
		switch {
		case strings.Contains(text, "You are a task orchestrator"):
			reply = `{"summary":"Analyze & draft","recommendedBots":2,"roles":[{"id":"a","role":"Analyst","task":"List constraints"},{"id":"b","role":"Drafter","task":"Draft reply"}]}`
		case strings.Contains(text, "lead synthesizer"):
			reply = "Final combined answer."
		default:
			reply = "Specialist findings."
		}
		enc, _ := json.Marshal(reply)
		_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", string(enc))
		flusher.Flush()
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer upstream.Close()

	store := NewStore(t.TempDir())
	_, _ = store.SaveSettings(Settings{
		Theme:                   "dark",
		ActiveProviderID:        "mock",
		ActiveModel:             "mock-m",
		AutoApproveOrchestrator: false,
		MaxParallelBots:         3,
		Providers:               []Provider{{ID: "mock", Name: "Mock", BaseURL: upstream.URL, Models: []string{"mock-m"}}},
	})

	srv, err := NewServer(store, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!--APP_TOKEN-->")}}, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Shutdown()

	ch := make(chan sseEvent, 64)
	srv.subsMu.Lock()
	srv.subscribers[ch] = struct{}{}
	srv.subsMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Run 1: must pause for approval, then persist AutoApproveNext = true
	go srv.runOrchestrator(ctx, "orch-1", store.LoadSettings().Providers[0], "mock-m", "", 0.5, "plan", "", store.LoadSettings(), []ChatMessage{{Role: "user", Content: "Compare SQL vs NoSQL"}})

	var gotApprovalPrompt bool
	var gotDone bool
	var synthesized string
	for !gotDone {
		select {
		case evt := <-ch:
			m, _ := evt.Data.(map[string]interface{})
			switch evt.Channel {
			case "orch:plan_ready":
				gotApprovalPrompt = true
				planID, _ := m["planId"].(string)
				body, _ := json.Marshal(OrchApprovalDecision{
					PlanID:          planID,
					Approved:        true,
					MaxConcurrency:  2,
					AutoApproveNext: true,
				})
				req, _ := http.NewRequest(http.MethodPost, srv.URL()+"/api/orchestrator/approve", bytes.NewReader(body))
				req.Header.Set("X-App-Token", srv.Token())
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatalf("approve failed: %v", err)
				}
				resp.Body.Close()
			case "chat:chunk":
				if c, ok := m["contentDelta"].(string); ok {
					synthesized += c
				}
			case "chat:done":
				gotDone = true
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for orch-1")
		}
	}
	if !gotApprovalPrompt {
		t.Fatalf("expected orch:plan_ready when AutoApproveOrchestrator is false")
	}
	if !strings.Contains(synthesized, "Final combined answer.") {
		t.Fatalf("expected synthesized response, got %q", synthesized)
	}
	if !store.LoadSettings().AutoApproveOrchestrator {
		t.Fatalf("expected AutoApproveOrchestrator to persist as true")
	}

	// Run 2: with AutoApproveOrchestrator == true, must NOT emit orch:plan_ready
	gotApprovalPrompt = false
	gotDone = false
	go srv.runOrchestrator(ctx, "orch-2", store.LoadSettings().Providers[0], "mock-m", "", 0.5, "plan", "", store.LoadSettings(), []ChatMessage{{Role: "user", Content: "Second task"}})
	for !gotDone {
		select {
		case evt := <-ch:
			if evt.Channel == "orch:plan_ready" {
				gotApprovalPrompt = true
			}
			if evt.Channel == "chat:done" {
				gotDone = true
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for orch-2")
		}
	}
	if gotApprovalPrompt {
		t.Fatalf("expected auto-approve run to skip orch:plan_ready")
	}
}
