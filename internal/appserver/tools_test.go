package appserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

func TestResolveWorkspacePathJail(t *testing.T) {
	ws := t.TempDir()
	nested, err := ResolveWorkspacePath(ws, "sub/file.txt")
	if err != nil {
		t.Fatalf("expected valid nested path, got %v", err)
	}
	if !strings.HasSuffix(filepath.ToSlash(nested), "sub/file.txt") {
		t.Fatalf("unexpected resolved path: %q", nested)
	}
	if _, err := ResolveWorkspacePath(ws, "../outside.txt"); err == nil {
		t.Fatalf("expected traversal path to be rejected")
	}
	otherDir := t.TempDir()
	if _, err := ResolveWorkspacePath(ws, filepath.Join(otherDir, "secret.txt")); err == nil {
		t.Fatalf("expected absolute path outside workspace to be rejected")
	}
}

func TestPlanModeBlocksMutatingTools(t *testing.T) {
	ws := t.TempDir()
	planSpecs := WorkspaceToolSpecs(false)
	for _, spec := range planSpecs {
		fn := spec["function"].(map[string]interface{})
		if IsMutatingTool(fn["name"].(string)) {
			t.Fatalf("plan mode spec must not expose %s", fn["name"])
		}
	}
	if _, _, err := ExecuteWorkspaceTool(context.Background(), ws, "plan", "write_file", `{"path":"a.txt","content":"hi"}`); err == nil {
		t.Fatalf("expected write_file to fail in plan mode")
	}
	if _, _, err := ExecuteWorkspaceTool(context.Background(), ws, "plan", "run_command", `{"command":"echo hi"}`); err == nil {
		t.Fatalf("expected run_command to fail in plan mode")
	}
}

func TestAskModeApprovalFlow(t *testing.T) {
	ws := t.TempDir()
	var turn atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		if turn.Add(1) == 1 {
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"function\":{\"name\":\"write_file\",\"arguments\":\"{\\\"path\\\":\\\"note.txt\\\",\\\"content\\\":\\\"approved!\\\"}\"}}]}}]}\n\n")
			flusher.Flush()
		} else {
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"File saved.\"}}]}\n\n")
			flusher.Flush()
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer upstream.Close()

	store := NewStore(t.TempDir())
	_, _ = store.SaveSettings(Settings{
		Theme:            "dark",
		ActiveProviderID: "mock",
		ActiveModel:      "mock-tool",
		Providers:        []Provider{{ID: "mock", Name: "Mock", BaseURL: upstream.URL, Models: []string{"mock-tool"}}},
	})
	srv, err := NewServer(store, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!--APP_TOKEN-->")}}, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Shutdown()

	ch := make(chan sseEvent, 32)
	srv.subsMu.Lock()
	srv.subscribers[ch] = struct{}{}
	srv.subsMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go srv.runAgentLoop(ctx, "s-ask", store.LoadSettings().Providers[0], "mock-tool", "", 0.5, "ask", ws, []ChatMessage{{Role: "user", Content: "Create note.txt"}})

	var approvalID string
	var gotDone bool
	var finalContent string
	for !gotDone {
		select {
		case evt := <-ch:
			m, _ := evt.Data.(map[string]interface{})
			switch evt.Channel {
			case "agent:approval_needed":
				approvalID, _ = m["approvalId"].(string)
				// Ensure file does NOT exist yet before user approves
				if _, err := os.Stat(filepath.Join(ws, "note.txt")); err == nil {
					t.Fatalf("file was written before approval")
				}
				body, _ := json.Marshal(ToolApprovalDecision{ApprovalID: approvalID, Approved: true})
				req, _ := http.NewRequest(http.MethodPost, srv.URL()+"/api/agent/approve", bytes.NewReader(body))
				req.Header.Set("X-App-Token", srv.Token())
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatalf("approve request failed: %v", err)
				}
				resp.Body.Close()
			case "chat:chunk":
				if c, ok := m["contentDelta"].(string); ok {
					finalContent += c
				}
			case "chat:done":
				gotDone = true
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for ask flow")
		}
	}

	if approvalID == "" {
		t.Fatalf("expected approval prompt in ask mode")
	}
	data, err := os.ReadFile(filepath.Join(ws, "note.txt"))
	if err != nil || string(data) != "approved!" {
		t.Fatalf("expected note.txt with approved!, got %q (err=%v)", string(data), err)
	}
	if !strings.Contains(finalContent, "File saved.") {
		t.Fatalf("expected final assistant text, got %q", finalContent)
	}
}
