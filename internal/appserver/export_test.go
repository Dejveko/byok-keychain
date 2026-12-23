package appserver

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSafeExportFilename(t *testing.T) {
	got := SafeExportFilename(`API: Plan / Build? "v2" *test*`, "md")
	if strings.ContainsAny(got, `<>:"/\|?*`) {
		t.Fatalf("filename still contains illegal characters: %q", got)
	}
	if !strings.HasSuffix(got, ".md") {
		t.Fatalf("expected .md suffix, got %q", got)
	}
	if empty := SafeExportFilename("   ", "html"); empty != "conversation.html" {
		t.Fatalf("expected conversation.html fallback, got %q", empty)
	}
	long := SafeExportFilename(strings.Repeat("a", 80), "json")
	if len(strings.TrimSuffix(long, ".json")) > 48 {
		t.Fatalf("expected base name capped at 48 chars, got %q", long)
	}
}

func TestFormatConversationExports(t *testing.T) {
	conv := Conversation{
		ID:        "c1",
		Title:     "Sample <Chat>",
		Model:     "deepseek-chat",
		UpdatedAt: 1700000000000,
		Messages: []ChatMessage{
			{
				Role:    "user",
				Content: "Check this <script>alert(1)</script>",
				Attachments: []Attachment{
					{Name: "notes.txt", Kind: "file", Size: 42},
				},
			},
			{
				Role:      "assistant",
				Reasoning: "Comparing options.",
				Content:   "Here is code:\n```go\nfmt.Println(\"hi\")\n```",
			},
		},
	}

	md := FormatConversationMarkdown(conv)
	if !strings.Contains(md, "# Sample <Chat>") || !strings.Contains(md, "notes.txt") || !strings.Contains(md, "<summary>Thinking</summary>") {
		t.Fatalf("unexpected markdown output:\n%s", md)
	}

	rawJSON, err := FormatConversationJSON(conv)
	if err != nil {
		t.Fatalf("FormatConversationJSON error: %v", err)
	}
	var roundtrip Conversation
	if err := json.Unmarshal(rawJSON, &roundtrip); err != nil {
		t.Fatalf("invalid exported JSON: %v", err)
	}
	if roundtrip.ID != "c1" || len(roundtrip.Messages) != 2 {
		t.Fatalf("roundtrip mismatch: %+v", roundtrip)
	}

	htmlOut := FormatConversationHTML(conv, "light")
	if strings.Contains(htmlOut, "<script>alert(1)</script>") {
		t.Fatalf("HTML export failed to escape raw script tag")
	}
	if !strings.Contains(htmlOut, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("expected escaped script text in HTML export")
	}
	if !strings.Contains(htmlOut, `data-theme="light"`) || !strings.Contains(htmlOut, "Comparing options.") {
		t.Fatalf("HTML export missing expected theme or reasoning")
	}
}
