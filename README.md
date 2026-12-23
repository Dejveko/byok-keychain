# BYOK Keychain

A lightweight (~4 MB), distraction-free desktop chat client for **DeepSeek** and any OpenAI-compatible API endpoint (OpenRouter, Ollama, LM Studio, vLLM, etc.) on **Windows** and **Linux**.

Built with a native Go backend and OS WebView (Microsoft Edge WebView2 on Windows, WebKit2GTK on Linux) — instant startup without bundling a 200 MB browser runtime.

## Features

- **Ultra-lightweight single binary (~4 MB):** Uses the OS's built-in WebView instead of Electron.
- **Zero hidden prompt overhead:** Sends only your conversation messages by default (optional custom system prompt is blank out of the box).
- **DeepSeek-first BYOK:** Pre-configured for `https://api.deepseek.com/v1` (`deepseek-chat` and `deepseek-reasoner`), with collapsible reasoning display for `reasoning_content` and `<think>` blocks.
- **Per-provider attachment controls:** Enable **Photos & Images** (vision `image_url`, clipboard paste, drag & drop) and/or **Files & Documents** (code, TXT, MD, JSON, CSV, HTML, logs) individually for each provider.
- **Full HTML & Markdown in chat:** Renders Markdown tables, inline/block HTML tags, and includes a live sandboxed **Preview / Code** toggle on `html` and `svg` blocks.
- **Smooth streaming scroll:** Incremental `requestAnimationFrame` token updates let you freely scroll up and read while a model is generating, with a one-click jump-to-latest pill.
- **Encrypted local key storage:** Uses Windows DPAPI (`CryptProtectData`) on Windows and local AES-256-GCM key storage on Linux.
- **Conversation history & themes:** Locally saved chats with auto-titling, rename, delete, and persisted Light/Dark themes (including native OS titlebar theming).

## Building from Source

### Prerequisites

- **Go 1.22+**
- **Windows:** Windows 10/11 (WebView2 Runtime is pre-installed)
- **Linux (Ubuntu / Debian / Linux Mint):** `sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev`

### Build on Windows

```powershell
go run ./cmd/genwinres
go build -trimpath -ldflags="-s -w -H windowsgui" -o "BYOK Keychain.exe" .
```

### Build on Linux

```bash
go build -trimpath -ldflags="-s -w" -o byok-keychain .
```

Pre-built Windows (`.exe`) and Linux (`.deb` + standalone binary) packages are built automatically via GitHub Actions on every push and `v*` release tag.

## License

MIT
