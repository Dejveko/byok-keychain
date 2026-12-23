// Local IPC shim exposing the same `window.api` contract over loopback HTTP + SSE.
(() => {
  const tokenMeta = document.querySelector('meta[name="app-token"]');
  const token = tokenMeta ? tokenMeta.getAttribute("content") || "" : "";

  const listeners = {
    "chat:chunk": new Set(),
    "chat:done": new Set(),
    "chat:error": new Set(),
    "agent:tool_step": new Set(),
    "agent:approval_needed": new Set(),
    "orch:status": new Set(),
    "orch:plan_ready": new Set(),
    "orch:plan_started": new Set(),
    "orch:worker_update": new Set()
  };

  // Subscribe to streaming chat deltas pushed from the Go backend.
  let eventSource = null;
  function connectSSE() {
    if (eventSource) eventSource.close();
    eventSource = new EventSource(`/api/events?token=${encodeURIComponent(token)}`);
    eventSource.onmessage = (e) => {
      try {
        const parsed = JSON.parse(e.data);
        const set = listeners[parsed.channel];
        if (set) {
          for (const cb of set) cb(parsed.data);
        }
      } catch {
        // Ignore malformed event payloads
      }
    };
    eventSource.onerror = () => {
      if (eventSource.readyState === EventSource.CLOSED) {
        setTimeout(connectSSE, 1000);
      }
    };
  }
  connectSSE();

  // Attach the per-session token header to block cross-origin browser requests.
  async function apiRequest(path, method = "GET", body = undefined) {
    const headers = { "X-App-Token": token };
    const opts = { method, headers };
    if (body !== undefined) {
      headers["Content-Type"] = "application/json";
      opts.body = JSON.stringify(body);
    }
    const res = await fetch(path, opts);
    const json = await res.json().catch(() => null);
    if (!res.ok) {
      throw new Error((json && json.error) || `HTTP ${res.status}: ${res.statusText}`);
    }
    return json;
  }

  window.api = {
    getSettings: () => apiRequest("/api/settings"),
    saveSettings: (settings) => apiRequest("/api/settings", "POST", settings),
    fetchModels: (params) => apiRequest("/api/providers/models", "POST", params),

    listConversations: () => apiRequest("/api/conversations"),
    saveConversation: (conv) => apiRequest("/api/conversations", "POST", conv),
    deleteConversation: (id) => apiRequest(`/api/conversations?id=${encodeURIComponent(id)}`, "DELETE"),
    clearAllConversations: () => apiRequest("/api/conversations?all=1", "DELETE"),
    exportConversation: (id, format) => apiRequest("/api/conversations/export", "POST", { id, format }),

    listSkills: () => apiRequest("/api/skills"),
    saveSkill: (skill) => apiRequest("/api/skills", "POST", skill),
    deleteSkill: (id) => apiRequest(`/api/skills?id=${encodeURIComponent(id)}`, "DELETE"),

    pickWorkspace: () => apiRequest("/api/workspace/pick", "POST"),
    approveToolCall: (decision) => apiRequest("/api/agent/approve", "POST", decision),
    approveOrchestratorPlan: (decision) => apiRequest("/api/orchestrator/approve", "POST", decision),

    sendChat: (payload) => apiRequest("/api/chat/send", "POST", payload),
    stopChat: (streamId) => apiRequest("/api/chat/stop", "POST", { streamId }),
    openExternal: (url) => apiRequest("/api/external", "POST", { url }),

    onChatChunk: (cb) => {
      listeners["chat:chunk"].add(cb);
      return () => listeners["chat:chunk"].delete(cb);
    },
    onChatDone: (cb) => {
      listeners["chat:done"].add(cb);
      return () => listeners["chat:done"].delete(cb);
    },
    onChatError: (cb) => {
      listeners["chat:error"].add(cb);
      return () => listeners["chat:error"].delete(cb);
    },
    onAgentStep: (cb) => {
      listeners["agent:tool_step"].add(cb);
      return () => listeners["agent:tool_step"].delete(cb);
    },
    onAgentApproval: (cb) => {
      listeners["agent:approval_needed"].add(cb);
      return () => listeners["agent:approval_needed"].delete(cb);
    },
    onOrchEvent: (cb) => {
      const channels = ["orch:status", "orch:plan_ready", "orch:plan_started", "orch:worker_update"];
      const unsubs = channels.map((ch) => {
        const fn = (data) => cb(ch, data);
        listeners[ch].add(fn);
        return () => listeners[ch].delete(fn);
      });
      return () => unsubs.forEach((u) => u());
    }
  };

  // Open external links in the user's default browser rather than navigating the app window.
  document.addEventListener("click", (e) => {
    const anchor = e.target.closest("a[href]");
    if (!anchor) return;
    const href = anchor.getAttribute("href") || "";
    if (/^https?:\/\//i.test(href)) {
      e.preventDefault();
      window.api.openExternal(href).catch(() => {});
    }
  });
})();
