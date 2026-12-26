const state = {
  settings: null,
  draftSettings: null,
  editingProviderId: null,
  conversations: [],
  activeConvId: null,
  activeStreamId: null,
  streamingMsgIndex: -1,
  autoScroll: true,
  pendingAttachments: [],
  skills: [],
  activeSkillIds: [],
  editingSkillId: null,
  activeApprovals: [],
  viewMode: "chat",
  agentSubMode: "ask",
  orchestrate: false,
  orchPhase: "",
  pendingOrchPlan: null
};

const PRESETS = {
  deepseek: {
    name: "DeepSeek Official",
    baseUrl: "https://api.deepseek.com/v1",
    models: ["deepseek-chat", "deepseek-reasoner"],
    allowImages: false,
    allowFiles: true
  },
  openrouter: {
    name: "OpenRouter",
    baseUrl: "https://openrouter.ai/api/v1",
    models: ["deepseek/deepseek-chat", "deepseek/deepseek-r1", "google/gemini-2.5-flash"],
    allowImages: true,
    allowFiles: true
  },
  ollama: {
    name: "Local Ollama",
    baseUrl: "http://127.0.0.1:11434/v1",
    models: ["deepseek-r1:8b"],
    allowImages: true,
    allowFiles: true
  },
  lmstudio: {
    name: "LM Studio",
    baseUrl: "http://127.0.0.1:1234/v1",
    models: ["local-model"],
    allowImages: true,
    allowFiles: true
  }
};

// DOM Elements
const $ = (id) => document.getElementById(id);
const sidebarEl = $("sidebar");
const mainAreaEl = $("mainArea");
const historyListEl = $("historyList");
const chatViewportEl = $("chatViewport");
const chatThreadEl = $("chatThread");
const scrollBottomBtnEl = $("scrollBottomBtn");
const messageInputEl = $("messageInput");
const sendBtnEl = $("sendBtn");
const stopBtnEl = $("stopBtn");
const attachBtnEl = $("attachBtn");
const attachBtnLabelEl = $("attachBtnLabel");
const fileInputEl = $("fileInput");
const attachmentStripEl = $("attachmentStrip");
const composerNoticeEl = $("composerNotice");
const dropOverlayEl = $("dropOverlay");
const dropOverlayTextEl = $("dropOverlayText");
const providerSelectEl = $("providerSelect");
const modelSelectEl = $("modelSelect");
const workspacePillEl = $("workspacePill");
const workspaceBtnEl = $("workspaceBtn");
const workspaceLabelEl = $("workspaceLabel");
const workspaceClearBtnEl = $("workspaceClearBtn");
const viewSwitcherEl = $("viewSwitcher");
const skillsPopoverWrapEl = $("skillsPopoverWrap");
const modeSelectorEl = $("modeSelector");
const orchestrateBtnEl = $("orchestrateBtn");
const composerHintEl = $("composerHint");
const attachCapBadgeEl = $("attachCapBadge");
const systemPromptBadgeEl = $("systemPromptBadge");
const exportBtnEl = $("exportBtn");
const exportMenuEl = $("exportMenu");
const skillsBtnEl = $("skillsBtn");
const skillsBtnLabelEl = $("skillsBtnLabel");
const skillsPopoverEl = $("skillsPopover");
const skillsChecklistEl = $("skillsChecklist");
const skillsModalEl = $("skillsModal");
const skillsManagerListEl = $("skillsManagerList");
const skillNameInputEl = $("skillNameInput");
const skillDescInputEl = $("skillDescInput");
const skillModeInputEl = $("skillModeInput");
const skillPromptInputEl = $("skillPromptInput");
const skillStatusEl = $("skillStatus");
const keyStatusDotEl = $("keyStatusDot");
const themeIconEl = $("themeIcon");
const themeLabelEl = $("themeLabel");

// Lightbox Elements
const lightboxModalEl = $("lightboxModal");
const lightboxImgEl = $("lightboxImg");
const lightboxCaptionEl = $("lightboxCaption");

// Modal Elements
const settingsModalEl = $("settingsModal");
const providerListEl = $("providerList");
const provNameEl = $("provName");
const provBaseUrlEl = $("provBaseUrl");
const provApiKeyEl = $("provApiKey");
const provModelsEl = $("provModels");
const provAllowImagesEl = $("provAllowImages");
const provAllowFilesEl = $("provAllowFiles");
const fetchStatusEl = $("fetchStatus");
const systemPromptInputEl = $("systemPromptInput");
const autoApproveOrchInputEl = $("autoApproveOrchInput");
const tempInputEl = $("tempInput");
const tempValueEl = $("tempValue");

// --- Scroll Management (Sticky Auto-Scroll without fighting user scroll) ---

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

function scrollToBottom(force = false) {
  if (force) {
    state.autoScroll = true;
  }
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

// Immediately release sticky scroll when user wheels upward
chatViewportEl.addEventListener(
  "wheel",
  (e) => {
    if (e.deltaY < 0) {
      state.autoScroll = false;
      updateScrollBottomButton();
    } else if (e.deltaY > 0 && isViewportNearBottom(36)) {
      state.autoScroll = true;
      updateScrollBottomButton();
    }
  },
  { passive: true }
);

chatViewportEl.addEventListener(
  "touchmove",
  () => {
    if (!isViewportNearBottom(42)) {
      state.autoScroll = false;
      updateScrollBottomButton();
    }
  },
  { passive: true }
);

chatViewportEl.addEventListener(
  "scroll",
  () => {
    if (isProgrammaticScroll) return;
    state.autoScroll = isViewportNearBottom(36);
    updateScrollBottomButton();
  },
  { passive: true }
);

scrollBottomBtnEl.addEventListener("click", () => {
  scrollToBottom(true);
});

// --- HTML Sanitization, Markdown, & Live HTML Preview ---

const KNOWN_HTML_TAGS = new Set([
  "a", "abbr", "address", "article", "aside", "b", "bdi", "bdo", "blockquote", "body", "br",
  "button", "caption", "cite", "code", "col", "colgroup", "data", "dd", "del", "details",
  "dfn", "div", "dl", "dt", "em", "figcaption", "figure", "footer", "h1", "h2", "h3", "h4",
  "h5", "h6", "head", "header", "hgroup", "hr", "html", "i", "iframe", "img", "input", "ins",
  "kbd", "label", "li", "link", "main", "mark", "meta", "meter", "nav", "noscript", "object",
  "ol", "optgroup", "option", "output", "p", "picture", "pre", "progress", "q", "rp", "rt",
  "ruby", "s", "samp", "script", "section", "select", "small", "source", "span", "strong",
  "style", "sub", "summary", "sup", "svg", "path", "circle", "rect", "line", "polyline",
  "polygon", "ellipse", "g", "defs", "lineargradient", "radialgradient", "stop", "text",
  "tspan", "table", "tbody", "td", "template", "textarea", "tfoot", "th", "thead", "time",
  "title", "tr", "u", "ul", "var", "wbr"
]);

const SAFE_CHAT_TAGS = new Set([
  "a", "abbr", "b", "blockquote", "br", "caption", "cite", "code", "col", "colgroup", "dd",
  "del", "details", "dfn", "div", "dl", "dt", "em", "figcaption", "figure", "h1", "h2", "h3",
  "h4", "h5", "h6", "hr", "i", "img", "ins", "kbd", "li", "mark", "meter", "ol", "p", "pre",
  "progress", "q", "rp", "rt", "ruby", "s", "samp", "section", "small", "span", "strong",
  "sub", "summary", "sup", "table", "tbody", "td", "tfoot", "th", "thead", "time", "tr", "u",
  "ul", "var", "wbr", "svg", "path", "circle", "rect", "line", "polyline", "polygon",
  "ellipse", "g", "defs", "lineargradient", "radialgradient", "stop", "text", "tspan"
]);

const DANGEROUS_DROP_TAGS = new Set(["script", "style", "iframe", "object", "embed", "applet", "meta", "link", "base"]);

const SAFE_GLOBAL_ATTRS = new Set(["title", "align", "colspan", "rowspan", "open", "start", "reversed", "width", "height", "dir", "lang", "aria-label"]);
const SAFE_SVG_ATTRS = new Set([
  "viewbox", "xmlns", "fill", "stroke", "stroke-width", "stroke-linecap", "stroke-linejoin",
  "d", "cx", "cy", "r", "rx", "ry", "x", "y", "x1", "y1", "x2", "y2", "points", "transform",
  "opacity", "offset", "stop-color", "stop-opacity", "id", "gradientunits", "text-anchor", "font-size"
]);

function escapeHtml(str) {
  return String(str)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

// Preserves real HTML tags while escaping non-HTML angle brackets like vector<int> or <API_KEY>
function protectUnknownAngleBrackets(str) {
  return str.replace(/<(\/?)([a-zA-Z][\w:-]*)(\s[^<>]*?)?>/g, (full, slash, tagName) => {
    if (KNOWN_HTML_TAGS.has(tagName.toLowerCase())) {
      return full;
    }
    return escapeHtml(full);
  });
}

function sanitizeStyleValue(styleStr) {
  const clean = [];
  const allowedProps = new Set([
    "color", "background", "background-color", "border", "border-color", "border-radius",
    "padding", "margin", "font-weight", "font-style", "font-size", "text-align",
    "text-decoration", "display", "gap", "max-width", "width", "opacity"
  ]);
  for (const part of String(styleStr).split(";")) {
    const idx = part.indexOf(":");
    if (idx === -1) continue;
    const prop = part.slice(0, idx).trim().toLowerCase();
    const val = part.slice(idx + 1).trim();
    if (!allowedProps.has(prop)) continue;
    if (/url\s*\(|expression\s*\(|javascript:/i.test(val)) continue;
    clean.push(`${prop}: ${val}`);
  }
  return clean.join("; ");
}

function sanitizeChatHTML(dirtyHtml) {
  const doc = new DOMParser().parseFromString(`<div>${dirtyHtml}</div>`, "text/html");
  const root = doc.body.firstElementChild;
  if (!root) return "";

  function cleanNode(node) {
    if (node.nodeType === Node.TEXT_NODE) {
      return document.createTextNode(node.textContent || "");
    }
    if (node.nodeType !== Node.ELEMENT_NODE) {
      return null;
    }

    const tag = node.tagName.toLowerCase();

    if (DANGEROUS_DROP_TAGS.has(tag)) {
      return null;
    }

    if (!SAFE_CHAT_TAGS.has(tag)) {
      const frag = document.createDocumentFragment();
      for (const child of Array.from(node.childNodes)) {
        const cleaned = cleanNode(child);
        if (cleaned) frag.appendChild(cleaned);
      }
      return frag;
    }

    const isSvg = tag === "svg" || node.namespaceURI === "http://www.w3.org/2000/svg";
    const el = isSvg
      ? document.createElementNS("http://www.w3.org/2000/svg", tag)
      : document.createElement(tag);

    for (const attr of Array.from(node.attributes)) {
      const name = attr.name.toLowerCase();
      const val = attr.value;
      if (name.startsWith("on")) continue;

      if (tag === "a" && name === "href") {
        if (/^(https?:|mailto:|#)/i.test(val.trim())) {
          el.setAttribute("href", val.trim());
          el.setAttribute("target", "_blank");
          el.setAttribute("rel", "noopener noreferrer");
        }
      } else if (tag === "img" && (name === "src" || name === "alt")) {
        if (name === "alt") {
          el.setAttribute("alt", val);
        } else if (/^(data:image\/|https?:\/\/)/i.test(val.trim())) {
          el.setAttribute("src", val.trim());
        }
      } else if (name === "class" && (val === "inline-code" || val === "muted")) {
        el.setAttribute("class", val);
      } else if (name === "style") {
        const safeStyle = sanitizeStyleValue(val);
        if (safeStyle) el.setAttribute("style", safeStyle);
      } else if (SAFE_GLOBAL_ATTRS.has(name) || (isSvg && SAFE_SVG_ATTRS.has(name))) {
        el.setAttribute(attr.name, val);
      }
    }

    for (const child of Array.from(node.childNodes)) {
      const cleaned = cleanNode(child);
      if (cleaned) el.appendChild(cleaned);
    }
    return el;
  }

  const outWrap = document.createElement("div");
  for (const child of Array.from(root.childNodes)) {
    const cleaned = cleanNode(child);
    if (cleaned) outWrap.appendChild(cleaned);
  }
  return outWrap.innerHTML;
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

function buildPreviewSrcdoc(rawHtml, lang) {
  const trimmed = rawHtml.trim();
  if (lang === "svg" || /^<svg[\s>]/i.test(trimmed)) {
    return `<!DOCTYPE html><html><head><meta charset="utf-8"><style>html,body{margin:0;padding:16px;display:flex;align-items:center;justify-content:center;min-height:100vh;background:#fff;font-family:system-ui,sans-serif;}svg{max-width:100%;height:auto;}</style></head><body>${trimmed}</body></html>`;
  }
  if (/<!doctype\s+html|<html[\s>]/i.test(trimmed)) {
    return trimmed;
  }
  return `<!DOCTYPE html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><style>body{font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif;margin:16px;line-height:1.5;color:#141824;background:#fff;}</style></head><body>${trimmed}</body></html>`;
}

function renderCodeBlockCard(code, rawLang, isStreaming) {
  const lang = (rawLang || "text").toLowerCase();
  const isPreviewable = lang === "html" || lang === "htm" || lang === "svg";
  const encoded = escapeHtml(code);
  const safeLang = escapeHtml(rawLang || "text");

  if (!isPreviewable) {
    return `<div class="code-block"><div class="code-header"><span>${safeLang}</span><div class="code-header-actions"><button class="code-copy" type="button" data-copy-code="1">Copy</button></div></div><pre><code>${encoded}</code></pre></div>`;
  }

  // Default to Code tab while actively streaming to prevent iframe flicker, and allow switching to Preview anytime
  const showPreviewDefault = !isStreaming;
  const srcdocAttr = escapeHtml(buildPreviewSrcdoc(code, lang));

  return `<div class="code-block" data-html-block="1"><div class="code-header"><span>${safeLang}</span><div class="code-header-actions"><button class="code-tab-btn${showPreviewDefault ? " active" : ""}" type="button" data-view-tab="preview">Preview</button><button class="code-tab-btn${showPreviewDefault ? "" : " active"}" type="button" data-view-tab="code">Code</button><button class="code-copy" type="button" data-copy-code="1">Copy</button></div></div><div class="html-preview-wrap${showPreviewDefault ? "" : " hidden"}"><iframe class="html-preview-frame" sandbox="allow-scripts" referrerpolicy="no-referrer" srcdoc="${srcdocAttr}"></iframe></div><pre class="${showPreviewDefault ? "hidden" : ""}"><code>${encoded}</code></pre></div>`;
}

function renderInlineMarkdown(text) {
  // 1. Extract inline code spans first so markdown/HTML inside `...` is never altered
  const codeTokens = [];
  let working = String(text).replace(/`([^`\n]+)`/g, (_m, inner) => {
    const token = `\x00CODE${codeTokens.length}\x00`;
    codeTokens.push(`<code class="inline-code">${escapeHtml(inner)}</code>`);
    return token;
  });

  // 2. Escape unknown angle brackets while preserving valid inline HTML tags & HTML entities
  working = protectUnknownAngleBrackets(working);

  // 3. Markdown images & links
  working = working.replace(
    /!\[([^\]]*)\]\((https?:\/\/[^\s)]+|data:image\/[^\s)]+)\)/g,
    (_m, alt, url) => `<img src="${escapeHtml(url)}" alt="${escapeHtml(alt)}" />`
  );
  working = working.replace(
    /\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g,
    (_m, label, url) => `<a href="${escapeHtml(url)}" target="_blank" rel="noopener noreferrer">${label}</a>`
  );

  // 4. Bold, italic, strikethrough
  working = working.replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>");
  working = working.replace(/~~([^~]+)~~/g, "<del>$1</del>");
  working = working.replace(/(^|[^*])\*([^*\n]+)\*(?!\*)/g, "$1<em>$2</em>");

  // 5. Restore inline code tokens
  working = working.replace(/\x00CODE(\d+)\x00/g, (_m, idx) => codeTokens[Number(idx)] || "");
  return working;
}

function parseMarkdownTable(lines, startIdx) {
  if (startIdx + 1 >= lines.length) return null;
  const headerLine = lines[startIdx].trim();
  const sepLine = lines[startIdx + 1].trim();
  if (!headerLine.includes("|")) return null;
  if (!/^\|?[\s:-]+\|[\s|:-]*$/.test(sepLine)) return null;

  const splitCells = (row) => {
    let trimmed = row.trim();
    if (trimmed.startsWith("|")) trimmed = trimmed.slice(1);
    if (trimmed.endsWith("|")) trimmed = trimmed.slice(0, -1);
    return trimmed.split("|").map((c) => c.trim());
  };

  const headers = splitCells(headerLine);
  let html = "<table><thead><tr>";
  for (const h of headers) {
    html += `<th>${renderInlineMarkdown(h)}</th>`;
  }
  html += "</tr></thead><tbody>";

  let i = startIdx + 2;
  while (i < lines.length && lines[i].trim().includes("|") && lines[i].trim() !== "") {
    const cells = splitCells(lines[i]);
    html += "<tr>";
    for (let c = 0; c < headers.length; c++) {
      html += `<td>${renderInlineMarkdown(cells[c] || "")}</td>`;
    }
    html += "</tr>";
    i++;
  }
  html += "</tbody></table>";
  return { html, nextIdx: i };
}

const CONTAINER_TAG_OPEN_G = /<(table|div|section|article|details|ul|ol|dl|blockquote|pre|figure|svg)\b[^<>]*>/gi;
const CONTAINER_TAG_CLOSE_G = /<\/(table|div|section|article|details|ul|ol|dl|blockquote|pre|figure|svg)\s*>/gi;
const BLOCK_HTML_START_RE = /^\s*<(table|div|section|article|details|ul|ol|dl|blockquote|pre|figure|svg|hr|p|h[1-6])\b/i;

function countContainerDelta(line) {
  let delta = 0;
  const opens = line.match(CONTAINER_TAG_OPEN_G);
  if (opens) {
    for (const tok of opens) {
      if (!/\/>\s*$/.test(tok)) delta++;
    }
  }
  const closes = line.match(CONTAINER_TAG_CLOSE_G);
  if (closes) {
    delta -= closes.length;
  }
  return delta;
}

function renderMarkdown(text, isStreaming = false) {
  if (!text) return "";

  // Detect raw full HTML document (or <style>+HTML widget) sent outside code fences
  const trimmedAll = text.trim();
  if (
    /^<!doctype\s+html[\s>]/i.test(trimmedAll) ||
    /^<html[\s>][\s\S]*<\/html>$/i.test(trimmedAll) ||
    (/^<style[\s>][\s\S]*<\/style>\s*<[a-z]/i.test(trimmedAll))
  ) {
    return renderCodeBlockCard(trimmedAll, "html", isStreaming);
  }

  const blocks = [];
  const fenceRegex = /```([\w+-]*)\r?\n([\s\S]*?)```/g;
  let lastIdx = 0;
  let match;

  while ((match = fenceRegex.exec(text)) !== null) {
    if (match.index > lastIdx) {
      blocks.push({ type: "text", value: text.slice(lastIdx, match.index) });
    }
    blocks.push({ type: "code", lang: match[1] || "text", value: match[2].replace(/\r?\n$/, "") });
    lastIdx = fenceRegex.lastIndex;
  }
  if (lastIdx < text.length) {
    const tail = text.slice(lastIdx);
    // Handle unclosed code fence while streaming
    const openFence = tail.match(/^([\s\S]*?)```([\w+-]*)\r?\n([\s\S]*)$/);
    if (isStreaming && openFence) {
      if (openFence[1]) blocks.push({ type: "text", value: openFence[1] });
      blocks.push({ type: "code", lang: openFence[2] || "text", value: openFence[3] });
    } else {
      blocks.push({ type: "text", value: tail });
    }
  }

  return blocks
    .map((block) => {
      if (block.type === "code") {
        return renderCodeBlockCard(block.value, block.lang, isStreaming);
      }

      const lines = block.value.split(/\r?\n/);
      let html = "";
      let inUl = false;
      let inOl = false;
      let htmlBlockDepth = 0;
      let htmlBlockBuf = [];

      const closeLists = () => {
        if (inUl) { html += "</ul>"; inUl = false; }
        if (inOl) { html += "</ol>"; inOl = false; }
      };

      for (let i = 0; i < lines.length; i++) {
        const line = lines[i];

        // Pass multi-line raw HTML blocks (<table...>...</table>, nested <div>, <details>, etc.) straight to sanitizer intact
        if (htmlBlockDepth > 0) {
          htmlBlockBuf.push(line);
          htmlBlockDepth += countContainerDelta(line);
          if (htmlBlockDepth <= 0) {
            htmlBlockDepth = 0;
            html += protectUnknownAngleBrackets(htmlBlockBuf.join("\n"));
            htmlBlockBuf = [];
          }
          continue;
        }

        if (BLOCK_HTML_START_RE.test(line)) {
          closeLists();
          const delta = countContainerDelta(line);
          if (delta <= 0) {
            html += protectUnknownAngleBrackets(line);
          } else {
            htmlBlockDepth = delta;
            htmlBlockBuf.push(line);
          }
          continue;
        }

        // Markdown Table check
        const tableParsed = parseMarkdownTable(lines, i);
        if (tableParsed) {
          closeLists();
          html += tableParsed.html;
          i = tableParsed.nextIdx - 1;
          continue;
        }

        const headingMatch = line.match(/^(#{1,6})\s+(.+)/);
        if (headingMatch) {
          closeLists();
          const lvl = headingMatch[1].length;
          html += `<h${lvl}>${renderInlineMarkdown(headingMatch[2])}</h${lvl}>`;
        } else if (/^\s*([-*_])\s*\1\s*\1[\s-*_]*$/.test(line)) {
          closeLists();
          html += "<hr />";
        } else if (/^>\s?(.*)/.test(line)) {
          closeLists();
          html += `<blockquote>${renderInlineMarkdown(line.replace(/^>\s?/, ""))}</blockquote>`;
        } else if (/^\s*[-*+]\s+(.+)/.test(line)) {
          if (inOl) { html += "</ol>"; inOl = false; }
          if (!inUl) { html += "<ul>"; inUl = true; }
          html += `<li>${renderInlineMarkdown(line.replace(/^\s*[-*+]\s+/, ""))}</li>`;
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

      if (htmlBlockBuf.length > 0) {
        html += protectUnknownAngleBrackets(htmlBlockBuf.join("\n"));
      }
      closeLists();
      return sanitizeChatHTML(html);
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

function formatBytes(bytes) {
  if (!Number.isFinite(bytes) || bytes < 1024) return `${bytes || 0} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

let noticeTimer = 0;
function showComposerNotice(msg) {
  clearTimeout(noticeTimer);
  composerNoticeEl.textContent = msg;
  composerNoticeEl.classList.remove("hidden");
  noticeTimer = setTimeout(() => {
    composerNoticeEl.classList.add("hidden");
  }, 4200);
}

// --- Attachment Handling ---

function updateAttachmentControls() {
  const active = getActiveProvider();
  const canImg = Boolean(active?.allowImages);
  const canFile = Boolean(active?.allowFiles);

  if (!canImg && !canFile) {
    attachBtnEl.classList.add("hidden");
    attachCapBadgeEl.classList.add("hidden");
    if (state.pendingAttachments.length > 0) {
      state.pendingAttachments = [];
      renderPendingAttachments();
    }
    return;
  }

  attachBtnEl.classList.remove("hidden");
  if (canImg && canFile) {
    attachBtnLabelEl.textContent = "Attach";
    attachBtnEl.title = "Attach photos or files (or paste / drag & drop)";
    fileInputEl.accept = "";
    attachCapBadgeEl.textContent = "Photos + Files";
    dropOverlayTextEl.textContent = "Drop photos or files to attach";
  } else if (canImg) {
    attachBtnLabelEl.textContent = "Photo";
    attachBtnEl.title = "Attach photos & images (or paste / drag & drop)";
    fileInputEl.accept = "image/*";
    attachCapBadgeEl.textContent = "Photos enabled";
    dropOverlayTextEl.textContent = "Drop photos or images to attach";
  } else {
    attachBtnLabelEl.textContent = "File";
    attachBtnEl.title = "Attach files & documents (or drag & drop)";
    fileInputEl.accept = ".txt,.md,.markdown,.json,.csv,.tsv,.html,.htm,.css,.js,.mjs,.ts,.tsx,.jsx,.py,.go,.rs,.c,.cpp,.h,.java,.kt,.cs,.php,.rb,.sql,.sh,.bat,.ps1,.yml,.yaml,.toml,.ini,.xml,.svg,.log,*/*";
    attachCapBadgeEl.textContent = "Files enabled";
    dropOverlayTextEl.textContent = "Drop files or documents to attach";
  }
  attachCapBadgeEl.classList.remove("hidden");

  // Filter out pending attachments if user switched to a provider that disallows them
  const filtered = state.pendingAttachments.filter(
    (a) => (a.kind === "image" && canImg) || (a.kind === "file" && canFile)
  );
  if (filtered.length !== state.pendingAttachments.length) {
    state.pendingAttachments = filtered;
    renderPendingAttachments();
  }
}

function readFileAsDataURL(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result || ""));
    reader.onerror = () => reject(new Error(`Failed to read ${file.name}`));
    reader.readAsDataURL(file);
  });
}

function readFileAsArrayBuffer(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result);
    reader.onerror = () => reject(new Error(`Failed to read ${file.name}`));
    reader.readAsArrayBuffer(file);
  });
}

async function optimizeImageIfNeeded(file) {
  const dataUrl = await readFileAsDataURL(file);
  if (file.size <= 2 * 1024 * 1024 || file.type === "image/gif") {
    return dataUrl;
  }
  return new Promise((resolve) => {
    const img = new Image();
    img.onload = () => {
      const maxDim = 2048;
      let { width, height } = img;
      if (width > maxDim || height > maxDim) {
        const scale = Math.min(maxDim / width, maxDim / height);
        width = Math.round(width * scale);
        height = Math.round(height * scale);
      }
      const canvas = document.createElement("canvas");
      canvas.width = width;
      canvas.height = height;
      const ctx = canvas.getContext("2d");
      ctx.drawImage(img, 0, 0, width, height);
      resolve(canvas.toDataURL("image/jpeg", 0.88));
    };
    img.onerror = () => resolve(dataUrl);
    img.src = dataUrl;
  });
}

async function handleIncomingFiles(fileList) {
  const active = getActiveProvider();
  if (!active) return;

  const canImg = Boolean(active.allowImages);
  const canFile = Boolean(active.allowFiles);

  if (!canImg && !canFile) {
    showComposerNotice(`Attachments are disabled for "${active.name}". Enable them in API Keys & Settings.`);
    return;
  }

  for (const file of Array.from(fileList)) {
    const isImg = file.type.startsWith("image/") && file.type !== "image/svg+xml";

    if (isImg) {
      if (!canImg) {
        showComposerNotice(`Photos & Images are turned off for "${active.name}" (check API Keys & Settings).`);
        continue;
      }
      if (file.size > 20 * 1024 * 1024) {
        showComposerNotice(`"${file.name}" exceeds the 20 MB image limit.`);
        continue;
      }
      const dataUrl = await optimizeImageIfNeeded(file);
      state.pendingAttachments.push({
        id: crypto.randomUUID(),
        kind: "image",
        name: file.name || "pasted-image.png",
        mimeType: file.type || "image/png",
        size: file.size,
        dataUrl
      });
    } else {
      if (!canFile) {
        showComposerNotice(`File attachments are turned off for "${active.name}" (check API Keys & Settings).`);
        continue;
      }
      if (file.size > 2 * 1024 * 1024) {
        showComposerNotice(`"${file.name}" exceeds the 2 MB text/file limit.`);
        continue;
      }
      const buf = await readFileAsArrayBuffer(file);
      const bytes = new Uint8Array(buf);
      let hasNullByte = false;
      const checkLen = Math.min(bytes.length, 8192);
      for (let i = 0; i < checkLen; i++) {
        if (bytes[i] === 0) {
          hasNullByte = true;
          break;
        }
      }
      let textContent = "";
      if (!hasNullByte) {
        textContent = new TextDecoder("utf-8", { fatal: false }).decode(bytes);
      }
      state.pendingAttachments.push({
        id: crypto.randomUUID(),
        kind: "file",
        name: file.name || "attachment.txt",
        mimeType: file.type || "text/plain",
        size: file.size,
        textContent
      });
    }
  }

  renderPendingAttachments();
  messageInputEl.focus();
}

function renderPendingAttachments() {
  attachmentStripEl.innerHTML = "";
  if (state.pendingAttachments.length === 0) {
    attachmentStripEl.classList.add("hidden");
    return;
  }
  attachmentStripEl.classList.remove("hidden");

  for (const att of state.pendingAttachments) {
    const chip = document.createElement("div");
    chip.className = "att-chip";

    if (att.kind === "image" && att.dataUrl) {
      const img = document.createElement("img");
      img.className = "att-thumb";
      img.src = att.dataUrl;
      img.alt = att.name;
      chip.appendChild(img);
    } else {
      const icon = document.createElement("div");
      icon.className = "att-file-icon";
      icon.innerHTML = `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/></svg>`;
      chip.appendChild(icon);
    }

    const meta = document.createElement("div");
    meta.className = "att-meta";
    meta.innerHTML = `<span class="att-name" title="${escapeHtml(att.name)}">${escapeHtml(att.name)}</span><span class="att-size">${formatBytes(att.size)}</span>`;
    chip.appendChild(meta);

    const removeBtn = document.createElement("button");
    removeBtn.type = "button";
    removeBtn.className = "att-remove";
    removeBtn.title = "Remove";
    removeBtn.textContent = "×";
    removeBtn.addEventListener("click", () => {
      state.pendingAttachments = state.pendingAttachments.filter((x) => x.id !== att.id);
      renderPendingAttachments();
    });
    chip.appendChild(removeBtn);

    attachmentStripEl.appendChild(chip);
  }
}

function openLightbox(src, caption) {
  lightboxImgEl.src = src;
  lightboxCaptionEl.textContent = caption || "";
  lightboxModalEl.classList.remove("hidden");
}

function closeLightbox() {
  lightboxModalEl.classList.add("hidden");
  lightboxImgEl.src = "";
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

  updatePromptBadge();
  updateExportButtonState();
  updateAttachmentControls();
  updateWorkspaceAndModeUI();
}

function updateWorkspaceAndModeUI() {
  const isAgent = state.viewMode === "agent";
  viewSwitcherEl.dataset.active = state.viewMode;
  viewSwitcherEl.querySelectorAll(".view-tab").forEach((tab) => {
    const active = tab.dataset.view === state.viewMode;
    tab.classList.toggle("active", active);
    tab.setAttribute("aria-selected", active ? "true" : "false");
  });

  // Smoothly expand/collapse Agent-only controls without snapping layout.
  workspacePillEl.classList.toggle("is-collapsed", !isAgent);
  skillsPopoverWrapEl.classList.toggle("is-collapsed", !isAgent);
  modeSelectorEl.classList.toggle("is-collapsed", !isAgent);
  orchestrateBtnEl.classList.toggle("is-collapsed", !isAgent);
  if (!isAgent) {
    skillsPopoverEl.classList.add("hidden");
  }

  const ws = (state.settings?.workspacePath || "").trim();
  const base = ws ? ws.replace(/[\\/]+$/, "").split(/[\\/]/).pop() : "";
  workspaceLabelEl.textContent = base ? `WS: ${base}` : "Workspace: None";
  workspaceBtnEl.title = ws ? `Workspace: ${ws}` : "Select workspace folder for Plan/Ask/Auto modes";
  workspacePillEl.classList.toggle("active", Boolean(ws));
  workspaceClearBtnEl.classList.toggle("hidden", !ws);

  const subMode = state.agentSubMode || "ask";
  modeSelectorEl.querySelectorAll(".mode-seg").forEach((btn) => {
    btn.classList.toggle("active", btn.dataset.mode === subMode);
  });
  orchestrateBtnEl.classList.toggle("has-active", Boolean(state.orchestrate));

  if (!isAgent) {
    composerHintEl.textContent = "Enter to send · Shift+Enter newline";
  } else {
    const hints = {
      plan: ws ? "Plan mode · Read-only workspace" : "Plan mode · No folder attached",
      ask: ws ? "Ask mode · Confirms writes/cmds" : "Ask mode · No folder attached",
      auto: ws ? "Auto mode · Scoped to workspace" : "Auto mode · No folder attached"
    };
    composerHintEl.textContent = state.orchestrate
      ? `Orchestrator · Multi-bot (${subMode})`
      : hints[subMode] || "Enter to send";
  }
  updatePromptBadge();
}

function buildOrchApprovalCardEl(pending) {
  const { planId, plan } = pending;
  const maxAllowed = Math.max(1, Math.min(6, (plan.roles || []).length || 6));
  const defaultBots = Math.max(1, Math.min(maxAllowed, plan.recommendedBots || 2));

  const card = document.createElement("div");
  card.className = "orch-panel pending";
  card.innerHTML = `<div class="orch-head"><span>Orchestrator Plan Approval</span><span class="orch-phase">${(plan.roles || []).length} roles</span></div><div class="orch-summary">${escapeHtml(plan.summary || "")}</div>`;

  const rolesList = document.createElement("div");
  rolesList.className = "orch-roles-list";
  for (const r of plan.roles || []) {
    const item = document.createElement("div");
    item.className = "orch-role-item";
    item.innerHTML = `<strong>${escapeHtml(r.role)}:</strong> ${escapeHtml(r.task)}`;
    rolesList.appendChild(item);
  }
  card.appendChild(rolesList);

  const controls = document.createElement("div");
  controls.className = "orch-controls";
  controls.innerHTML = `
    <label class="orch-bot-count">
      <span>Simultaneous bots:</span>
      <input type="number" class="orch-bots-input" min="1" max="${maxAllowed}" value="${defaultBots}" />
    </label>
    <label class="orch-auto-check">
      <input type="checkbox" class="orch-auto-input" />
      <span>Don't ask again — run automatically</span>
    </label>
  `;
  card.appendChild(controls);

  const actions = document.createElement("div");
  actions.className = "approval-actions";

  const approveBtn = document.createElement("button");
  approveBtn.type = "button";
  approveBtn.className = "btn-primary";
  approveBtn.textContent = "Approve & Run";

  const cancelBtn = document.createElement("button");
  cancelBtn.type = "button";
  cancelBtn.className = "btn-danger-ghost";
  cancelBtn.textContent = "Cancel";

  const sendDecision = async (approved) => {
    approveBtn.disabled = cancelBtn.disabled = true;
    const botsInput = card.querySelector(".orch-bots-input");
    const autoInput = card.querySelector(".orch-auto-input");
    const maxConcurrency = Math.max(1, Math.min(maxAllowed, Number(botsInput?.value) || defaultBots));
    const autoApproveNext = Boolean(autoInput?.checked);

    state.pendingOrchPlan = null;
    if (approved && autoApproveNext) {
      state.settings.autoApproveOrchestrator = true;
      state.settings.maxParallelBots = maxConcurrency;
    }
    updateStreamingMessageDOM(false);
    await window.api.approveOrchestratorPlan({
      planId,
      approved,
      maxConcurrency,
      autoApproveNext,
      roles: plan.roles
    });
  };

  approveBtn.addEventListener("click", () => sendDecision(true));
  cancelBtn.addEventListener("click", () => sendDecision(false));
  actions.appendChild(approveBtn);
  actions.appendChild(cancelBtn);
  card.appendChild(actions);
  return card;
}

function buildOrchPanelEl(orch, phase = "") {
  const panel = document.createElement("div");
  panel.className = "orch-panel";
  const label = phase === "planning"
    ? "Analyzing task & assigning roles…"
    : phase === "synthesizing"
      ? "Synthesizing final answer…"
      : `${orch.concurrency || 1} simultaneous bot${(orch.concurrency || 1) === 1 ? "" : "s"}`;

  panel.innerHTML = `<div class="orch-head"><span>Orchestrator Team</span><span class="orch-phase">${escapeHtml(label)}</span></div>${orch.summary ? `<div class="orch-summary">${escapeHtml(orch.summary)}</div>` : ""}`;

  if (Array.isArray(orch.workers) && orch.workers.length > 0) {
    const wrap = document.createElement("div");
    wrap.className = "orch-workers";
    for (const w of orch.workers) {
      const det = document.createElement("details");
      det.className = "orch-worker-card";
      if (w.status === "running" || w.status === "error") {
        det.open = true;
      }
      const badgeCls = escapeHtml(w.status || "done");
      det.innerHTML = `<summary><span class="step-badge ${badgeCls}">${badgeCls}</span><span>${escapeHtml(w.role)}</span></summary><div class="orch-worker-body">${escapeHtml(w.output || w.task || "")}</div>`;
      wrap.appendChild(det);
    }
    panel.appendChild(wrap);
  }
  return panel;
}

function buildToolStepsEl(steps) {
  const wrap = document.createElement("div");
  wrap.className = "tool-steps";
  for (const step of steps) {
    const det = document.createElement("details");
    det.className = "tool-step-card";
    if (step.status === "error" || step.status === "denied") {
      det.open = true;
    }
    const badgeCls = escapeHtml(step.status || "done");
    det.innerHTML = `<summary><span class="step-badge ${badgeCls}">${badgeCls}</span><span>${escapeHtml(step.summary || step.name)}</span></summary>${step.output ? `<pre class="tool-step-output">${escapeHtml(step.output)}</pre>` : ""}`;
    wrap.appendChild(det);
  }
  return wrap;
}

function buildApprovalCardEl(approval) {
  const card = document.createElement("div");
  card.className = "approval-card";
  card.innerHTML = `<div class="approval-title">Approve action: ${escapeHtml(approval.summary || approval.toolName)}</div><pre class="approval-preview">${escapeHtml(approval.preview || "")}</pre>`;

  const actions = document.createElement("div");
  actions.className = "approval-actions";

  const approveBtn = document.createElement("button");
  approveBtn.type = "button";
  approveBtn.className = "btn-primary";
  approveBtn.textContent = "Approve";

  const autoBtn = document.createElement("button");
  autoBtn.type = "button";
  autoBtn.className = "btn-small";
  autoBtn.textContent = "Auto for this run";

  const denyBtn = document.createElement("button");
  denyBtn.type = "button";
  denyBtn.className = "btn-danger-ghost";
  denyBtn.textContent = "Deny";

  const resolve = async (approved, switchToAuto = false) => {
    approveBtn.disabled = autoBtn.disabled = denyBtn.disabled = true;
    state.activeApprovals = state.activeApprovals.filter((a) => a.approvalId !== approval.approvalId);
    updateStreamingMessageDOM(false);
    await window.api.approveToolCall({
      approvalId: approval.approvalId,
      approved,
      switchToAuto
    });
  };

  approveBtn.addEventListener("click", () => resolve(true, false));
  autoBtn.addEventListener("click", () => resolve(true, true));
  denyBtn.addEventListener("click", () => resolve(false, false));

  actions.appendChild(approveBtn);
  actions.appendChild(autoBtn);
  actions.appendChild(denyBtn);
  card.appendChild(actions);
  return card;
}

function updatePromptBadge() {
  const hasSys = Boolean(state.settings?.systemPrompt && state.settings.systemPrompt.trim());
  const activeCount = state.viewMode === "agent" ? state.activeSkillIds.length : 0;
  if (activeCount > 0) {
    systemPromptBadgeEl.textContent = hasSys
      ? `Custom + ${activeCount} skill${activeCount > 1 ? "s" : ""}`
      : `${activeCount} skill${activeCount > 1 ? "s" : ""} active`;
  } else {
    systemPromptBadgeEl.textContent = hasSys ? "Custom system prompt" : "Raw · 0 sys tokens";
  }
  skillsBtnEl.classList.toggle("has-active", state.activeSkillIds.length > 0);
  skillsBtnLabelEl.textContent = state.activeSkillIds.length > 0 ? `Skills (${state.activeSkillIds.length})` : "Skills";
}

function renderSkillsChecklist() {
  skillsChecklistEl.innerHTML = "";
  if (state.skills.length === 0) {
    skillsChecklistEl.innerHTML = '<div class="history-empty">No skills saved</div>';
    return;
  }
  for (const sk of state.skills) {
    const label = document.createElement("label");
    label.className = "skill-check-item";
    const cb = document.createElement("input");
    cb.type = "checkbox";
    cb.checked = state.activeSkillIds.includes(sk.id);
    cb.addEventListener("change", () => {
      if (cb.checked) {
        if (!state.activeSkillIds.includes(sk.id)) state.activeSkillIds.push(sk.id);
      } else {
        state.activeSkillIds = state.activeSkillIds.filter((x) => x !== sk.id);
      }
      updatePromptBadge();
    });
    const meta = document.createElement("div");
    meta.className = "skill-check-meta";
    meta.innerHTML = `<span class="skill-check-name">${escapeHtml(sk.name)}</span><span class="skill-check-desc">${escapeHtml(sk.description || "")}</span>`;
    label.appendChild(cb);
    label.appendChild(meta);
    skillsChecklistEl.appendChild(label);
  }
}

function openSkillsModal() {
  skillsPopoverEl.classList.add("hidden");
  skillStatusEl.textContent = "";
  skillStatusEl.className = "fetch-status";
  if (!state.editingSkillId && state.skills.length > 0) {
    state.editingSkillId = state.skills[0].id;
  }
  renderSkillsManagerList();
  loadSkillIntoForm();
  skillsModalEl.classList.remove("hidden");
}

function closeSkillsModal() {
  skillsModalEl.classList.add("hidden");
}

function renderSkillsManagerList() {
  skillsManagerListEl.innerHTML = "";
  for (const sk of state.skills) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = `provider-item${sk.id === state.editingSkillId ? " active" : ""}`;
    btn.innerHTML = `<span class="history-title">${escapeHtml(sk.name)}</span>`;
    btn.addEventListener("click", () => {
      state.editingSkillId = sk.id;
      skillStatusEl.textContent = "";
      renderSkillsManagerList();
      loadSkillIntoForm();
    });
    skillsManagerListEl.appendChild(btn);
  }
}

function loadSkillIntoForm() {
  const sk = state.skills.find((x) => x.id === state.editingSkillId);
  if (!sk) {
    skillNameInputEl.value = "";
    skillDescInputEl.value = "";
    skillModeInputEl.value = "";
    skillPromptInputEl.value = "";
    return;
  }
  skillNameInputEl.value = sk.name || "";
  skillDescInputEl.value = sk.description || "";
  skillModeInputEl.value = sk.defaultMode || "";
  skillPromptInputEl.value = sk.prompt || "";
}

function updateExportButtonState() {
  const conv = getActiveConversation();
  const hasMsgs = Boolean(conv && conv.messages && conv.messages.length > 0);
  exportBtnEl.classList.toggle("hidden", !hasMsgs);
  if (!hasMsgs) exportMenuEl.classList.add("hidden");
}

let toastTimer = 0;
function showToast(msg) {
  let el = document.getElementById("appToast");
  if (!el) {
    el = document.createElement("div");
    el.id = "appToast";
    el.className = "toast-banner";
    document.body.appendChild(el);
  }
  el.textContent = msg;
  el.classList.remove("hidden");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.add("hidden"), 2800);
}

// Export a conversation through the native Save As dialog, falling back to a Blob download.
async function exportConversationById(convId, format) {
  if (!convId) return;
  try {
    const res = await window.api.exportConversation(convId, format);
    if (res.cancelled) return;
    if (res.saved) {
      showToast(`Exported ${res.filename}`);
      return;
    }
    if (typeof res.fallbackContent === "string") {
      const blob = new Blob([res.fallbackContent], { type: res.mimeType || "text/plain" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = res.filename || `conversation.${format}`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      showToast(`Downloaded ${a.download}`);
    }
  } catch (err) {
    showToast(`Export failed: ${err.message || err}`);
  }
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

    const expBtn = document.createElement("button");
    expBtn.className = "history-act-btn";
    expBtn.title = "Export Markdown";
    expBtn.innerHTML = `<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></svg>`;
    expBtn.addEventListener("click", (e) => {
      e.stopPropagation();
      exportConversationById(conv.id, "md");
    });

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

    actions.appendChild(expBtn);
    actions.appendChild(renameBtn);
    actions.appendChild(delBtn);
    item.appendChild(title);
    item.appendChild(actions);

    item.addEventListener("click", () => {
      if (state.activeStreamId) return;
      state.activeConvId = conv.id;
      state.autoScroll = true;
      renderHistory();
      renderChat(true);
    });

    historyListEl.appendChild(item);
  }
}

function buildMessageMetaEl(msg) {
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
  return meta;
}

function createMessageRow(msg, index) {
  const row = document.createElement("div");
  row.className = `msg-row ${msg.role}`;
  row.dataset.index = index;
  const isRowStreaming = Boolean(state.activeStreamId && index === state.streamingMsgIndex);

  if (msg.role === "user") {
    if (Array.isArray(msg.attachments) && msg.attachments.length > 0) {
      const attWrap = document.createElement("div");
      attWrap.className = "msg-attachments";
      for (const att of msg.attachments) {
        if (att.kind === "image" && att.dataUrl) {
          const img = document.createElement("img");
          img.className = "msg-att-img";
          img.src = att.dataUrl;
          img.alt = att.name || "Attached image";
          img.title = att.name || "Click to enlarge";
          img.addEventListener("click", () => openLightbox(att.dataUrl, att.name));
          attWrap.appendChild(img);
        } else {
          const fileCard = document.createElement("div");
          fileCard.className = "msg-att-file";
          fileCard.innerHTML = `
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/></svg>
            <div class="msg-att-file-info">
              <span class="msg-att-file-name" title="${escapeHtml(att.name)}">${escapeHtml(att.name)}</span>
              <span class="msg-att-file-size">${formatBytes(att.size)}</span>
            </div>
          `;
          attWrap.appendChild(fileCard);
        }
      }
      row.appendChild(attWrap);
    }

    if (msg.content) {
      const bubble = document.createElement("div");
      bubble.className = "msg-bubble";
      bubble.textContent = msg.content;
      row.appendChild(bubble);
    }
  } else {
    const bubble = document.createElement("div");
    bubble.className = "msg-bubble";

    if (msg.error) {
      bubble.innerHTML = `<div class="msg-error">${escapeHtml(msg.error)}</div>`;
    } else {
      if (isRowStreaming && state.pendingOrchPlan) {
        const slot = document.createElement("div");
        slot.className = "orch-approval-slot";
        slot.appendChild(buildOrchApprovalCardEl(state.pendingOrchPlan));
        bubble.appendChild(slot);
      }
      if (msg.orchestration || (isRowStreaming && state.orchPhase)) {
        bubble.appendChild(buildOrchPanelEl(msg.orchestration || { summary: "", concurrency: 0, workers: [] }, isRowStreaming ? state.orchPhase : ""));
      }
      if (Array.isArray(msg.toolSteps) && msg.toolSteps.length > 0) {
        bubble.appendChild(buildToolStepsEl(msg.toolSteps));
      }
      if (isRowStreaming && state.activeApprovals.length > 0) {
        const apprWrap = document.createElement("div");
        apprWrap.className = "approval-slot";
        for (const a of state.activeApprovals) {
          apprWrap.appendChild(buildApprovalCardEl(a));
        }
        bubble.appendChild(apprWrap);
      }
      const { reasoning, content } = splitThinkTags(msg.content, msg.reasoning);
      if (reasoning) {
        const details = document.createElement("details");
        details.className = "think-box";
        if (isRowStreaming && !content) {
          details.open = true;
        }
        const summary = document.createElement("summary");
        summary.textContent = "Thinking";
        summary.addEventListener("click", () => {
          details.dataset.userToggled = "1";
        });
        const thinkBody = document.createElement("div");
        thinkBody.className = "think-content";
        thinkBody.textContent = reasoning;
        details.appendChild(summary);
        details.appendChild(thinkBody);
        bubble.appendChild(details);
      }

      const mdDiv = document.createElement("div");
      mdDiv.className = "md-content";
      mdDiv.innerHTML = content
        ? renderMarkdown(content, isRowStreaming)
        : isRowStreaming
          ? '<span class="muted">...</span>'
          : "";
      bubble.appendChild(mdDiv);
    }

    row.appendChild(bubble);

    if (!isRowStreaming) {
      row.appendChild(buildMessageMetaEl(msg));
    }
  }

  return row;
}

// Incremental DOM update for active streaming message — preserves scroll position & other rows
function updateStreamingMessageDOM(finalize = false) {
  const conv = getActiveConversation();
  if (!conv) return;
  const idx = state.streamingMsgIndex;
  const msg = conv.messages[idx];
  if (!msg) return;

  const row = chatThreadEl.querySelector(`.msg-row[data-index="${idx}"]`);
  if (!row) {
    renderChat(false);
    scrollToBottom(false);
    return;
  }

  const bubble = row.querySelector(".msg-bubble");
  if (!bubble) return;

  if (msg.error) {
    bubble.innerHTML = `<div class="msg-error">${escapeHtml(msg.error)}</div>`;
  } else {
    // Sync orchestrator approval card
    const existingOrchAppr = bubble.querySelector(".orch-approval-slot");
    if (!finalize && state.pendingOrchPlan) {
      const slot = document.createElement("div");
      slot.className = "orch-approval-slot";
      slot.appendChild(buildOrchApprovalCardEl(state.pendingOrchPlan));
      if (existingOrchAppr) existingOrchAppr.replaceWith(slot);
      else bubble.insertBefore(slot, bubble.firstChild);
    } else if (existingOrchAppr) {
      existingOrchAppr.remove();
    }

    // Sync orchestrator live worker status panel
    const existingOrch = bubble.querySelector(".orch-panel:not(.pending)");
    const showOrch = Boolean(msg.orchestration || (!finalize && state.orchPhase));
    if (showOrch) {
      const panelEl = buildOrchPanelEl(msg.orchestration || { summary: "", concurrency: 0, workers: [] }, finalize ? "" : state.orchPhase);
      if (existingOrch) existingOrch.replaceWith(panelEl);
      else {
        const apprRef = bubble.querySelector(".orch-approval-slot");
        if (apprRef) apprRef.after(panelEl);
        else bubble.insertBefore(panelEl, bubble.firstChild);
      }
    } else if (existingOrch) {
      existingOrch.remove();
    }

    // Sync tool step trace cards
    const existingSteps = bubble.querySelector(".tool-steps");
    if (Array.isArray(msg.toolSteps) && msg.toolSteps.length > 0) {
      const newStepsEl = buildToolStepsEl(msg.toolSteps);
      if (existingSteps) existingSteps.replaceWith(newStepsEl);
      else bubble.insertBefore(newStepsEl, bubble.firstChild);
    } else if (existingSteps) {
      existingSteps.remove();
    }

    // Sync inline approval cards for Ask mode
    const existingAppr = bubble.querySelector(".approval-slot");
    if (!finalize && state.activeApprovals.length > 0) {
      const slot = document.createElement("div");
      slot.className = "approval-slot";
      for (const a of state.activeApprovals) {
        slot.appendChild(buildApprovalCardEl(a));
      }
      if (existingAppr) existingAppr.replaceWith(slot);
      else {
        const stepsRef = bubble.querySelector(".tool-steps");
        if (stepsRef) stepsRef.after(slot);
        else bubble.insertBefore(slot, bubble.firstChild);
      }
    } else if (existingAppr) {
      existingAppr.remove();
    }

    const { reasoning, content } = splitThinkTags(msg.content, msg.reasoning);
    let details = bubble.querySelector("details.think-box");

    if (reasoning) {
      if (!details) {
        details = document.createElement("details");
        details.className = "think-box";
        details.open = !content;
        const summary = document.createElement("summary");
        summary.textContent = "Thinking";
        summary.addEventListener("click", () => {
          details.dataset.userToggled = "1";
        });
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
    mdDiv.innerHTML = content
      ? renderMarkdown(content, !finalize)
      : !finalize
        ? '<span class="muted">...</span>'
        : "";
  }

  if (finalize) {
    const existingMeta = row.querySelector(".msg-meta");
    if (existingMeta) existingMeta.remove();
    row.appendChild(buildMessageMetaEl(msg));
  }

  scrollToBottom(false);
}

function scheduleStreamingDOMUpdate() {
  if (streamRenderRaf) return;
  streamRenderRaf = requestAnimationFrame(() => {
    streamRenderRaf = 0;
    updateStreamingMessageDOM(false);
  });
}

function renderChat(forceBottom = false) {
  const conv = getActiveConversation();
  chatThreadEl.innerHTML = "";

  if (!conv || conv.messages.length === 0) {
    const provider = getActiveProvider();
    const ready = isProviderReady(provider);
    const caps = [];
    if (provider?.allowImages) caps.push("photos");
    if (provider?.allowFiles) caps.push("files");
    const capNote = caps.length ? ` Attachments (${caps.join(" & ")}) enabled.` : "";

    chatThreadEl.innerHTML = `
      <div class="empty-state">
        <div class="empty-logo">BK</div>
        <h1>BYOK Keychain</h1>
        <p>${
          ready
            ? `Connected to <strong>${escapeHtml(provider.name)}</strong> (${escapeHtml(state.settings.activeModel)}). Pure chat with zero hidden system prompts.${escapeHtml(capNote)}`
            : `Add your DeepSeek API key (or any OpenAI-compatible endpoint) to start chatting.`
        }</p>
        ${ready ? "" : '<button class="empty-cta" id="openKeysCta">Add API Key</button>'}
      </div>
    `;
    const cta = $("openKeysCta");
    if (cta) cta.addEventListener("click", openSettingsModal);
    scrollBottomBtnEl.classList.add("hidden");
    updateExportButtonState();
    return;
  }

  conv.messages.forEach((msg, index) => {
    chatThreadEl.appendChild(createMessageRow(msg, index));
  });

  if (forceBottom) {
    scrollToBottom(true);
  } else {
    updateScrollBottomButton();
  }
  updateExportButtonState();
}

function setStreamingUI(isStreaming) {
  sendBtnEl.classList.toggle("hidden", isStreaming);
  stopBtnEl.classList.toggle("hidden", !isStreaming);
  providerSelectEl.disabled = isStreaming;
  modelSelectEl.disabled = isStreaming;
  viewSwitcherEl.querySelectorAll(".view-tab").forEach((t) => { t.disabled = isStreaming; });
}

// --- Conversation Actions ---

function createNewChat() {
  if (state.activeStreamId) return;
  state.activeConvId = null;
  state.autoScroll = true;
  renderHistory();
  renderChat(false);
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
  renderChat(true);
}

// --- Sending Messages ---

async function sendMessage() {
  if (state.activeStreamId) return;
  const text = messageInputEl.value.trim();
  const attachments = [...state.pendingAttachments];
  if (!text && attachments.length === 0) return;

  const provider = getActiveProvider();
  if (!provider || !isProviderReady(provider)) {
    openSettingsModal();
    return;
  }

  let conv = getActiveConversation();
  const titleSeed = text || attachments[0]?.name || "Attachment";
  if (!conv) {
    conv = {
      id: crypto.randomUUID(),
      title: titleSeed.slice(0, 48).replace(/\s+/g, " "),
      createdAt: Date.now(),
      updatedAt: Date.now(),
      providerId: provider.id,
      model: state.settings.activeModel,
      messages: []
    };
    state.conversations.unshift(conv);
    state.activeConvId = conv.id;
  }

  const userMsg = {
    role: "user",
    content: text,
    timestamp: Date.now()
  };
  if (attachments.length > 0) {
    userMsg.attachments = attachments;
  }

  conv.messages.push(userMsg);
  const assistantMsg = { role: "assistant", content: "", reasoning: "", timestamp: Date.now() };
  conv.messages.push(assistantMsg);
  conv.updatedAt = Date.now();
  conv.providerId = provider.id;
  conv.model = state.settings.activeModel;

  messageInputEl.value = "";
  state.pendingAttachments = [];
  renderPendingAttachments();
  autoResizeInput();

  const isAgent = state.viewMode === "agent";
  const streamId = crypto.randomUUID();
  state.activeStreamId = streamId;
  state.streamingMsgIndex = conv.messages.length - 1;
  state.autoScroll = true;
  state.orchPhase = isAgent && state.orchestrate ? "planning" : "";
  state.pendingOrchPlan = null;
  state.activeApprovals = [];
  setStreamingUI(true);
  renderHistory();
  renderChat(true);

  const historyToSend = conv.messages.slice(0, -1).map((m) => ({
    role: m.role,
    content: m.content,
    attachments: m.attachments
  }));

  try {
    const chatPayload = {
      streamId,
      providerId: provider.id,
      model: state.settings.activeModel,
      messages: historyToSend,
      mode: isAgent ? (state.agentSubMode || "ask") : "chat",
      workspacePath: isAgent ? (state.settings.workspacePath || "") : "",
      orchestrate: Boolean(isAgent && state.orchestrate)
    };
    if (isAgent && state.activeSkillIds.length > 0) {
      chatPayload.skillIds = [...state.activeSkillIds];
    }
    await window.api.sendChat(chatPayload);
  } catch (err) {
    handleStreamError({ streamId, error: err.message || String(err) });
  }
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

async function handleStreamDone({ streamId, usage, toolSteps, orchestration }) {
  if (streamId !== state.activeStreamId) return;
  if (streamRenderRaf) {
    cancelAnimationFrame(streamRenderRaf);
    streamRenderRaf = 0;
  }
  state.activeApprovals = [];
  state.pendingOrchPlan = null;
  state.orchPhase = "";
  const conv = getActiveConversation();
  if (conv && conv.messages[state.streamingMsgIndex]) {
    conv.messages[state.streamingMsgIndex].usage = usage || null;
    if (Array.isArray(toolSteps) && toolSteps.length > 0) {
      conv.messages[state.streamingMsgIndex].toolSteps = toolSteps;
    }
    if (orchestration) {
      conv.messages[state.streamingMsgIndex].orchestration = orchestration;
    }
    conv.updatedAt = Date.now();
    await window.api.saveConversation(conv);
  }
  updateStreamingMessageDOM(true);
  state.activeStreamId = null;
  state.streamingMsgIndex = -1;
  setStreamingUI(false);
  renderHistory();
  messageInputEl.focus();
}

function handleOrchEvent(channel, data) {
  if (data.streamId !== state.activeStreamId) return;
  const conv = getActiveConversation();
  const msg = conv?.messages?.[state.streamingMsgIndex];
  if (!msg) return;

  if (channel === "orch:status") {
    state.orchPhase = data.phase || "";
    updateStreamingMessageDOM(false);
  } else if (channel === "orch:plan_ready") {
    state.pendingOrchPlan = { planId: data.planId, plan: data.plan };
    state.orchPhase = "";
    updateStreamingMessageDOM(false);
  } else if (channel === "orch:plan_started") {
    state.pendingOrchPlan = null;
    msg.orchestration = {
      summary: data.plan?.summary || "",
      concurrency: data.maxConcurrency || 1,
      workers: (data.plan?.roles || []).map((r) => ({ id: r.id, role: r.role, task: r.task, output: "", status: "running" }))
    };
    state.orchPhase = "running";
    updateStreamingMessageDOM(false);
  } else if (channel === "orch:worker_update") {
    if (!msg.orchestration) {
      msg.orchestration = { summary: "", concurrency: 1, workers: [] };
    }
    let w = msg.orchestration.workers.find((x) => x.id === data.roleId);
    if (!w) {
      w = { id: data.roleId, role: data.role, task: data.task || "", output: "", status: data.status || "running" };
      msg.orchestration.workers.push(w);
    }
    if (data.status) w.status = data.status;
    if (data.contentDelta) w.output += data.contentDelta;
    scheduleStreamingDOMUpdate();
  }
}

function handleAgentStep({ streamId, step }) {
  if (streamId !== state.activeStreamId) return;
  const conv = getActiveConversation();
  if (!conv) return;
  const msg = conv.messages[state.streamingMsgIndex];
  if (!msg) return;
  if (!Array.isArray(msg.toolSteps)) msg.toolSteps = [];
  const idx = msg.toolSteps.findIndex((s) => s.id === step.id);
  if (idx >= 0) msg.toolSteps[idx] = step;
  else msg.toolSteps.push(step);
  scheduleStreamingDOMUpdate();
}

function handleAgentApproval(data) {
  if (data.streamId !== state.activeStreamId) return;
  if (!state.activeApprovals.some((a) => a.approvalId === data.approvalId)) {
    state.activeApprovals.push(data);
  }
  updateStreamingMessageDOM(false);
}

async function handleStreamError({ streamId, error }) {
  if (streamId !== state.activeStreamId) return;
  if (streamRenderRaf) {
    cancelAnimationFrame(streamRenderRaf);
    streamRenderRaf = 0;
  }
  state.activeApprovals = [];
  state.pendingOrchPlan = null;
  state.orchPhase = "";
  const conv = getActiveConversation();
  if (conv && conv.messages[state.streamingMsgIndex]) {
    conv.messages[state.streamingMsgIndex].error = error || "Request failed.";
    conv.updatedAt = Date.now();
    await window.api.saveConversation(conv);
  }
  updateStreamingMessageDOM(true);
  state.activeStreamId = null;
  state.streamingMsgIndex = -1;
  setStreamingUI(false);
}

// --- Settings Modal ---

function openSettingsModal() {
  state.draftSettings = JSON.parse(JSON.stringify(state.settings));
  state.editingProviderId = state.draftSettings.activeProviderId || state.draftSettings.providers[0]?.id;
  systemPromptInputEl.value = state.draftSettings.systemPrompt || "";
  autoApproveOrchInputEl.checked = Boolean(state.draftSettings.autoApproveOrchestrator);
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
  prov.allowImages = Boolean(provAllowImagesEl.checked);
  prov.allowFiles = Boolean(provAllowFilesEl.checked);
}

function renderProviderList() {
  providerListEl.innerHTML = "";
  for (const p of state.draftSettings.providers) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = `provider-item${p.id === state.editingProviderId ? " active" : ""}`;
    const dotClass = isProviderReady(p) ? "status-dot ready" : "status-dot";
    const badges = [];
    if (p.allowImages) badges.push('<span class="prov-cap-pill">IMG</span>');
    if (p.allowFiles) badges.push('<span class="prov-cap-pill">FILE</span>');
    btn.innerHTML = `<span class="history-title">${escapeHtml(p.name)}</span><span class="prov-badges">${badges.join("")}<span class="${dotClass}"></span></span>`;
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
  provAllowImagesEl.checked = Boolean(prov.allowImages);
  provAllowFilesEl.checked = prov.allowFiles !== undefined ? Boolean(prov.allowFiles) : true;
  fetchStatusEl.textContent = "";
  fetchStatusEl.className = "fetch-status";
}

function addProviderFromPreset(presetKey) {
  syncFormToDraftProvider();
  const base = PRESETS[presetKey] || {
    name: "Custom Provider",
    baseUrl: "https://api.deepseek.com/v1",
    models: ["deepseek-chat"],
    allowImages: false,
    allowFiles: true
  };
  const next = {
    id: crypto.randomUUID(),
    name: base.name,
    baseUrl: base.baseUrl,
    apiKey: "",
    models: [...base.models],
    allowImages: Boolean(base.allowImages),
    allowFiles: Boolean(base.allowFiles)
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
workspaceBtnEl.addEventListener("click", async () => {
  try {
    const res = await window.api.pickWorkspace();
    if (res.cancelled) return;
    let chosen = res.path || "";
    if (res.unavailable && !chosen) {
      const manual = window.prompt("Enter workspace folder path:", state.settings.workspacePath || "");
      if (manual === null) return;
      chosen = manual.trim();
    }
    state.settings.workspacePath = chosen;
    state.settings = await window.api.saveSettings(state.settings);
    updateWorkspaceAndModeUI();
  } catch (err) {
    showToast(`Workspace error: ${err.message || err}`);
  }
});
workspaceClearBtnEl.addEventListener("click", async () => {
  state.settings.workspacePath = "";
  state.settings = await window.api.saveSettings(state.settings);
  updateWorkspaceAndModeUI();
});
viewSwitcherEl.querySelectorAll(".view-tab").forEach((tab) => {
  tab.addEventListener("click", async () => {
    if (state.activeStreamId) return;
    const nextView = tab.dataset.view === "agent" ? "agent" : "chat";
    state.viewMode = nextView;
    state.settings.agentMode = nextView === "agent" ? (state.agentSubMode || "ask") : "chat";
    updateWorkspaceAndModeUI();
    state.settings = await window.api.saveSettings(state.settings);
  });
});
modeSelectorEl.querySelectorAll(".mode-seg").forEach((btn) => {
  btn.addEventListener("click", async () => {
    const nextSub = btn.dataset.mode || "ask";
    state.agentSubMode = nextSub;
    state.settings.agentMode = nextSub;
    updateWorkspaceAndModeUI();
    state.settings = await window.api.saveSettings(state.settings);
  });
});
orchestrateBtnEl.addEventListener("click", () => {
  state.orchestrate = !state.orchestrate;
  updateWorkspaceAndModeUI();
});
exportBtnEl.addEventListener("click", (e) => {
  e.stopPropagation();
  exportMenuEl.classList.toggle("hidden");
});
exportMenuEl.querySelectorAll("[data-export-fmt]").forEach((btn) => {
  btn.addEventListener("click", () => {
    exportMenuEl.classList.add("hidden");
    exportConversationById(state.activeConvId, btn.dataset.exportFmt);
  });
});
document.addEventListener("click", (e) => {
  if (!e.target.closest("#exportMenuWrap")) {
    exportMenuEl.classList.add("hidden");
  }
  if (!e.target.closest("#skillsPopoverWrap")) {
    skillsPopoverEl.classList.add("hidden");
  }
});
skillsBtnEl.addEventListener("click", (e) => {
  e.stopPropagation();
  renderSkillsChecklist();
  skillsPopoverEl.classList.toggle("hidden");
});
$("manageSkillsBtn").addEventListener("click", openSkillsModal);
$("closeSkillsBtn").addEventListener("click", closeSkillsModal);
$("cancelSkillBtn").addEventListener("click", closeSkillsModal);
skillsModalEl.addEventListener("click", (e) => {
  if (e.target === skillsModalEl) closeSkillsModal();
});
$("newSkillBtn").addEventListener("click", () => {
  state.editingSkillId = null;
  skillStatusEl.textContent = "";
  renderSkillsManagerList();
  loadSkillIntoForm();
  skillNameInputEl.focus();
});
$("saveSkillBtn").addEventListener("click", async () => {
  const name = skillNameInputEl.value.trim();
  if (!name) {
    skillStatusEl.textContent = "Skill name is required.";
    skillStatusEl.className = "fetch-status err";
    return;
  }
  try {
    const saved = await window.api.saveSkill({
      id: state.editingSkillId || "",
      name,
      description: skillDescInputEl.value.trim(),
      defaultMode: skillModeInputEl.value,
      prompt: skillPromptInputEl.value
    });
    state.skills = await window.api.listSkills();
    state.editingSkillId = saved.id;
    renderSkillsManagerList();
    renderSkillsChecklist();
    updatePromptBadge();
    skillStatusEl.textContent = `Saved "${saved.name}".`;
    skillStatusEl.className = "fetch-status ok";
  } catch (err) {
    skillStatusEl.textContent = err.message || "Failed to save skill.";
    skillStatusEl.className = "fetch-status err";
  }
});
$("deleteSkillBtn").addEventListener("click", async () => {
  if (!state.editingSkillId) return;
  try {
    await window.api.deleteSkill(state.editingSkillId);
    state.activeSkillIds = state.activeSkillIds.filter((x) => x !== state.editingSkillId);
    state.skills = await window.api.listSkills();
    state.editingSkillId = state.skills[0]?.id || null;
    renderSkillsManagerList();
    renderSkillsChecklist();
    loadSkillIntoForm();
    updatePromptBadge();
    skillStatusEl.textContent = "Skill deleted.";
    skillStatusEl.className = "fetch-status";
  } catch (err) {
    skillStatusEl.textContent = err.message || "Failed to delete skill.";
    skillStatusEl.className = "fetch-status err";
  }
});
$("settingsBtn").addEventListener("click", openSettingsModal);
$("closeSettingsBtn").addEventListener("click", closeSettingsModal);
$("cancelSettingsBtn").addEventListener("click", closeSettingsModal);
$("closeLightboxBtn").addEventListener("click", closeLightbox);
lightboxModalEl.addEventListener("click", (e) => {
  if (e.target === lightboxModalEl) closeLightbox();
});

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
  if (!getActiveConversation()) renderChat(false);
});

modelSelectEl.addEventListener("change", async () => {
  state.settings.activeModel = modelSelectEl.value;
  state.settings = await window.api.saveSettings(state.settings);
  renderTopbar();
});

// Attachments: button, file input, clipboard paste, drag & drop
attachBtnEl.addEventListener("click", () => {
  fileInputEl.value = "";
  fileInputEl.click();
});

fileInputEl.addEventListener("change", () => {
  if (fileInputEl.files && fileInputEl.files.length > 0) {
    handleIncomingFiles(fileInputEl.files);
  }
});

messageInputEl.addEventListener("paste", (e) => {
  const files = e.clipboardData?.files;
  if (files && files.length > 0) {
    e.preventDefault();
    handleIncomingFiles(files);
  }
});

let dragCounter = 0;
mainAreaEl.addEventListener("dragenter", (e) => {
  if (!e.dataTransfer?.types?.includes("Files")) return;
  e.preventDefault();
  dragCounter++;
  const active = getActiveProvider();
  if (active && (active.allowImages || active.allowFiles)) {
    dropOverlayEl.classList.remove("hidden");
  }
});

mainAreaEl.addEventListener("dragover", (e) => {
  if (!e.dataTransfer?.types?.includes("Files")) return;
  e.preventDefault();
});

mainAreaEl.addEventListener("dragleave", (e) => {
  if (!e.dataTransfer?.types?.includes("Files")) return;
  dragCounter = Math.max(0, dragCounter - 1);
  if (dragCounter === 0) {
    dropOverlayEl.classList.add("hidden");
  }
});

mainAreaEl.addEventListener("drop", (e) => {
  dragCounter = 0;
  dropOverlayEl.classList.add("hidden");
  if (!e.dataTransfer?.files?.length) return;
  e.preventDefault();
  handleIncomingFiles(e.dataTransfer.files);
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

// Copy code & Preview/Code tab delegation inside chat thread
chatThreadEl.addEventListener("click", (e) => {
  const tabBtn = e.target.closest("[data-view-tab]");
  if (tabBtn) {
    const block = tabBtn.closest("[data-html-block]");
    if (!block) return;
    const mode = tabBtn.dataset.viewTab;
    const previewWrap = block.querySelector(".html-preview-wrap");
    const preEl = block.querySelector("pre");
    block.querySelectorAll("[data-view-tab]").forEach((b) => {
      b.classList.toggle("active", b === tabBtn);
    });
    if (previewWrap && preEl) {
      previewWrap.classList.toggle("hidden", mode !== "preview");
      preEl.classList.toggle("hidden", mode !== "code");
    }
    return;
  }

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

provAllowImagesEl.addEventListener("change", () => {
  syncFormToDraftProvider();
  renderProviderList();
});

provAllowFilesEl.addEventListener("change", () => {
  syncFormToDraftProvider();
  renderProviderList();
});

provNameEl.addEventListener("input", () => {
  syncFormToDraftProvider();
  renderProviderList();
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
  renderChat(false);
});

$("saveSettingsBtn").addEventListener("click", async () => {
  syncFormToDraftProvider();
  state.draftSettings.systemPrompt = systemPromptInputEl.value;
  state.draftSettings.autoApproveOrchestrator = Boolean(autoApproveOrchInputEl.checked);
  state.draftSettings.temperature = Number(tempInputEl.value);
  if (!state.draftSettings.providers.some((p) => p.id === state.draftSettings.activeProviderId)) {
    state.draftSettings.activeProviderId = state.draftSettings.providers[0].id;
  }
  state.settings = await window.api.saveSettings(state.draftSettings);
  closeSettingsModal();
  renderTopbar();
  if (!getActiveConversation()) renderChat(false);
});

settingsModalEl.addEventListener("click", (e) => {
  if (e.target === settingsModalEl) closeSettingsModal();
});

window.addEventListener("keydown", (e) => {
  if (e.key === "Escape") {
    if (!lightboxModalEl.classList.contains("hidden")) {
      closeLightbox();
      return;
    }
    if (!settingsModalEl.classList.contains("hidden")) {
      closeSettingsModal();
      return;
    }
    if (!skillsModalEl.classList.contains("hidden")) {
      closeSkillsModal();
      return;
    }
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "n") {
    e.preventDefault();
    createNewChat();
  } else if ((e.ctrlKey || e.metaKey) && e.key === ",") {
    e.preventDefault();
    if (settingsModalEl.classList.contains("hidden")) openSettingsModal();
    else closeSettingsModal();
  }
});

// --- Init ---

async function init() {
  state.settings = await window.api.getSettings();
  const savedMode = state.settings.agentMode || "chat";
  if (savedMode === "plan" || savedMode === "ask" || savedMode === "auto") {
    state.viewMode = "agent";
    state.agentSubMode = savedMode;
  } else {
    state.viewMode = "chat";
    state.agentSubMode = "ask";
  }
  state.conversations = await window.api.listConversations();
  state.skills = await window.api.listSkills().catch(() => []);
  state.activeConvId = state.conversations[0]?.id || null;

  applyTheme(state.settings.theme);
  if (window.innerWidth <= 680) {
    sidebarEl.classList.add("collapsed");
  }
  renderTopbar();
  renderSkillsChecklist();
  renderHistory();
  renderChat(true);

  window.api.onChatChunk(handleStreamChunk);
  window.api.onChatDone(handleStreamDone);
  window.api.onChatError(handleStreamError);
  window.api.onAgentStep(handleAgentStep);
  window.api.onAgentApproval(handleAgentApproval);
  window.api.onOrchEvent(handleOrchEvent);
}

init();
