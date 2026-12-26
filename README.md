# BYOK Keychain

A lightweight (~4 MB), distraction-free chat client for **DeepSeek** and any OpenAI-compatible API endpoint (OpenRouter, Ollama, LM Studio, vLLM, etc.) on **Windows**, **Linux**, and **Android**.

Built with a native Go backend and OS WebView (Microsoft Edge WebView2 on Windows, WebKit2GTK on Linux, Android WebView on mobile) — instant startup without bundling a 200 MB browser runtime.

## Features

- **Ultra-lightweight single binary (~4 MB):** Uses the OS's built-in WebView instead of Electron.
- **Zero hidden prompt overhead:** Sends only your conversation messages by default (optional custom system prompt is blank out of the box).
- **DeepSeek-first BYOK:** Pre-configured for `https://api.deepseek.com/v1` (`deepseek-chat` and `deepseek-reasoner`), with collapsible reasoning display for `reasoning_content` and `<think>` blocks.
- **Per-provider attachment controls:** Enable **Photos & Images** (vision `image_url`, clipboard paste, drag & drop) and/or **Files & Documents** (code, TXT, MD, JSON, CSV, HTML, logs) individually for each provider.
- **Full HTML & Markdown in chat:** Renders Markdown tables, inline/block HTML tags, and includes a live sandboxed **Preview / Code** toggle on `html` and `svg` blocks.
- **Smooth streaming scroll:** Incremental `requestAnimationFrame` token updates let you freely scroll up and read while a model is generating, with a one-click jump-to-latest pill.
- **Encrypted local key storage:** Uses Windows DPAPI (`CryptProtectData`) on Windows and local AES-256-GCM key storage on Linux.
- **Conversation history & themes:** Locally saved chats with auto-titling, rename, delete, and persisted Light/Dark themes (including native OS titlebar theming).
- **Chat export:** Export any conversation as Markdown (`.md`), standalone themed HTML (`.html`), or JSON (`.json`).
- **Skills library:** Toggle reusable Markdown skill presets on demand or create/edit custom skills under your local config folder.
- **Execution modes (`Chat` / `Plan` / `Ask` / `Auto`):** Plain `Chat` stays untouched by default; pick an optional workspace folder to unlock read-only `Plan`, approval-gated `Ask`, or autonomous `Auto` file and command tools strictly jailed inside that folder.
- **Multi-bot orchestrator:** Toggle **Orchestrate** to split complex tasks into specialist roles, adjust the recommended simultaneous bot count (`1–6`), and approve inline (with a **"Don't ask again"** toggle to run future plans automatically).

## Interactive Installer Wizard

The easiest way to install **BYOK Keychain** is the interactive setup wizard (`install.sh` on Linux, `install.ps1` on Windows). It:

1. Checks and installs required OS runtime dependencies (`libgtk-3-0` / `libwebkit2gtk-4.1-0` on Linux, WebView2 check on Windows).
2. Prompts you for the **install location**.
3. Asks whether you want a **Desktop shortcut** (and marks it trusted on Linux Mint Cinnamon).
4. Downloads the latest release binary from GitHub and sets up app menu entries.
5. Automatically deletes the installer wizard file once installation finishes.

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

Pre-built Windows (`.exe`), Linux (`.deb` + standalone binary), and Android (`.apk`) packages are built automatically via GitHub Actions on every push and `v*` release tag.

### Android (`.apk`)

Download **`BYOK-Keychain-android.apk`** directly from the [GitHub Releases](https://github.com/Dejveko/byok-keychain/releases/latest) page and tap to install on Android 7.0+ (`arm64-v8a` / `x86_64`).

## License

MIT

---

## Quick Install (All Dependencies + Installer to Desktop)

### Linux (Ubuntu / Debian / Linux Mint Cinnamon)

Checks `curl` (installs only if missing), downloads the interactive setup wizard to your Desktop, installs any missing GTK/WebKit dependencies, lets you choose install folder + Desktop shortcut, and removes the wizard afterward:

```bash
command -v curl >/dev/null || (sudo apt-get update && sudo apt-get install -y curl); curl -fsSL https://raw.githubusercontent.com/Dejveko/byok-keychain/main/install.sh -o ~/Desktop/byok-install.sh && chmod +x ~/Desktop/byok-install.sh && ~/Desktop/byok-install.sh
```

### Windows (PowerShell)

Checks WebView2, downloads the interactive setup wizard to your Desktop, runs it (choose install folder + Desktop shortcut), and removes the wizard afterward:

```powershell
$wiz = "$HOME\Desktop\byok-install.ps1"; Invoke-WebRequest -Uri "https://raw.githubusercontent.com/Dejveko/byok-keychain/main/install.ps1" -OutFile $wiz -UseBasicParsing; powershell -ExecutionPolicy Bypass -File $wiz
```
