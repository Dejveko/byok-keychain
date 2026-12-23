package appserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"
)

func TestKeyEncryptionRoundtrip(t *testing.T) {
	tmp := t.TempDir()
	secret := "sk-test-1234567890abcdef"
	enc := EncryptKey(tmp, secret)
	if enc == secret {
		t.Fatalf("expected encrypted value to differ from plaintext")
	}
	dec := DecryptKey(tmp, enc)
	if dec != secret {
		t.Fatalf("decrypted key mismatch: got %q, want %q", dec, secret)
	}
}

func TestServerSSEStreamingAndAuth(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"Thinking...\"}}]}\n\n")
		flusher.Flush()
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hello world\"}}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2}}\n\n")
		flusher.Flush()
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer upstream.Close()

	uiFS := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html><head><!--APP_TOKEN--></head></html>")},
	}
	store := NewStore(t.TempDir())
	_, err := store.SaveSettings(Settings{
		Theme:            "dark",
		ActiveProviderID: "local",
		ActiveModel:      "test-model",
		Temperature:      0.7,
		Providers: []Provider{
			{
				ID:      "local",
				Name:    "Mock Local",
				BaseURL: upstream.URL,
				Models:  []string{"test-model"},
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	srv, err := NewServer(store, uiFS, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Shutdown()

	unauthResp, err := http.Get(srv.URL() + "/api/settings")
	if err != nil {
		t.Fatalf("GET /api/settings: %v", err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", unauthResp.StatusCode)
	}

	ch := make(chan sseEvent, 16)
	srv.subsMu.Lock()
	srv.subscribers[ch] = struct{}{}
	srv.subsMu.Unlock()

	payload, _ := json.Marshal(chatSendPayload{
		StreamID:   "stream-1",
		ProviderID: "local",
		Model:      "test-model",
		Messages:   []ChatMessage{{Role: "user", Content: "Hi"}},
	})
	req, _ := http.NewRequest(http.MethodPost, srv.URL()+"/api/chat/send", bytes.NewReader(payload))
	req.Header.Set("X-App-Token", srv.Token())
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /api/chat/send: %v", err)
	}
	resp.Body.Close()

	var gotDone bool
	var combinedContent string
	timeout := time.After(3 * time.Second)
	for !gotDone {
		select {
		case evt := <-ch:
			m, _ := evt.Data.(map[string]interface{})
			if evt.Channel == "chat:chunk" {
				if c, ok := m["contentDelta"].(string); ok {
					combinedContent += c
				}
			} else if evt.Channel == "chat:done" {
				gotDone = true
			}
		case <-timeout:
			t.Fatalf("timed out waiting for chat:done")
		}
	}
	if combinedContent != "Hello world" {
		t.Fatalf("unexpected streamed content: %q", combinedContent)
	}
}
