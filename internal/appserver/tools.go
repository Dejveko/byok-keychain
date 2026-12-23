package appserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	maxListEntries  = 200
	maxReadBytes    = 64 * 1024
	maxSearchHits   = 60
	maxSearchFileSz = 1024 * 1024
	maxCmdOutput    = 32 * 1024
)

var ignoredDirNames = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	".venv":        true,
	"__pycache__":  true,
}

// IsMutatingTool reports whether a tool modifies files or executes shell commands.
func IsMutatingTool(name string) bool {
	return name == "write_file" || name == "run_command"
}

// ResolveWorkspacePath strictly confines target paths inside workspaceRoot,
// rejecting `..` traversal, cross-volume paths, and symlinks pointing outside.
func ResolveWorkspacePath(workspaceRoot, target string) (string, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return "", errors.New("no workspace folder selected")
	}
	absRoot, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return "", err
	}
	if realRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = realRoot
	}

	cleaned := strings.TrimSpace(target)
	if cleaned == "" || cleaned == "." {
		return absRoot, nil
	}
	var candidate string
	if filepath.IsAbs(cleaned) {
		candidate = filepath.Clean(cleaned)
	} else {
		candidate = filepath.Clean(filepath.Join(absRoot, cleaned))
	}

	// Verify lexical containment first
	rel, err := filepath.Rel(absRoot, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes workspace root: %s", target)
	}

	// Verify symlink resolution on the target or its deepest existing ancestor
	probe := candidate
	var tail []string
	for {
		realProbe, err := filepath.EvalSymlinks(probe)
		if err == nil {
			resolved := realProbe
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			relReal, err := filepath.Rel(absRoot, resolved)
			if err != nil || relReal == ".." || strings.HasPrefix(relReal, ".."+string(filepath.Separator)) {
				return "", fmt.Errorf("symlink escapes workspace root: %s", target)
			}
			return resolved, nil
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		tail = append(tail, filepath.Base(probe))
		probe = parent
	}
	return candidate, nil
}

// WorkspaceToolSpecs returns OpenAI function-calling schemas scoped to the current mode.
// Mutating tools are never exposed in Plan mode.
func WorkspaceToolSpecs(allowWrite bool) []map[string]interface{} {
	specs := []map[string]interface{}{
		{
			"type": "function",
			"function": map[string]interface{}{
				"name":        "list_dir",
				"description": "List files and directories inside the workspace (relative path, or '.' for root).",
				"parameters": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"path": map[string]interface{}{"type": "string", "description": "Relative path inside the workspace."},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]interface{}{
				"name":        "read_file",
				"description": "Read a text file inside the workspace with optional 1-based line range.",
				"parameters": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"path":      map[string]interface{}{"type": "string"},
						"startLine": map[string]interface{}{"type": "integer"},
						"endLine":   map[string]interface{}{"type": "integer"},
					},
					"required": []string{"path"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]interface{}{
				"name":        "search_text",
				"description": "Case-insensitive substring search across text files in the workspace.",
				"parameters": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"query": map[string]interface{}{"type": "string"},
						"path":  map[string]interface{}{"type": "string", "description": "Optional relative subdirectory."},
					},
					"required": []string{"query"},
				},
			},
		},
	}

	if allowWrite {
		specs = append(specs,
			map[string]interface{}{
				"type": "function",
				"function": map[string]interface{}{
					"name":        "write_file",
					"description": "Create or overwrite a file inside the workspace.",
					"parameters": map[string]interface{}{
						"type": "object",
						"properties": map[string]interface{}{
							"path":    map[string]interface{}{"type": "string"},
							"content": map[string]interface{}{"type": "string"},
						},
						"required": []string{"path", "content"},
					},
				},
			},
			map[string]interface{}{
				"type": "function",
				"function": map[string]interface{}{
					"name":        "run_command",
					"description": "Execute a shell command with the workspace root as the working directory.",
					"parameters": map[string]interface{}{
						"type": "object",
						"properties": map[string]interface{}{
							"command": map[string]interface{}{"type": "string"},
						},
						"required": []string{"command"},
					},
				},
			},
		)
	}
	return specs
}

// DescribeToolCall returns a short label and preview text for UI logs and Ask approval cards.
func DescribeToolCall(name, rawArgsJSON string) (string, string) {
	var args map[string]interface{}
	_ = json.Unmarshal([]byte(rawArgsJSON), &args)
	str := func(k string) string {
		if v, ok := args[k].(string); ok {
			return v
		}
		return ""
	}
	switch name {
	case "list_dir":
		p := str("path")
		if p == "" {
			p = "."
		}
		return "List " + p, p
	case "read_file":
		return "Read " + str("path"), str("path")
	case "search_text":
		return "Search: " + str("query"), str("query")
	case "write_file":
		content := str("content")
		preview := fmt.Sprintf("File: %s (%d bytes)\n\n%s", str("path"), len(content), truncateStr(content, 1200))
		return "Write " + str("path"), preview
	case "run_command":
		return "Run command", str("command")
	default:
		return name, truncateStr(rawArgsJSON, 500)
	}
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n… [truncated]"
}

// ExecuteWorkspaceTool runs a single workspace tool while enforcing mode and path-jail rules.
func ExecuteWorkspaceTool(ctx context.Context, workspaceRoot, mode, name, rawArgsJSON string) (string, string, error) {
	summary, _ := DescribeToolCall(name, rawArgsJSON)
	if mode == "plan" && IsMutatingTool(name) {
		return summary, "", errors.New("blocked in plan mode: read-only tools only")
	}

	var args map[string]interface{}
	if strings.TrimSpace(rawArgsJSON) != "" {
		if err := json.Unmarshal([]byte(rawArgsJSON), &args); err != nil {
			return summary, "", fmt.Errorf("invalid tool arguments: %w", err)
		}
	}
	strArg := func(k string) string {
		if v, ok := args[k].(string); ok {
			return v
		}
		return ""
	}
	intArg := func(k string) int {
		if v, ok := args[k].(float64); ok {
			return int(v)
		}
		return 0
	}

	switch name {
	case "list_dir":
		target, err := ResolveWorkspacePath(workspaceRoot, strArg("path"))
		if err != nil {
			return summary, "", err
		}
		out, err := execListDir(target, workspaceRoot)
		return summary, out, err

	case "read_file":
		target, err := ResolveWorkspacePath(workspaceRoot, strArg("path"))
		if err != nil {
			return summary, "", err
		}
		out, err := execReadFile(target, intArg("startLine"), intArg("endLine"))
		return summary, out, err

	case "search_text":
		query := strArg("query")
		if query == "" {
			return summary, "", errors.New("query is required")
		}
		target, err := ResolveWorkspacePath(workspaceRoot, strArg("path"))
		if err != nil {
			return summary, "", err
		}
		out, err := execSearchText(target, workspaceRoot, query)
		return summary, out, err

	case "write_file":
		target, err := ResolveWorkspacePath(workspaceRoot, strArg("path"))
		if err != nil {
			return summary, "", err
		}
		content := strArg("content")
		if err := writeBytesAtomic(target, []byte(content)); err != nil {
			return summary, "", err
		}
		return summary, fmt.Sprintf("Wrote %d bytes to %s", len(content), strArg("path")), nil

	case "run_command":
		command := strings.TrimSpace(strArg("command"))
		if command == "" {
			return summary, "", errors.New("command is required")
		}
		absRoot, err := filepath.Abs(workspaceRoot)
		if err != nil {
			return summary, "", err
		}
		out, err := execRunCommand(ctx, absRoot, command)
		return summary, out, err

	default:
		return summary, "", fmt.Errorf("unknown tool: %s", name)
	}
}

func execListDir(target, root string) (string, error) {
	absRoot, _ := filepath.Abs(root)
	var lines []string
	count := 0
	err := filepath.WalkDir(target, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && ignoredDirNames[strings.ToLower(d.Name())] {
			return filepath.SkipDir
		}
		if p == target {
			return nil
		}
		rel, err := filepath.Rel(absRoot, p)
		if err != nil {
			return nil
		}
		if strings.Count(rel, string(filepath.Separator)) > 3 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		entry := filepath.ToSlash(rel)
		if d.IsDir() {
			entry += "/"
		}
		lines = append(lines, entry)
		count++
		if count >= maxListEntries {
			return errors.New("limit reached")
		}
		return nil
	})
	if err != nil && err.Error() != "limit reached" {
		return "", err
	}
	if len(lines) == 0 {
		return "(empty directory)", nil
	}
	result := strings.Join(lines, "\n")
	if count >= maxListEntries {
		result += "\n… [listing capped at 200 entries]"
	}
	return result, nil
}

func execReadFile(target string, startLine, endLine int) (string, error) {
	data, err := os.ReadFile(target)
	if err != nil {
		return "", err
	}
	if bytes.IndexByte(data[:minInt(len(data), 4096)], 0) >= 0 {
		return "", errors.New("binary file cannot be read as text")
	}
	if startLine <= 0 && endLine <= 0 {
		return truncateStr(string(data), maxReadBytes), nil
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if startLine < 1 {
		startLine = 1
	}
	if endLine <= 0 || endLine > len(lines) {
		endLine = len(lines)
	}
	if startLine > len(lines) {
		return "", nil
	}
	var b strings.Builder
	for i := startLine; i <= endLine; i++ {
		fmt.Fprintf(&b, "%d: %s\n", i, lines[i-1])
		if b.Len() >= maxReadBytes {
			b.WriteString("… [truncated]\n")
			break
		}
	}
	return b.String(), nil
}

func execSearchText(target, root, query string) (string, error) {
	absRoot, _ := filepath.Abs(root)
	qLower := strings.ToLower(query)
	var hits []string
	err := filepath.WalkDir(target, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if ignoredDirNames[strings.ToLower(d.Name())] {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > maxSearchFileSz {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil || bytes.IndexByte(data[:minInt(len(data), 4096)], 0) >= 0 {
			return nil
		}
		rel, _ := filepath.Rel(absRoot, p)
		lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		for idx, line := range lines {
			if strings.Contains(strings.ToLower(line), qLower) {
				hits = append(hits, fmt.Sprintf("%s:%d: %s", filepath.ToSlash(rel), idx+1, strings.TrimSpace(truncateStr(line, 200))))
				if len(hits) >= maxSearchHits {
					return errors.New("limit reached")
				}
			}
		}
		return nil
	})
	if err != nil && err.Error() != "limit reached" {
		return "", err
	}
	if len(hits) == 0 {
		return "No matches found.", nil
	}
	return strings.Join(hits, "\n"), nil
}

func execRunCommand(ctx context.Context, cwd, command string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(runCtx, "cmd", "/c", command)
	} else {
		cmd = exec.CommandContext(runCtx, "sh", "-c", command)
	}
	cmd.Dir = cwd
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	err := cmd.Run()
	text := truncateStr(out.String(), maxCmdOutput)
	if err != nil {
		if text != "" {
			return text, fmt.Errorf("command failed: %w", err)
		}
		return "", fmt.Errorf("command failed: %w", err)
	}
	if strings.TrimSpace(text) == "" {
		return "(command finished with no output)", nil
	}
	return text, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
