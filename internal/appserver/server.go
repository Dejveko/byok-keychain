package appserver

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type sseEvent struct {
	Channel string      `json:"channel"`
	Data    interface{} `json:"data"`
}

// Server serves the embedded frontend over a loopback listener and proxies
// streaming OpenAI-compatible requests while keeping API keys off the network origin.
type Server struct {
	store         *Store
	uiFS          fs.FS
	token         string
	httpSrv       *http.Server
	addr          string
	onThemeChange func(theme string)

	streamsMu     sync.Mutex
	activeStreams map[string]context.CancelFunc

	approvalsMu      sync.Mutex
	pendingApprovals map[string]chan ToolApprovalDecision

	orchMu           sync.Mutex
	pendingOrchPlans map[string]chan OrchApprovalDecision

	subsMu      sync.Mutex
	subscribers map[chan sseEvent]struct{}
}

func NewServer(store *Store, uiFS fs.FS, onThemeChange func(string)) (*Server, error) {
	tokBytes := make([]byte, 32)
	if _, err := rand.Read(tokBytes); err != nil {
		return nil, err
	}
	s := &Server{
		store:            store,
		uiFS:             uiFS,
		token:            hex.EncodeToString(tokBytes),
		onThemeChange:    onThemeChange,
		activeStreams:    make(map[string]context.CancelFunc),
		pendingApprovals: make(map[string]chan ToolApprovalDecision),
		pendingOrchPlans: make(map[string]chan OrchApprovalDecision),
		subscribers:      make(map[chan sseEvent]struct{}),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleUI)
	mux.HandleFunc("/api/events", s.handleSSE)
	mux.HandleFunc("/api/settings", s.requireAuth(s.handleSettings))
	mux.HandleFunc("/api/providers/models", s.requireAuth(s.handleFetchModels))
	mux.HandleFunc("/api/conversations", s.requireAuth(s.handleConversations))
	mux.HandleFunc("/api/conversations/export", s.requireAuth(s.handleExportConversation))
	mux.HandleFunc("/api/skills", s.requireAuth(s.handleSkills))
	mux.HandleFunc("/api/workspace/pick", s.requireAuth(s.handleWorkspacePick))
	mux.HandleFunc("/api/agent/approve", s.requireAuth(s.handleAgentApprove))
	mux.HandleFunc("/api/orchestrator/approve", s.requireAuth(s.handleOrchApprove))
	mux.HandleFunc("/api/chat/send", s.requireAuth(s.handleChatSend))
	mux.HandleFunc("/api/chat/stop", s.requireAuth(s.handleChatStop))
	mux.HandleFunc("/api/external", s.requireAuth(s.handleOpenExternal))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s.addr = "http://" + ln.Addr().String()
	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = s.httpSrv.Serve(ln)
	}()

	return s, nil
}

func (s *Server) URL() string {
	return s.addr
}

func (s *Server) Token() string {
	return s.token
}

func (s *Server) Shutdown() {
	s.streamsMu.Lock()
	for id, cancel := range s.activeStreams {
		cancel()
		delete(s.activeStreams, id)
	}
	s.streamsMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.httpSrv.Shutdown(ctx)
}

func (s *Server) validToken(candidate string) bool {
	if len(candidate) != len(s.token) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(s.token)) == 1
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get("X-App-Token")
		if !s.validToken(tok) {
			writeError(w, http.StatusForbidden, "Forbidden")
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) broadcast(channel string, data interface{}) {
	evt := sseEvent{Channel: channel, Data: data}
	s.subsMu.Lock()
	defer s.subsMu.Unlock()
	for ch := range s.subscribers {
		select {
		case ch <- evt:
		default:
		}
	}
}

func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) {
	cleanPath := strings.TrimPrefix(r.URL.Path, "/")
	if cleanPath == "" || cleanPath == "index.html" {
		raw, err := fs.ReadFile(s.uiFS, "index.html")
		if err != nil {
			http.Error(w, "UI missing", http.StatusInternalServerError)
			return
		}
		injected := strings.Replace(
			string(raw),
			"<!--APP_TOKEN-->",
			`<meta name="app-token" content="`+s.token+`" />`,
			1,
		)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, injected)
		return
	}

	data, err := fs.ReadFile(s.uiFS, cleanPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	switch strings.ToLower(filepath.Ext(cleanPath)) {
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".js":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	if !s.validToken(r.URL.Query().Get("token")) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan sseEvent, 256)
	s.subsMu.Lock()
	s.subscribers[ch] = struct{}{}
	s.subsMu.Unlock()

	defer func() {
		s.subsMu.Lock()
		delete(s.subscribers, ch)
		s.subsMu.Unlock()
	}()

	_, _ = io.WriteString(w, ": connected\n\n")
	flusher.Flush()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case evt := <-ch:
			payload, err := json.Marshal(evt)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
			flusher.Flush()
		}
	}
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.store.LoadSettings())
	case http.MethodPost:
		var next Settings
		if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid settings payload")
			return
		}
		saved, err := s.store.SaveSettings(next)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.onThemeChange != nil {
			s.onThemeChange(saved.Theme)
		}
		writeJSON(w, http.StatusOK, saved)
	default:
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (s *Server) handleFetchModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		BaseURL string `json:"baseUrl"`
		APIKey  string `json:"apiKey"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request")
		return
	}
	cleanURL := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	if cleanURL == "" {
		writeError(w, http.StatusBadRequest, "Base URL is required.")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, cleanURL+"/models", nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	httpReq.Header.Set("Accept", "application/json")
	if key := strings.TrimSpace(req.APIKey); key != "" {
		httpReq.Header.Set("Authorization", "Bearer "+key)
	}

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		preview := strings.TrimSpace(string(bodyBytes))
		if len(preview) > 200 {
			preview = preview[:200]
		}
		if preview == "" {
			preview = resp.Status
		}
		writeError(w, http.StatusBadGateway, fmt.Sprintf("HTTP %d: %s", resp.StatusCode, preview))
		return
	}

	var parsed struct {
		Data   []json.RawMessage `json:"data"`
		Models []json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		writeError(w, http.StatusBadGateway, "Invalid JSON from /models endpoint")
		return
	}

	items := parsed.Data
	if len(items) == 0 {
		items = parsed.Models
	}

	seen := make(map[string]struct{})
	ids := make([]string, 0, len(items))
	for _, raw := range items {
		var str string
		if json.Unmarshal(raw, &str) == nil && str != "" {
			if _, exists := seen[str]; !exists {
				seen[str] = struct{}{}
				ids = append(ids, str)
			}
			continue
		}
		var obj struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if json.Unmarshal(raw, &obj) == nil {
			val := strings.TrimSpace(obj.ID)
			if val == "" {
				val = strings.TrimSpace(obj.Name)
			}
			if val != "" {
				if _, exists := seen[val]; !exists {
					seen[val] = struct{}{}
					ids = append(ids, val)
				}
			}
		}
	}
	sort.Strings(ids)
	writeJSON(w, http.StatusOK, ids)
}

func (s *Server) handleConversations(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.store.ListConversations())
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 64*1024*1024)
		var conv Conversation
		if err := json.NewDecoder(r.Body).Decode(&conv); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid conversation payload")
			return
		}
		saved, err := s.store.SaveConversation(conv)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, saved)
	case http.MethodDelete:
		if r.URL.Query().Get("all") == "1" {
			if err := s.store.ClearConversations(); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, true)
			return
		}
		id := r.URL.Query().Get("id")
		if err := s.store.DeleteConversation(id); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, true)
	default:
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (s *Server) handleExportConversation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		ID     string `json:"id"`
		Format string `json:"format"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid export request")
		return
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format != "md" && format != "json" && format != "html" {
		format = "md"
	}

	var found *Conversation
	list := s.store.ListConversations()
	for i := range list {
		if list[i].ID == req.ID {
			found = &list[i]
			break
		}
	}
	if found == nil {
		writeError(w, http.StatusNotFound, "Conversation not found")
		return
	}

	var content []byte
	var filterLabel, filterPattern, mimeType string
	switch format {
	case "json":
		raw, err := FormatConversationJSON(*found)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		content = raw
		filterLabel, filterPattern, mimeType = "JSON Files (*.json)", "*.json", "application/json"
	case "html":
		settings := s.store.LoadSettings()
		content = []byte(FormatConversationHTML(*found, settings.Theme))
		filterLabel, filterPattern, mimeType = "HTML Files (*.html)", "*.html", "text/html"
	default:
		content = []byte(FormatConversationMarkdown(*found))
		filterLabel, filterPattern, mimeType = "Markdown Files (*.md)", "*.md", "text/markdown"
	}

	filename := SafeExportFilename(found.Title, format)
	chosen, cancelled, err := SaveFileDialog(filename, filterLabel, filterPattern)
	if cancelled {
		writeJSON(w, http.StatusOK, map[string]interface{}{"saved": false, "cancelled": true})
		return
	}
	if errors.Is(err, errDialogUnavailable) {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"saved":           false,
			"filename":        filename,
			"mimeType":        mimeType,
			"fallbackContent": string(content),
		})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if err := osWriteFile(chosen, content); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"saved":    true,
		"path":     chosen,
		"filename": filepath.Base(chosen),
	})
}

func osWriteFile(path string, data []byte) error {
	return writeBytesAtomic(path, data)
}

func (s *Server) handleSkills(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		skills, err := s.store.ListSkills()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, skills)
	case http.MethodPost:
		var sk Skill
		if err := json.NewDecoder(r.Body).Decode(&sk); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid skill payload")
			return
		}
		saved, err := s.store.SaveSkill(sk)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, saved)
	case http.MethodDelete:
		id := r.URL.Query().Get("id")
		if err := s.store.DeleteSkill(id); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, true)
	default:
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (s *Server) handleOpenExternal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid payload")
		return
	}
	u, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		writeError(w, http.StatusBadRequest, "Only http/https URLs are allowed")
		return
	}

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u.String())
	} else if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", u.String())
	} else {
		cmd = exec.Command("xdg-open", u.String())
	}
	_ = cmd.Start()
	writeJSON(w, http.StatusOK, true)
}

var localHostRe = regexp.MustCompile(`(?i)^https?://(localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\])(:\d+)?`)

type chatSendPayload struct {
	StreamID      string        `json:"streamId"`
	ProviderID    string        `json:"providerId"`
	Model         string        `json:"model"`
	Messages      []ChatMessage `json:"messages"`
	SkillIDs      []string      `json:"skillIds,omitempty"`
	Mode          string        `json:"mode,omitempty"`
	WorkspacePath string        `json:"workspacePath,omitempty"`
	Orchestrate   bool          `json:"orchestrate,omitempty"`
}

// BuildAPIMessages converts stored chat history into the OpenAI Chat Completions wire format.
// Messages without images keep a string `content` field so text-only endpoints remain compatible,
// while messages containing images switch to a multimodal content-part array (`image_url`).
func BuildAPIMessages(systemPrompt string, messages []ChatMessage) []map[string]interface{} {
	apiMsgs := make([]map[string]interface{}, 0, len(messages)+1)
	if trimmed := strings.TrimSpace(systemPrompt); trimmed != "" {
		apiMsgs = append(apiMsgs, map[string]interface{}{
			"role":    "system",
			"content": trimmed,
		})
	}

	for _, m := range messages {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		if m.Role == "assistant" || len(m.Attachments) == 0 {
			apiMsgs = append(apiMsgs, map[string]interface{}{
				"role":    m.Role,
				"content": m.Content,
			})
			continue
		}

		// User message with attachments
		var textParts []string
		if strings.TrimSpace(m.Content) != "" {
			textParts = append(textParts, m.Content)
		}

		var imageURLs []string
		for _, att := range m.Attachments {
			if att.Kind == "image" && strings.HasPrefix(att.DataURL, "data:image/") {
				imageURLs = append(imageURLs, att.DataURL)
			} else if att.Kind == "file" {
				ext := strings.TrimPrefix(filepath.Ext(att.Name), ".")
				if att.TextContent != "" {
					textParts = append(textParts, fmt.Sprintf("[Attached file: %s]\n```%s\n%s\n```", att.Name, ext, att.TextContent))
				} else {
					textParts = append(textParts, fmt.Sprintf("[Attached binary file: %s (%s, %d bytes)]", att.Name, att.MimeType, att.Size))
				}
			}
		}

		combinedText := strings.Join(textParts, "\n\n")
		if len(imageURLs) == 0 {
			apiMsgs = append(apiMsgs, map[string]interface{}{
				"role":    "user",
				"content": combinedText,
			})
			continue
		}

		parts := make([]map[string]interface{}, 0, len(imageURLs)+1)
		if combinedText != "" {
			parts = append(parts, map[string]interface{}{
				"type": "text",
				"text": combinedText,
			})
		}
		for _, imgURL := range imageURLs {
			parts = append(parts, map[string]interface{}{
				"type": "image_url",
				"image_url": map[string]string{
					"url": imgURL,
				},
			})
		}
		apiMsgs = append(apiMsgs, map[string]interface{}{
			"role":    "user",
			"content": parts,
		})
	}

	return apiMsgs
}

func (s *Server) handleChatStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		StreamID string `json:"streamId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	s.streamsMu.Lock()
	cancel, ok := s.activeStreams[req.StreamID]
	if ok {
		delete(s.activeStreams, req.StreamID)
	}
	s.streamsMu.Unlock()

	if ok {
		cancel()
		writeJSON(w, http.StatusOK, true)
		return
	}
	writeJSON(w, http.StatusOK, false)
}

func (s *Server) handleChatSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024*1024)
	var payload chatSendPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid chat payload")
		return
	}

	settings := s.store.LoadSettings()
	var provider *Provider
	for i := range settings.Providers {
		if settings.Providers[i].ID == payload.ProviderID {
			provider = &settings.Providers[i]
			break
		}
	}
	if provider == nil {
		writeError(w, http.StatusBadRequest, "Selected provider not found. Open Settings to configure a key.")
		return
	}

	baseURL := strings.TrimRight(strings.TrimSpace(provider.BaseURL), "/")
	if baseURL == "" {
		writeError(w, http.StatusBadRequest, fmt.Sprintf(`Provider "%s" has no Base URL configured.`, provider.Name))
		return
	}

	isLocal := localHostRe.MatchString(baseURL)
	if provider.APIKey == "" && !isLocal {
		writeError(w, http.StatusBadRequest, fmt.Sprintf(`No API key set for "%s". Open Keys & Settings to add your key.`, provider.Name))
		return
	}

	activeSkills := s.store.GetSkillsByIDs(payload.SkillIDs)
	sysPrompt := composeSystemPrompt(settings.SystemPrompt, activeSkills)
	mode := strings.ToLower(strings.TrimSpace(payload.Mode))
	if mode != "plan" && mode != "ask" && mode != "auto" {
		mode = "chat"
	}
	workspacePath := strings.TrimSpace(payload.WorkspacePath)
	if workspacePath == "" {
		workspacePath = strings.TrimSpace(settings.WorkspacePath)
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.streamsMu.Lock()
	s.activeStreams[payload.StreamID] = cancel
	s.streamsMu.Unlock()

	if payload.Orchestrate {
		provCopy := *provider
		go s.runOrchestrator(ctx, payload.StreamID, provCopy, payload.Model, sysPrompt, settings.Temperature, mode, workspacePath, settings, payload.Messages)
	} else if mode == "chat" {
		apiMsgs := BuildAPIMessages(sysPrompt, payload.Messages)
		reqBody := map[string]interface{}{
			"model":    payload.Model,
			"messages": apiMsgs,
			"stream":   true,
		}
		if !strings.Contains(strings.ToLower(payload.Model), "reasoner") {
			reqBody["temperature"] = settings.Temperature
		}
		encodedBody, err := json.Marshal(reqBody)
		if err != nil {
			cancel()
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		go s.runStream(ctx, payload.StreamID, baseURL, provider.APIKey, encodedBody)
	} else {
		provCopy := *provider
		go s.runAgentLoop(ctx, payload.StreamID, provCopy, payload.Model, sysPrompt, settings.Temperature, mode, workspacePath, payload.Messages)
	}

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// runStream forwards an upstream `/chat/completions` response and broadcasts SSE deltas to the UI.
func (s *Server) runStream(ctx context.Context, streamID, baseURL, apiKey string, encodedBody []byte) {
	defer func() {
		s.streamsMu.Lock()
		delete(s.activeStreams, streamID)
		s.streamsMu.Unlock()
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(encodedBody))
	if err != nil {
		s.broadcast("chat:error", map[string]interface{}{
			"streamId": streamID,
			"error":    err.Error(),
		})
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			s.broadcast("chat:done", map[string]interface{}{
				"streamId": streamID,
				"aborted":  true,
				"usage":    nil,
			})
			return
		}
		s.broadcast("chat:error", map[string]interface{}{
			"streamId": streamID,
			"error":    err.Error(),
		})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		errText := strings.TrimSpace(string(errBytes))
		errMsg := fmt.Sprintf("HTTP %d: %s", resp.StatusCode, resp.Status)
		var parsedErr struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(errBytes, &parsedErr) == nil && parsedErr.Error.Message != "" {
			errMsg = parsedErr.Error.Message
		} else if errText != "" {
			if len(errText) > 300 {
				errText = errText[:300]
			}
			errMsg = errMsg + " — " + errText
		}
		s.broadcast("chat:error", map[string]interface{}{
			"streamId": streamID,
			"error":    errMsg,
		})
		return
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") {
		rawJSON, _ := io.ReadAll(resp.Body)
		var nonStream struct {
			Choices []struct {
				Message struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"message"`
			} `json:"choices"`
			Usage interface{} `json:"usage"`
		}
		if json.Unmarshal(rawJSON, &nonStream) == nil && len(nonStream.Choices) > 0 {
			choice := nonStream.Choices[0].Message
			if choice.ReasoningContent != "" {
				s.broadcast("chat:chunk", map[string]interface{}{
					"streamId":       streamID,
					"reasoningDelta": choice.ReasoningContent,
				})
			}
			if choice.Content != "" {
				s.broadcast("chat:chunk", map[string]interface{}{
					"streamId":     streamID,
					"contentDelta": choice.Content,
				})
			}
		}
		s.broadcast("chat:done", map[string]interface{}{
			"streamId": streamID,
			"usage":    nonStream.Usage,
		})
		return
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var usage interface{}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
			continue
		}
		dataStr := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if dataStr == "[DONE]" {
			continue
		}

		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
				} `json:"delta"`
			} `json:"choices"`
			Usage interface{} `json:"usage"`
		}
		if json.Unmarshal([]byte(dataStr), &chunk) != nil {
			continue
		}
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		d := chunk.Choices[0].Delta
		reasoning := d.ReasoningContent
		if reasoning == "" {
			reasoning = d.Reasoning
		}
		if d.Content != "" || reasoning != "" {
			s.broadcast("chat:chunk", map[string]interface{}{
				"streamId":       streamID,
				"contentDelta":   d.Content,
				"reasoningDelta": reasoning,
			})
		}
	}

	if errors.Is(ctx.Err(), context.Canceled) {
		s.broadcast("chat:done", map[string]interface{}{
			"streamId": streamID,
			"aborted":  true,
			"usage":    nil,
		})
		return
	}

	s.broadcast("chat:done", map[string]interface{}{
		"streamId": streamID,
		"usage":    usage,
	})
}
