# DeepSeek BYOK

A lightweight, distraction-free desktop chat client for **DeepSeek** and any OpenAI-compatible API endpoint (Ollama, LM Studio, OpenRouter, vLLM, etc.) on **Linux** and **Windows**.

## Features

- **Zero hidden prompt overhead:** Sends only your conversation messages by default (optional custom system prompt is blank out of the box).
- **DeepSeek-first BYOK:** Pre-configured for `https://api.deepseek.com/v1` (`deepseek-chat` and `deepseek-reasoner`), with collapsible reasoning display for `reasoning_content` and `<think>` blocks.
- **Multiple API keys & endpoints:** Add and switch between any number of API keys or local OpenAI-compatible servers, including one-click model fetching from `/models`.
- **Encrypted local key storage:** Uses OS keychain encryption (`safeStorage`) when available on Linux/Windows.
- **Conversation history:** Locally saved chats with auto-titling, inline rename, delete, and instant switching.
- **Light & Dark themes:** Clean minimal interface with persisted theme toggle.
- **Streaming responses & Markdown:** Real-time token streaming with stop button, formatted Markdown, and one-click code block copy.

## Getting Started

### Prerequisites

- Node.js 20+ and npm

### Run locally

```bash
npm install
npm start
```

### Build packages

**Linux (`.AppImage` and `.deb` — works great on Linux Mint / Ubuntu):**

```bash
npm run dist:linux
```

**Windows (`.exe` installer and portable `.exe`):**

```bash
npm run dist:win
```

Pre-built Linux and Windows binaries are also built automatically via GitHub Actions on every push and release tag.

## License

MIT
