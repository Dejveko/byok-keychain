# DeepSeek BYOK

A lightweight (~7 MB), distraction-free desktop chat client for **DeepSeek** and any OpenAI-compatible API endpoint (OpenRouter, Ollama, LM Studio, vLLM, etc.) on **Windows** and **Linux**.

Built with a native Go backend and OS WebView (Microsoft Edge WebView2 on Windows, WebKit2GTK on Linux) — instant startup without bundling a 200 MB browser runtime.

## Features

- **Ultra-lightweight single binary:** Uses the OS's built-in WebView instead of Electron.
- **Zero hidden prompt overhead:** Sends only your conversation messages by default (optional custom system prompt is blank out of the box).
- **DeepSeek-first BYOK:** Pre-configured for `https://api.deepseek.com/v1` (`deepseek-chat` and `deepseek-reasoner`), with collapsible reasoning display for `reasoning_content` and `<think>` blocks.
- **Multiple API keys & endpoints:** Add and switch between any number of API keys or local OpenAI-compatible servers, including one-click model fetching from `/models`.
- **Encrypted local key storage:** Uses Windows DPAPI (`CryptProtectData`) on Windows and local AES-256-GCM key storage on Linux.
- **Conversation history & themes:** Locally saved chats with auto-titling, rename, delete, and persisted Light/Dark themes.

## Building from Source

### Prerequisites

- **Go 1.22+**
- **Windows:** Windows 10/11 (WebView2 Runtime is pre-installed)
- **Linux (Ubuntu / Debian / Linux Mint):** `sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev`

### Build on Windows

```powershell
go run ./cmd/genwinres
go build -trimpath -ldflags="-s -w -H windowsgui" -o "DeepSeek BYOK.exe" .
```

### Build on Linux

```bash
go build -trimpath -ldflags="-s -w" -o deepseek-byok .
```

## License

MIT
