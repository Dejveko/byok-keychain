const { contextBridge, ipcRenderer } = require("electron");

contextBridge.exposeInMainWorld("api", {
  getSettings: () => ipcRenderer.invoke("settings:get"),
  saveSettings: (settings) => ipcRenderer.invoke("settings:save", settings),
  fetchModels: (params) => ipcRenderer.invoke("providers:fetchModels", params),

  listConversations: () => ipcRenderer.invoke("conversations:list"),
  saveConversation: (conv) => ipcRenderer.invoke("conversations:save", conv),
  deleteConversation: (id) => ipcRenderer.invoke("conversations:delete", id),
  clearAllConversations: () => ipcRenderer.invoke("conversations:clearAll"),

  sendChat: (payload) => ipcRenderer.invoke("chat:send", payload),
  stopChat: (streamId) => ipcRenderer.invoke("chat:stop", streamId),

  onChatChunk: (cb) => {
    const handler = (_event, data) => cb(data);
    ipcRenderer.on("chat:chunk", handler);
    return () => ipcRenderer.removeListener("chat:chunk", handler);
  },
  onChatDone: (cb) => {
    const handler = (_event, data) => cb(data);
    ipcRenderer.on("chat:done", handler);
    return () => ipcRenderer.removeListener("chat:done", handler);
  },
  onChatError: (cb) => {
    const handler = (_event, data) => cb(data);
    ipcRenderer.on("chat:error", handler);
    return () => ipcRenderer.removeListener("chat:error", handler);
  }
});
