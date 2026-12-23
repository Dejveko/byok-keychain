package appserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestSettingsCapabilitiesPersistence(t *testing.T) {
	tmp := t.TempDir()
	store := NewStore(tmp)

	initial := store.LoadSettings()
	if len(initial.Providers) < 2 {
		t.Fatalf("expected default providers")
	}

	initial.Providers = append(initial.Providers, Provider{
		ID:          "custom-vision",
		Name:        "Vision Endpoint",
		BaseURL:     "https://openrouter.ai/api/v1",
		APIKey:      "sk-or-secret",
		Models:      []string{"google/gemini-2.5-flash"},
		AllowImages: true,
		AllowFiles:  false,
	})

	saved, err := store.SaveSettings(initial)
	if err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}

	var found *Provider
	for i := range saved.Providers {
		if saved.Providers[i].ID == "custom-vision" {
			found = &saved.Providers[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("custom-vision provider not found after reload")
	}
	if !found.AllowImages || found.AllowFiles {
		t.Fatalf("unexpected capabilities: AllowImages=%v AllowFiles=%v", found.AllowImages, found.AllowFiles)
	}
	if found.APIKey != "sk-or-secret" {
		t.Fatalf("APIKey roundtrip failed")
	}
}

func TestBuildAPIMessagesAttachments(t *testing.T) {
	// 1. Text + file attachment stays plain string content (compatible with DeepSeek Official)
	fileMsgs := BuildAPIMessages("", []ChatMessage{
		{
			Role:    "user",
			Content: "Explain this code",
			Attachments: []Attachment{
				{
					ID:          "1",
					Kind:        "file",
					Name:        "hello.py",
					MimeType:    "text/x-python",
					Size:        20,
					TextContent: "print('hello')",
				},
			},
		},
	})
	if len(fileMsgs) != 1 {
		t.Fatalf("expected 1 message, got %d", len(fileMsgs))
	}
	strContent, ok := fileMsgs[0]["content"].(string)
	if !ok {
		t.Fatalf("expected string content for file-only message, got %T", fileMsgs[0]["content"])
	}
	if !strings.Contains(strContent, "[Attached file: hello.py]") || !strings.Contains(strContent, "print('hello')") {
		t.Fatalf("expected file content embedded, got %q", strContent)
	}

	// 2. Image attachment builds OpenAI multimodal content array
	imgMsgs := BuildAPIMessages("Be concise", []ChatMessage{
		{
			Role:    "user",
			Content: "What is in this photo?",
			Attachments: []Attachment{
				{
					ID:       "2",
					Kind:     "image",
					Name:     "cat.png",
					MimeType: "image/png",
					Size:     128,
					DataURL:  "data:image/png;base64,iVBORw0KGgo=",
				},
			},
		},
	})
	if len(imgMsgs) != 2 || imgMsgs[0]["role"] != "system" {
		t.Fatalf("expected system + user message, got %#v", imgMsgs)
	}
	parts, ok := imgMsgs[1]["content"].([]map[string]interface{})
	if !ok || len(parts) != 2 {
		t.Fatalf("expected 2 multimodal content parts, got %#v", imgMsgs[1]["content"])
	}
	if parts[0]["type"] != "text" || parts[1]["type"] != "image_url" {
		t.Fatalf("unexpected multimodal part types: %#v", parts)
	}
}

func TestServerSSEStreamingAndAuth(t *testing.T) {
	// Mock upstream OpenAI-compatible SSE server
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

	// Unauthenticated request must return 403
	unauthResp, err := http.Get(srv.URL() + "/api/settings")
	if err != nil {
		t.Fatalf("GET /api/settings: %v", err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", unauthResp.StatusCode)
	}

	// Subscribe internal channel via SSE endpoint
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
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /api/chat/send, got %d", resp.StatusCode)
	}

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
