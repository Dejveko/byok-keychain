package appserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

// ToolApprovalDecision is sent from the UI when the user approves or denies a gated tool call in Ask mode.
type ToolApprovalDecision struct {
	ApprovalID   string `json:"approvalId"`
	Approved     bool   `json:"approved"`
	SwitchToAuto bool   `json:"switchToAuto,omitempty"`
}

type accumulatedToolCall struct {
	Index     int
	ID        string
	Name      string
	Arguments strings.Builder
}

type streamTurnResult struct {
	Content   string
	Reasoning string
	ToolCalls []accumulatedToolCall
	Usage     interface{}
	Aborted   bool
	HTTPError int
	ErrMsg    string
}

const maxAgentTurns = 12

func (s *Server) handleWorkspacePick(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	chosen, cancelled, err := PickFolderDialog("Select Workspace Folder")
	if cancelled {
		writeJSON(w, http.StatusOK, map[string]interface{}{"path": "", "cancelled": true})
		return
	}
	if errors.Is(err, errDialogUnavailable) {
		writeJSON(w, http.StatusOK, map[string]interface{}{"path": "", "unavailable": true})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"path": chosen, "cancelled": false})
}

func (s *Server) handleAgentApprove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var dec ToolApprovalDecision
	if err := json.NewDecoder(r.Body).Decode(&dec); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid approval payload")
		return
	}
	s.approvalsMu.Lock()
	ch, ok := s.pendingApprovals[dec.ApprovalID]
	if ok {
		delete(s.pendingApprovals, dec.ApprovalID)
	}
	s.approvalsMu.Unlock()

	if !ok {
		writeJSON(w, http.StatusOK, map[string]bool{"resolved": false})
		return
	}
	ch <- dec
	writeJSON(w, http.StatusOK, map[string]bool{"resolved": true})
}

func modeSystemInstruction(mode, workspacePath string) string {
	hasWS := strings.TrimSpace(workspacePath) != ""
	switch mode {
	case "plan":
		if hasWS {
			return fmt.Sprintf("You are in PLAN mode (read-only). Workspace root: %s. Inspect files with the read-only tools as needed, do not attempt to modify files or run commands, and output a clear, actionable plan.", workspacePath)
		}
		return "You are in PLAN mode (read-only). Analyze the request carefully and output a clear, structured, step-by-step plan."
	case "ask":
		if hasWS {
			return fmt.Sprintf("You are in ASK mode. Workspace root: %s. You may read, write files, and run commands inside this workspace; write/command actions pause for user approval.", workspacePath)
		}
		return "You are in ASK mode. Think carefully and clearly before answering; no local workspace folder is attached."
	case "auto":
		if hasWS {
			return fmt.Sprintf("You are in AUTO mode. Workspace root: %s. You have read, write, and command tools scoped to this workspace. Execute steps carefully and report exact verification results.", workspacePath)
		}
		return "You are in AUTO mode. Complete the task thoroughly; no local workspace folder is attached."
	default:
		return ""
	}
}

// runModelStreamTurn performs one OpenAI-compatible streaming request while optionally collecting tool_calls.
func (s *Server) runModelStreamTurn(
	ctx context.Context,
	baseURL, apiKey, model string,
	temperature float64,
	messages []map[string]interface{},
	tools []map[string]interface{},
	onContent func(string),
	onReasoning func(string),
) streamTurnResult {
	body := map[string]interface{}{
		"model":    model,
		"messages": messages,
		"stream":   true,
	}
	if !strings.Contains(strings.ToLower(model), "reasoner") {
		body["temperature"] = temperature
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}

	encoded, err := json.Marshal(body)
	if err != nil {
		return streamTurnResult{ErrMsg: err.Error()}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(encoded))
	if err != nil {
		return streamTurnResult{ErrMsg: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return streamTurnResult{Aborted: true}
		}
		return streamTurnResult{ErrMsg: err.Error()}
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
			errMsg = errMsg + " — " + truncateStr(errText, 300)
		}
		return streamTurnResult{HTTPError: resp.StatusCode, ErrMsg: errMsg}
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") {
		rawJSON, _ := io.ReadAll(resp.Body)
		var nonStream struct {
			Choices []struct {
				Message struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []struct {
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"message"`
			} `json:"choices"`
			Usage interface{} `json:"usage"`
		}
		res := streamTurnResult{Usage: nonStream.Usage}
		if json.Unmarshal(rawJSON, &nonStream) == nil && len(nonStream.Choices) > 0 {
			res.Usage = nonStream.Usage
			msg := nonStream.Choices[0].Message
			if msg.ReasoningContent != "" {
				res.Reasoning = msg.ReasoningContent
				if onReasoning != nil {
					onReasoning(msg.ReasoningContent)
				}
			}
			if msg.Content != "" {
				res.Content = msg.Content
				if onContent != nil {
					onContent(msg.Content)
				}
			}
			for i, tc := range msg.ToolCalls {
				acc := accumulatedToolCall{Index: i, ID: tc.ID, Name: tc.Function.Name}
				acc.Arguments.WriteString(tc.Function.Arguments)
				res.ToolCalls = append(res.ToolCalls, acc)
			}
		}
		return res
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var contentBuf, reasonBuf strings.Builder
	tcMap := make(map[int]*accumulatedToolCall)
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
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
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
		if reasoning != "" {
			reasonBuf.WriteString(reasoning)
			if onReasoning != nil {
				onReasoning(reasoning)
			}
		}
		if d.Content != "" {
			contentBuf.WriteString(d.Content)
			if onContent != nil {
				onContent(d.Content)
			}
		}
		for _, tc := range d.ToolCalls {
			acc, ok := tcMap[tc.Index]
			if !ok {
				acc = &accumulatedToolCall{Index: tc.Index}
				tcMap[tc.Index] = acc
			}
			if tc.ID != "" {
				acc.ID = tc.ID
			}
			if tc.Function.Name != "" {
				acc.Name += tc.Function.Name
			}
			if tc.Function.Arguments != "" {
				acc.Arguments.WriteString(tc.Function.Arguments)
			}
		}
	}

	if errors.Is(ctx.Err(), context.Canceled) {
		return streamTurnResult{Aborted: true, Content: contentBuf.String(), Reasoning: reasonBuf.String()}
	}

	indices := make([]int, 0, len(tcMap))
	for idx := range tcMap {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	toolCalls := make([]accumulatedToolCall, 0, len(indices))
	for _, idx := range indices {
		toolCalls = append(toolCalls, *tcMap[idx])
	}

	return streamTurnResult{
		Content:   contentBuf.String(),
		Reasoning: reasonBuf.String(),
		ToolCalls: toolCalls,
		Usage:     usage,
	}
}

func (s *Server) waitForToolApproval(ctx context.Context, streamID, toolName, summary, preview string) (ToolApprovalDecision, bool) {
	approvalID := newUUID()
	ch := make(chan ToolApprovalDecision, 1)

	s.approvalsMu.Lock()
	s.pendingApprovals[approvalID] = ch
	s.approvalsMu.Unlock()

	defer func() {
		s.approvalsMu.Lock()
		delete(s.pendingApprovals, approvalID)
		s.approvalsMu.Unlock()
	}()

	s.broadcast("agent:approval_needed", map[string]interface{}{
		"streamId":   streamID,
		"approvalId": approvalID,
		"toolName":   toolName,
		"summary":    summary,
		"preview":    preview,
	})

	select {
	case dec := <-ch:
		return dec, true
	case <-ctx.Done():
		return ToolApprovalDecision{Approved: false}, false
	}
}

func (s *Server) runAgentLoop(
	ctx context.Context,
	streamID string,
	provider Provider,
	model string,
	sysPrompt string,
	temperature float64,
	mode string,
	workspacePath string,
	history []ChatMessage,
) {
	defer func() {
		s.streamsMu.Lock()
		delete(s.activeStreams, streamID)
		s.streamsMu.Unlock()
	}()

	baseURL := strings.TrimRight(strings.TrimSpace(provider.BaseURL), "/")
	fullSys := strings.TrimSpace(modeSystemInstruction(mode, workspacePath))
	if trimmed := strings.TrimSpace(sysPrompt); trimmed != "" {
		if fullSys != "" {
			fullSys = fullSys + "\n\n" + trimmed
		} else {
			fullSys = trimmed
		}
	}

	apiMsgs := BuildAPIMessages(fullSys, history)
	var tools []map[string]interface{}
	if strings.TrimSpace(workspacePath) != "" {
		tools = WorkspaceToolSpecs(mode == "ask" || mode == "auto")
	}

	activeMode := mode
	var recordedSteps []ToolStep
	var lastUsage interface{}

	for turn := 0; turn < maxAgentTurns; turn++ {
		res := s.runModelStreamTurn(
			ctx, baseURL, provider.APIKey, model, temperature, apiMsgs, tools,
			func(delta string) {
				s.broadcast("chat:chunk", map[string]interface{}{"streamId": streamID, "contentDelta": delta})
			},
			func(delta string) {
				s.broadcast("chat:chunk", map[string]interface{}{"streamId": streamID, "reasoningDelta": delta})
			},
		)

		// Fall back cleanly if the selected model rejects OpenAI tool definitions on turn 0.
		if turn == 0 && len(tools) > 0 && res.HTTPError == http.StatusBadRequest {
			step := ToolStep{
				ID:      newUUID(),
				Name:    "notice",
				Summary: "Model does not support tool calling",
				Output:  "Continuing without workspace tools.",
				Status:  "done",
			}
			recordedSteps = append(recordedSteps, step)
			s.broadcast("agent:tool_step", map[string]interface{}{"streamId": streamID, "step": step})
			tools = nil
			res = s.runModelStreamTurn(
				ctx, baseURL, provider.APIKey, model, temperature, apiMsgs, nil,
				func(delta string) {
					s.broadcast("chat:chunk", map[string]interface{}{"streamId": streamID, "contentDelta": delta})
				},
				func(delta string) {
					s.broadcast("chat:chunk", map[string]interface{}{"streamId": streamID, "reasoningDelta": delta})
				},
			)
		}

		if res.Aborted {
			s.broadcast("chat:done", map[string]interface{}{"streamId": streamID, "aborted": true, "usage": lastUsage, "toolSteps": recordedSteps})
			return
		}
		if res.ErrMsg != "" {
			s.broadcast("chat:error", map[string]interface{}{"streamId": streamID, "error": res.ErrMsg})
			return
		}
		if res.Usage != nil {
			lastUsage = res.Usage
		}
		if len(res.ToolCalls) == 0 {
			s.broadcast("chat:done", map[string]interface{}{"streamId": streamID, "usage": lastUsage, "toolSteps": recordedSteps})
			return
		}

		// Record the assistant message carrying tool_calls before appending tool outputs.
		apiToolCalls := make([]map[string]interface{}, 0, len(res.ToolCalls))
		for _, tc := range res.ToolCalls {
			tcID := tc.ID
			if tcID == "" {
				tcID = "call_" + newUUID()[:8]
			}
			apiToolCalls = append(apiToolCalls, map[string]interface{}{
				"id":   tcID,
				"type": "function",
				"function": map[string]string{
					"name":      tc.Name,
					"arguments": tc.Arguments.String(),
				},
			})
		}
		apiMsgs = append(apiMsgs, map[string]interface{}{
			"role":       "assistant",
			"content":    res.Content,
			"tool_calls": apiToolCalls,
		})

		for i, tc := range res.ToolCalls {
			tcID := apiToolCalls[i]["id"].(string)
			rawArgs := tc.Arguments.String()
			summary, preview := DescribeToolCall(tc.Name, rawArgs)
			stepID := newUUID()

			if activeMode == "ask" && IsMutatingTool(tc.Name) {
				dec, ok := s.waitForToolApproval(ctx, streamID, tc.Name, summary, preview)
				if !ok {
					s.broadcast("chat:done", map[string]interface{}{"streamId": streamID, "aborted": true, "usage": lastUsage, "toolSteps": recordedSteps})
					return
				}
				if !dec.Approved {
					step := ToolStep{ID: stepID, Name: tc.Name, Summary: summary, Output: "Denied by user.", Status: "denied"}
					recordedSteps = append(recordedSteps, step)
					s.broadcast("agent:tool_step", map[string]interface{}{"streamId": streamID, "step": step})
					apiMsgs = append(apiMsgs, map[string]interface{}{"role": "tool", "tool_call_id": tcID, "content": "Action denied by user."})
					continue
				}
				if dec.SwitchToAuto {
					activeMode = "auto"
				}
			}

			running := ToolStep{ID: stepID, Name: tc.Name, Summary: summary, Status: "running"}
			s.broadcast("agent:tool_step", map[string]interface{}{"streamId": streamID, "step": running})

			_, out, execErr := ExecuteWorkspaceTool(ctx, workspacePath, activeMode, tc.Name, rawArgs)
			finalStep := ToolStep{ID: stepID, Name: tc.Name, Summary: summary, Output: out, Status: "done"}
			toolContent := out
			if execErr != nil {
				finalStep.Status = "error"
				if out != "" {
					finalStep.Output = out + "\n" + execErr.Error()
					toolContent = finalStep.Output
				} else {
					finalStep.Output = execErr.Error()
					toolContent = execErr.Error()
				}
			}
			recordedSteps = append(recordedSteps, finalStep)
			s.broadcast("agent:tool_step", map[string]interface{}{"streamId": streamID, "step": finalStep})
			apiMsgs = append(apiMsgs, map[string]interface{}{"role": "tool", "tool_call_id": tcID, "content": toolContent})
		}

		// Visually separate reasoning/text across consecutive tool turns.
		if res.Content != "" {
			s.broadcast("chat:chunk", map[string]interface{}{"streamId": streamID, "contentDelta": "\n\n"})
		}
	}

	s.broadcast("chat:done", map[string]interface{}{"streamId": streamID, "usage": lastUsage, "toolSteps": recordedSteps})
}
