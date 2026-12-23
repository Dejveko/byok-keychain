package appserver

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
	"unicode"
)

var (
	invalidFileCharsRe = regexp.MustCompile(`[<>:"/\\|?*]+`)
	whitespaceRunRe    = regexp.MustCompile(`\s+`)
	thinkBlockRe       = regexp.MustCompile(`(?s)<think>(.*?)</think>`)
	fencedCodeExportRe = regexp.MustCompile("(?s)```([\\w+-]*)\\r?\\n(.*?)```")
)

// SafeExportFilename turns a conversation title into a clean cross-platform filename.
func SafeExportFilename(title, ext string) string {
	cleanExt := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ext)), ".")
	switch cleanExt {
	case "md", "json", "html":
	default:
		cleanExt = "md"
	}

	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(title))

	cleaned = invalidFileCharsRe.ReplaceAllString(cleaned, "-")
	cleaned = whitespaceRunRe.ReplaceAllString(cleaned, "-")
	cleaned = strings.Trim(cleaned, "-. ")

	runes := []rune(cleaned)
	if len(runes) > 48 {
		cleaned = strings.TrimRight(string(runes[:48]), "-. ")
	}
	if cleaned == "" {
		cleaned = "conversation"
	}
	return cleaned + "." + cleanExt
}

func splitReasoningForExport(content, explicitReasoning string) (string, string) {
	reasoning := strings.TrimSpace(explicitReasoning)
	body := content
	if reasoning == "" && strings.Contains(body, "<think>") {
		if m := thinkBlockRe.FindStringSubmatch(body); len(m) == 2 {
			reasoning = strings.TrimSpace(m[1])
			body = strings.TrimSpace(thinkBlockRe.ReplaceAllString(body, ""))
		}
	}
	return reasoning, body
}

// FormatConversationMarkdown renders a conversation into a readable Markdown transcript.
func FormatConversationMarkdown(conv Conversation) string {
	var b strings.Builder
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "Conversation"
	}
	fmt.Fprintf(&b, "# %s\n\n", title)

	var meta []string
	if conv.Model != "" {
		meta = append(meta, fmt.Sprintf("Model: `%s`", conv.Model))
	}
	if conv.UpdatedAt > 0 {
		ts := time.UnixMilli(conv.UpdatedAt).Format("2006-01-02 15:04")
		meta = append(meta, "Updated: "+ts)
	}
	if len(meta) > 0 {
		b.WriteString(strings.Join(meta, " · "))
		b.WriteString("\n\n---\n\n")
	}

	for _, msg := range conv.Messages {
		roleLabel := "Assistant"
		if msg.Role == "user" {
			roleLabel = "User"
		}
		fmt.Fprintf(&b, "## %s\n\n", roleLabel)

		if len(msg.Attachments) > 0 {
			b.WriteString("Attachments:\n")
			for _, att := range msg.Attachments {
				fmt.Fprintf(&b, "- `%s` (%s, %d bytes)\n", att.Name, att.Kind, att.Size)
			}
			b.WriteString("\n")
		}

		if msg.Error != "" {
			fmt.Fprintf(&b, "> **Error:** %s\n\n", msg.Error)
			continue
		}

		reasoning, body := splitReasoningForExport(msg.Content, msg.Reasoning)
		if reasoning != "" {
			b.WriteString("<details>\n<summary>Thinking</summary>\n\n")
			b.WriteString(reasoning)
			b.WriteString("\n\n</details>\n\n")
		}

		if strings.TrimSpace(body) != "" {
			b.WriteString(body)
			b.WriteString("\n\n")
		}
	}
	return b.String()
}

// FormatConversationJSON serializes the full conversation record with indentation.
func FormatConversationJSON(conv Conversation) ([]byte, error) {
	return json.MarshalIndent(conv, "", "  ")
}

func formatExportHTMLBody(raw string) string {
	var b strings.Builder
	last := 0
	matches := fencedCodeExportRe.FindAllStringSubmatchIndex(raw, -1)
	for _, m := range matches {
		if m[0] > last {
			writeEscapedParagraphs(&b, raw[last:m[0]])
		}
		lang := html.EscapeString(strings.TrimSpace(raw[m[2]:m[3]]))
		code := html.EscapeString(strings.TrimSuffix(raw[m[4]:m[5]], "\n"))
		if lang == "" {
			lang = "text"
		}
		fmt.Fprintf(&b, `<div class="code-card"><div class="code-lang">%s</div><pre><code>%s</code></pre></div>`, lang, code)
		last = m[1]
	}
	if last < len(raw) {
		writeEscapedParagraphs(&b, raw[last:])
	}
	return b.String()
}

func writeEscapedParagraphs(b *strings.Builder, segment string) {
	lines := strings.Split(strings.ReplaceAll(segment, "\r\n", "\n"), "\n")
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fmt.Fprintf(b, "<p>%s</p>", html.EscapeString(line))
	}
}

// FormatConversationHTML generates a standalone, self-contained HTML transcript.
func FormatConversationHTML(conv Conversation, theme string) string {
	mode := "dark"
	if theme == "light" {
		mode = "light"
	}
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "Conversation"
	}

	var msgs strings.Builder
	for _, msg := range conv.Messages {
		cls := "assistant"
		label := "Assistant"
		if msg.Role == "user" {
			cls = "user"
			label = "User"
		}
		fmt.Fprintf(&msgs, `<article class="msg %s"><div class="role">%s</div>`, cls, label)

		if len(msg.Attachments) > 0 {
			msgs.WriteString(`<div class="attachments">`)
			for _, att := range msg.Attachments {
				if att.Kind == "image" && strings.HasPrefix(att.DataURL, "data:image/") {
					fmt.Fprintf(&msgs, `<img class="att-img" src="%s" alt="%s" />`, html.EscapeString(att.DataURL), html.EscapeString(att.Name))
				} else {
					fmt.Fprintf(&msgs, `<span class="att-file">%s (%d B)</span>`, html.EscapeString(att.Name), att.Size)
				}
			}
			msgs.WriteString(`</div>`)
		}

		if msg.Error != "" {
			fmt.Fprintf(&msgs, `<div class="error">%s</div>`, html.EscapeString(msg.Error))
		} else {
			reasoning, body := splitReasoningForExport(msg.Content, msg.Reasoning)
			if reasoning != "" {
				fmt.Fprintf(&msgs, `<details class="think"><summary>Thinking</summary><pre>%s</pre></details>`, html.EscapeString(reasoning))
			}
			if strings.TrimSpace(body) != "" {
				msgs.WriteString(`<div class="content">`)
				msgs.WriteString(formatExportHTMLBody(body))
				msgs.WriteString(`</div>`)
			}
		}
		msgs.WriteString(`</article>`)
	}

	metaLine := ""
	if conv.Model != "" {
		metaLine = fmt.Sprintf(`<span>Model: %s</span>`, html.EscapeString(conv.Model))
	}
	if conv.UpdatedAt > 0 {
		ts := time.UnixMilli(conv.UpdatedAt).Format("2006-01-02 15:04")
		metaLine += fmt.Sprintf(`<span>Updated: %s</span>`, html.EscapeString(ts))
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en" data-theme="%s">
<head>
<meta charset="UTF-8" />
<meta name="viewport" content="width=device-width, initial-scale=1.0" />
<title>%s — BYOK Keychain</title>
<style>
:root,[data-theme="dark"]{--bg:#0d0f14;--card:#161a24;--user:#202940;--code:#0a0c10;--border:#232838;--text:#eceff6;--muted:#98a2b8;--accent:#4d7cff;--danger:#f05d6c;}
[data-theme="light"]{--bg:#f7f8fa;--card:#ffffff;--user:#e8efff;--code:#f0f2f7;--border:#dfe3ec;--text:#141824;--muted:#525d73;--accent:#3b63f6;--danger:#dc3545;}
*{box-sizing:border-box;margin:0;padding:0;}
body{background:var(--bg);color:var(--text);font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;line-height:1.55;padding:32px 16px;}
.wrap{max-width:820px;margin:0 auto;}
header{border-bottom:1px solid var(--border);padding-bottom:16px;margin-bottom:24px;}
header h1{font-size:22px;margin-bottom:6px;}
.meta{display:flex;gap:14px;color:var(--muted);font-size:13px;}
.msg{border:1px solid var(--border);background:var(--card);border-radius:12px;padding:14px 16px;margin-bottom:16px;}
.msg.user{background:var(--user);}
.role{font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:.06em;color:var(--muted);margin-bottom:6px;}
.content p{margin-bottom:8px;white-space:pre-wrap;word-break:break-word;}
.content p:last-child{margin-bottom:0;}
.code-card{margin:10px 0;border:1px solid var(--border);border-radius:8px;background:var(--code);overflow:hidden;}
.code-lang{font-size:11px;color:var(--muted);padding:5px 10px;border-bottom:1px solid var(--border);}
.code-card pre,.think pre{padding:10px 12px;overflow-x:auto;font-family:ui-monospace,Consolas,monospace;font-size:12.5px;white-space:pre-wrap;}
.think{margin-bottom:10px;border:1px solid var(--border);border-radius:8px;padding:6px 10px;}
.think summary{cursor:pointer;font-size:12px;color:var(--muted);font-weight:600;}
.attachments{display:flex;flex-wrap:wrap;gap:8px;margin-bottom:8px;}
.att-img{max-width:220px;max-height:180px;border-radius:8px;border:1px solid var(--border);}
.att-file{font-size:12px;padding:4px 8px;border:1px solid var(--border);border-radius:6px;background:var(--code);}
.error{color:var(--danger);font-size:13px;}
</style>
</head>
<body>
<div class="wrap">
<header><h1>%s</h1><div class="meta">%s</div></header>
%s
</div>
</body>
</html>`, mode, html.EscapeString(title), html.EscapeString(title), metaLine, msgs.String())
}
