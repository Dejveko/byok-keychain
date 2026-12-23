package appserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
)

// BotRole defines a single delegated subtask inside an orchestrator plan.
type BotRole struct {
	ID   string `json:"id"`
	Role string `json:"role"`
	Task string `json:"task"`
}

// OrchestratorPlan is produced during task analysis before spawning parallel workers.
type OrchestratorPlan struct {
	Summary         string    `json:"summary"`
	RecommendedBots int       `json:"recommendedBots"`
	Roles           []BotRole `json:"roles"`
}

// OrchApprovalDecision resolves an inline plan approval card sent from the UI.
type OrchApprovalDecision struct {
	PlanID          string    `json:"planId"`
	Approved        bool      `json:"approved"`
	MaxConcurrency  int       `json:"maxConcurrency"`
	AutoApproveNext bool      `json:"autoApproveNext"`
	Roles           []BotRole `json:"roles,omitempty"`
}

// WorkerResult stores the finished output of one orchestrated role for chat persistence.
type WorkerResult struct {
	ID     string `json:"id"`
	Role   string `json:"role"`
	Task   string `json:"task"`
	Output string `json:"output"`
	Status string `json:"status"` // "running" | "done" | "error"
}

// OrchestrationRecord summarizes an entire multi-bot run stored on an assistant message.
type OrchestrationRecord struct {
	Summary     string         `json:"summary"`
	Concurrency int            `json:"concurrency"`
	Workers     []WorkerResult `json:"workers"`
}

var jsonFenceRe = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")

// ParseOrchestratorPlan extracts a valid role division and bounded concurrency recommendation
// from model output, falling back to a 2-bot split if the response is plain prose.
func ParseOrchestratorPlan(raw string) OrchestratorPlan {
	cleaned := strings.TrimSpace(raw)
	jsonCandidate := ""
	if m := jsonFenceRe.FindStringSubmatch(cleaned); len(m) == 2 {
		jsonCandidate = m[1]
	} else if start := strings.Index(cleaned, "{"); start != -1 {
		if end := strings.LastIndex(cleaned, "}"); end > start {
			jsonCandidate = cleaned[start : end+1]
		}
	}

	var parsed OrchestratorPlan
	if jsonCandidate != "" && json.Unmarshal([]byte(jsonCandidate), &parsed) == nil && len(parsed.Roles) > 0 {
		if len(parsed.Roles) > 6 {
			parsed.Roles = parsed.Roles[:6]
		}
		for i := range parsed.Roles {
			if strings.TrimSpace(parsed.Roles[i].ID) == "" {
				parsed.Roles[i].ID = fmt.Sprintf("bot-%d", i+1)
			}
			if strings.TrimSpace(parsed.Roles[i].Role) == "" {
				parsed.Roles[i].Role = fmt.Sprintf("Specialist %d", i+1)
			}
		}
		if parsed.RecommendedBots < 1 {
			parsed.RecommendedBots = minInt(len(parsed.Roles), 3)
		}
		if parsed.RecommendedBots > 6 {
			parsed.RecommendedBots = 6
		}
		if parsed.RecommendedBots > len(parsed.Roles) {
			parsed.RecommendedBots = len(parsed.Roles)
		}
		if strings.TrimSpace(parsed.Summary) == "" {
			parsed.Summary = "Split task across parallel specialists."
		}
		return parsed
	}

	return OrchestratorPlan{
		Summary:         "Coordinate analysis and implementation across two parallel bots.",
		RecommendedBots: 2,
		Roles: []BotRole{
			{ID: "bot-1", Role: "Analyst", Task: "Analyze requirements, edge cases, and key constraints for the user's request."},
			{ID: "bot-2", Role: "Builder", Task: "Draft the concrete solution, implementation details, or deliverable requested."},
		},
	}
}

func (s *Server) handleOrchApprove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var dec OrchApprovalDecision
	if err := json.NewDecoder(r.Body).Decode(&dec); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid orchestrator approval payload")
		return
	}

	if dec.AutoApproveNext {
		settings := s.store.LoadSettings()
		settings.AutoApproveOrchestrator = true
		if dec.MaxConcurrency >= 1 && dec.MaxConcurrency <= 6 {
			settings.MaxParallelBots = dec.MaxConcurrency
		}
		saved, err := s.store.SaveSettings(settings)
		if err == nil && s.onThemeChange != nil {
			s.onThemeChange(saved.Theme)
		}
	}

	s.orchMu.Lock()
	ch, ok := s.pendingOrchPlans[dec.PlanID]
	if ok {
		delete(s.pendingOrchPlans, dec.PlanID)
	}
	s.orchMu.Unlock()

	if !ok {
		writeJSON(w, http.StatusOK, map[string]bool{"resolved": false})
		return
	}
	ch <- dec
	writeJSON(w, http.StatusOK, map[string]bool{"resolved": true})
}

func (s *Server) waitForOrchApproval(ctx context.Context, streamID string, plan OrchestratorPlan) (OrchApprovalDecision, bool) {
	planID := newUUID()
	ch := make(chan OrchApprovalDecision, 1)

	s.orchMu.Lock()
	s.pendingOrchPlans[planID] = ch
	s.orchMu.Unlock()

	defer func() {
		s.orchMu.Lock()
		delete(s.pendingOrchPlans, planID)
		s.orchMu.Unlock()
	}()

	s.broadcast("orch:plan_ready", map[string]interface{}{
		"streamId": streamID,
		"planId":   planID,
		"plan":     plan,
	})

	select {
	case dec := <-ch:
		return dec, true
	case <-ctx.Done():
		return OrchApprovalDecision{Approved: false}, false
	}
}

func lastUserTask(history []ChatMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "user" {
			return history[i].Content
		}
	}
	return ""
}

// runOrchestrator analyzes the task, splits it into specialized roles, obtains approval
// (unless auto-approve is saved), runs bounded parallel worker bots, and synthesizes the final reply.
func (s *Server) runOrchestrator(
	ctx context.Context,
	streamID string,
	provider Provider,
	model string,
	sysPrompt string,
	temperature float64,
	mode string,
	workspacePath string,
	settings Settings,
	history []ChatMessage,
) {
	defer func() {
		s.streamsMu.Lock()
		delete(s.activeStreams, streamID)
		s.streamsMu.Unlock()
	}()

	baseURL := strings.TrimRight(strings.TrimSpace(provider.BaseURL), "/")
	task := lastUserTask(history)

	// 1. Planning & role division
	s.broadcast("orch:status", map[string]interface{}{"streamId": streamID, "phase": "planning"})
	plannerSys := "You are a task orchestrator. Break the user's request into 2 to 5 focused, non-overlapping specialist roles that can run simultaneously. Respond ONLY with a valid JSON object matching: {\"summary\":\"short summary\",\"recommendedBots\":2,\"roles\":[{\"id\":\"role-1\",\"role\":\"Role Title\",\"task\":\"clear instructions for this role\"}]}."
	if strings.TrimSpace(workspacePath) != "" {
		plannerSys += fmt.Sprintf(" Workspace root: %s.", workspacePath)
	}
	planMsgs := []map[string]interface{}{
		{"role": "system", "content": plannerSys},
		{"role": "user", "content": task},
	}

	planTurn := s.runModelStreamTurn(ctx, baseURL, provider.APIKey, model, temperature, planMsgs, nil, nil, nil)
	if planTurn.Aborted {
		s.broadcast("chat:done", map[string]interface{}{"streamId": streamID, "aborted": true})
		return
	}
	if planTurn.ErrMsg != "" {
		s.broadcast("chat:error", map[string]interface{}{"streamId": streamID, "error": planTurn.ErrMsg})
		return
	}

	plan := ParseOrchestratorPlan(planTurn.Content)

	// 2. Approval gate (skipped when user ticked "Don't ask again")
	concurrency := plan.RecommendedBots
	if settings.AutoApproveOrchestrator {
		if settings.MaxParallelBots >= 1 && settings.MaxParallelBots < concurrency {
			concurrency = settings.MaxParallelBots
		}
		if concurrency < 1 {
			concurrency = 1
		}
		s.broadcast("orch:plan_started", map[string]interface{}{
			"streamId":       streamID,
			"plan":           plan,
			"maxConcurrency": concurrency,
		})
	} else {
		dec, ok := s.waitForOrchApproval(ctx, streamID, plan)
		if !ok || !dec.Approved {
			s.broadcast("chat:done", map[string]interface{}{"streamId": streamID, "aborted": true})
			return
		}
		if len(dec.Roles) > 0 {
			plan.Roles = dec.Roles
		}
		if dec.MaxConcurrency >= 1 && dec.MaxConcurrency <= 6 {
			concurrency = dec.MaxConcurrency
		}
		if concurrency > len(plan.Roles) {
			concurrency = len(plan.Roles)
		}
		if concurrency < 1 {
			concurrency = 1
		}
		s.broadcast("orch:plan_started", map[string]interface{}{
			"streamId":       streamID,
			"plan":           plan,
			"maxConcurrency": concurrency,
		})
	}

	// 3. Parallel worker execution bounded by semaphore
	s.broadcast("orch:status", map[string]interface{}{"streamId": streamID, "phase": "running"})
	results := make([]WorkerResult, len(plan.Roles))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	// Workers inherit read-only workspace tools when a workspace is attached (mutating actions
	// stay with the final lead step or require explicit single-agent Ask/Auto mode to avoid write races).
	var workerTools []map[string]interface{}
	if strings.TrimSpace(workspacePath) != "" && (mode == "plan" || mode == "ask" || mode == "auto") {
		workerTools = WorkspaceToolSpecs(false)
	}

	for idx, role := range plan.Roles {
		results[idx] = WorkerResult{ID: role.ID, Role: role.Role, Task: role.Task, Status: "running"}
		s.broadcast("orch:worker_update", map[string]interface{}{
			"streamId": streamID,
			"roleId":   role.ID,
			"role":     role.Role,
			"task":     role.Task,
			"status":   "running",
		})

		wg.Add(1)
		go func(i int, r BotRole) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[i].Status = "error"
				results[i].Output = "Cancelled."
				return
			}

			workerSys := fmt.Sprintf("You are acting as the '%s' specialist on a parallel team. Focus solely on your assigned subtask and deliver clear, concise findings.", r.Role)
			if strings.TrimSpace(sysPrompt) != "" {
				workerSys = workerSys + "\n\n" + sysPrompt
			}
			wMsgs := []map[string]interface{}{
				{"role": "system", "content": workerSys},
				{"role": "user", "content": fmt.Sprintf("Overall task:\n%s\n\nYour assigned role (%s):\n%s", task, r.Role, r.Task)},
			}

			var outBuf strings.Builder
			var failedErr string
			for stepTurn := 0; stepTurn < 4; stepTurn++ {
				res := s.runModelStreamTurn(
					ctx, baseURL, provider.APIKey, model, temperature, wMsgs, workerTools,
					func(delta string) {
						outBuf.WriteString(delta)
						s.broadcast("orch:worker_update", map[string]interface{}{
							"streamId":     streamID,
							"roleId":       r.ID,
							"role":         r.Role,
							"task":         r.Task,
							"status":       "running",
							"contentDelta": delta,
						})
					},
					nil,
				)
				if res.ErrMsg != "" {
					failedErr = res.ErrMsg
					break
				}
				if res.Aborted {
					failedErr = "Cancelled."
					break
				}
				if len(res.ToolCalls) == 0 || len(workerTools) == 0 {
					break
				}
				apiTCs := make([]map[string]interface{}, 0, len(res.ToolCalls))
				for _, tc := range res.ToolCalls {
					tcID := tc.ID
					if tcID == "" {
						tcID = "wcall_" + newUUID()[:8]
					}
					apiTCs = append(apiTCs, map[string]interface{}{
						"id":       tcID,
						"type":     "function",
						"function": map[string]string{"name": tc.Name, "arguments": tc.Arguments.String()},
					})
				}
				wMsgs = append(wMsgs, map[string]interface{}{"role": "assistant", "content": res.Content, "tool_calls": apiTCs})
				for ti, tc := range res.ToolCalls {
					_, tOut, tErr := ExecuteWorkspaceTool(ctx, workspacePath, "plan", tc.Name, tc.Arguments.String())
					if tErr != nil {
						tOut = tErr.Error()
					}
					wMsgs = append(wMsgs, map[string]interface{}{
						"role":         "tool",
						"tool_call_id": apiTCs[ti]["id"].(string),
						"content":      tOut,
					})
				}
			}

			if failedErr != "" {
				results[i].Status = "error"
				results[i].Output = failedErr
			} else {
				results[i].Status = "done"
				results[i].Output = outBuf.String()
			}
			s.broadcast("orch:worker_update", map[string]interface{}{
				"streamId": streamID,
				"roleId":   r.ID,
				"role":     r.Role,
				"task":     r.Task,
				"status":   results[i].Status,
			})
		}(idx, role)
	}

	wg.Wait()
	if ctx.Err() != nil {
		s.broadcast("chat:done", map[string]interface{}{"streamId": streamID, "aborted": true})
		return
	}

	// 4. Synthesis pass merges specialist outputs into one coherent chat reply
	s.broadcast("orch:status", map[string]interface{}{"streamId": streamID, "phase": "synthesizing"})
	var workerSummary strings.Builder
	for _, wr := range results {
		fmt.Fprintf(&workerSummary, "### %s (%s)\nTask: %s\n%s\n\n", wr.Role, wr.Status, wr.Task, wr.Output)
	}
	synthSys := "You are the lead synthesizer. Combine the specialist reports below into one cohesive, accurate final answer for the user without repeating redundant filler."
	if strings.TrimSpace(sysPrompt) != "" {
		synthSys = synthSys + "\n\n" + sysPrompt
	}
	synthMsgs := []map[string]interface{}{
		{"role": "system", "content": synthSys},
		{"role": "user", "content": fmt.Sprintf("Original request:\n%s\n\nSpecialist reports:\n\n%s", task, workerSummary.String())},
	}

	synthRes := s.runModelStreamTurn(
		ctx, baseURL, provider.APIKey, model, temperature, synthMsgs, nil,
		func(delta string) {
			s.broadcast("chat:chunk", map[string]interface{}{"streamId": streamID, "contentDelta": delta})
		},
		func(delta string) {
			s.broadcast("chat:chunk", map[string]interface{}{"streamId": streamID, "reasoningDelta": delta})
		},
	)
	if synthRes.ErrMsg != "" {
		s.broadcast("chat:error", map[string]interface{}{"streamId": streamID, "error": synthRes.ErrMsg})
		return
	}

	record := &OrchestrationRecord{
		Summary:     plan.Summary,
		Concurrency: concurrency,
		Workers:     results,
	}
	s.broadcast("chat:done", map[string]interface{}{
		"streamId":      streamID,
		"usage":         synthRes.Usage,
		"orchestration": record,
	})
}
