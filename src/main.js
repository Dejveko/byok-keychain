const { app, BrowserWindow, ipcMain, safeStorage, shell } = require("electron");
const path = require("path");
const fs = require("fs");
const crypto = require("crypto");

let mainWindow = null;
const activeStreams = new Map();

function getDataPath(filename) {
  return path.join(app.getPath("userData"), filename);
}

function readJsonSafe(filePath, fallback) {
  try {
    if (!fs.existsSync(filePath)) return fallback;
    const raw = fs.readFileSync(filePath, "utf8");
    return JSON.parse(raw);
  } catch {
    return fallback;
  }
}

function writeJsonSafe(filePath, data) {
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  const tmpPath = `${filePath}.tmp`;
  fs.writeFileSync(tmpPath, JSON.stringify(data, null, 2), "utf8");
  fs.renameSync(tmpPath, filePath);
}

function encryptKey(plain) {
  if (!plain) return "";
  try {
    if (safeStorage.isEncryptionAvailable()) {
      return "enc:" + safeStorage.encryptString(plain).toString("base64");
    }
  } catch {
    // Fallback to plain storage if OS keyring is unavailable
  }
  return plain;
}

function decryptKey(stored) {
  if (!stored) return "";
  if (typeof stored === "string" && stored.startsWith("enc:")) {
    try {
      if (safeStorage.isEncryptionAvailable()) {
        const buf = Buffer.from(stored.slice(4), "base64");
        return safeStorage.decryptString(buf);
      }
    } catch {
      return "";
    }
  }
  return stored;
}

function defaultSettings() {
  return {
    theme: "dark",
    activeProviderId: "deepseek-official",
    activeModel: "deepseek-chat",
    systemPrompt: "",
    temperature: 1.0,
    providers: [
      {
        id: "deepseek-official",
        name: "DeepSeek Official",
        baseUrl: "https://api.deepseek.com/v1",
        apiKey: "",
        models: ["deepseek-chat", "deepseek-reasoner"]
      },
      {
        id: "local-ollama",
        name: "Local Ollama",
        baseUrl: "http://127.0.0.1:11434/v1",
        apiKey: "",
        models: ["deepseek-r1:8b"]
      }
    ]
  };
}

function loadSettings() {
  const defaults = defaultSettings();
  const stored = readJsonSafe(getDataPath("settings.json"), null);
  if (!stored) return defaults;

  const merged = {
    ...defaults,
    ...stored,
    providers: Array.isArray(stored.providers) && stored.providers.length > 0
      ? stored.providers.map((p) => ({
          id: p.id || crypto.randomUUID(),
          name: String(p.name || "Custom Provider"),
          baseUrl: String(p.baseUrl || "").replace(/\/+$/, ""),
          apiKey: decryptKey(p.apiKey || ""),
          models: Array.isArray(p.models) && p.models.length > 0 ? p.models : ["deepseek-chat"]
        }))
      : defaults.providers
  };

  if (!merged.providers.some((p) => p.id === merged.activeProviderId)) {
    merged.activeProviderId = merged.providers[0].id;
  }

  return merged;
}

function saveSettings(settings) {
  const sanitized = {
    theme: settings.theme === "light" ? "light" : "dark",
    activeProviderId: String(settings.activeProviderId || ""),
    activeModel: String(settings.activeModel || ""),
    systemPrompt: typeof settings.systemPrompt === "string" ? settings.systemPrompt : "",
    temperature: Number.isFinite(Number(settings.temperature))
      ? Math.min(2, Math.max(0, Number(settings.temperature)))
      : 1.0,
    providers: (Array.isArray(settings.providers) ? settings.providers : []).map((p) => ({
      id: p.id || crypto.randomUUID(),
      name: String(p.name || "Custom Provider").trim() || "Custom Provider",
      baseUrl: String(p.baseUrl || "").trim().replace(/\/+$/, ""),
      apiKey: encryptKey(String(p.apiKey || "").trim()),
      models: Array.isArray(p.models)
        ? p.models.map((m) => String(m).trim()).filter(Boolean)
        : []
    }))
  };

  writeJsonSafe(getDataPath("settings.json"), sanitized);
  return loadSettings();
}

function loadConversations() {
  const list = readJsonSafe(getDataPath("conversations.json"), []);
  return Array.isArray(list) ? list : [];
}

function saveConversations(list) {
  writeJsonSafe(getDataPath("conversations.json"), list);
}

function createWindow() {
  const settings = loadSettings();
  mainWindow = new BrowserWindow({
    width: 1120,
    height: 740,
    minWidth: 760,
    minHeight: 520,
    title: "DeepSeek BYOK",
    icon: path.join(__dirname, "..", "assets", "icon.png"),
    backgroundColor: settings.theme === "light" ? "#f7f8fa" : "#0d0f14",
    autoHideMenuBar: true,
    webPreferences: {
      preload: path.join(__dirname, "preload.js"),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true
    }
  });

  mainWindow.loadFile(path.join(__dirname, "renderer", "index.html"));

  mainWindow.webContents.setWindowOpenHandler(({ url }) => {
    if (url.startsWith("https://") || url.startsWith("http://")) {
      shell.openExternal(url);
    }
    return { action: "deny" };
  });
}

app.whenReady().then(() => {
  createWindow();

  app.on("activate", () => {
    if (BrowserWindow.getAllWindows().length === 0) createWindow();
  });
});

app.on("window-all-closed", () => {
  for (const controller of activeStreams.values()) {
    controller.abort();
  }
  activeStreams.clear();
  if (process.platform !== "darwin") app.quit();
});

// --- IPC: Settings ---

ipcMain.handle("settings:get", () => loadSettings());

ipcMain.handle("settings:save", (_event, nextSettings) => saveSettings(nextSettings));

// --- IPC: Providers ---

ipcMain.handle("providers:fetchModels", async (_event, { baseUrl, apiKey }) => {
  const cleanUrl = String(baseUrl || "").trim().replace(/\/+$/, "");
  if (!cleanUrl) throw new Error("Base URL is required.");

  const headers = { Accept: "application/json" };
  if (apiKey && String(apiKey).trim()) {
    headers.Authorization = `Bearer ${String(apiKey).trim()}`;
  }

  const res = await fetch(`${cleanUrl}/models`, {
    method: "GET",
    headers,
    signal: AbortSignal.timeout(15000)
  });

  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`HTTP ${res.status}: ${body.slice(0, 200) || res.statusText}`);
  }

  const json = await res.json();
  const data = Array.isArray(json.data) ? json.data : Array.isArray(json.models) ? json.models : [];
  const ids = data
    .map((item) => (typeof item === "string" ? item : item.id || item.name))
    .filter(Boolean)
    .sort();

  return Array.from(new Set(ids));
});

// --- IPC: Conversations ---

ipcMain.handle("conversations:list", () => {
  return loadConversations().sort((a, b) => (b.updatedAt || 0) - (a.updatedAt || 0));
});

ipcMain.handle("conversations:save", (_event, conversation) => {
  const list = loadConversations();
  const idx = list.findIndex((c) => c.id === conversation.id);
  if (idx >= 0) {
    list[idx] = conversation;
  } else {
    list.unshift(conversation);
  }
  saveConversations(list);
  return conversation;
});

ipcMain.handle("conversations:delete", (_event, id) => {
  const list = loadConversations().filter((c) => c.id !== id);
  saveConversations(list);
  return true;
});

ipcMain.handle("conversations:clearAll", () => {
  saveConversations([]);
  return true;
});

// --- IPC: Streaming Chat ---

ipcMain.handle("chat:stop", (_event, streamId) => {
  const controller = activeStreams.get(streamId);
  if (controller) {
    controller.abort();
    activeStreams.delete(streamId);
    return true;
  }
  return false;
});

ipcMain.handle("chat:send", async (event, payload) => {
  const { streamId, providerId, model, messages } = payload;
  const settings = loadSettings();
  const provider = settings.providers.find((p) => p.id === providerId);

  if (!provider) {
    throw new Error("Selected provider not found. Open Settings to configure a key.");
  }

  const baseUrl = String(provider.baseUrl || "").trim().replace(/\/+$/, "");
  if (!baseUrl) {
    throw new Error(`Provider "${provider.name}" has no Base URL configured.`);
  }

  const isLocal = /^https?:\/\/(localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\])(:\d+)?/i.test(baseUrl);
  if (!provider.apiKey && !isLocal) {
    throw new Error(`No API key set for "${provider.name}". Open Keys & Settings to add your key.`);
  }

  const apiMessages = [];
  if (settings.systemPrompt && settings.systemPrompt.trim().length > 0) {
    apiMessages.push({ role: "system", content: settings.systemPrompt.trim() });
  }
  for (const m of messages) {
    if (m.role === "user" || m.role === "assistant") {
      apiMessages.push({ role: m.role, content: m.content });
    }
  }

  const controller = new AbortController();
  activeStreams.set(streamId, controller);

  const headers = {
    "Content-Type": "application/json",
    Accept: "text/event-stream"
  };
  if (provider.apiKey) {
    headers.Authorization = `Bearer ${provider.apiKey}`;
  }

  const body = {
    model,
    messages: apiMessages,
    stream: true
  };

  if (!/reasoner/i.test(model) && Number.isFinite(settings.temperature)) {
    body.temperature = settings.temperature;
  }

  const sendToRenderer = (channel, data) => {
    if (!event.sender.isDestroyed()) {
      event.sender.send(channel, data);
    }
  };

  try {
    const response = await fetch(`${baseUrl}/chat/completions`, {
      method: "POST",
      headers,
      body: JSON.stringify(body),
      signal: controller.signal
    });

    if (!response.ok) {
      const errText = await response.text().catch(() => "");
      let errMsg = `HTTP ${response.status}: ${response.statusText}`;
      try {
        const parsed = JSON.parse(errText);
        if (parsed?.error?.message) errMsg = parsed.error.message;
      } catch {
        if (errText) errMsg = `${errMsg} — ${errText.slice(0, 300)}`;
      }
      throw new Error(errMsg);
    }

    const contentType = response.headers.get("content-type") || "";
    if (!response.body || contentType.includes("application/json")) {
      const json = await response.json();
      const choice = json.choices?.[0]?.message || {};
      if (choice.reasoning_content) {
        sendToRenderer("chat:chunk", { streamId, reasoningDelta: choice.reasoning_content });
      }
      if (choice.content) {
        sendToRenderer("chat:chunk", { streamId, contentDelta: choice.content });
      }
      sendToRenderer("chat:done", { streamId, usage: json.usage || null });
      return { ok: true };
    }

    const reader = response.body.getReader();
    const decoder = new TextDecoder("utf-8");
    let buffer = "";
    let usage = null;

    while (true) {
      const { value, done } = await reader.read();
      if (done) break;

      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split(/\r?\n/);
      buffer = lines.pop() || "";

      for (const rawLine of lines) {
        const line = rawLine.trim();
        if (!line || line.startsWith(":")) continue;
        if (!line.startsWith("data:")) continue;

        const dataStr = line.slice(5).trim();
        if (dataStr === "[DONE]") continue;

        let parsed;
        try {
          parsed = JSON.parse(dataStr);
        } catch {
          continue;
        }

        if (parsed.usage) {
          usage = parsed.usage;
        }

        const delta = parsed.choices?.[0]?.delta;
        if (!delta) continue;

        const contentDelta = typeof delta.content === "string" ? delta.content : "";
        const reasoningDelta =
          typeof delta.reasoning_content === "string"
            ? delta.reasoning_content
            : typeof delta.reasoning === "string"
              ? delta.reasoning
              : "";

        if (contentDelta || reasoningDelta) {
          sendToRenderer("chat:chunk", { streamId, contentDelta, reasoningDelta });
        }
      }
    }

    sendToRenderer("chat:done", { streamId, usage });
    return { ok: true };
  } catch (err) {
    if (err.name === "AbortError") {
      sendToRenderer("chat:done", { streamId, aborted: true, usage: null });
      return { ok: true, aborted: true };
    }
    sendToRenderer("chat:error", { streamId, error: err.message || String(err) });
    return { ok: false, error: err.message || String(err) };
  } finally {
    activeStreams.delete(streamId);
  }
});
