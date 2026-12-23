package appserver

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// Provider holds connection details, model list, and attachment flags for an OpenAI-compatible endpoint.
type Provider struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	BaseURL     string   `json:"baseUrl"`
	APIKey      string   `json:"apiKey"`
	Models      []string `json:"models"`
	AllowImages bool     `json:"allowImages"`
	AllowFiles  bool     `json:"allowFiles"`
}

type storedProvider struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	BaseURL     string   `json:"baseUrl"`
	APIKey      string   `json:"apiKey"`
	Models      []string `json:"models"`
	AllowImages *bool    `json:"allowImages,omitempty"`
	AllowFiles  *bool    `json:"allowFiles,omitempty"`
}

type Settings struct {
	Theme                   string     `json:"theme"`
	ActiveProviderID        string     `json:"activeProviderId"`
	ActiveModel             string     `json:"activeModel"`
	SystemPrompt            string     `json:"systemPrompt"`
	Temperature             float64    `json:"temperature"`
	AgentMode               string     `json:"agentMode"`
	WorkspacePath           string     `json:"workspacePath"`
	AutoApproveOrchestrator bool       `json:"autoApproveOrchestrator"`
	MaxParallelBots         int        `json:"maxParallelBots"`
	Providers               []Provider `json:"providers"`
}

type storedSettings struct {
	Theme                   string           `json:"theme"`
	ActiveProviderID        string           `json:"activeProviderId"`
	ActiveModel             string           `json:"activeModel"`
	SystemPrompt            string           `json:"systemPrompt"`
	Temperature             *float64         `json:"temperature"`
	AgentMode               string           `json:"agentMode,omitempty"`
	WorkspacePath           string           `json:"workspacePath,omitempty"`
	AutoApproveOrchestrator *bool            `json:"autoApproveOrchestrator,omitempty"`
	MaxParallelBots         *int             `json:"maxParallelBots,omitempty"`
	Providers               []storedProvider `json:"providers"`
}

// ToolStep records a workspace tool invocation shown inside assistant messages.
type ToolStep struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Output  string `json:"output,omitempty"`
	Status  string `json:"status"` // "running" | "done" | "error" | "denied"
}

type Attachment struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // "image" | "file"
	Name        string `json:"name"`
	MimeType    string `json:"mimeType"`
	Size        int64  `json:"size"`
	DataURL     string `json:"dataUrl,omitempty"`
	TextContent string `json:"textContent,omitempty"`
}

type ChatMessage struct {
	Role        string                 `json:"role"`
	Content     string                 `json:"content"`
	Reasoning   string                 `json:"reasoning,omitempty"`
	Error       string                 `json:"error,omitempty"`
	Timestamp   int64                  `json:"timestamp,omitempty"`
	Usage       map[string]interface{} `json:"usage,omitempty"`
	Attachments   []Attachment         `json:"attachments,omitempty"`
	ToolSteps     []ToolStep           `json:"toolSteps,omitempty"`
	Orchestration *OrchestrationRecord `json:"orchestration,omitempty"`
}

type Conversation struct {
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	CreatedAt  int64         `json:"createdAt"`
	UpdatedAt  int64         `json:"updatedAt"`
	ProviderID string        `json:"providerId"`
	Model      string        `json:"model"`
	Messages   []ChatMessage `json:"messages"`
}

type Store struct {
	mu      sync.Mutex
	dataDir string
}

func NewStore(dataDir string) *Store {
	if dataDir == "" {
		dataDir = DefaultDataDir()
		migrateLegacyDataDir(dataDir)
	}
	return &Store{dataDir: dataDir}
}

func (s *Store) DataDir() string {
	return s.dataDir
}

// DefaultDataDir resolves the per-user app config folder (%APPDATA%\byok-keychain on Windows,
// ~/.config/byok-keychain on Linux).
func DefaultDataDir() string {
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			return filepath.Join(appData, "byok-keychain")
		}
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, "byok-keychain")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".byok-keychain")
}

// migrateLegacyDataDir copies saved settings, keys, and chat history from the
// earlier deepseek-byok data folder on first launch under the new app name.
func migrateLegacyDataDir(targetDir string) {
	if _, err := os.Stat(filepath.Join(targetDir, "settings.json")); err == nil {
		return
	}
	legacyDir := filepath.Join(filepath.Dir(targetDir), "deepseek-byok")
	if filepath.Base(targetDir) == ".byok-keychain" {
		legacyDir = filepath.Join(filepath.Dir(targetDir), ".deepseek-byok")
	}
	if _, err := os.Stat(legacyDir); err != nil {
		return
	}
	_ = os.MkdirAll(targetDir, 0o755)
	for _, name := range []string{"settings.json", "conversations.json", ".keyfile", "Local State"} {
		src := filepath.Join(legacyDir, name)
		dst := filepath.Join(targetDir, name)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if data, err := os.ReadFile(src); err == nil {
			_ = os.WriteFile(dst, data, 0o600)
		}
	}
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func DefaultSettings() Settings {
	return Settings{
		Theme:                   "dark",
		ActiveProviderID:        "deepseek-official",
		ActiveModel:             "deepseek-chat",
		SystemPrompt:            "",
		Temperature:             1.0,
		AgentMode:               "chat",
		WorkspacePath:           "",
		AutoApproveOrchestrator: false,
		MaxParallelBots:         3,
		Providers: []Provider{
			{
				ID:          "deepseek-official",
				Name:        "DeepSeek Official",
				BaseURL:     "https://api.deepseek.com/v1",
				APIKey:      "",
				Models:      []string{"deepseek-chat", "deepseek-reasoner"},
				AllowImages: false,
				AllowFiles:  true,
			},
			{
				ID:          "local-ollama",
				Name:        "Local Ollama",
				BaseURL:     "http://127.0.0.1:11434/v1",
				APIKey:      "",
				Models:      []string{"deepseek-r1:8b"},
				AllowImages: false,
				AllowFiles:  true,
			},
		},
	}
}

func inferDefaultImages(baseURL string) bool {
	lower := strings.ToLower(baseURL)
	return strings.Contains(lower, "openrouter.ai") ||
		strings.Contains(lower, "api.openai.com") ||
		strings.Contains(lower, "generativelanguage.googleapis.com")
}

// writeBytesAtomic writes raw bytes to a sibling .tmp file and renames it into place.
func writeBytesAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// writeJSONAtomic writes to a sibling .tmp file and renames it into place to avoid partial writes.
func writeJSONAtomic(path string, v interface{}) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) LoadSettings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadSettingsUnlocked()
}

func (s *Store) loadSettingsUnlocked() Settings {
	defaults := DefaultSettings()
	path := filepath.Join(s.dataDir, "settings.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return defaults
	}

	var stored storedSettings
	if err := json.Unmarshal(raw, &stored); err != nil {
		return defaults
	}

	out := defaults
	if stored.Theme == "light" {
		out.Theme = "light"
	} else {
		out.Theme = "dark"
	}
	if stored.ActiveProviderID != "" {
		out.ActiveProviderID = stored.ActiveProviderID
	}
	if stored.ActiveModel != "" {
		out.ActiveModel = stored.ActiveModel
	}
	out.SystemPrompt = stored.SystemPrompt
	if stored.Temperature != nil && !math.IsNaN(*stored.Temperature) && !math.IsInf(*stored.Temperature, 0) {
		out.Temperature = math.Min(2.0, math.Max(0.0, *stored.Temperature))
	}
	switch strings.ToLower(strings.TrimSpace(stored.AgentMode)) {
	case "plan", "ask", "auto":
		out.AgentMode = strings.ToLower(strings.TrimSpace(stored.AgentMode))
	default:
		out.AgentMode = "chat"
	}
	out.WorkspacePath = strings.TrimSpace(stored.WorkspacePath)
	if stored.AutoApproveOrchestrator != nil {
		out.AutoApproveOrchestrator = *stored.AutoApproveOrchestrator
	}
	if stored.MaxParallelBots != nil && *stored.MaxParallelBots >= 1 {
		out.MaxParallelBots = minInt(6, *stored.MaxParallelBots)
	}

	if len(stored.Providers) > 0 {
		providers := make([]Provider, 0, len(stored.Providers))
		for _, p := range stored.Providers {
			id := strings.TrimSpace(p.ID)
			if id == "" {
				id = newUUID()
			}
			name := strings.TrimSpace(p.Name)
			if name == "" {
				name = "Custom Provider"
			}
			baseURL := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
			models := make([]string, 0, len(p.Models))
			for _, m := range p.Models {
				if trimmed := strings.TrimSpace(m); trimmed != "" {
					models = append(models, trimmed)
				}
			}
			if len(models) == 0 {
				models = []string{"deepseek-chat"}
			}
			allowImages := inferDefaultImages(baseURL)
			if p.AllowImages != nil {
				allowImages = *p.AllowImages
			}
			allowFiles := true
			if p.AllowFiles != nil {
				allowFiles = *p.AllowFiles
			}
			providers = append(providers, Provider{
				ID:          id,
				Name:        name,
				BaseURL:     baseURL,
				APIKey:      DecryptKey(s.dataDir, p.APIKey),
				Models:      models,
				AllowImages: allowImages,
				AllowFiles:  allowFiles,
			})
		}
		out.Providers = providers
	}

	foundActive := false
	for _, p := range out.Providers {
		if p.ID == out.ActiveProviderID {
			foundActive = true
			break
		}
	}
	if !foundActive && len(out.Providers) > 0 {
		out.ActiveProviderID = out.Providers[0].ID
	}

	return out
}

func (s *Store) SaveSettings(next Settings) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	theme := "dark"
	if next.Theme == "light" {
		theme = "light"
	}
	temp := next.Temperature
	if math.IsNaN(temp) || math.IsInf(temp, 0) {
		temp = 1.0
	}
	temp = math.Min(2.0, math.Max(0.0, temp))

	storedProvs := make([]storedProvider, 0, len(next.Providers))
	for _, p := range next.Providers {
		id := strings.TrimSpace(p.ID)
		if id == "" {
			id = newUUID()
		}
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = "Custom Provider"
		}
		baseURL := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
		models := make([]string, 0, len(p.Models))
		for _, m := range p.Models {
			if trimmed := strings.TrimSpace(m); trimmed != "" {
				models = append(models, trimmed)
			}
		}
		allowImg := p.AllowImages
		allowFl := p.AllowFiles
		storedProvs = append(storedProvs, storedProvider{
			ID:          id,
			Name:        name,
			BaseURL:     baseURL,
			APIKey:      EncryptKey(s.dataDir, strings.TrimSpace(p.APIKey)),
			Models:      models,
			AllowImages: &allowImg,
			AllowFiles:  &allowFl,
		})
	}

	agentMode := strings.ToLower(strings.TrimSpace(next.AgentMode))
	if agentMode != "plan" && agentMode != "ask" && agentMode != "auto" {
		agentMode = "chat"
	}
	autoOrch := next.AutoApproveOrchestrator
	maxBots := next.MaxParallelBots
	if maxBots < 1 {
		maxBots = 3
	}
	if maxBots > 6 {
		maxBots = 6
	}

	toWrite := storedSettings{
		Theme:                   theme,
		ActiveProviderID:        strings.TrimSpace(next.ActiveProviderID),
		ActiveModel:             strings.TrimSpace(next.ActiveModel),
		SystemPrompt:            next.SystemPrompt,
		Temperature:             &temp,
		AgentMode:               agentMode,
		WorkspacePath:           strings.TrimSpace(next.WorkspacePath),
		AutoApproveOrchestrator: &autoOrch,
		MaxParallelBots:         &maxBots,
		Providers:               storedProvs,
	}

	path := filepath.Join(s.dataDir, "settings.json")
	if err := writeJSONAtomic(path, toWrite); err != nil {
		return Settings{}, err
	}
	return s.loadSettingsUnlocked(), nil
}

func (s *Store) ListConversations() []Conversation {
	s.mu.Lock()
	defer s.mu.Unlock()

	list := s.loadConversationsUnlocked()
	sort.Slice(list, func(i, j int) bool {
		return list[i].UpdatedAt > list[j].UpdatedAt
	})
	return list
}

func (s *Store) loadConversationsUnlocked() []Conversation {
	path := filepath.Join(s.dataDir, "conversations.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return []Conversation{}
	}
	var list []Conversation
	if err := json.Unmarshal(raw, &list); err != nil || list == nil {
		return []Conversation{}
	}
	return list
}

func (s *Store) SaveConversation(conv Conversation) (Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	list := s.loadConversationsUnlocked()
	replaced := false
	for i := range list {
		if list[i].ID == conv.ID {
			list[i] = conv
			replaced = true
			break
		}
	}
	if !replaced {
		list = append([]Conversation{conv}, list...)
	}
	path := filepath.Join(s.dataDir, "conversations.json")
	if err := writeJSONAtomic(path, list); err != nil {
		return Conversation{}, err
	}
	return conv, nil
}

func (s *Store) DeleteConversation(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	list := s.loadConversationsUnlocked()
	filtered := make([]Conversation, 0, len(list))
	for _, c := range list {
		if c.ID != id {
			filtered = append(filtered, c)
		}
	}
	path := filepath.Join(s.dataDir, "conversations.json")
	return writeJSONAtomic(path, filtered)
}

func (s *Store) ClearConversations() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := filepath.Join(s.dataDir, "conversations.json")
	return writeJSONAtomic(path, []Conversation{})
}
