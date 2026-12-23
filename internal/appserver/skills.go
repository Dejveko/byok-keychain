package appserver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Skill defines a reusable prompt preset stored as a Markdown file with frontmatter.
type Skill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	DefaultMode string `json:"defaultMode,omitempty"`
	Prompt      string `json:"prompt"`
}

var (
	nonSlugRe    = regexp.MustCompile(`[^a-z0-9]+`)
	multiDashRe  = regexp.MustCompile(`-+`)
	errInvalidID = errors.New("invalid skill id")
)

// SlugifySkillID normalizes a skill name or id into a safe lowercase filename stem.
func SlugifySkillID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || strings.Contains(s, "..") || strings.ContainsAny(s, `/\`) {
		return ""
	}
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = multiDashRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-")
	}
	return s
}

func (s *Store) skillsDir() string {
	return filepath.Join(s.dataDir, "skills")
}

func starterSkills() []Skill {
	return []Skill{
		{
			ID:          "code-reviewer",
			Name:        "Code Reviewer",
			Description: "Inspect code for bugs, edge cases, security issues, and maintainability.",
			Prompt:      "Review the provided code carefully. Lead with concrete bugs, edge cases, or security flaws sorted by severity, citing exact lines or functions. Keep suggestions minimal and practical.",
		},
		{
			ID:          "architecture-planner",
			Name:        "Architecture Planner",
			Description: "Break a feature into clear milestones, file changes, and trade-offs.",
			DefaultMode: "plan",
			Prompt:      "Produce a concise, actionable implementation plan. List affected files, key interfaces, edge cases, trade-offs, and a clear verification checklist before any code is written.",
		},
		{
			ID:          "research-synthesizer",
			Name:        "Research Synthesizer",
			Description: "Compare options and organize findings into crisp takeaways.",
			Prompt:      "Organize the answer clearly with a short executive summary, a structured comparison table where useful, pros/cons, uncertainties, and a concrete recommendation.",
		},
		{
			ID:          "html-ui-builder",
			Name:        "HTML UI Prototyper",
			Description: "Generate self-contained single-file HTML/CSS/JS interfaces.",
			Prompt:      "Respond with a clean, self-contained HTML document (inline CSS and JS, responsive layout, zero external build step) inside an ```html code fence so it can be previewed immediately.",
		},
	}
}

func parseSkillMarkdown(id, raw string) Skill {
	sk := Skill{ID: id, Name: id}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")

	if strings.HasPrefix(normalized, "---\n") {
		rest := normalized[4:]
		if endIdx := strings.Index(rest, "\n---\n"); endIdx != -1 {
			fm := rest[:endIdx]
			sk.Prompt = strings.TrimSpace(rest[endIdx+5:])
			for _, line := range strings.Split(fm, "\n") {
				idx := strings.Index(line, ":")
				if idx == -1 {
					continue
				}
				key := strings.TrimSpace(strings.ToLower(line[:idx]))
				val := strings.Trim(strings.TrimSpace(line[idx+1:]), `"'`)
				switch key {
				case "name":
					if val != "" {
						sk.Name = val
					}
				case "description":
					sk.Description = val
				case "defaultmode":
					sk.DefaultMode = val
				}
			}
			return sk
		}
	}

	sk.Prompt = strings.TrimSpace(normalized)
	return sk
}

func formatSkillMarkdown(sk Skill) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\n", strings.ReplaceAll(sk.Name, "\n", " "))
	if sk.Description != "" {
		fmt.Fprintf(&b, "description: %s\n", strings.ReplaceAll(sk.Description, "\n", " "))
	}
	if sk.DefaultMode != "" {
		fmt.Fprintf(&b, "defaultMode: %s\n", sk.DefaultMode)
	}
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimSpace(sk.Prompt))
	b.WriteString("\n")
	return b.String()
}

// ensureStarterSkillsUnlocked seeds starter skill files once, guarded by a .seeded marker
// so deleted defaults are not recreated on later launches.
func (s *Store) ensureStarterSkillsUnlocked() error {
	dir := s.skillsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	marker := filepath.Join(dir, ".seeded")
	if _, err := os.Stat(marker); err == nil {
		return nil
	}
	for _, sk := range starterSkills() {
		p := filepath.Join(dir, sk.ID+".md")
		if _, err := os.Stat(p); err != nil {
			_ = writeBytesAtomic(p, []byte(formatSkillMarkdown(sk)))
		}
	}
	return os.WriteFile(marker, []byte("1\n"), 0o644)
}

// ListSkills returns all saved skills sorted alphabetically by name.
func (s *Store) ListSkills() ([]Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listSkillsUnlocked()
}

func (s *Store) listSkillsUnlocked() ([]Skill, error) {
	if err := s.ensureStarterSkillsUnlocked(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.skillsDir())
	if err != nil {
		return []Skill{}, err
	}
	skills := make([]Skill, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		raw, err := os.ReadFile(filepath.Join(s.skillsDir(), e.Name()))
		if err != nil {
			continue
		}
		skills = append(skills, parseSkillMarkdown(id, string(raw)))
	}
	sort.Slice(skills, func(i, j int) bool {
		return strings.ToLower(skills[i].Name) < strings.ToLower(skills[j].Name)
	})
	return skills, nil
}

// SaveSkill validates and writes a skill Markdown file under the user's skills directory.
func (s *Store) SaveSkill(sk Skill) (Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureStarterSkillsUnlocked(); err != nil {
		return Skill{}, err
	}

	rawID := strings.TrimSpace(sk.ID)
	if rawID == "" {
		rawID = sk.Name
	}
	id := SlugifySkillID(rawID)
	if id == "" {
		return Skill{}, errInvalidID
	}

	name := strings.TrimSpace(sk.Name)
	if name == "" {
		name = id
	}
	mode := strings.ToLower(strings.TrimSpace(sk.DefaultMode))
	if mode != "plan" && mode != "ask" && mode != "auto" && mode != "chat" {
		mode = ""
	}

	clean := Skill{
		ID:          id,
		Name:        name,
		Description: strings.TrimSpace(sk.Description),
		DefaultMode: mode,
		Prompt:      strings.TrimSpace(sk.Prompt),
	}
	target := filepath.Join(s.skillsDir(), id+".md")
	if err := writeBytesAtomic(target, []byte(formatSkillMarkdown(clean))); err != nil {
		return Skill{}, err
	}
	return clean, nil
}

// DeleteSkill removes a skill file by ID.
func (s *Store) DeleteSkill(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureStarterSkillsUnlocked(); err != nil {
		return err
	}
	cleanID := SlugifySkillID(id)
	if cleanID == "" {
		return errInvalidID
	}
	target := filepath.Join(s.skillsDir(), cleanID+".md")
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// GetSkillsByIDs returns matching skills in the order requested by ids.
func (s *Store) GetSkillsByIDs(ids []string) []Skill {
	if len(ids) == 0 {
		return nil
	}
	all, err := s.ListSkills()
	if err != nil {
		return nil
	}
	byID := make(map[string]Skill, len(all))
	for _, sk := range all {
		byID[sk.ID] = sk
	}
	var out []Skill
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		cleanID := SlugifySkillID(id)
		if _, dup := seen[cleanID]; dup {
			continue
		}
		if sk, ok := byID[cleanID]; ok {
			seen[cleanID] = struct{}{}
			out = append(out, sk)
		}
	}
	return out
}

// composeSystemPrompt appends active skill instructions only when skills are selected,
// preserving zero hidden tokens for plain Chat mode.
func composeSystemPrompt(basePrompt string, skills []Skill) string {
	base := strings.TrimSpace(basePrompt)
	if len(skills) == 0 {
		return base
	}
	var parts []string
	if base != "" {
		parts = append(parts, base)
	}
	for _, sk := range skills {
		if strings.TrimSpace(sk.Prompt) != "" {
			parts = append(parts, fmt.Sprintf("[Skill: %s]\n%s", sk.Name, strings.TrimSpace(sk.Prompt)))
		}
	}
	return strings.Join(parts, "\n\n")
}
