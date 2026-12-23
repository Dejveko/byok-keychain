const state = {
  settings: null,
  draftSettings: null,
  editingProviderId: null,
  conversations: [],
  activeConvId: null,
  activeStreamId: null,
  streamingMsgIndex: -1,
  autoScroll: true
};

const PRESETS = {
  deepseek: {
    name: "DeepSeek Official",
    baseUrl: "https://api.deepseek.com/v1",
    models: ["deepseek-chat", "deepseek-reasoner"]
  },
  openrouter: {
    name: "OpenRouter",
    baseUrl: "https://openrouter.ai/api/v1",
    models: ["deepseek/deepseek-chat", "deepseek/deepseek-r1"]
  },
  ollama: {
    name: "Local Ollama",
    baseUrl: "http://127.0.0.1:11434/v1",
    models: ["deepseek-r1:8b"]
  },
  lmstudio: {
    name: "LM Studio",
    baseUrl: "http://127.0.0.1:1234/v1",
    models: ["local-model"]
  }
};

// DOM Elements
const $ = (id) => document.getElementById(id);
const sidebarEl = $("sidebar");
const historyListEl = $("historyList");
const chatViewportEl = $("chatViewport");
const chatThreadEl = $("chatThread");
const scrollBottomBtnEl = $("scrollBottomBtn");
const messageInputEl = $("messageInput");
const sendBtnEl = $("sendBtn");
const stopBtnEl = $("stopBtn");
const providerSelectEl = $("providerSelect");
const modelSelectEl = $("modelSelect");
const systemPromptBadgeEl = $("systemPromptBadge");
const keyStatusDotEl = $("keyStatusDot");
const themeIconEl = $("themeIcon");
const themeLabelEl = $("themeLabel");

// Modal Elements
const settingsModalEl = $("settingsModal");
const providerListEl = $("providerList");
const provNameEl = $("provName");
const provBaseUrlEl = $("provBaseUrl");
const provApiKeyEl = $("provApiKey");
const provModelsEl = $("provModels");
const fetchStatusEl = $("fetchStatus");
const systemPromptInputEl = $("systemPromptInput");
const tempInputEl = $("tempInput");
const tempValueEl = $("tempValue");

// --- Sticky Scroll Management ---
// Releases auto-scroll immediately when the user wheels or scrolls upward during generation,
// and only updates the active streaming DOM row via requestAnimationFrame.

let isProgrammaticScroll = false;
let streamRenderRaf = 0;

function isViewportNearBottom(threshold = 42) {
  const distance = chatViewportEl.scrollHeight - chatViewportEl.scrollTop - chatViewportEl.clientHeight;
  return distance <= threshold;
}

function updateScrollBottomButton() {
  const show = !state.autoScroll && !isViewportNearBottom(42);
  scrollBottomBtnEl.classList.toggle("hidden", !show);
}

function scrollToBottomFn(force = false) {
  if (force) state.autoScroll = true;
  if (!state.autoScroll) {
    updateScrollBottomButton();
    return;
  }
  isProgrammaticScroll = true;
  chatViewportEl.scrollTop = chatViewportEl.scrollHeight;
  scrollBottomBtnEl.classList.add("hidden");
  requestAnimationFrame(() => {
    isProgrammaticScroll = false;
  });
}

chatViewportEl.addEventListener("wheel", (e) => {
  if (e.deltaY < 0) {
    state.autoScroll = false;
    updateScrollBottomButton();
  } else if (e.deltaY > 0 && isViewportNearBottom(36)) {
    state.autoScroll = true;
    updateScrollBottomButton();
  }
}, { passive: true });

chatViewportEl.addEventListener("touchmove", () => {
  if (!isViewportNearBottom(42)) {
    state.autoScroll = false;
    updateScrollBottomButton();
  }
}, { passive: true });

chatViewportEl.addEventListener("scroll", () => {
  if (isProgrammaticScroll) return;
  state.autoScroll = isViewportNearBottom(36);
  updateScrollBottomButton();
}, { passive: true });

scrollBottomBtnEl.addEventListener("click", () => scrollToBottomFn(true));

// --- Markdown & Think Parsing ---

function escapeHtml(str) {
  return String(str)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function splitThinkTags(rawText, explicitReasoning) {
  let reasoning = explicitReasoning || "";
  let content = rawText || "";

  if (!reasoning && content.includes("<think>")) {
    const openIdx = content.indexOf("<think>");
    const closeIdx = content.indexOf("</think>", openIdx + 7);
    if (closeIdx !== -1) {
      reasoning = content.slice(openIdx + 7, closeIdx).trim();
      content = (content.slice(0, openIdx) + content.slice(closeIdx + 8)).trimStart();
    } else {
      reasoning = content.slice(openIdx + 7).trim();
      content = content.slice(0, openIdx);
    }
  }
  return { reasoning, content };
}

function renderInlineMarkdown(text) {
  let out = escapeHtml(text);
  out = out.replace(/`([^`]+)`/g, '<code class="inline-code">$1</code>');
  out = out.replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>");
  out = out.replace(/\*([^*]+)\*/g, "<em>$1</em>");
  out = out.replace(
    /\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g,
    '<a href="$2" target="_blank" rel="noopener noreferrer">$1</a>'
  );
  return out;
}

function renderMarkdown(text) {
  if (!text) return "";

  const blocks = [];
  const fenceRegex = /```([\w+-]*)\n?([\s\S]*?)```/g;
  let lastIdx = 0;
  let match;

  while ((match = fenceRegex.exec(text)) !== null) {
    if (match.index > lastIdx) {
      blocks.push({ type: "text", value: text.slice(lastIdx, match.index) });
    }
    blocks.push({ type: "code", lang: match[1] || "text", value: match[2].replace(/\n$/, "") });
    lastIdx = fenceRegex.lastIndex;
  }
  if (lastIdx < text.length) {
    blocks.push({ type: "text", value: text.slice(lastIdx) });
  }

  return blocks
    .map((block) => {
      if (block.type === "code") {
        const encoded = escapeHtml(block.value);
        const lang = escapeHtml(block.lang);
        return `
          <div class="code-block">
            <div class="code-header">
              <span>${lang}</span>
              <button class="code-copy" type="button" data-copy-code="1">Copy</button>
            </div>
            <pre><code>${encoded}</code></pre>
          </div>
        `;
      }

      const lines = block.value.split(/\r?\n/);
      let html = "";
      let inUl = false;
      let inOl = false;

      const closeLists = () => {
        if (inUl) { html += "</ul>"; inUl = false; }
        if (inOl) { html += "</ol>"; inOl = false; }
      };

      for (const line of lines) {
        if (/^###\s+(.+)/.test(line)) {
          closeLists();
          html += `<h3>${renderInlineMarkdown(line.replace(/^###\s+/, ""))}</h3>`;
        } else if (/^##\s+(.+)/.test(line)) {
          closeLists();
          html += `<h2>${renderInlineMarkdown(line.replace(/^##\s+/, ""))}</h2>`;
        } else if (/^#\s+(.+)/.test(line)) {
          closeLists();
          html += `<h1>${renderInlineMarkdown(line.replace(/^#\s+/, ""))}</h1>`;
        } else if (/^>\s?(.+)/.test(line)) {
          closeLists();
          html += `<blockquote>${renderInlineMarkdown(line.replace(/^>\s?/, ""))}</blockquote>`;
        } else if (/^\s*[-*]\s+(.+)/.test(line)) {
          if (inOl) { html += "</ol>"; inOl = false; }
          if (!inUl) { html += "<ul>"; inUl = true; }
          html += `<li>${renderInlineMarkdown(line.replace(/^\s*[-*]\s+/, ""))}</li>`;
        } else if (/^\s*\d+\.\s+(.+)/.test(line)) {
          if (inUl) { html += "</ul>"; inUl = false; }
          if (!inOl) { html += "<ol>"; inOl = true; }
          html += `<li>${renderInlineMarkdown(line.replace(/^\s*\d+\.\s+/, ""))}</li>`;
        } else if (line.trim() === "") {
          closeLists();
        } else {
          closeLists();
          html += `<p>${renderInlineMarkdown(line)}</p>`;
        }
      }
      closeLists();
      return html;
    })
    .join("");
}

// --- Theme ---

function applyTheme(theme) {
  const mode = theme === "light" ? "light" : "dark";
  document.documentElement.setAttribute("data-theme", mode);
  if (mode === "dark") {
    themeLabelEl.textContent = "Light Mode";
    themeIconEl.innerHTML = `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41"/></svg>`;
  } else {
    themeLabelEl.textContent = "Dark Mode";
    themeIconEl.innerHTML = `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>`;
  }
}

// --- Helpers ---

function getActiveProvider() {
  if (!state.settings?.providers?.length) return null;
  return (
    state.settings.providers.find((p) => p.id === state.settings.activeProviderId) ||
    state.settings.providers[0]
  );
}

function getActiveConversation() {
  return state.conversations.find((c) => c.id === state.activeConvId) || null;
}

function isProviderReady(provider) {
  if (!provider) return false;
  const isLocal = /^https?:\/\/(localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\])/i.test(provider.baseUrl || "");
  return Boolean(provider.apiKey || isLocal);
}

// --- Rendering ---

function renderTopbar() {
  const providers = state.settings.providers || [];
  providerSelectEl.innerHTML = "";

  for (const p of providers) {
    const opt = document.createElement("option");
    opt.value = p.id;
    opt.textContent = p.name;
    providerSelectEl.appendChild(opt);
  }

  const active = getActiveProvider();
  if (active) {
    providerSelectEl.value = active.id;
    modelSelectEl.innerHTML = "";
    const models = active.models?.length ? active.models : ["deepseek-chat"];
    for (const m of models) {
      const opt = document.createElement("option");
      opt.value = m;
      opt.textContent = m;
      modelSelectEl.appendChild(opt);
    }
    if (models.includes(state.settings.activeModel)) {
      modelSelectEl.value = state.settings.activeModel;
    } else {
      state.settings.activeModel = models[0];
      modelSelectEl.value = models[0];
    }
    keyStatusDotEl.classList.toggle("ready", isProviderReady(active));
    messageInputEl.placeholder = `Message ${modelSelectEl.value}...`;
  }

  const hasSys = Boolean(state.settings.systemPrompt && state.settings.systemPrompt.trim());
  systemPromptBadgeEl.textContent = hasSys ? "Custom system prompt" : "Raw · 0 sys tokens";
}

function renderHistory() {
  historyListEl.innerHTML = "";
  if (state.conversations.length === 0) {
    historyListEl.innerHTML = '<div class="history-empty">No conversations yet</div>';
    return;
  }

  for (const conv of state.conversations) {
    const item = document.createElement("div");
    item.className = `history-item${conv.id === state.activeConvId ? " active" : ""}`;
    item.dataset.id = conv.id;

    const title = document.createElement("span");
    title.className = "history-title";
    title.textContent = conv.title || "New Chat";

    const actions = document.createElement("div");
    actions.className = "history-actions";

    const renameBtn = document.createElement("button");
    renameBtn.className = "history-act-btn";
    renameBtn.title = "Rename";
    renameBtn.innerHTML = `<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg>`;
    renameBtn.addEventListener("click", (e) => {
      e.stopPropagation();
      renameConversation(conv.id);
    });

    const delBtn = document.createElement("button");
    delBtn.className = "history-act-btn del";
    delBtn.title = "Delete";
    delBtn.innerHTML = `<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6"/></svg>`;
    delBtn.addEventListener("click", (e) => {
      e.stopPropagation();
      deleteConversation(conv.id);
    });

    actions.appendChild(renameBtn);
    actions.appendChild(delBtn);
    item.appendChild(title);
    item.appendChild(actions);

    item.addEventListener("click", () => {
      if (state.activeStreamId) return;
      state.activeConvId = conv.id;
      renderHistory();
      renderChat();
    });

    historyListEl.appendChild(item);
  }
}

function renderChat(scrollToBottom = true) {
  const conv = getActiveConversation();
  chatThreadEl.innerHTML = "";

  if (!conv || conv.messages.length === 0) {
    const provider = getActiveProvider();
    const ready = isProviderReady(provider);
    chatThreadEl.innerHTML = `
      <div class="empty-state">
        <div class="empty-logo">DS</div>
        <h1>DeepSeek BYOK</h1>
        <p>${
          ready
            ? `Connected to <strong>${escapeHtml(provider.name)}</strong> (${escapeHtml(state.settings.activeModel)}). Pure text chat with zero hidden system prompts.`
            : `Add your DeepSeek API key (or any OpenAI-compatible endpoint) to start chatting.`
        }</p>
        ${ready ? "" : '<button class="empty-cta" id="openKeysCta">Add API Key</button>'}
      </div>
    `;
    const cta = $("openKeysCta");
    if (cta) cta.addEventListener("click", openSettingsModal);
    return;
  }

  conv.messages.forEach((msg, index) => {
    const row = document.createElement("div");
    row.className = `msg-row ${msg.role}`;
    row.dataset.index = index;

    if (msg.role === "user") {
      const bubble = document.createElement("div");
      bubble.className = "msg-bubble";
      bubble.textContent = msg.content;
      row.appendChild(bubble);
    } else {
      const bubble = document.createElement("div");
      bubble.className = "msg-bubble";

      if (msg.error) {
        bubble.innerHTML = `<div class="msg-error">${escapeHtml(msg.error)}</div>`;
      } else {
        const { reasoning, content } = splitThinkTags(msg.content, msg.reasoning);
        if (reasoning) {
          const details = document.createElement("details");
          details.className = "think-box";
          if (state.activeStreamId && index === state.streamingMsgIndex && !content) {
            details.open = true;
          }
          details.innerHTML = `<summary>Thinking</summary><div class="think-content">${escapeHtml(reasoning)}</div>`;
          bubble.appendChild(details);
        }

        const mdDiv = document.createElement("div");
        mdDiv.className = "md-content";
        mdDiv.innerHTML = content ? renderMarkdown(content) : (state.activeStreamId && index === state.streamingMsgIndex ? '<span class="muted">...</span>' : "");
        bubble.appendChild(mdDiv);
      }

      row.appendChild(bubble);

      if (!state.activeStreamId || index !== state.streamingMsgIndex) {
        const meta = document.createElement("div");
        meta.className = "msg-meta";

        const copyBtn = document.createElement("button");
        copyBtn.className = "msg-copy-btn";
        copyBtn.textContent = "Copy";
        copyBtn.addEventListener("click", () => {
          navigator.clipboard.writeText(msg.content || "");
          copyBtn.textContent = "Copied";
          setTimeout(() => { copyBtn.textContent = "Copy"; }, 1400);
        });
        meta.appendChild(copyBtn);

        if (msg.usage && (msg.usage.prompt_tokens || msg.usage.completion_tokens)) {
          const usageSpan = document.createElement("span");
          usageSpan.textContent = `${msg.usage.prompt_tokens || 0} in · ${msg.usage.completion_tokens || 0} out`;
          meta.appendChild(usageSpan);
        }

        row.appendChild(meta);
      }
    }

    chatThreadEl.appendChild(row);
  });

  if (scrollToBottom) {
    scrollToBottomFn(true);
  } else {
    updateScrollBottomButton();
  }
}

function setStreamingUI(isStreaming) {
  sendBtnEl.classList.toggle("hidden", isStreaming);
  stopBtnEl.classList.toggle("hidden", !isStreaming);
  providerSelectEl.disabled = isStreaming;
  modelSelectEl.disabled = isStreaming;
}

// --- Conversation Actions ---

function createNewChat() {
  if (state.activeStreamId) return;
  state.activeConvId = null;
  renderHistory();
  renderChat();
  messageInputEl.focus();
}

async function renameConversation(id) {
  const conv = state.conversations.find((c) => c.id === id);
  if (!conv) return;
  const next = window.prompt("Rename conversation:", conv.title || "New Chat");
  if (next && next.trim()) {
    conv.title = next.trim();
    conv.updatedAt = Date.now();
    await window.api.saveConversation(conv);
    renderHistory();
  }
}

async function deleteConversation(id) {
  if (state.activeStreamId && state.activeConvId === id) {
    await window.api.stopChat(state.activeStreamId);
    state.activeStreamId = null;
    setStreamingUI(false);
  }
  await window.api.deleteConversation(id);
  state.conversations = state.conversations.filter((c) => c.id !== id);
  if (state.activeConvId === id) {
    state.activeConvId = state.conversations[0]?.id || null;
  }
  renderHistory();
  renderChat();
}

// --- Sending Messages ---

async function sendMessage() {
  if (state.activeStreamId) return;
  const text = messageInputEl.value.trim();
  if (!text) return;

  const provider = getActiveProvider();
  if (!provider || !isProviderReady(provider)) {
    openSettingsModal();
    return;
  }

  let conv = getActiveConversation();
  if (!conv) {
    conv = {
      id: crypto.randomUUID(),
      title: text.slice(0, 48).replace(/\s+/g, " "),
      createdAt: Date.now(),
      updatedAt: Date.now(),
      providerId: provider.id,
      model: state.settings.activeModel,
      messages: []
    };
    state.conversations.unshift(conv);
    state.activeConvId = conv.id;
  }

  conv.messages.push({ role: "user", content: text, timestamp: Date.now() });
  const assistantMsg = { role: "assistant", content: "", reasoning: "", timestamp: Date.now() };
  conv.messages.push(assistantMsg);
  conv.updatedAt = Date.now();
  conv.providerId = provider.id;
  conv.model = state.settings.activeModel;

  messageInputEl.value = "";
  autoResizeInput();

  const streamId = crypto.randomUUID();
  state.activeStreamId = streamId;
  state.streamingMsgIndex = conv.messages.length - 1;
  setStreamingUI(true);
  renderHistory();
  renderChat(true);

  const historyToSend = conv.messages.slice(0, -1).map((m) => ({
    role: m.role,
    content: m.content
  }));

  try {
    await window.api.sendChat({
      streamId,
      providerId: provider.id,
      model: state.settings.activeModel,
      messages: historyToSend
    });
  } catch (err) {
    handleStreamError({ streamId, error: err.message || String(err) });
  }
}

// Update only the active streaming message row instead of rebuilding the full chat thread DOM.
function updateStreamingMessageDOM(finalize = false) {
  const conv = getActiveConversation();
  if (!conv) return;
  const idx = state.streamingMsgIndex;
  const msg = conv.messages[idx];
  if (!msg) return;

  const row = chatThreadEl.querySelector(`.msg-row[data-index="${idx}"]`);
  if (!row) {
    renderChat(false);
    scrollToBottomFn(false);
    return;
  }

  const bubble = row.querySelector(".msg-bubble");
  if (!bubble) return;

  if (msg.error) {
    bubble.innerHTML = `<div class="msg-error">${escapeHtml(msg.error)}</div>`;
  } else {
    const { reasoning, content } = splitThinkTags(msg.content, msg.reasoning);
    let details = bubble.querySelector("details.think-box");
    if (reasoning) {
      if (!details) {
        details = document.createElement("details");
        details.className = "think-box";
        details.open = !content;
        const summary = document.createElement("summary");
        summary.textContent = "Thinking";
        summary.addEventListener("click", () => { details.dataset.userToggled = "1"; });
        const thinkBody = document.createElement("div");
        thinkBody.className = "think-content";
        details.appendChild(summary);
        details.appendChild(thinkBody);
        bubble.insertBefore(details, bubble.firstChild);
      }
      const thinkBody = details.querySelector(".think-content");
      if (thinkBody && thinkBody.textContent !== reasoning) {
        thinkBody.textContent = reasoning;
      }
      if (!details.dataset.userToggled) {
        details.open = !content;
      }
    }

    let mdDiv = bubble.querySelector(".md-content");
    if (!mdDiv) {
      mdDiv = document.createElement("div");
      mdDiv.className = "md-content";
      bubble.appendChild(mdDiv);
    }
    mdDiv.innerHTML = content ? renderMarkdown(content) : (!finalize ? '<span class="muted">...</span>' : "");
  }

  if (finalize) {
    renderChat(false);
  }
  scrollToBottomFn(false);
}

function scheduleStreamingDOMUpdate() {
  if (streamRenderRaf) return;
  streamRenderRaf = requestAnimationFrame(() => {
    streamRenderRaf = 0;
    updateStreamingMessageDOM(false);
  });
}

function handleStreamChunk({ streamId, contentDelta, reasoningDelta }) {
  if (streamId !== state.activeStreamId) return;
  const conv = getActiveConversation();
  if (!conv) return;
  const msg = conv.messages[state.streamingMsgIndex];
  if (!msg) return;

  if (reasoningDelta) msg.reasoning = (msg.reasoning || "") + reasoningDelta;
  if (contentDelta) msg.content = (msg.content || "") + contentDelta;

  scheduleStreamingDOMUpdate();
}

async function handleStreamDone({ streamId, usage }) {
  if (streamId !== state.activeStreamId) return;
  if (streamRenderRaf) {
    cancelAnimationFrame(streamRenderRaf);
    streamRenderRaf = 0;
  }
  const conv = getActiveConversation();
  if (conv && conv.messages[state.streamingMsgIndex]) {
    conv.messages[state.streamingMsgIndex].usage = usage || null;
    conv.updatedAt = Date.now();
    await window.api.saveConversation(conv);
  }
  state.activeStreamId = null;
  state.streamingMsgIndex = -1;
  setStreamingUI(false);
  renderHistory();
  renderChat(false);
  scrollToBottomFn(false);
  messageInputEl.focus();
}

async function handleStreamError({ streamId, error }) {
  if (streamId !== state.activeStreamId) return;
  if (streamRenderRaf) {
    cancelAnimationFrame(streamRenderRaf);
    streamRenderRaf = 0;
  }
  const conv = getActiveConversation();
  if (conv && conv.messages[state.streamingMsgIndex]) {
    conv.messages[state.streamingMsgIndex].error = error || "Request failed.";
    conv.updatedAt = Date.now();
    await window.api.saveConversation(conv);
  }
  state.activeStreamId = null;
  state.streamingMsgIndex = -1;
  setStreamingUI(false);
  renderChat(false);
  scrollToBottomFn(false);
}

// --- Settings Modal ---

function openSettingsModal() {
  state.draftSettings = JSON.parse(JSON.stringify(state.settings));
  state.editingProviderId = state.draftSettings.activeProviderId || state.draftSettings.providers[0]?.id;
  systemPromptInputEl.value = state.draftSettings.systemPrompt || "";
  tempInputEl.value = state.draftSettings.temperature ?? 1.0;
  tempValueEl.textContent = Number(tempInputEl.value).toFixed(1);
  fetchStatusEl.textContent = "";
  fetchStatusEl.className = "fetch-status";

  renderProviderList();
  loadProviderIntoForm();
  settingsModalEl.classList.remove("hidden");
}

function closeSettingsModal() {
  settingsModalEl.classList.add("hidden");
  state.draftSettings = null;
}

function syncFormToDraftProvider() {
  if (!state.draftSettings || !state.editingProviderId) return;
  const prov = state.draftSettings.providers.find((p) => p.id === state.editingProviderId);
  if (!prov) return;

  prov.name = provNameEl.value.trim() || "Custom Provider";
  prov.baseUrl = provBaseUrlEl.value.trim().replace(/\/+$/, "");
  prov.apiKey = provApiKeyEl.value.trim();
  prov.models = provModelsEl.value
    .split(/[\n,]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

function renderProviderList() {
  providerListEl.innerHTML = "";
  for (const p of state.draftSettings.providers) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = `provider-item${p.id === state.editingProviderId ? " active" : ""}`;
    const dotClass = isProviderReady(p) ? "status-dot ready" : "status-dot";
    btn.innerHTML = `<span class="history-title">${escapeHtml(p.name)}</span><span class="${dotClass}"></span>`;
    btn.addEventListener("click", () => {
      syncFormToDraftProvider();
      state.editingProviderId = p.id;
      renderProviderList();
      loadProviderIntoForm();
    });
    providerListEl.appendChild(btn);
  }
}

function loadProviderIntoForm() {
  const prov = state.draftSettings.providers.find((p) => p.id === state.editingProviderId);
  if (!prov) return;
  provNameEl.value = prov.name || "";
  provBaseUrlEl.value = prov.baseUrl || "";
  provApiKeyEl.value = prov.apiKey || "";
  provApiKeyEl.type = "password";
  $("toggleKeyVisBtn").textContent = "Show";
  provModelsEl.value = (prov.models || []).join("\n");
  fetchStatusEl.textContent = "";
  fetchStatusEl.className = "fetch-status";
}

function addProviderFromPreset(presetKey) {
  syncFormToDraftProvider();
  const base = PRESETS[presetKey] || {
    name: "Custom Provider",
    baseUrl: "https://api.deepseek.com/v1",
    models: ["deepseek-chat"]
  };
  const next = {
    id: crypto.randomUUID(),
    name: base.name,
    baseUrl: base.baseUrl,
    apiKey: "",
    models: [...base.models]
  };
  state.draftSettings.providers.push(next);
  state.editingProviderId = next.id;
  renderProviderList();
  loadProviderIntoForm();
  provApiKeyEl.focus();
}

function autoResizeInput() {
  messageInputEl.style.height = "auto";
  messageInputEl.style.height = Math.min(messageInputEl.scrollHeight, 180) + "px";
}

// --- Event Listeners ---

$("newChatBtn").addEventListener("click", createNewChat);
$("toggleSidebarBtn").addEventListener("click", () => sidebarEl.classList.toggle("collapsed"));
$("settingsBtn").addEventListener("click", openSettingsModal);
$("closeSettingsBtn").addEventListener("click", closeSettingsModal);
$("cancelSettingsBtn").addEventListener("click", closeSettingsModal);

$("themeToggleBtn").addEventListener("click", async () => {
  state.settings.theme = state.settings.theme === "light" ? "dark" : "light";
  applyTheme(state.settings.theme);
  state.settings = await window.api.saveSettings(state.settings);
});

providerSelectEl.addEventListener("change", async () => {
  state.settings.activeProviderId = providerSelectEl.value;
  const prov = getActiveProvider();
  state.settings.activeModel = prov?.models?.[0] || "deepseek-chat";
  state.settings = await window.api.saveSettings(state.settings);
  renderTopbar();
  renderChat(false);
});

modelSelectEl.addEventListener("change", async () => {
  state.settings.activeModel = modelSelectEl.value;
  state.settings = await window.api.saveSettings(state.settings);
  renderTopbar();
});

sendBtnEl.addEventListener("click", sendMessage);

stopBtnEl.addEventListener("click", async () => {
  if (state.activeStreamId) {
    await window.api.stopChat(state.activeStreamId);
  }
});

messageInputEl.addEventListener("input", autoResizeInput);
messageInputEl.addEventListener("keydown", (e) => {
  if (e.key === "Enter" && !e.shiftKey) {
    e.preventDefault();
    sendMessage();
  }
});

// Copy code button delegation
chatThreadEl.addEventListener("click", (e) => {
  const btn = e.target.closest("[data-copy-code]");
  if (!btn) return;
  const codeEl = btn.closest(".code-block")?.querySelector("code");
  if (!codeEl) return;
  navigator.clipboard.writeText(codeEl.textContent || "");
  btn.textContent = "Copied";
  setTimeout(() => { btn.textContent = "Copy"; }, 1400);
});

// Modal Controls
$("addProviderBtn").addEventListener("click", () => addProviderFromPreset(null));

document.querySelectorAll(".chip[data-preset]").forEach((chip) => {
  chip.addEventListener("click", () => addProviderFromPreset(chip.dataset.preset));
});

$("toggleKeyVisBtn").addEventListener("click", () => {
  const isPass = provApiKeyEl.type === "password";
  provApiKeyEl.type = isPass ? "text" : "password";
  $("toggleKeyVisBtn").textContent = isPass ? "Hide" : "Show";
});

$("fetchModelsBtn").addEventListener("click", async () => {
  fetchStatusEl.textContent = "Fetching models...";
  fetchStatusEl.className = "fetch-status";
  try {
    const models = await window.api.fetchModels({
      baseUrl: provBaseUrlEl.value.trim(),
      apiKey: provApiKeyEl.value.trim()
    });
    if (models.length === 0) {
      fetchStatusEl.textContent = "Endpoint returned no models.";
    } else {
      provModelsEl.value = models.join("\n");
      fetchStatusEl.textContent = `Loaded ${models.length} model(s).`;
      fetchStatusEl.className = "fetch-status ok";
      syncFormToDraftProvider();
    }
  } catch (err) {
    fetchStatusEl.textContent = err.message || "Failed to fetch models.";
    fetchStatusEl.className = "fetch-status err";
  }
});

$("deleteProviderBtn").addEventListener("click", () => {
  if (state.draftSettings.providers.length <= 1) {
    fetchStatusEl.textContent = "At least one provider is required.";
    fetchStatusEl.className = "fetch-status err";
    return;
  }
  state.draftSettings.providers = state.draftSettings.providers.filter(
    (p) => p.id !== state.editingProviderId
  );
  state.editingProviderId = state.draftSettings.providers[0].id;
  renderProviderList();
  loadProviderIntoForm();
});

tempInputEl.addEventListener("input", () => {
  tempValueEl.textContent = Number(tempInputEl.value).toFixed(1);
});

$("clearHistoryBtn").addEventListener("click", async () => {
  if (!window.confirm("Delete all saved conversations?")) return;
  await window.api.clearAllConversations();
  state.conversations = [];
  state.activeConvId = null;
  renderHistory();
  renderChat();
});

$("saveSettingsBtn").addEventListener("click", async () => {
  syncFormToDraftProvider();
  state.draftSettings.systemPrompt = systemPromptInputEl.value;
  state.draftSettings.temperature = Number(tempInputEl.value);
  if (!state.draftSettings.providers.some((p) => p.id === state.draftSettings.activeProviderId)) {
    state.draftSettings.activeProviderId = state.draftSettings.providers[0].id;
  }
  state.settings = await window.api.saveSettings(state.draftSettings);
  closeSettingsModal();
  renderTopbar();
  renderChat(false);
});

settingsModalEl.addEventListener("click", (e) => {
  if (e.target === settingsModalEl) closeSettingsModal();
});

window.addEventListener("keydown", (e) => {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "n") {
    e.preventDefault();
    createNewChat();
  } else if ((e.ctrlKey || e.metaKey) && e.key === ",") {
    e.preventDefault();
    if (settingsModalEl.classList.contains("hidden")) openSettingsModal();
    else closeSettingsModal();
  } else if (e.key === "Escape" && !settingsModalEl.classList.contains("hidden")) {
    closeSettingsModal();
  }
});

// --- Init ---

async function init() {
  state.settings = await window.api.getSettings();
  state.conversations = await window.api.listConversations();
  state.activeConvId = state.conversations[0]?.id || null;

  applyTheme(state.settings.theme);
  renderTopbar();
  renderHistory();
  renderChat(false);

  window.api.onChatChunk(handleStreamChunk);
  window.api.onChatDone(handleStreamDone);
  window.api.onChatError(handleStreamError);
}

init();
