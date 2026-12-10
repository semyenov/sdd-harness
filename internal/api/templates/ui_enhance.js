(function() {
  document.addEventListener("alpine:init", () => {
    if (!window.Alpine) return;
    window.Alpine.data("sidebarNav", () => ({
      open: false,
      init() {
        if (this.$el && this.$el.dataset && this.$el.dataset.initialOpen === "true") {
          this.open = true;
        }
      },
      toggle() { this.open = !this.open; },
      close() { this.open = false; },
      sidebarClass() { return this.open ? "is-open" : ""; },
      chevronClass() { return this.open ? "rotate-180" : ""; },
      closed() { return !this.open; }
    }));
    window.Alpine.data("shadcnSelect", () => ({
      open: false,
      selected: "",
      selectedLabel: "",
      init() {
        this.selected = this.$el.dataset.initialValue || "";
        this.selectedLabel = this.$el.dataset.initialLabel || "";
        this.syncOptions();
      },
      toggle() { this.open = !this.open; },
      close() { this.open = false; },
      choose(ev) {
        const btn = ev && ev.currentTarget;
        if (!btn) return;
        const val = btn.dataset.optionValue || "";
        const label = btn.dataset.optionLabel || val;
        const changed = this.selected !== val;
        this.selected = val;
        this.selectedLabel = label;
        this.open = false;
        this.syncOptions();
        const input = this.$el.querySelector("[data-shadcn-select-input]");
        if (input) {
          input.value = val;
          if (changed) {
            input.dispatchEvent(new Event("change", { bubbles: true }));
          }
        }
      },
      syncOptions() {
        const opts = this.$el.querySelectorAll("[data-option-value]");
        opts.forEach((opt) => {
          const isSelected = (opt.dataset.optionValue || "") === this.selected;
          opt.setAttribute("aria-selected", isSelected ? "true" : "false");
          const check = opt.querySelector("[data-option-check]");
          if (check) {
            check.classList.toggle("opacity-100", isSelected);
            check.classList.toggle("opacity-0", !isSelected);
          }
        });
      }
    }));
  });

  const THEME_KEY = "sdd_theme";
  const root = document.documentElement;

  function applyTheme(mode) {
    if (mode === "light" || mode === "dark") {
      root.setAttribute("data-theme", mode);
      try { localStorage.setItem(THEME_KEY, mode); } catch (_) {}
    } else {
      root.removeAttribute("data-theme");
      try { localStorage.removeItem(THEME_KEY); } catch (_) {}
      mode = "system";
    }
    document.querySelectorAll("[data-set-theme]").forEach((btn) => {
      btn.setAttribute("aria-pressed", btn.getAttribute("data-set-theme") === mode ? "true" : "false");
    });
  }

  function syncThemeButtons() {
    let savedTheme = "system";
    try {
      const v = localStorage.getItem(THEME_KEY);
      if (v === "light" || v === "dark") savedTheme = v;
    } catch (_) {}
    applyTheme(savedTheme);
  }
  syncThemeButtons();

  if (window.__sddUIEnhanceBound) {
    return;
  }
  window.__sddUIEnhanceBound = true;

  function closeNavMore() {
    const pop = document.getElementById("tg-more-popover");
    if (pop && typeof pop.hidePopover === "function") {
      try { pop.hidePopover(); } catch (_) {}
    }
  }

  function positionNavMore() {
    const btn = document.getElementById("tg-nav-more-btn");
    const pop = document.getElementById("tg-more-popover");
    if (!btn || !pop) return;
    const rect = btn.getBoundingClientRect();
    const popWidth = Math.max(pop.offsetWidth || 216, 196);
    const maxLeft = Math.max(12, window.innerWidth - popWidth - 12);
    const left = Math.max(12, Math.min(Math.round(rect.left), maxLeft));
    const top = Math.max(12, Math.round(rect.bottom + 6));
    pop.style.left = left + "px";
    pop.style.right = "auto";
    pop.style.top = top + "px";
    pop.style.marginLeft = "0";
  }

  function bindNavMorePositioning() {
    const pop = document.getElementById("tg-more-popover");
    if (!pop || pop.dataset.posBound === "1") return;
    pop.dataset.posBound = "1";
    pop.addEventListener("beforetoggle", (ev) => {
      if (ev && ev.newState === "open") {
        positionNavMore();
      }
    });
    pop.addEventListener("toggle", (ev) => {
      if (ev && ev.newState === "open") {
        positionNavMore();
      }
    });
  }

  function formatRelativeTimestamps() {
    const nodes = document.querySelectorAll("time[data-utc]");
    if (!nodes.length) return;
    const now = Date.now();
    nodes.forEach((el) => {
      const raw = (el.getAttribute("data-utc") || "").trim();
      if (!raw) return;
      const iso = raw.replace(" UTC", "Z").replace(" ", "T");
      const ts = Date.parse(iso);
      if (Number.isNaN(ts)) return;
      if (!el.getAttribute("title")) el.setAttribute("title", raw);
      const diffSec = Math.max(0, Math.floor((now - ts) / 1000));
      if (diffSec < 60) {
        el.textContent = "только что";
      } else if (diffSec < 3600) {
        el.textContent = Math.floor(diffSec / 60) + " мин назад";
      } else if (diffSec < 86400) {
        el.textContent = Math.floor(diffSec / 3600) + " ч назад";
      } else {
        const d = new Date(ts);
        el.textContent = d.toLocaleDateString("ru-RU", { day: "2-digit", month: "short" }) + ", " + d.toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" });
      }
    });
  }

  bindNavMorePositioning();
  formatRelativeTimestamps();
  window.addEventListener("resize", () => {
    const pop = document.getElementById("tg-more-popover");
    if (pop && pop.matches && pop.matches(":popover-open")) {
      positionNavMore();
    }
  });

  function reinitEnhancedUI(ev) {
    closeNavMore();
    bindNavMorePositioning();
    formatRelativeTimestamps();
    cancelCmdkPending();
    syncThemeButtons();
    initDocTabs();
    initTocScrollspy();
    initInlineAnnotations();
    initActionDock();
    initDecisionReceiptFocus();
    const swapped = ev && ev.detail && ev.detail.target;
    const isPartialSwap = Boolean(ev && ev.type === "htmx:afterSwap" && swapped);
    if (!isPartialSwap || (swapped.matches && swapped.matches("form[data-thread-composer]")) || (swapped.querySelector && swapped.querySelector("form[data-thread-composer]"))) {
      initThreadComposer();
    }
  }

  // Reload full document when hx-boost receives a response with newer static asset hashes
  // (e.g. after control-plane rebuild/restart), because hx-boost swaps only <body> and keeps <head>.
  document.addEventListener("htmx:beforeSwap", function(ev) {
    const detail = ev && ev.detail;
    if (!detail || !detail.boosted || !detail.xhr) return;
    const html = typeof detail.xhr.responseText === "string" ? detail.xhr.responseText : "";
    if (!html) return;
    const curStyleEl = document.querySelector('link[rel="stylesheet"][href^="/assets/styles."]');
    const curStyle = curStyleEl ? curStyleEl.getAttribute("href") : "";
    const nextStyleMatch = html.match(/\/assets\/styles\.[a-f0-9]+\.css/);
    const nextStyle = nextStyleMatch ? nextStyleMatch[0] : "";
    const curScriptEl = document.querySelector('script[src^="/assets/ui_enhance."]');
    const curScript = curScriptEl ? curScriptEl.getAttribute("src") : "";
    const nextScriptMatch = html.match(/\/assets\/ui_enhance\.[a-f0-9]+\.js/);
    const nextScript = nextScriptMatch ? nextScriptMatch[0] : "";
    const styleChanged = Boolean(curStyle && nextStyle && curStyle !== nextStyle);
    const scriptChanged = Boolean(curScript && nextScript && curScript !== nextScript);
    if (styleChanged || scriptChanged) {
      detail.shouldSwap = false;
      const targetURL = (detail.xhr.responseURL || (detail.pathInfo && detail.pathInfo.requestPath) || window.location.href);
      window.location.assign(targetURL);
    }
  });

  document.addEventListener("htmx:afterSwap", reinitEnhancedUI);
  document.addEventListener("htmx:historyRestore", reinitEnhancedUI);

  // Global HTMX loading progress bar (#tg-htmx-bar)
  let htmxInFlight = 0;

  function syncHtmxBar() {
    const bar = document.getElementById("tg-htmx-bar");
    if (!bar) return;
    const active = htmxInFlight > 0;
    bar.classList.toggle("is-loading", active);
    bar.setAttribute("aria-hidden", active ? "false" : "true");
  }

  document.addEventListener("htmx:beforeRequest", () => {
    htmxInFlight += 1;
    syncHtmxBar();
  });

  document.addEventListener("htmx:afterRequest", () => {
    htmxInFlight = Math.max(0, htmxInFlight - 1);
    syncHtmxBar();
  });

  document.addEventListener("htmx:afterSwap", () => {
    syncHtmxBar();
  });

  document.addEventListener("click", (ev) => {
    const themeBtn = ev.target.closest("[data-set-theme]");
    if (themeBtn) {
      applyTheme(themeBtn.getAttribute("data-set-theme") || "system");
      return;
    }
    const logoutBtn = ev.target.closest("[data-logout]");
    if (logoutBtn) {
      if (logoutBtn.disabled) return;
      const csrf = logoutBtn.getAttribute("data-csrf-token") || "";
      const origLabel = logoutBtn.textContent || "Выйти";
      logoutBtn.disabled = true;
      logoutBtn.textContent = "Выход...";
      fetch("/api/v1/auth/session", {
        method: "DELETE",
        credentials: "same-origin",
        headers: { "X-CSRF-Token": csrf }
      }).then((res) => {
        if (res.ok || res.status === 401) {
          window.location.href = "/inbox";
          return;
        }
        logoutBtn.disabled = false;
        logoutBtn.textContent = "Ошибка выхода";
        window.setTimeout(() => { logoutBtn.textContent = origLabel; }, 2000);
      }).catch(() => {
        logoutBtn.disabled = false;
        logoutBtn.textContent = "Ошибка сети";
        window.setTimeout(() => { logoutBtn.textContent = origLabel; }, 2000);
      });
      return;
    }
  });

  // Sonner-style toast helper (#tg-toast-stack)
  let lastAutoToastAt = 0;
  window.ctxToast = function(message, tone) {
    if (!message) return;
    let stack = document.getElementById("tg-toast-stack");
    if (!stack) {
      stack = document.createElement("div");
      stack.id = "tg-toast-stack";
      stack.className = "fixed bottom-4 right-4 z-50 flex flex-col gap-2 pointer-events-none max-w-sm";
      stack.setAttribute("aria-live", "polite");
      stack.setAttribute("aria-atomic", "false");
      document.body.appendChild(stack);
    }
    while (stack.children.length >= 4) {
      stack.firstElementChild.remove();
    }
    const toast = document.createElement("div");
    toast.setAttribute("role", "status");
    toast.className = "pointer-events-auto rounded-lg border border-border bg-card text-text-strong px-3.5 py-2.5 shadow-lg text-[12.5px] font-medium flex items-center gap-2.5 transition-all duration-200";
    const dot = document.createElement("span");
    let dotColor = "bg-accent";
    if (tone === "ok" || tone === "success") dotColor = "bg-ok-dot";
    else if (tone === "warn") dotColor = "bg-warn-dot";
    else if (tone === "error" || tone === "danger") dotColor = "bg-danger";
    dot.className = "w-2 h-2 rounded-full shrink-0 " + dotColor;
    dot.setAttribute("aria-hidden", "true");
    const text = document.createElement("span");
    text.className = "flex-1 leading-snug";
    text.textContent = String(message);
    const closeBtn = document.createElement("button");
    closeBtn.type = "button";
    closeBtn.className = "text-muted hover:text-text-strong text-[12px] leading-none px-1 bg-transparent border-0 cursor-pointer shrink-0";
    closeBtn.setAttribute("aria-label", "Закрыть");
    closeBtn.textContent = "×";
    const dismiss = () => {
      toast.classList.add("opacity-0", "translate-y-1");
      window.setTimeout(() => toast.remove(), 220);
    };
    closeBtn.addEventListener("click", dismiss);
    toast.appendChild(dot);
    toast.appendChild(text);
    toast.appendChild(closeBtn);
    stack.appendChild(toast);
    window.setTimeout(dismiss, 3200);
  };

  document.addEventListener("htmx:afterRequest", (ev) => {
    const detail = ev.detail || {};
    const cfg = detail.requestConfig || {};
    const verb = String(cfg.verb || "").toUpperCase();
    if (!verb || verb === "GET" || verb === "HEAD") return;
    if (detail.successful) {
      window.ctxToast("Изменения сохранены", "ok");
    } else if (detail.xhr && detail.xhr.status >= 400) {
      window.ctxToast("Не удалось выполнить действие (" + detail.xhr.status + ")", "danger");
    }
  });

  document.addEventListener("htmx:sseMessage", () => {
    const now = Date.now();
    if (now - lastAutoToastAt > 8000) {
      lastAutoToastAt = now;
      window.ctxToast("Данные обновлены", "info");
    }
  });

  window.addEventListener("DOMContentLoaded", () => {
    const notice = document.querySelector('main [role="status"]');
    if (notice && notice.textContent && notice.textContent.trim().length > 0 && notice.textContent.trim().length < 140) {
      window.ctxToast(notice.textContent.trim(), "ok");
    }
  });

  // One-click copy with double-click protection and plain-HTTP fallback
  function fallbackCopy(text) {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.setAttribute("readonly", "");
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    let ok = false;
    try { ok = document.execCommand("copy"); } catch (_) {}
    document.body.removeChild(ta);
    return ok;
  }

  async function copyText(text, btn) {
    if (!text) return;
    const labelEl = btn.querySelector("[data-copy-label]") || btn;
    if (!btn.dataset.origLabel) {
      btn.dataset.origLabel = labelEl.textContent || "Копировать";
    }
    if (btn._copyTimer) {
      window.clearTimeout(btn._copyTimer);
      btn._copyTimer = null;
    }
    let ok = false;
    try {
      if (navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
        await navigator.clipboard.writeText(text);
        ok = true;
      } else {
        ok = fallbackCopy(text);
      }
    } catch (_) {
      ok = fallbackCopy(text);
    }
    labelEl.textContent = ok ? "Скопировано" : "Не удалось";
    btn.classList.toggle("is-copied", ok);
    if (ok && typeof window.ctxToast === "function") {
      window.ctxToast("Скопировано в буфер", "ok");
    }
    if (btn._copyTimer) {
      window.clearTimeout(btn._copyTimer);
      btn._copyTimer = null;
    }
    btn._copyTimer = window.setTimeout(() => {
      labelEl.textContent = btn.dataset.origLabel;
      btn.classList.remove("is-copied");
      btn._copyTimer = null;
    }, 1400);
  }

  document.addEventListener("click", (ev) => {
    const codeBtn = ev.target.closest("[data-copy-code]");
    if (codeBtn) {
      const block = codeBtn.closest(".tg-codeblock");
      const code = block ? block.querySelector("pre code") : null;
      if (code) copyText(code.textContent || "", codeBtn);
      return;
    }
    const urlBtn = ev.target.closest("[data-copy-url]");
    if (urlBtn) {
      const raw = (urlBtn.getAttribute("data-copy-url") || "").trim();
      const fallbackUrl = window.location.origin + window.location.pathname;
      let resolved = fallbackUrl;
      if (raw) {
        try {
          const parsed = new URL(raw, window.location.origin);
          if (parsed.origin === window.location.origin) {
            resolved = parsed.href;
          }
        } catch (_) {
          resolved = window.location.href;
        }
      }
      copyText(resolved, urlBtn);
      return;
    }
    const textBtn = ev.target.closest("[data-copy-text]");
    if (textBtn) {
      copyText(textBtn.getAttribute("data-copy-text") || "", textBtn);
    }
  });

  // Command Palette (<dialog id="tg-cmdk">) - live lookup so hx-boost body swaps stay wired
  if (typeof navigator !== "undefined" && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent || "")) {
    document.querySelectorAll(".tg-cmdk-trigger .tg-kbd").forEach((el) => {
      if (el.textContent && el.textContent.trim() === "Ctrl+K") {
        el.textContent = "\u2318K";
      }
    });
  }
  let cmdkItems = [];
  let cmdkActive = 0;
  let cmdkDebounceTimer = null;
  let cmdkAbortCtrl = null;
  let cmdkNextInbox = null;
  let cmdkNextInboxLoaded = false;
  let cmdkRemoteGroups = [];
  let cmdkStatusText = "";

  function getCmdkEls() {
    return {
      cmdk: document.getElementById("tg-cmdk"),
      cmdkInput: document.getElementById("tg-cmdk-input"),
      cmdkList: document.getElementById("tg-cmdk-list")
    };
  }

  function isSafeCmdkHref(href) {
    if (typeof href !== "string") return false;
    const h = href.trim();
    if (!h || h.includes("\\") || /[\x00-\x1f]/.test(h)) return false;
    if (h.startsWith("#")) return true;
    if (!h.startsWith("/") || h.startsWith("//")) return false;
    try {
      const parsed = new URL(h, window.location.origin);
      return parsed.origin === window.location.origin;
    } catch (_) {
      return false;
    }
  }

  function cancelCmdkPending() {
    if (cmdkDebounceTimer) {
      window.clearTimeout(cmdkDebounceTimer);
      cmdkDebounceTimer = null;
    }
    if (cmdkAbortCtrl) {
      cmdkAbortCtrl.abort();
      cmdkAbortCtrl = null;
    }
  }

  function collectCmdkItems() {
    const base = [
      { title: "Входящие", meta: "g i · /inbox", href: "/inbox", group: "nav" },
      { title: "Входящие: Вся почта", meta: "/inbox?scope=all", href: "/inbox?scope=all", group: "nav" },
      { title: "Командные задачи", meta: "g t · /tasks", href: "/tasks", group: "nav" },
      { title: "Агенты", meta: "g a · /agents", href: "/agents", group: "nav" },
      { title: "Таймлайн", meta: "g l · /timeline", href: "/timeline", group: "nav" },
      { title: "Предложения и решения", meta: "g p · /proposals", href: "/proposals", group: "nav" },
      { title: "Спецификации OpenSpec", meta: "g s · /specs", href: "/specs", group: "nav" },
      { title: "Архитектура", meta: "g r · /architecture", href: "/architecture", group: "nav" },
      { title: "Лента событий", meta: "g e · /events", href: "/events", group: "nav" },
      { title: "Команда", meta: "g m · /team", href: "/team", group: "nav" },
      { title: "Сменить тему (светлая / тёмная / система)", meta: "Оформление", action: "theme:cycle", group: "actions", keywords: "theme dark light system cycle тема темная тёмная светлая система оформление" },
      { title: "Открыть Таймлайн", meta: "g l · /timeline", href: "/timeline", group: "actions", keywords: "timeline open таймлайн открыть вехи события" },
      { title: "Открыть Входящие", meta: "g i · /inbox", href: "/inbox", group: "actions", keywords: "inbox open входящие открыть запросы согласования" },
      { title: "Открыть Предложения", meta: "g p · /proposals", href: "/proposals", group: "actions", keywords: "proposals open предложения открыть решения" },
      { title: "Следующий открытый запрос во входящих", meta: "/inbox", action: "next-inbox", group: "actions", keywords: "next inbox blocker следующий входящие блокер" }
    ];
    const seen = new Set(base.filter((x) => x.href).map((x) => x.href));
    document.querySelectorAll("a.tg-mail-title, .tg-mail-item a[href^='/pages/'], .tg-toc a").forEach((a) => {
      const href = a.getAttribute("href");
      let title = (a.textContent || "").trim();
      const card = a.closest(".tg-mail-item");
      if (card && !a.classList.contains("tg-mail-title")) {
        const plain = card.querySelector(".tg-mail-title-plain");
        if (plain && plain.textContent) title = plain.textContent.trim();
      }
      if (!isSafeCmdkHref(href) || !title || seen.has(href)) return;
      seen.add(href);
      base.push({ title: title, meta: href.startsWith("#") ? "Раздел" : href, href: href, group: "page" });
    });
    return base;
  }

  function cycleTheme() {
    const cur = root.getAttribute("data-theme") || "system";
    const next = cur === "dark" ? "light" : (cur === "light" ? "system" : "dark");
    applyTheme(next);
    const label = next === "dark" ? "Тема: темная" : (next === "light" ? "Тема: светлая" : "Тема: системная");
    if (typeof window.ctxToast === "function") window.ctxToast(label, "info");
    return next;
  }

  function runCmdkAction(action) {
    const { cmdk } = getCmdkEls();
    if (action === "theme:cycle") {
      cycleTheme();
      if (cmdk && cmdk.open) cmdk.close();
      return;
    }
    if (action === "theme:system") {
      applyTheme("system");
      if (cmdk && cmdk.open) cmdk.close();
      return;
    }
    if (action === "theme:light") {
      applyTheme("light");
      if (cmdk && cmdk.open) cmdk.close();
      return;
    }
    if (action === "theme:dark") {
      applyTheme("dark");
      if (cmdk && cmdk.open) cmdk.close();
      return;
    }
    if (action === "next-inbox") {
      let target = "/inbox";
      if (cmdkNextInbox && isSafeCmdkHref(cmdkNextInbox.href)) {
        target = cmdkNextInbox.href.trim();
      }
      if (cmdk && cmdk.open) cmdk.close();
      window.location.href = target;
    }
  }

  function appendHighlightedText(parent, text, query) {
    const raw = text || "";
    const q = (query || "").trim();
    if (!q) {
      parent.textContent = raw;
      return;
    }
    const lowerRaw = raw.toLowerCase();
    const lowerQ = q.toLowerCase();
    const idx = lowerRaw.indexOf(lowerQ);
    if (idx < 0) {
      parent.textContent = raw;
      return;
    }
    if (idx > 0) {
      parent.appendChild(document.createTextNode(raw.slice(0, idx)));
    }
    const mark = document.createElement("mark");
    mark.className = "tg-cmdk-mark";
    mark.textContent = raw.slice(idx, idx + q.length);
    parent.appendChild(mark);
    if (idx + q.length < raw.length) {
      parent.appendChild(document.createTextNode(raw.slice(idx + q.length)));
    }
  }

  function appendCmdkGroup(cmdkList, label, items, cmdk, query) {
    if (!items || !items.length) return 0;
    const valid = [];
    for (const it of items) {
      if (it.action) {
        valid.push(it);
      } else if (isSafeCmdkHref(it.href)) {
        valid.push(it);
      }
    }
    if (!valid.length) return 0;

    const header = document.createElement("li");
    header.className = "tg-cmdk-group";
    header.setAttribute("role", "presentation");
    header.textContent = label;
    cmdkList.appendChild(header);

    let added = 0;
    for (const it of valid) {
      const li = document.createElement("li");
      let el;
      if (it.action) {
        el = document.createElement("button");
        el.type = "button";
        el.className = "tg-cmdk-item";
        el.addEventListener("click", () => {
          runCmdkAction(it.action);
        });
      } else {
        const safeHref = it.href.trim();
        el = document.createElement("a");
        el.className = "tg-cmdk-item";
        el.setAttribute("href", safeHref);
        el.addEventListener("click", () => {
          cancelCmdkPending();
          if (safeHref.startsWith("#") && cmdk && cmdk.open) cmdk.close();
        });
      }
      el.addEventListener("mouseenter", () => {
        const all = Array.from(cmdkList.querySelectorAll("a.tg-cmdk-item, button.tg-cmdk-item"));
        const idx = all.indexOf(el);
        if (idx >= 0) {
          cmdkActive = idx;
          all.forEach((node, i) => node.classList.toggle("is-active", i === cmdkActive));
        }
      });
      const main = document.createElement("span");
      main.className = "tg-cmdk-main";
      const t = document.createElement("span");
      t.className = "tg-cmdk-title";
      appendHighlightedText(t, it.title || "", query);
      main.appendChild(t);
      if (it.subtitle) {
        const sub = document.createElement("span");
        sub.className = "tg-cmdk-subtitle";
        appendHighlightedText(sub, it.subtitle, query);
        main.appendChild(sub);
      }
      el.appendChild(main);
      if (it.meta) {
        const m = document.createElement("span");
        m.className = it.match_type === "semantic" ? "tg-cmdk-meta tg-cmdk-meta--semantic" : "tg-cmdk-meta";
        m.textContent = it.meta;
        if (it.uri) {
          m.title = it.uri;
        }
        el.appendChild(m);
      }
      li.appendChild(el);
      cmdkList.appendChild(li);
      added += 1;
    }
    return added;
  }

  function renderCmdk(query) {
    const { cmdk, cmdkList } = getCmdkEls();
    if (!cmdkList) return;
    const q = (query || "").trim().toLowerCase();

    const matchesLocal = (it) => {
      if (!q) return true;
      const t = (it.title || "").toLowerCase();
      const s = (it.subtitle || "").toLowerCase();
      const m = (it.meta || "").toLowerCase();
      const k = (it.keywords || "").toLowerCase();
      return t.includes(q) || s.includes(q) || m.includes(q) || k.includes(q);
    };

    const navItems = cmdkItems.filter((it) => it.group === "nav" && matchesLocal(it));
    const actionItems = cmdkItems
      .filter((it) => it.group === "actions")
      .map((it) => {
        if (it.action === "next-inbox" && cmdkNextInbox) {
          const nextSub = cmdkNextInbox.meta
            ? cmdkNextInbox.title + " (" + cmdkNextInbox.meta + ")"
            : cmdkNextInbox.title;
          return { title: it.title, subtitle: nextSub || "", meta: "/inbox", action: it.action, group: it.group };
        }
        return it;
      })
      .filter(matchesLocal);

    const remoteHrefs = new Set();
    if (q && Array.isArray(cmdkRemoteGroups)) {
      for (const grp of cmdkRemoteGroups) {
        if (grp && Array.isArray(grp.items)) {
          for (const rit of grp.items) {
            if (rit && isSafeCmdkHref(rit.href)) {
              remoteHrefs.add(rit.href);
            }
          }
        }
      }
    }

    const pageItems = cmdkItems
      .filter((it) => it.group === "page" && !remoteHrefs.has(it.href) && matchesLocal(it))
      .slice(0, 12);

    cmdkList.textContent = "";
    cmdkActive = 0;

    let total = 0;
    total += appendCmdkGroup(cmdkList, "Разделы", navItems, cmdk, q);
    total += appendCmdkGroup(cmdkList, "Действия", actionItems, cmdk, q);

    if (q && Array.isArray(cmdkRemoteGroups)) {
      for (const grp of cmdkRemoteGroups) {
        if (!grp || !Array.isArray(grp.items) || !grp.items.length) continue;
        total += appendCmdkGroup(cmdkList, grp.label || grp.key || "Результаты", grp.items, cmdk, q);
      }
    }

    total += appendCmdkGroup(cmdkList, "На этой странице", pageItems, cmdk, q);

    if (cmdkStatusText) {
      const st = document.createElement("li");
      st.className = "tg-cmdk-status";
      st.setAttribute("role", "status");
      st.textContent = cmdkStatusText;
      cmdkList.appendChild(st);
    } else if (total === 0) {
      const empty = document.createElement("li");
      empty.className = "tg-cmdk-status";
      empty.textContent = "Ничего не найдено";
      cmdkList.appendChild(empty);
    }

    const interactive = cmdkList.querySelectorAll("a.tg-cmdk-item, button.tg-cmdk-item");
    if (interactive.length > 0) {
      interactive[0].classList.add("is-active");
    }
  }

  function fetchCmdkSearch(query) {
    if (cmdkAbortCtrl) {
      cmdkAbortCtrl.abort();
      cmdkAbortCtrl = null;
    }
    const ctrl = typeof AbortController === "function" ? new AbortController() : null;
    cmdkAbortCtrl = ctrl;
    const url = query ? "/api/v1/ui/search?q=" + encodeURIComponent(query) : "/api/v1/ui/search";
    fetch(url, {
      credentials: "same-origin",
      headers: { "Accept": "application/json" },
      signal: ctrl ? ctrl.signal : undefined
    }).then((res) => {
      const { cmdk, cmdkInput } = getCmdkEls();
      if (!cmdk || !cmdk.open) return null;
      const current = cmdkInput ? cmdkInput.value.trim() : "";
      if (current !== query) return null;
      if (!res.ok) {
        if (query) {
          cmdkRemoteGroups = [];
          cmdkStatusText = res.status === 401 || res.status === 403
            ? "Требуется авторизация для глобального поиска"
            : "Не удалось выполнить глобальный поиск";
          renderCmdk(query);
        }
        return null;
      }
      return res.json();
    }).then((data) => {
      if (!data) return;
      const { cmdk, cmdkInput } = getCmdkEls();
      if (!cmdk || !cmdk.open) return;
      const current = cmdkInput ? cmdkInput.value.trim() : "";
      if (current !== query) return;
      cmdkNextInboxLoaded = true;
      if (data.next_inbox_item && isSafeCmdkHref(data.next_inbox_item.href)) {
        cmdkNextInbox = data.next_inbox_item;
      } else {
        cmdkNextInbox = null;
      }
      if (query) {
        cmdkRemoteGroups = Array.isArray(data.groups) ? data.groups : [];
        cmdkStatusText = data.degraded
          ? "Семантический поиск временно недоступен - показаны точные совпадения"
          : "";
      }
      renderCmdk(query);
    }).catch((err) => {
      if (err && err.name === "AbortError") return;
      const { cmdk, cmdkInput } = getCmdkEls();
      if (!cmdk || !cmdk.open) return;
      const current = cmdkInput ? cmdkInput.value.trim() : "";
      if (current !== query) return;
      if (query) {
        cmdkRemoteGroups = [];
        cmdkStatusText = "Ошибка сети при глобальном поиске";
        renderCmdk(query);
      }
    });
  }

  function openCmdk() {
    const { cmdk, cmdkInput, cmdkList } = getCmdkEls();
    if (!cmdk || typeof cmdk.showModal !== "function") return false;
    cancelCmdkPending();
    if (!cmdk.__sddCloseBound) {
      cmdk.__sddCloseBound = true;
      cmdk.addEventListener("close", cancelCmdkPending);
    }
    cmdkItems = collectCmdkItems();
    cmdkRemoteGroups = [];
    cmdkStatusText = "";
    cmdkNextInbox = null;
    cmdkNextInboxLoaded = false;
    if (cmdkInput) cmdkInput.value = "";
    renderCmdk("");
    if (cmdkList) cmdkList.scrollTop = 0;
    if (!cmdk.open) cmdk.showModal();
    if (cmdkInput) cmdkInput.focus();
    fetchCmdkSearch("");
    return true;
  }

  document.addEventListener("click", (ev) => {
    if (ev.target.closest("#tg-more-popover a")) {
      closeNavMore();
    }
    if (ev.target.closest("[data-open-cmdk]")) {
      openCmdk();
      return;
    }
    if (ev.target.closest("[data-theme-cycle]")) {
      cycleTheme();
      return;
    }
    const { cmdk } = getCmdkEls();
    if (cmdk && ev.target === cmdk) {
      cancelCmdkPending();
      cmdk.close();
    }
  });

  document.addEventListener("input", (ev) => {
    if (ev.target && ev.target.id === "tg-cmdk-input") {
      const trimmed = (ev.target.value || "").trim();
      cancelCmdkPending();
      if (!trimmed) {
        cmdkRemoteGroups = [];
        cmdkStatusText = "";
        renderCmdk("");
        if (!cmdkNextInboxLoaded) {
          fetchCmdkSearch("");
        }
        return;
      }
      cmdkRemoteGroups = [];
      cmdkStatusText = "Поиск...";
      renderCmdk(trimmed);
      cmdkDebounceTimer = window.setTimeout(() => {
        cmdkDebounceTimer = null;
        fetchCmdkSearch(trimmed);
      }, 180);
    }
  });

  document.addEventListener("keydown", (ev) => {
    if (!ev.target || ev.target.id !== "tg-cmdk-input") return;
    if (ev.isComposing) return;
    const { cmdkList } = getCmdkEls();
    if (!cmdkList) return;
    const items = Array.from(cmdkList.querySelectorAll("a.tg-cmdk-item, button.tg-cmdk-item"));
    if (!items.length) return;
    if (ev.key === "ArrowDown" || (ev.ctrlKey && !ev.metaKey && !ev.altKey && (ev.code === "KeyN" || ev.key.toLowerCase() === "n"))) {
      ev.preventDefault();
      cmdkActive = (cmdkActive + 1) % items.length;
    } else if (ev.key === "ArrowUp" || (ev.ctrlKey && !ev.metaKey && !ev.altKey && (ev.code === "KeyP" || ev.key.toLowerCase() === "p"))) {
      ev.preventDefault();
      cmdkActive = (cmdkActive - 1 + items.length) % items.length;
    } else if (ev.key === "Enter") {
      ev.preventDefault();
      items[cmdkActive].click();
      return;
    } else {
      return;
    }
    items.forEach((el, i) => el.classList.toggle("is-active", i === cmdkActive));
    items[cmdkActive].scrollIntoView({ block: "nearest" });
  });

  // Keyboard Navigation (j/k, Enter, p, a, r, /, g+i/t/p/s, Cmd/Ctrl+K, Cmd/Ctrl+Enter, ?)
  let listIdx = -1;
  let pendingG = 0;
  let activeInboxID = "";
  let splitPreviewOpen = false;
  let previewAbortCtrl = null;

  function isInboxTriagePage() {
    return Boolean(document.getElementById("inbox-triage-layout"));
  }

  function getNavListItems() {
    if (isInboxTriagePage()) {
      return Array.from(document.querySelectorAll("#inbox-list-wrap [data-inbox-item]"));
    }
    return Array.from(document.querySelectorAll(".tg-mail-list > .tg-mail-item"));
  }

  function clearListFocus() {
    document.querySelectorAll("[data-inbox-item].is-kbd-focus, .tg-mail-list > .tg-mail-item.is-kbd-focus").forEach((el) => {
      el.classList.remove("is-kbd-focus");
      el.removeAttribute("aria-selected");
    });
    listIdx = -1;
    activeInboxID = "";
  }

  function isEditable(el) {
    if (!el) return false;
    const tag = (el.tagName || "").toLowerCase();
    return tag === "input" || tag === "textarea" || tag === "select" || el.isContentEditable;
  }

  function isInteractiveControl(el) {
    if (!el || !el.closest) return false;
    return Boolean(el.closest("a, button, summary, input, textarea, select, [tabindex]"));
  }

  function getInboxHelpDialog() {
    return document.getElementById("inbox-kbd-help");
  }

  function closeInboxHelp() {
    const dlg = getInboxHelpDialog();
    if (dlg && dlg.open) {
      dlg.close();
      return true;
    }
    return false;
  }

  function toggleInboxHelp() {
    const dlg = getInboxHelpDialog();
    if (!dlg || typeof dlg.showModal !== "function") return false;
    if (dlg.open) {
      dlg.close();
    } else {
      dlg.showModal();
    }
    return true;
  }

  function findTriageActionControl(rootEl, action) {
    if (!rootEl) return null;
    const direct = rootEl.querySelector('[data-triage-action="' + action + '"]');
    if (direct) return direct;
    if (action === "approve") {
      return rootEl.querySelector('button[type="submit"][name="option_id"], button[type="submit"]');
    }
    if (action === "revise") {
      const opts = rootEl.querySelectorAll('button[type="submit"][name="option_id"]');
      if (opts.length > 1) return opts[1];
      return rootEl.querySelector("textarea");
    }
    return null;
  }

  function closeInboxPreview() {
    if (previewAbortCtrl) {
      previewAbortCtrl.abort();
      previewAbortCtrl = null;
    }
    splitPreviewOpen = false;
    const layout = document.getElementById("inbox-triage-layout");
    const panel = document.getElementById("inbox-split-preview");
    if (layout) layout.setAttribute("data-split-open", "false");
    if (panel) panel.hidden = true;
  }

  function loadInboxPreview(itemEl, focusAction) {
    if (!itemEl) return;
    const layout = document.getElementById("inbox-triage-layout");
    const panel = document.getElementById("inbox-split-preview");
    const titleEl = document.getElementById("inbox-preview-title");
    const fullLink = document.getElementById("inbox-preview-full-link");
    const bodyEl = document.getElementById("inbox-preview-body");
    if (!layout || !panel || !bodyEl) return;

    const itemType = (itemEl.getAttribute("data-inbox-type") || "").trim();
    const itemID = (itemEl.getAttribute("data-inbox-item-id") || "").trim();
    const itemURL = (itemEl.getAttribute("data-inbox-url") || "/inbox").trim();
    const itemTitle = (itemEl.getAttribute("data-inbox-title") || "Предпросмотр").trim();
    const returnTo = (layout.getAttribute("data-current-url") || window.location.pathname + window.location.search).trim();

    splitPreviewOpen = true;
    layout.setAttribute("data-split-open", "true");
    panel.hidden = false;
    if (titleEl) titleEl.textContent = itemTitle;
    if (fullLink && isSafeCmdkHref(itemURL)) fullLink.setAttribute("href", itemURL);

    if (previewAbortCtrl) {
      previewAbortCtrl.abort();
      previewAbortCtrl = null;
    }
    const ctrl = typeof AbortController === "function" ? new AbortController() : null;
    previewAbortCtrl = ctrl;

    const loadingEl = document.createElement("div");
    loadingEl.className = "text-[13px] text-muted py-6 text-center";
    loadingEl.textContent = "Загрузка предпросмотра...";
    bodyEl.replaceChildren(loadingEl);
    const previewURL = "/inbox/preview?item_type=" + encodeURIComponent(itemType) +
      "&id=" + encodeURIComponent(itemID) +
      "&return_to=" + encodeURIComponent(returnTo);

    fetch(previewURL, {
      credentials: "same-origin",
      headers: { "Accept": "text/html", "X-Inbox-Preview": "1" },
      signal: ctrl ? ctrl.signal : undefined
    }).then((res) => {
      if (!res.ok) throw new Error("preview " + res.status);
      return res.text();
    }).then((html) => {
      if (ctrl && ctrl.signal.aborted) return;
      if (typeof DOMParser !== "undefined") {
        const parsed = new DOMParser().parseFromString(html, "text/html");
        const imported = Array.from(parsed.body.childNodes).map((node) => document.importNode(node, true));
        bodyEl.replaceChildren(...imported);
      } else {
        bodyEl.textContent = "";
      }
      if (window.htmx && typeof window.htmx.process === "function") {
        window.htmx.process(bodyEl);
      }
      formatRelativeTimestamps();
      if (focusAction) {
        const target = findTriageActionControl(bodyEl, focusAction);
        if (target && typeof target.focus === "function") {
          target.focus();
        }
      }
    }).catch((err) => {
      if (err && err.name === "AbortError") return;
      const errWrap = document.createElement("div");
      errWrap.className = "text-[13px] text-muted py-4 flex flex-col gap-2";
      const errMsg = document.createElement("p");
      errMsg.className = "m-0";
      errMsg.textContent = "Не удалось загрузить предпросмотр.";
      errWrap.appendChild(errMsg);
      bodyEl.replaceChildren(errWrap);
    });
  }

  function applyListFocus(items, idx, shouldScroll) {
    items.forEach((el, i) => {
      const active = i === idx;
      el.classList.toggle("is-kbd-focus", active);
      if (active) {
        el.setAttribute("aria-selected", "true");
      } else {
        el.removeAttribute("aria-selected");
      }
    });
    listIdx = idx;
    const current = items[idx] || null;
    activeInboxID = current ? (current.getAttribute("data-inbox-id") || "").trim() : "";
    if (current && shouldScroll && typeof current.scrollIntoView === "function") {
      current.scrollIntoView({ block: "nearest", behavior: "smooth" });
    }
    if (current && isInboxTriagePage() && splitPreviewOpen) {
      loadInboxPreview(current, "");
    }
    return current;
  }

  function moveListFocus(delta) {
    const items = getNavListItems();
    if (!items.length) return;
    const nextIdx = listIdx < 0 ? (delta > 0 ? 0 : items.length - 1) : (listIdx + delta + items.length) % items.length;
    applyListFocus(items, nextIdx, true);
  }

  function toggleInboxPreview() {
    if (!isInboxTriagePage()) return false;
    if (splitPreviewOpen) {
      closeInboxPreview();
      return true;
    }
    const items = getNavListItems();
    if (!items.length) return false;
    const idx = listIdx >= 0 && listIdx < items.length ? listIdx : 0;
    const current = applyListFocus(items, idx, true);
    loadInboxPreview(current, "");
    return true;
  }

  function focusInboxTriageAction(action) {
    if (!isInboxTriagePage()) return false;
    const items = getNavListItems();
    if (!items.length) return false;
    const idx = listIdx >= 0 && listIdx < items.length ? listIdx : 0;
    const current = applyListFocus(items, idx, true);
    if (!current) return false;

    if (splitPreviewOpen) {
      const bodyEl = document.getElementById("inbox-preview-body");
      const previewCtrl = findTriageActionControl(bodyEl, action);
      if (previewCtrl && typeof previewCtrl.focus === "function") {
        previewCtrl.focus();
        return true;
      }
    }
    const cardCtrl = findTriageActionControl(current, action);
    if (cardCtrl && typeof cardCtrl.focus === "function") {
      cardCtrl.focus();
      return true;
    }
    loadInboxPreview(current, action);
    return true;
  }

  function syncInboxTriageAfterSwap() {
    if (!isInboxTriagePage()) {
      clearListFocus();
      splitPreviewOpen = false;
      return;
    }
    const items = getNavListItems();
    if (!items.length) {
      clearListFocus();
      if (splitPreviewOpen) closeInboxPreview();
      return;
    }
    if (activeInboxID) {
      const foundIdx = items.findIndex((el) => (el.getAttribute("data-inbox-id") || "").trim() === activeInboxID);
      if (foundIdx >= 0) {
        items.forEach((el, i) => {
          el.classList.toggle("is-kbd-focus", i === foundIdx);
          if (i === foundIdx) el.setAttribute("aria-selected", "true");
          else el.removeAttribute("aria-selected");
        });
        listIdx = foundIdx;
        return;
      }
      const fallbackIdx = Math.min(Math.max(listIdx, 0), items.length - 1);
      applyListFocus(items, fallbackIdx, false);
    }
  }

  document.addEventListener("click", (ev) => {
    const helpBtn = ev.target.closest("[data-inbox-help-trigger]");
    if (helpBtn) {
      toggleInboxHelp();
      return;
    }
    const helpClose = ev.target.closest("[data-inbox-help-close]");
    if (helpClose) {
      closeInboxHelp();
      return;
    }
    const helpDlg = getInboxHelpDialog();
    if (helpDlg && ev.target === helpDlg) {
      closeInboxHelp();
      return;
    }
    const closePreviewBtn = ev.target.closest("#inbox-preview-close");
    if (closePreviewBtn) {
      closeInboxPreview();
      return;
    }
    const previewBtn = ev.target.closest("[data-inbox-preview-trigger]");
    if (previewBtn) {
      const card = previewBtn.closest("[data-inbox-item]");
      if (card) {
        const items = getNavListItems();
        const idx = items.indexOf(card);
        if (idx >= 0) {
          applyListFocus(items, idx, false);
        }
        loadInboxPreview(card, "");
      }
      return;
    }
  });

  document.addEventListener("pointerdown", (ev) => {
    if (ev.target && ev.target.closest && ev.target.closest("#inbox-split-preview, [data-inbox-preview-trigger], [data-inbox-help-trigger], #inbox-kbd-help")) {
      return;
    }
    clearListFocus();
  });
  document.addEventListener("htmx:afterSwap", () => { syncInboxTriageAfterSwap(); });

  document.addEventListener("keydown", (ev) => {
    if (ev.isComposing) return;
    const { cmdk } = getCmdkEls();
    if ((ev.metaKey || ev.ctrlKey) && !ev.shiftKey && !ev.altKey && (ev.code === "KeyK" || ev.key.toLowerCase() === "k")) {
      if (cmdk && typeof cmdk.showModal === "function") {
        ev.preventDefault();
        if (cmdk.open) cmdk.close(); else openCmdk();
      }
      return;
    }
    if ((ev.metaKey || ev.ctrlKey) && !ev.shiftKey && !ev.altKey && ev.key === "Enter") {
      const form = ev.target && ev.target.closest ? ev.target.closest("form") : null;
      if (form && ev.target.tagName && ev.target.tagName.toLowerCase() === "textarea") {
        // В confirm-режиме /pages/{id} нет дефолтного option_id — не отправляем без выбранной кнопки.
        const confirmOptionBtns = form.querySelectorAll('button[type="submit"][name="option_id"]');
        if (confirmOptionBtns.length > 0) return;
        ev.preventDefault();
        if (typeof form.requestSubmit === "function") form.requestSubmit(); else form.submit();
      }
      return;
    }
    if (cmdk && cmdk.open) return;

    const helpDlg = getInboxHelpDialog();
    if (helpDlg && helpDlg.open) {
      if (ev.key === "Escape" || ev.key === "?" || (ev.shiftKey && ev.code === "Slash")) {
        ev.preventDefault();
        closeInboxHelp();
      }
      return;
    }
    if (document.querySelector("dialog[open]")) return;
    if (ev.metaKey || ev.ctrlKey || ev.altKey || isEditable(ev.target)) return;

    const now = Date.now();
    const code = ev.code || "";
    const keyLower = (ev.key || "").toLowerCase();
    if (pendingG && now - pendingG < 900) {
      pendingG = 0;
      const codeMap = {
        KeyI: "/inbox", KeyT: "/tasks", KeyA: "/agents", KeyL: "/timeline", KeyP: "/proposals",
        KeyS: "/specs", KeyR: "/architecture", KeyE: "/events", KeyM: "/team"
      };
      const keyMap = { i: "/inbox", t: "/tasks", a: "/agents", l: "/timeline", p: "/proposals", s: "/specs", r: "/architecture", e: "/events", m: "/team" };
      const dest = codeMap[code] || keyMap[keyLower];
      if (dest) {
        ev.preventDefault();
        window.location.href = dest;
        return;
      }
    }

    if (ev.key === "Escape") {
      closeNavMore();
      if (closeInboxHelp()) return;
      if (splitPreviewOpen) {
        closeInboxPreview();
        return;
      }
      clearListFocus();
    } else if (!ev.shiftKey && (code === "KeyG" || keyLower === "g")) {
      pendingG = now;
    } else if (!ev.shiftKey && (code === "KeyJ" || keyLower === "j")) {
      ev.preventDefault();
      moveListFocus(1);
    } else if (!ev.shiftKey && (code === "KeyK" || keyLower === "k")) {
      ev.preventDefault();
      moveListFocus(-1);
    } else if (!ev.shiftKey && (code === "KeyP" || keyLower === "p") && isInboxTriagePage()) {
      ev.preventDefault();
      toggleInboxPreview();
    } else if (!ev.shiftKey && (code === "KeyA" || keyLower === "a") && isInboxTriagePage()) {
      ev.preventDefault();
      focusInboxTriageAction("approve");
    } else if (!ev.shiftKey && (code === "KeyR" || keyLower === "r") && isInboxTriagePage()) {
      ev.preventDefault();
      focusInboxTriageAction("revise");
    } else if (ev.key === "Enter" && listIdx >= 0 && !isInteractiveControl(ev.target)) {
      const items = getNavListItems();
      const item = items[listIdx];
      const dataURL = item ? (item.getAttribute("data-inbox-url") || "").trim() : "";
      if (dataURL && isSafeCmdkHref(dataURL)) {
        ev.preventDefault();
        window.location.href = dataURL;
        return;
      }
      const link = item ? item.querySelector("a.tg-mail-title, a[href]") : null;
      if (link) {
        ev.preventDefault();
        window.location.href = link.getAttribute("href");
      }
    } else if (ev.key === "/" || (!ev.shiftKey && code === "Slash")) {
      const search = document.querySelector('main input[type="search"]');
      if (search) {
        ev.preventDefault();
        search.focus();
        search.select();
      } else if (openCmdk()) {
        ev.preventDefault();
      }
    } else if (ev.key === "?" || (ev.shiftKey && code === "Slash")) {
      if (isInboxTriagePage() && toggleInboxHelp()) {
        ev.preventDefault();
      } else if (openCmdk()) {
        ev.preventDefault();
      }
    }
  });

  // Live SSE Update Stream & Soft HTMX List Refresh:
  // - Single leader per browser via Web Locks API + BroadcastChannel (avoids HTTP/1.1 & pgxpool starvation)
  // - Continuous stream (does not abort after the first event); pauses on hidden/pagehide and stops on 401/403/409
  const mainEl = document.querySelector("main[data-stream-epoch]");
  const toast = document.getElementById("tg-sse-toast");

  const SOFT_REFRESH_TARGETS = {
    "/inbox": "#inbox-list-wrap",
    "/timeline": "#timeline-list-wrap",
    "/events": "#events-list-wrap",
    "/tasks": "#tasks-list-wrap",
    "/agents": "#agents-list-wrap",
    "/proposals": "#proposals-list-wrap"
  };

  function getSoftRefreshTarget() {
    const sel = SOFT_REFRESH_TARGETS[window.location.pathname];
    if (sel) {
      return document.querySelector(sel) ? sel : null;
    }
    if (window.location.pathname.startsWith("/tasks/") && document.querySelector("#task-live-region")) {
      return "#task-live-region";
    }
    return null;
  }

  function getCurrentTaskWorkspaceID() {
    const el = document.getElementById("task-live-region");
    return el ? (el.getAttribute("data-task-id") || "").trim() : "";
  }

  function canAutoSoftRefresh(targetSelector) {
    if (!window.htmx || typeof window.htmx.ajax !== "function") return false;
    const active = document.activeElement;
    if (isEditable(active)) {
      const targetEl = document.querySelector(targetSelector);
      if (targetSelector === "#inbox-list-wrap" && targetEl && !targetEl.contains(active)) {
        // Фокус в форме внутри #inbox-split-preview (вне #inbox-list-wrap) — список можно безопасно обновить.
      } else {
        if (targetSelector !== "#task-live-region") return false;
        if (!targetEl || targetEl.contains(active)) return false;
      }
    }
    if (document.querySelector("dialog[open]")) return false;
    try {
      if (document.querySelector("#tg-prefs-popover:popover-open")) return false;
    } catch (_) {}
    return true;
  }

  function syncNavCountersFromHTML(htmlText) {
    if (!htmlText || typeof DOMParser === "undefined") return;
    try {
      const doc = new DOMParser().parseFromString(htmlText, "text/html");
      ["tg-nav-inbox", "tg-nav-proposals", "tg-nav-agents", "tg-nav-more-btn"].forEach((id) => {
        const nextEl = doc.getElementById(id);
        const curEl = document.getElementById(id);
        if (!nextEl || !curEl) return;
        const nextCount = nextEl.getAttribute("data-count");
        if (nextCount) {
          curEl.setAttribute("data-count", nextCount);
        } else {
          curEl.removeAttribute("data-count");
        }
        if (id === "tg-nav-agents") {
          const nextState = nextEl.getAttribute("data-agents-state");
          if (nextState) {
            curEl.setAttribute("data-agents-state", nextState);
          } else {
            curEl.removeAttribute("data-agents-state");
          }
        }
      });
      const nextAgentTabs = doc.getElementById("agents-filter-tabs");
      const curAgentTabs = document.getElementById("agents-filter-tabs");
      if (nextAgentTabs && curAgentTabs) {
        const imported = Array.from(nextAgentTabs.childNodes).map((node) => document.importNode(node, true));
        curAgentTabs.replaceChildren(...imported);
        if (window.htmx && typeof window.htmx.process === "function") {
          window.htmx.process(curAgentTabs);
        }
      }
      const nextLive = doc.getElementById("task-live-region");
      const nextTaskID = nextLive ? (nextLive.getAttribute("data-task-id") || "").trim() : "";
      const curTaskID = getCurrentTaskWorkspaceID();
      const nextTaskHeader = doc.getElementById("task-status-header");
      const curTaskHeader = document.getElementById("task-status-header");
      if (nextTaskHeader && curTaskHeader && curTaskHeader.parentNode && curTaskID && nextTaskID === curTaskID) {
        curTaskHeader.replaceWith(document.importNode(nextTaskHeader, true));
      }
    } catch (_) {}
  }

  let softRefreshPending = false;
  let softRefreshScrollY = 0;
  let softRefreshFocusKey = null;
  let softRefreshTargetSelector = "";
  let softRefreshTimer = null;
  let pendingSoftToastInfo = null;
  let pendingSoftDeferred = null;

  function escapeAttrSelectorValue(val) {
    if (typeof CSS !== "undefined" && typeof CSS.escape === "function") {
      return CSS.escape(val);
    }
    return String(val).replace(/\\/g, "\\\\").replace(/"/g, '\\"');
  }

  function captureSoftRefreshFocus(targetSelector) {
    const active = document.activeElement;
    if (!active || active === document.body || active === document.documentElement) return null;
    const container = targetSelector ? document.querySelector(targetSelector) : null;
    if (!container || !container.contains(active)) return null;
    if (!active.matches || !active.matches("a, button, input, summary")) return null;
    const inboxItem = active.closest ? active.closest("[data-inbox-id]") : null;
    return {
      id: active.id || "",
      tag: (active.tagName || "").toLowerCase(),
      inboxID: inboxItem ? (inboxItem.getAttribute("data-inbox-id") || "").trim() : "",
      href: active.getAttribute("href") || "",
      name: active.getAttribute("name") || "",
      value: active.getAttribute("value") || "",
      isTitle: Boolean(active.classList && active.classList.contains("tg-mail-title"))
    };
  }

  function restoreSoftRefreshFocus(targetSelector, key) {
    if (!targetSelector || !key) return;
    const container = document.querySelector(targetSelector);
    if (!container) return;
    let match = null;
    if (key.id) {
      const byID = document.getElementById(key.id);
      if (byID && container.contains(byID)) match = byID;
    }
    if (!match && key.inboxID) {
      const item = container.querySelector('[data-inbox-id="' + escapeAttrSelectorValue(key.inboxID) + '"]');
      if (item) {
        if (key.tag === "button" && key.name && key.value) {
          match = Array.from(item.querySelectorAll("button")).find(
            (b) => b.getAttribute("name") === key.name && b.getAttribute("value") === key.value
          ) || null;
        }
        if (!match && key.href) {
          const links = Array.from(item.querySelectorAll("a[href]")).filter((a) => a.getAttribute("href") === key.href);
          if (links.length > 0) {
            match = (key.isTitle ? links.find((a) => a.classList.contains("tg-mail-title")) : null) || links[0];
          }
        }
        if (!match) {
          match = item.querySelector("a.tg-mail-title, a[href], button, input, summary");
        }
      }
    }
    if (!match && key.href) {
      const links = Array.from(container.querySelectorAll("a[href]")).filter((a) => a.getAttribute("href") === key.href);
      if (links.length > 0) {
        match = (key.isTitle ? links.find((a) => a.classList.contains("tg-mail-title")) : null) || links[0];
      }
    }
    if (!match && key.tag && key.name) {
      match = Array.from(container.querySelectorAll(key.tag)).find(
        (el) => el.getAttribute("name") === key.name && (!key.value || el.getAttribute("value") === key.value)
      ) || null;
    }
    if (match && typeof match.focus === "function") {
      try {
        match.focus({ preventScroll: true });
      } catch (_) {
        match.focus();
      }
    }
  }

  function softRefreshList(targetSelector) {
    if (!targetSelector || !window.htmx || typeof window.htmx.ajax !== "function") return false;
    if (!document.querySelector(targetSelector)) return false;
    softRefreshScrollY = window.scrollY || 0;
    softRefreshFocusKey = captureSoftRefreshFocus(targetSelector);
    softRefreshTargetSelector = targetSelector;
    softRefreshPending = true;
    const url = window.location.pathname + window.location.search;
    Promise.resolve(window.htmx.ajax("GET", url, {
      target: targetSelector,
      select: targetSelector,
      swap: "outerHTML"
    })).catch(() => {}).finally(() => {
      softRefreshPending = false;
      softRefreshFocusKey = null;
      softRefreshTargetSelector = "";
    });
    return true;
  }

  function scheduleSoftRefresh(targetSelector, info, onDeferred) {
    if (info && (!info.silent || !pendingSoftToastInfo || pendingSoftToastInfo.silent)) {
      pendingSoftToastInfo = info;
      pendingSoftDeferred = typeof onDeferred === "function" ? onDeferred : null;
    }
    if (softRefreshTimer) {
      window.clearTimeout(softRefreshTimer);
      softRefreshTimer = null;
    }
    softRefreshTimer = window.setTimeout(() => {
      softRefreshTimer = null;
      const deferredInfo = pendingSoftToastInfo;
      const onDeferred = pendingSoftDeferred;
      pendingSoftToastInfo = null;
      pendingSoftDeferred = null;
      if (canAutoSoftRefresh(targetSelector) && getSoftRefreshTarget() === targetSelector) {
        softRefreshList(targetSelector);
      } else if (deferredInfo && !deferredInfo.silent && typeof onDeferred === "function") {
        onDeferred(deferredInfo);
      }
    }, 450);
  }

  document.addEventListener("htmx:afterSwap", (ev) => {
    if (!softRefreshPending) return;
    const xhr = ev && ev.detail && ev.detail.xhr;
    if (xhr && xhr.status >= 200 && xhr.status < 300 && typeof xhr.responseText === "string" && xhr.responseText) {
      syncNavCountersFromHTML(xhr.responseText);
    }
    const savedY = softRefreshScrollY;
    const savedFocusKey = softRefreshFocusKey;
    const savedTargetSelector = softRefreshTargetSelector;
    softRefreshPending = false;
    softRefreshFocusKey = null;
    softRefreshTargetSelector = "";
    window.requestAnimationFrame(() => {
      restoreSoftRefreshFocus(savedTargetSelector, savedFocusKey);
      if (Math.abs((window.scrollY || 0) - savedY) > 2) {
        window.scrollTo(window.scrollX || 0, savedY);
      }
    });
  });

  function describeSSEEvent(rawData) {
    let ev = null;
    try { ev = JSON.parse(rawData); } catch (_) { return null; }
    if (!ev || typeof ev !== "object") return null;
    const kind = String(ev.kind || "");
    const entityID = String(ev.entity_id || "").trim();
    const specID = String(ev.spec_id || "").trim();
    const payload = ev.payload && typeof ev.payload === "object" ? ev.payload : {};
    const payloadTaskID = String(payload.task_id || "").trim();
    const taskID = payloadTaskID || entityID;

    switch (kind) {
      case "action_page.created":
        return { label: "Новый запрос агента", href: entityID ? "/pages/" + encodeURIComponent(entityID) : "/inbox", taskID: payloadTaskID, kind: "action_page.created" };
      case "action_page.responded":
        return { label: "Записан ответ по запросу", href: entityID ? "/pages/" + encodeURIComponent(entityID) : "/inbox", taskID: payloadTaskID, kind: "action_page.responded" };
      case "action_page.closed":
        return { label: "", href: "", taskID: payloadTaskID, kind: "action_page.closed", silent: true };
      case "task_message.posted":
        return { label: "Новое сообщение в треде", href: taskID ? "/tasks/" + encodeURIComponent(taskID) : "/inbox", taskID: taskID, kind: "task_message.posted" };
      case "workflow.decision_recorded":
        return { label: "Записано решение по задаче", href: taskID ? "/tasks/" + encodeURIComponent(taskID) : "/tasks", taskID: taskID, kind: "workflow.decision_recorded" };
      case "task_handoff_updated":
        return { label: "", href: "", taskID: payloadTaskID, kind: "task_handoff_updated", silent: true };
      case "agent_lease.updated":
        return { label: "", href: "/agents", taskID: payloadTaskID, kind: "agent_lease.updated", silent: true };
      case "proposal.created":
      case "proposal.rejected":
        return { label: "Обновились предложения", href: "/proposals" };
      case "spec.updated":
        return { label: "Обновилась спецификация", href: specID ? "/specs/" + encodeURIComponent(specID) : "/specs" };
      case "task.created":
      case "task.updated":
        return { label: "Обновилась задача", href: entityID ? "/tasks/" + encodeURIComponent(entityID) : "/tasks", taskID: taskID };
      default:
        // Фоновые события (admission.recorded, context.updated и т.п.) не спамят баннером.
        return null;
    }
  }

  if (mainEl && toast && typeof fetch === "function" && typeof ReadableStream !== "undefined") {
    const epoch = mainEl.getAttribute("data-stream-epoch") || "";
    let cursor = parseInt(mainEl.getAttribute("data-stream-cursor") || "0", 10);
    if (Number.isNaN(cursor) || cursor < 0) cursor = 0;

    let backoffMs = 2000;
    let streamHalted = false;
    let epochMismatch = false;
    let paused = document.visibilityState === "hidden";
    let activeCtrl = null;
    let retryTimer = null;
    let streamRunning = false;

    const bc = typeof BroadcastChannel === "function" ? new BroadcastChannel("sdd-sse-v1") : null;

    function abortStream() {
      if (retryTimer) {
        window.clearTimeout(retryTimer);
        retryTimer = null;
      }
      if (activeCtrl) {
        activeCtrl.abort();
        activeCtrl = null;
      }
      streamRunning = false;
    }

    function showToast(info) {
      const label = (info && info.label) ? info.label : "Появились новые обновления";
      const href = (info && info.href) ? info.href : "";
      const liveToast = document.getElementById("tg-sse-toast");
      const liveText = document.getElementById("tg-sse-text");
      const liveOpen = document.getElementById("tg-sse-open");
      if (liveText) liveText.textContent = label;
      if (liveOpen) {
        if (href && href !== window.location.pathname) {
          liveOpen.setAttribute("href", href);
          liveOpen.classList.add("is-visible");
        } else {
          liveOpen.classList.remove("is-visible");
        }
      }
      if (liveToast) liveToast.classList.add("is-visible");
    }

    function notifyUpdate(newCursor, info, fromBroadcast, forceToast) {
      if (typeof newCursor === "number" && newCursor > cursor) {
        cursor = newCursor;
      }
      const label = (info && info.label) ? info.label : "Появились новые обновления";
      const href = (info && info.href) ? info.href : "";
      const eventTaskID = info && info.taskID ? String(info.taskID).trim() : "";
      const eventKind = info && info.kind ? String(info.kind).trim() : "";
      const isSilent = Boolean(info && info.silent);
      if (!fromBroadcast && bc) {
        try { bc.postMessage({ type: "update", epoch: epoch, cursor: cursor, label: label, href: href, taskID: eventTaskID, kind: eventKind, silent: isSilent }); } catch (_) {}
      }
      if (typeof window.__sddOnSSENotification === "function") {
        try { window.__sddOnSSENotification({ label: label, href: href, taskID: eventTaskID, kind: eventKind, silent: isSilent }); } catch (_) {}
      }
      if (forceToast || epochMismatch) {
        showToast({ label: label, href: href });
        return;
      }
      const target = getSoftRefreshTarget();
      const currentTaskID = target === "#task-live-region" ? getCurrentTaskWorkspaceID() : "";
      if (target === "#task-live-region" && (!currentTaskID || eventTaskID !== currentTaskID)) {
        if (!isSilent) {
          showToast({ label: label, href: href });
        }
        return;
      }
      if (isSilent) {
        if (target && canAutoSoftRefresh(target)) {
          scheduleSoftRefresh(target, { label: "", href: href, taskID: eventTaskID, kind: eventKind, silent: true }, null);
        }
        return;
      }
      if (target === "#agents-list-wrap" && (eventKind === "action_page.created" || eventKind === "action_page.responded")) {
        if (canAutoSoftRefresh(target)) {
          scheduleSoftRefresh(target, { label: "", href: href, taskID: eventTaskID, kind: eventKind, silent: true }, null);
        }
        return;
      }
      if (target && canAutoSoftRefresh(target)) {
        const liveToast = document.getElementById("tg-sse-toast");
        if (liveToast) liveToast.classList.remove("is-visible");
        scheduleSoftRefresh(target, { label: label, href: href, taskID: eventTaskID, silent: false }, showToast);
        return;
      }
      showToast({ label: label, href: href });
    }

    document.addEventListener("click", (ev) => {
      if (ev.target && ev.target.id === "tg-sse-reload") {
        const liveToast = document.getElementById("tg-sse-toast");
        const target = getSoftRefreshTarget();
        if (!epochMismatch && target && softRefreshList(target)) {
          if (liveToast) liveToast.classList.remove("is-visible");
          return;
        }
        window.location.reload();
        return;
      }
      if (ev.target && ev.target.id === "tg-sse-dismiss") {
        const liveToast = document.getElementById("tg-sse-toast");
        if (liveToast) liveToast.classList.remove("is-visible");
      }
    });

    if (bc) {
      bc.addEventListener("message", (ev) => {
        const msg = ev.data;
        if (!msg || msg.type !== "update") return;
        const info = { label: msg.label, href: msg.href, taskID: msg.taskID, kind: msg.kind, silent: Boolean(msg.silent) };
        if (msg.epoch && epoch && msg.epoch !== epoch) {
          epochMismatch = true;
          streamHalted = true;
          abortStream();
          notifyUpdate(cursor, info, true, true);
        } else if (typeof msg.cursor === "number" && msg.cursor > cursor) {
          notifyUpdate(msg.cursor, info, true, false);
        }
      });
    }

    async function runStreamOnce() {
      if (paused || streamHalted || !epoch || streamRunning) return;
      streamRunning = true;
      activeCtrl = new AbortController();
      try {
        const res = await fetch("/api/v1/events", {
          method: "GET",
          credentials: "same-origin",
          headers: {
            "Accept": "text/event-stream",
            "Recovery-Version": "recovery.v1",
            "Stream-Epoch": epoch,
            "Last-Event-ID": String(cursor)
          },
          signal: activeCtrl.signal
        });
        if (res.status === 401 || res.status === 403) {
          streamHalted = true;
          return;
        }
        if (res.status === 409) {
          epochMismatch = true;
          streamHalted = true;
          notifyUpdate(cursor, { label: "Лента обновилась — перезагрузите страницу", href: "" }, false, true);
          return;
        }
        if (!res.ok || !res.body) throw new Error("sse " + res.status);
        backoffMs = 2000;
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buf = "";
        let curID = null;
        let dataLines = [];

        function processLines(lines) {
          for (const line of lines) {
            if (line === "") {
              if (dataLines.length > 0) {
                const isNew = curID === null || curID > cursor;
                if (curID !== null && curID > cursor) {
                  cursor = curID;
                }
                if (isNew) {
                  const info = describeSSEEvent(dataLines.join("\n"));
                  if (info) {
                    notifyUpdate(cursor, info, false, false);
                  }
                }
              }
              curID = null;
              dataLines = [];
            } else if (line.startsWith("id:")) {
              const rawID = line.slice(3).trim();
              if (/^\d+$/.test(rawID)) {
                curID = parseInt(rawID, 10);
              }
            } else if (line.startsWith("data:")) {
              dataLines.push(line.slice(5).trimStart());
            }
          }
        }

        while (!paused && !streamHalted) {
          const { value, done } = await reader.read();
          if (done) {
            buf += decoder.decode();
            if (buf) processLines(buf.split(/\r?\n/).concat(""));
            break;
          }
          buf += decoder.decode(value, { stream: true });
          const lines = buf.split(/\r?\n/);
          buf = lines.pop() || "";
          processLines(lines);
        }
      } catch (_) {
        // Silent retry with capped backoff
      } finally {
        activeCtrl = null;
        streamRunning = false;
      }
      if (!paused && !streamHalted) {
        const wait = backoffMs;
        backoffMs = Math.min(backoffMs * 2, 30000);
        scheduleStart(wait);
      }
    }

    function startAsLeader() {
      if (paused || streamHalted || !epoch || streamRunning) return;
      if (navigator.locks && typeof navigator.locks.request === "function") {
        navigator.locks.request("sdd-sse-stream", { ifAvailable: true }, async (lock) => {
          if (!lock) {
            // Another visible tab already holds the single browser SSE stream.
            if (!paused && !streamHalted) scheduleStart(8000);
            return;
          }
          await runStreamOnce();
        }).catch(() => {});
      } else {
        runStreamOnce();
      }
    }

    function scheduleStart(delayMs) {
      if (paused || streamHalted || !epoch) return;
      if (retryTimer) window.clearTimeout(retryTimer);
      retryTimer = window.setTimeout(() => {
        retryTimer = null;
        startAsLeader();
      }, delayMs);
    }

    document.addEventListener("visibilitychange", () => {
      const keepAlive = typeof window.__sddDesktopPushActive === "function" && window.__sddDesktopPushActive();
      if (document.visibilityState === "hidden" && !keepAlive) {
        paused = true;
        abortStream();
      } else {
        paused = false;
        if (!streamHalted && !streamRunning) scheduleStart(250);
      }
    });

    window.addEventListener("pagehide", () => {
      paused = true;
      abortStream();
    });

    window.addEventListener("pageshow", (ev) => {
      if (ev.persisted) {
        paused = document.visibilityState === "hidden";
        if (!paused && !streamHalted) scheduleStart(300);
      }
    });

    if (!paused) scheduleStart(350);
  }

  // TOC Scrollspy + mobile TOC auto-collapse (supports hx-boost via htmx:afterSwap)
  let tocObserver = null;
  let tocScrollHandler = null;
  let tocScrollRaf = 0;

  function cleanupTocScrollspy() {
    if (tocObserver) {
      tocObserver.disconnect();
      tocObserver = null;
    }
    if (tocScrollHandler) {
      window.removeEventListener("scroll", tocScrollHandler);
      tocScrollHandler = null;
    }
    if (tocScrollRaf) {
      window.cancelAnimationFrame(tocScrollRaf);
      tocScrollRaf = 0;
    }
  }

  function initTocScrollspy() {
    cleanupTocScrollspy();
    const links = Array.from(document.querySelectorAll('.tg-toc a[href^="#"], .tg-toc-mobile-list a[href^="#"]'));
    if (!links.length) return;

    const seenIDs = new Set();
    const headings = [];
    for (const a of links) {
      const rawHref = a.getAttribute("href") || "";
      const id = rawHref.slice(1);
      if (!id || seenIDs.has(id)) continue;
      const target = document.getElementById(id);
      if (!target || target.closest("[hidden]")) continue;
      seenIDs.add(id);
      headings.push(target);
    }
    if (!headings.length) return;

    let currentActiveID = "";
    function setActiveToc(id) {
      if (!id || id === currentActiveID) return;
      currentActiveID = id;
      const expectedHref = "#" + id;
      for (const a of links) {
        const isActive = a.getAttribute("href") === expectedHref;
        a.classList.toggle("is-active", isActive);
        if (isActive) {
          a.setAttribute("aria-current", "location");
        } else {
          a.removeAttribute("aria-current");
        }
      }
    }

    function syncActiveByScroll() {
      let chosen = headings[0].id;
      for (const h of headings) {
        if (h.getBoundingClientRect().top <= 110) {
          chosen = h.id;
        } else {
          break;
        }
      }
      setActiveToc(chosen);
    }

    if (typeof IntersectionObserver === "function") {
      tocObserver = new IntersectionObserver((entries) => {
        let best = null;
        for (const entry of entries) {
          if (!entry.isIntersecting) continue;
          if (!best || entry.boundingClientRect.top < best.boundingClientRect.top) {
            best = entry;
          }
        }
        if (best && best.target && best.target.id) {
          setActiveToc(best.target.id);
        } else {
          syncActiveByScroll();
        }
      }, { rootMargin: "-76px 0px -65% 0px", threshold: [0, 1] });
      for (const h of headings) {
        tocObserver.observe(h);
      }
    }

    tocScrollHandler = () => {
      if (tocScrollRaf) return;
      tocScrollRaf = window.requestAnimationFrame(() => {
        tocScrollRaf = 0;
        syncActiveByScroll();
      });
    };
    window.addEventListener("scroll", tocScrollHandler, { passive: true });
    syncActiveByScroll();
  }

  document.addEventListener("click", (ev) => {
    const mobileTocLink = ev.target.closest('.tg-toc-mobile a[href^="#"]');
    if (mobileTocLink) {
      const details = mobileTocLink.closest("details.tg-toc-mobile");
      if (details) details.open = false;
    }
  });

  // Thread Composer (/tasks/{id}) with sessionStorage drafts and hx-boost support
  const THREAD_DRAFT_PREFIX = "sdd_thread_draft_v1:";

  function getThreadDraftKey(form) {
    const taskID = form ? (form.getAttribute("data-task-id") || "").trim() : "";
    return taskID ? THREAD_DRAFT_PREFIX + taskID : "";
  }

  function updateThreadDeliveryHint(form) {
    if (!form) return;
    const recipientEl = form.querySelector("#reply-recipient");
    const kindEl = form.querySelector("#reply-kind");
    const hintEl = form.querySelector("#reply-delivery-hint");
    if (!kindEl || !hintEl) return;
    const targetLabel = recipientEl && recipientEl.value && recipientEl.selectedIndex >= 0
      ? recipientEl.options[recipientEl.selectedIndex].text
      : "участникам задачи";
    const kindVal = kindEl.type === "checkbox" ? (kindEl.checked ? "question" : "reply") : kindEl.value;
    if (kindVal === "question") {
      hintEl.textContent = "Сохранится в треде задачи и отправит уведомление " + targetLabel + " (включая агентскую сессию через CTX Hub).";
    } else {
      hintEl.textContent = "Сохранится в истории треда задачи без push-уведомления.";
    }
  }

  function clearThreadDraft(form) {
    const key = getThreadDraftKey(form);
    if (!key) return;
    try {
      sessionStorage.removeItem(key);
    } catch (_) {}
  }

  function saveThreadDraft(form) {
    const key = getThreadDraftKey(form);
    if (!key) return;
    const bodyEl = form.querySelector("#reply-body");
    const recipientEl = form.querySelector("#reply-recipient");
    const kindEl = form.querySelector("#reply-kind");
    const parentEl = form.querySelector("#reply-parent-id");
    const parentTextEl = form.querySelector("#reply-parent-text");
    const draft = {
      body: bodyEl ? bodyEl.value : "",
      recipient: recipientEl ? recipientEl.value : "",
      kind: kindEl ? (kindEl.type === "checkbox" ? (kindEl.checked ? "question" : "reply") : kindEl.value) : "question",
      parent_id: parentEl ? parentEl.value : "",
      parent_text: parentTextEl ? (parentTextEl.textContent || "") : ""
    };
    if (!draft.body && !draft.parent_id && !draft.recipient && (!draft.kind || draft.kind === "question")) {
      clearThreadDraft(form);
      return;
    }
    try {
      sessionStorage.setItem(key, JSON.stringify(draft));
    } catch (_) {}
  }

  function hasSelectOption(selectEl, value) {
    if (!selectEl) return false;
    for (let i = 0; i < selectEl.options.length; i++) {
      if (selectEl.options[i].value === value) return true;
    }
    return false;
  }

  function initThreadComposer() {
    const form = document.querySelector("form[data-thread-composer]");
    if (!form) return;
    const key = getThreadDraftKey(form);
    const bodyEl = form.querySelector("#reply-body");
    const recipientEl = form.querySelector("#reply-recipient");
    const kindEl = form.querySelector("#reply-kind");
    const parentEl = form.querySelector("#reply-parent-id");
    const bannerEl = form.querySelector("#reply-parent-banner");
    const bannerTextEl = form.querySelector("#reply-parent-text");

    if (key && bodyEl && !bodyEl.value) {
      try {
        const raw = sessionStorage.getItem(key);
        if (raw) {
          const draft = JSON.parse(raw);
          if (draft && typeof draft === "object") {
            if (typeof draft.body === "string") bodyEl.value = draft.body;
            if (typeof draft.recipient === "string" && hasSelectOption(recipientEl, draft.recipient)) {
              recipientEl.value = draft.recipient;
            }
            if (typeof draft.kind === "string" && kindEl) {
              if (kindEl.type === "checkbox") {
                kindEl.checked = draft.kind !== "reply";
              } else if (hasSelectOption(kindEl, draft.kind)) {
                kindEl.value = draft.kind;
              }
            }
            if (typeof draft.parent_id === "string" && draft.parent_id && parentEl) {
              parentEl.value = draft.parent_id;
              if (bannerTextEl) {
                bannerTextEl.textContent = typeof draft.parent_text === "string" && draft.parent_text
                  ? draft.parent_text
                  : "Ответ на сообщение (#" + draft.parent_id.slice(0, 8) + ")";
              }
              if (bannerEl) bannerEl.style.display = "flex";
            }
          }
        }
      } catch (_) {}
    }
    updateThreadDeliveryHint(form);
  }

  document.addEventListener("input", (ev) => {
    const form = ev.target && ev.target.closest ? ev.target.closest("form[data-thread-composer]") : null;
    if (form) {
      saveThreadDraft(form);
    }
  });

  let recipientAutoSwitched = false;
  let prevRecipient = "";

  document.addEventListener("change", (ev) => {
    const form = ev.target && ev.target.closest ? ev.target.closest("form[data-thread-composer]") : null;
    if (form) {
      if (ev.target && ev.target.id === "reply-recipient") {
        recipientAutoSwitched = false;
      }
      updateThreadDeliveryHint(form);
      saveThreadDraft(form);
    }
  });

  document.addEventListener("submit", (ev) => {
    const form = ev.target;
    if (form && form.matches && form.matches("form[data-thread-composer]")) {
      recipientAutoSwitched = false;
      clearThreadDraft(form);
    }
  });

  document.addEventListener("click", (ev) => {
    const clearBtn = ev.target.closest("#reply-parent-clear");
    if (clearBtn) {
      const form = clearBtn.closest("form[data-thread-composer]") || document.querySelector("form[data-thread-composer]");
      const parentInput = document.getElementById("reply-parent-id");
      const banner = document.getElementById("reply-parent-banner");
      const bannerText = document.getElementById("reply-parent-text");
      const recipientEl = form ? form.querySelector("#reply-recipient") : document.getElementById("reply-recipient");
      if (parentInput) parentInput.value = "";
      if (bannerText) bannerText.textContent = "";
      if (banner) banner.style.display = "none";
      if (recipientAutoSwitched) {
        if (recipientEl) {
          recipientEl.value = prevRecipient;
        }
        recipientAutoSwitched = false;
        if (form) updateThreadDeliveryHint(form);
      }
      if (form) saveThreadDraft(form);
      return;
    }

    const actionBtn = ev.target.closest("[data-reply-action][data-parent], .tg-quote-btn[data-parent]");
    if (actionBtn) {
      const action = actionBtn.getAttribute("data-reply-action") || (actionBtn.classList.contains("tg-quote-btn") ? "quote" : "reply");
      const form = document.querySelector("form[data-thread-composer]");
      if (!form) return;
      const currentActor = form.getAttribute("data-current-actor") || "";
      const recipientEl = form.querySelector("#reply-recipient");
      const parentInput = form.querySelector("#reply-parent-id");
      const banner = form.querySelector("#reply-parent-banner");
      const bannerText = form.querySelector("#reply-parent-text");
      const body = form.querySelector("#reply-body");
      const authorID = actionBtn.getAttribute("data-author") || "";
      const fromAddress = actionBtn.getAttribute("data-from-address") || "";
      const authorName = actionBtn.getAttribute("data-author-name") || authorID;
      const parentID = actionBtn.getAttribute("data-parent") || "";
      const excerpt = actionBtn.getAttribute("data-excerpt") || "";

      if (parentInput) parentInput.value = parentID;
      const targetRecipient = (fromAddress && hasSelectOption(recipientEl, fromAddress))
        ? fromAddress
        : (authorID && authorID !== currentActor && hasSelectOption(recipientEl, authorID) ? authorID : "");
      if (recipientEl && targetRecipient) {
        if (!recipientAutoSwitched) {
          prevRecipient = recipientEl.value;
        }
        if (recipientEl.value !== targetRecipient) {
          recipientEl.value = targetRecipient;
          recipientAutoSwitched = true;
          updateThreadDeliveryHint(form);
        }
      }
      if (bannerText) {
        let label = "Ответ на сообщение от " + authorName + " (#" + parentID.slice(0, 8) + ")";
        if (excerpt) {
          label += ": " + excerpt;
        }
        bannerText.textContent = label;
      }
      if (banner) banner.style.display = "flex";
      if (body) {
        if (action === "quote") {
          const q = actionBtn.getAttribute("data-quote") || "";
          if (q && body.value.indexOf(q) === -1) {
            body.value = q + body.value;
          }
        }
        body.focus();
      }
      saveThreadDraft(form);
      const replyBox = document.getElementById("reply-box");
      if (replyBox) replyBox.scrollIntoView({ behavior: "smooth" });
    }
  });

  // Repeatable structured annotations & Click-to-Annotate ([data-ann-trigger], [data-ann-count], [data-ann-jump])
  const ANN_REQ_MAX_RUNES = 64;
  const ANN_PATH_MAX_RUNES = 240;

  function truncateRunes(str, max) {
    const clean = String(str || "").replace(/\s+/g, " ").trim();
    if (!clean) return "";
    const chars = Array.from(clean);
    return chars.length > max ? chars.slice(0, max).join("") : clean;
  }

  function isSafeAnnotationFilePath(raw) {
    const p = String(raw || "").trim();
    if (!p || Array.from(p).length > ANN_PATH_MAX_RUNES) return false;
    if (p.startsWith("/") || p.startsWith("~")) return false;
    if (p.includes("..") || p.includes("\\") || p.includes(":")) return false;
    if (/[\x00-\x1f\x7f\s]/.test(p)) return false;
    return true;
  }

  function extractHeadingText(heading) {
    if (!heading) return "";
    const clone = heading.cloneNode(true);
    clone.querySelectorAll(".tg-inline-ann-controls, [data-ann-trigger], [data-ann-target-count]").forEach((el) => {
      el.remove();
    });
    return (clone.textContent || "").replace(/\s+/g, " ").trim();
  }

  function extractPathFromHeading(text) {
    const tokens = String(text || "").split(/\s+/);
    for (const rawTok of tokens) {
      const tok = rawTok.replace(/^[`"'([{<]+|[`"'.,;!?)\]}>]+$/g, "");
      if (!tok || !/^[A-Za-z0-9._/-]+$/.test(tok)) continue;
      const isKnownName = /(?:^|\/)(?:Makefile|Dockerfile|go\.mod|go\.sum)$/.test(tok);
      const hasFileExt = /(?:^|\/)[A-Za-z0-9_-][A-Za-z0-9._-]*\.[A-Za-z0-9]{1,10}$/.test(tok);
      if ((isKnownName || hasFileExt) && isSafeAnnotationFilePath(tok)) {
        return tok;
      }
    }
    return "";
  }

  function extractReqRefFromHeading(text) {
    const clean = String(text || "").replace(/\s+/g, " ").trim();
    if (!clean) return "";
    const m = clean.match(/\b(R\d+(?:\.\d+)*)\b/);
    if (m && m[1]) {
      return truncateRunes(m[1], ANN_REQ_MAX_RUNES);
    }
    return truncateRunes(clean, ANN_REQ_MAX_RUNES);
  }

  function isAnnotationRowEmpty(row) {
    if (!row) return true;
    const fields = ["file_path", "line_range", "requirement_ref", "comment"];
    for (const name of fields) {
      const input = row.querySelector('[data-ann-field="' + name + '"]');
      if (input && (input.value || "").trim() !== "") {
        return false;
      }
    }
    return true;
  }

  function ensureAnnJumpButton(row, sourceID) {
    if (!row) return;
    const actions = row.querySelector(".tg-ann-row-actions");
    if (!actions) return;
    let jumpBtn = actions.querySelector("[data-ann-jump]");
    if (!sourceID) {
      if (jumpBtn) jumpBtn.remove();
      return;
    }
    if (!jumpBtn) {
      jumpBtn = document.createElement("button");
      jumpBtn.type = "button";
      jumpBtn.className = "tg-btn secondary tg-ann-jump";
      jumpBtn.setAttribute("data-ann-jump", "");
      jumpBtn.setAttribute("aria-label", "Перейти к фрагменту");
      jumpBtn.textContent = "К фрагменту";
      const removeBtn = actions.querySelector("[data-ann-remove]");
      if (removeBtn) {
        actions.insertBefore(jumpBtn, removeBtn);
      } else {
        actions.appendChild(jumpBtn);
      }
    }
    jumpBtn.setAttribute("data-ann-source-id", sourceID);
  }

  function createInlineAnnControls(opts) {
    const wrap = document.createElement("span");
    wrap.className = "tg-inline-ann-controls";

    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = opts.extraClass ? opts.extraClass + " tg-inline-ann-btn" : "tg-inline-ann-btn";
    btn.setAttribute("data-ann-trigger", opts.kind || "item");
    if (opts.sourceID) btn.setAttribute("data-ann-source-id", opts.sourceID);
    if (opts.reqRef) btn.setAttribute("data-ann-req", opts.reqRef);
    if (opts.filePath) btn.setAttribute("data-ann-file", opts.filePath);
    if (opts.ariaLabel) btn.setAttribute("aria-label", opts.ariaLabel);
    btn.textContent = "+ Замечание";

    const badge = document.createElement("button");
    badge.type = "button";
    badge.className = "tg-pill tg-ann-target-badge";
    badge.setAttribute("data-ann-target-count", "");
    if (opts.sourceID) badge.setAttribute("data-ann-source-id", opts.sourceID);
    badge.hidden = true;
    badge.textContent = "0";

    wrap.appendChild(btn);
    wrap.appendChild(badge);
    return wrap;
  }

  function syncAnnBox(box) {
    if (!box) return;
    const rowsEl = box.querySelector("[data-ann-rows]");
    const addBtn = box.querySelector("[data-ann-add]");
    if (!rowsEl) return;
    const max = parseInt(rowsEl.getAttribute("data-ann-max") || "50", 10) || 50;
    const rows = Array.from(rowsEl.querySelectorAll(".tg-ann-row"));
    if (addBtn) {
      addBtn.disabled = rows.length >= max;
    }

    let nonEmptyCount = 0;
    const bySource = new Map();
    for (const row of rows) {
      if (isAnnotationRowEmpty(row)) {
        row.removeAttribute("data-ann-source-id");
        const staleJump = row.querySelector("[data-ann-jump]");
        if (staleJump) staleJump.remove();
        continue;
      }
      nonEmptyCount += 1;
      const sid = (row.getAttribute("data-ann-source-id") || "").trim();
      if (sid) {
        bySource.set(sid, (bySource.get(sid) || 0) + 1);
      }
    }

    const countEl = box.querySelector("[data-ann-count]");
    if (countEl) {
      countEl.textContent = String(nonEmptyCount);
      countEl.hidden = nonEmptyCount === 0;
    }

    document.querySelectorAll("[data-ann-target-count][data-ann-source-id]").forEach((badge) => {
      const sid = (badge.getAttribute("data-ann-source-id") || "").trim();
      const cnt = sid ? (bySource.get(sid) || 0) : 0;
      badge.textContent = String(cnt);
      badge.hidden = cnt === 0;
      badge.setAttribute("aria-label", "Замечаний к фрагменту: " + cnt);
    });

    syncActionDockCount();
  }

  function openAnnotationForTarget(target) {
    const annotatable = document.querySelector('[data-annotatable="true"]');
    const box = (annotatable && annotatable.querySelector(".tg-ann-box")) || document.querySelector(".tg-ann-box");
    const rowsEl = box ? box.querySelector("[data-ann-rows]") : null;
    if (!box || !rowsEl) return;

    box.open = true;
    const max = parseInt(rowsEl.getAttribute("data-ann-max") || "50", 10) || 50;
    const rows = Array.from(rowsEl.querySelectorAll(".tg-ann-row"));
    if (!rows.length) return;

    let row = rows.find((r) => isAnnotationRowEmpty(r)) || null;
    if (!row) {
      if (rows.length >= max) {
        syncAnnBox(box);
        box.scrollIntoView({ behavior: "smooth", block: "nearest" });
        return;
      }
      row = rows[0].cloneNode(true);
      row.removeAttribute("data-ann-source-id");
      const oldJump = row.querySelector("[data-ann-jump]");
      if (oldJump) oldJump.remove();
      row.querySelectorAll("input, textarea").forEach((el) => {
        el.value = "";
        if (el.id) el.removeAttribute("id");
        el.removeAttribute("aria-invalid");
        el.removeAttribute("aria-describedby");
        el.removeAttribute("autofocus");
      });
      rowsEl.appendChild(row);
    }

    const fileInput = row.querySelector('[data-ann-field="file_path"]');
    const reqInput = row.querySelector('[data-ann-field="requirement_ref"]');
    const commentInput = row.querySelector('[data-ann-field="comment"]');

    const safePath = target.filePath && isSafeAnnotationFilePath(target.filePath) ? target.filePath.trim() : "";
    const reqRef = target.reqRef ? truncateRunes(target.reqRef, ANN_REQ_MAX_RUNES) : "";
    const sourceID = (target.sourceID || "").trim();

    if (fileInput && safePath) {
      fileInput.value = safePath;
    }
    if (reqInput && reqRef) {
      reqInput.value = reqRef;
    }
    if (sourceID) {
      row.setAttribute("data-ann-source-id", sourceID);
      ensureAnnJumpButton(row, sourceID);
    }

    syncAnnBox(box);
    row.scrollIntoView({ behavior: "smooth", block: "nearest" });
    if (commentInput) {
      commentInput.focus();
    }
  }

  function initInlineAnnotations() {
    const annotatable = document.querySelector('[data-annotatable="true"]');
    if (!annotatable) return;
    const box = annotatable.querySelector(".tg-ann-box");
    const rowsEl = box ? box.querySelector("[data-ann-rows]") : null;
    if (!box || !rowsEl) return;

    // 1. Requirements (.tg-req-item[data-ann-req])
    const reqItems = Array.from(annotatable.querySelectorAll(".tg-req-item[data-ann-req]"));
    reqItems.forEach((item, idx) => {
      const reqKey = (item.getAttribute("data-ann-req") || "").trim();
      if (!reqKey) return;
      if (!item.id) {
        item.id = "ann-req-" + idx;
      }
      const header = item.querySelector(".tg-req-key");
      if (!header || header.querySelector("[data-ann-trigger]")) return;
      const controls = createInlineAnnControls({
        kind: "req",
        sourceID: item.id,
        reqRef: truncateRunes(reqKey, ANN_REQ_MAX_RUNES),
        ariaLabel: "Добавить замечание к требованию " + reqKey
      });
      header.appendChild(controls);
    });

    // 2. Section headings (h2[id], h3[id] inside .tg-body and .tg-section, excluding decision/sign/sources)
    const eligibleHeadings = [];
    const headingNodes = Array.from(annotatable.querySelectorAll(".tg-body h2[id], .tg-body h3[id], .tg-section h2[id], .tg-section h3[id]"));
    headingNodes.forEach((heading) => {
      if (heading.closest("#decision-section, #sign-section, #sources-section")) return;
      eligibleHeadings.push(heading);
      if (heading.querySelector("[data-ann-trigger]")) return;
      const text = extractHeadingText(heading);
      if (!text) return;
      const filePath = extractPathFromHeading(text);
      const reqRef = extractReqRefFromHeading(text);
      const controls = createInlineAnnControls({
        kind: "heading",
        sourceID: heading.id,
        filePath: filePath,
        reqRef: reqRef,
        ariaLabel: "Добавить замечание к разделу " + text
      });
      heading.appendChild(controls);
    });

    // 3. Code blocks (.tg-codeblock)
    const codeBlocks = Array.from(annotatable.querySelectorAll(".tg-codeblock"));
    codeBlocks.forEach((block, idx) => {
      if (block.closest("#decision-section, #sign-section, #sources-section")) return;
      if (!block.id) {
        block.id = "ann-code-" + idx;
      }
      const actions = block.querySelector(".tg-codehead-actions") || block.querySelector(".tg-codehead");
      if (!actions || actions.querySelector("[data-ann-trigger]")) return;

      const rawPath = (block.getAttribute("data-file-path") || "").trim();
      const filePath = isSafeAnnotationFilePath(rawPath) ? rawPath : "";
      let reqRef = "";
      if (!filePath && eligibleHeadings.length > 0) {
        let prevHeading = null;
        for (const h of eligibleHeadings) {
          if ((h.compareDocumentPosition(block) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0) {
            prevHeading = h;
          } else {
            break;
          }
        }
        if (prevHeading) {
          reqRef = truncateRunes(extractHeadingText(prevHeading), ANN_REQ_MAX_RUNES);
        }
      }

      const controls = createInlineAnnControls({
        kind: "code",
        sourceID: block.id,
        filePath: filePath,
        reqRef: reqRef,
        extraClass: "tg-copy-btn",
        ariaLabel: filePath ? "Добавить замечание к файлу " + filePath : "Добавить замечание к блоку кода"
      });
      const copyBtn = actions.querySelector("[data-copy-code]");
      if (copyBtn) {
        actions.insertBefore(controls, copyBtn);
      } else {
        actions.appendChild(controls);
      }
    });

    syncAnnBox(box);
  }

  document.addEventListener("input", (ev) => {
    if (!ev.target || !ev.target.closest) return;
    if (ev.target.closest("[data-ann-rows]")) {
      const box = ev.target.closest(".tg-ann-box");
      if (box) syncAnnBox(box);
    }
  });

  document.addEventListener("click", (ev) => {
    const triggerBtn = ev.target.closest("[data-ann-trigger]");
    if (triggerBtn) {
      ev.preventDefault();
      openAnnotationForTarget({
        filePath: triggerBtn.getAttribute("data-ann-file") || "",
        reqRef: triggerBtn.getAttribute("data-ann-req") || "",
        sourceID: triggerBtn.getAttribute("data-ann-source-id") || ""
      });
      return;
    }

    const targetBadge = ev.target.closest("[data-ann-target-count]");
    if (targetBadge) {
      ev.preventDefault();
      const sourceID = (targetBadge.getAttribute("data-ann-source-id") || "").trim();
      const box = document.querySelector(".tg-ann-box");
      const rowsEl = box ? box.querySelector("[data-ann-rows]") : null;
      if (!box || !rowsEl || !sourceID) return;
      box.open = true;
      const rows = Array.from(rowsEl.querySelectorAll(".tg-ann-row"));
      const match = rows.find((r) => (r.getAttribute("data-ann-source-id") || "").trim() === sourceID && !isAnnotationRowEmpty(r))
        || rows.find((r) => (r.getAttribute("data-ann-source-id") || "").trim() === sourceID);
      if (match) {
        match.scrollIntoView({ behavior: "smooth", block: "nearest" });
        const commentInput = match.querySelector('[data-ann-field="comment"]');
        if (commentInput) commentInput.focus();
      }
      return;
    }

    const jumpBtn = ev.target.closest("[data-ann-jump]");
    if (jumpBtn) {
      ev.preventDefault();
      const row = jumpBtn.closest(".tg-ann-row");
      const sourceID = (jumpBtn.getAttribute("data-ann-source-id") || (row ? row.getAttribute("data-ann-source-id") : "") || "").trim();
      if (!sourceID) return;
      const target = document.getElementById(sourceID);
      if (!target) return;
      activateDocTabForElement(target);
      target.scrollIntoView({ behavior: "smooth", block: "center" });
      target.classList.add("is-ann-highlight");
      if (target._annHighlightTimer) {
        window.clearTimeout(target._annHighlightTimer);
      }
      target._annHighlightTimer = window.setTimeout(() => {
        target.classList.remove("is-ann-highlight");
        target._annHighlightTimer = null;
      }, 1600);
      return;
    }

    const addBtn = ev.target.closest("[data-ann-add]");
    if (addBtn) {
      const box = addBtn.closest(".tg-ann-box") || addBtn.parentElement;
      const rowsEl = box ? box.querySelector("[data-ann-rows]") : null;
      if (!rowsEl) return;
      const max = parseInt(rowsEl.getAttribute("data-ann-max") || "50", 10) || 50;
      const rows = rowsEl.querySelectorAll(".tg-ann-row");
      if (!rows.length || rows.length >= max) {
        syncAnnBox(box);
        return;
      }
      const clone = rows[0].cloneNode(true);
      clone.removeAttribute("data-ann-source-id");
      const oldJump = clone.querySelector("[data-ann-jump]");
      if (oldJump) oldJump.remove();
      clone.querySelectorAll("input, textarea").forEach((el) => {
        el.value = "";
        if (el.id) el.removeAttribute("id");
        el.removeAttribute("aria-invalid");
        el.removeAttribute("aria-describedby");
        el.removeAttribute("autofocus");
      });
      rowsEl.appendChild(clone);
      syncAnnBox(box);
      const firstInput = clone.querySelector("input, textarea");
      if (firstInput) firstInput.focus();
      return;
    }

    const removeBtn = ev.target.closest("[data-ann-remove]");
    if (removeBtn) {
      const row = removeBtn.closest(".tg-ann-row");
      const rowsEl = removeBtn.closest("[data-ann-rows]");
      const box = removeBtn.closest(".tg-ann-box");
      if (!row || !rowsEl) return;
      const rows = rowsEl.querySelectorAll(".tg-ann-row");
      if (rows.length > 1) {
        row.remove();
      } else {
        row.removeAttribute("data-ann-source-id");
        const oldJump = row.querySelector("[data-ann-jump]");
        if (oldJump) oldJump.remove();
        row.querySelectorAll("input, textarea").forEach((el) => {
          el.value = "";
        });
      }
      syncAnnBox(box);
    }
  });

  // Decision flow: Sticky Action Dock ([data-action-dock]) & OpenSpec Document Tabs ([data-doc-tabs])
  let dockObserver = null;

  function cleanupActionDock() {
    if (dockObserver) {
      dockObserver.disconnect();
      dockObserver = null;
    }
  }

  function syncActionDockCount() {
    const dock = document.querySelector("[data-action-dock]");
    if (!dock || dock.getAttribute("data-dock-live-ann") !== "true") return;
    const countEl = dock.querySelector("[data-dock-ann-count]");
    if (!countEl) return;
    const rows = Array.from(document.querySelectorAll(".tg-ann-box .tg-ann-row"));
    let nonEmpty = 0;
    for (const row of rows) {
      if (!isAnnotationRowEmpty(row)) {
        nonEmpty += 1;
      }
    }
    countEl.textContent = String(nonEmpty);
  }

  function focusFirstDecisionControl(targetEl) {
    if (!targetEl) return;
    const control = targetEl.querySelector(
      'input[name="option_id"]:not([disabled]), input[name="selected_ids"]:not([disabled]), input[name="confirm_l3"]:not([disabled]), button[type="submit"]:not([disabled]), textarea:not([disabled])'
    );
    if (control && typeof control.focus === "function") {
      try {
        control.focus({ preventScroll: true });
      } catch (_) {
        control.focus();
      }
    }
  }

  function initDecisionReceiptFocus() {
    const receipt = document.querySelector("[data-decision-receipt]");
    if (!receipt) return;
    if (document.querySelector("[autofocus]")) return;
    const hash = (window.location.hash || "").trim();
    if (hash && hash !== "#decision-section" && hash !== "#decision-receipt") return;
    const nextLink = receipt.querySelector("[data-next-queue-link]");
    const focusTarget = nextLink || receipt;
    if (focusTarget && typeof focusTarget.focus === "function") {
      try {
        focusTarget.focus({ preventScroll: false });
      } catch (_) {
        focusTarget.focus();
      }
    }
  }

  function initActionDock() {
    cleanupActionDock();
    const dock = document.querySelector("[data-action-dock]");
    if (!dock) return;
    syncActionDockCount();

    const jumpBtn = dock.querySelector("[data-dock-jump]");
    const targetSel = (dock.getAttribute("data-dock-target") || "").trim();
    if (!jumpBtn || !targetSel) return;
    const targetEl = document.querySelector(targetSel);
    if (!targetEl || typeof IntersectionObserver !== "function") return;

    dockObserver = new IntersectionObserver((entries) => {
      for (const entry of entries) {
        if (entry.target === targetEl) {
          jumpBtn.classList.toggle("is-target-visible", entry.isIntersecting);
        }
      }
    }, { threshold: 0.15 });
    dockObserver.observe(targetEl);
  }

  const DOC_TAB_PREFIX = "sdd_doc_tab_v1:";

  function getDocTabStorageKey(tabsEl) {
    const pageID = tabsEl ? (tabsEl.getAttribute("data-page-id") || "").trim() : "";
    return pageID ? DOC_TAB_PREFIX + pageID : "";
  }

  function applyDocTab(tabsEl, tabID, persist) {
    if (!tabsEl) return;
    const container = tabsEl.closest(".tg-body-tabbed") || document;
    const panels = Array.from(container.querySelectorAll("[data-doc-panel]"));
    const buttons = Array.from(tabsEl.querySelectorAll("[data-doc-tab]"));
    if (!panels.length || !buttons.length) return;

    let resolved = tabID;
    if (resolved !== "all") {
      const hasPanel = panels.some((p) => p.getAttribute("data-doc-panel") === resolved);
      if (!hasPanel) {
        resolved = panels[0].getAttribute("data-doc-panel") || "all";
      }
    }

    for (const panel of panels) {
      panel.hidden = resolved !== "all" && panel.getAttribute("data-doc-panel") !== resolved;
    }
    for (const btn of buttons) {
      const active = btn.getAttribute("data-doc-tab") === resolved;
      btn.setAttribute("aria-selected", active ? "true" : "false");
      btn.setAttribute("tabindex", active ? "0" : "-1");
    }

    if (persist) {
      const key = getDocTabStorageKey(tabsEl);
      if (key) {
        try {
          sessionStorage.setItem(key, resolved);
        } catch (_) {}
      }
    }
    initTocScrollspy();
  }

  function activateDocTabForElement(el) {
    if (!el || !el.closest) return;
    const panel = el.closest("[data-doc-panel]");
    if (!panel || !panel.hidden) return;
    const panelID = (panel.getAttribute("data-doc-panel") || "").trim();
    const container = panel.closest(".tg-body-tabbed") || document;
    const tabsEl = container.querySelector("[data-doc-tabs]");
    if (tabsEl && panelID) {
      applyDocTab(tabsEl, panelID, true);
    }
  }

  function decodeHashTargetID(rawHash) {
    const raw = String(rawHash || "").replace(/^#/, "");
    if (!raw) return "";
    try {
      return decodeURIComponent(raw);
    } catch (_) {
      return raw;
    }
  }

  function initDocTabs() {
    const tabsEl = document.querySelector("[data-doc-tabs]");
    if (!tabsEl) return;
    const container = tabsEl.closest(".tg-body-tabbed") || document;
    const panels = Array.from(container.querySelectorAll("[data-doc-panel]"));
    if (!panels.length) return;

    let chosen = "";
    const hash = decodeHashTargetID(window.location.hash);
    if (hash) {
      const hashTarget = document.getElementById(hash);
      const hashPanel = hashTarget && hashTarget.closest ? hashTarget.closest("[data-doc-panel]") : null;
      if (hashPanel) {
        chosen = (hashPanel.getAttribute("data-doc-panel") || "").trim();
      }
    }
    if (!chosen) {
      const key = getDocTabStorageKey(tabsEl);
      if (key) {
        try {
          const saved = (sessionStorage.getItem(key) || "").trim();
          if (saved === "all" || panels.some((p) => p.getAttribute("data-doc-panel") === saved)) {
            chosen = saved;
          }
        } catch (_) {}
      }
    }
    if (!chosen) {
      chosen = (panels[0].getAttribute("data-doc-panel") || "").trim();
    }
    applyDocTab(tabsEl, chosen, false);
  }

  window.addEventListener("hashchange", () => {
    const targetID = decodeHashTargetID(window.location.hash);
    if (!targetID) return;
    const targetEl = document.getElementById(targetID);
    if (targetEl) {
      activateDocTabForElement(targetEl);
    }
  });

  document.addEventListener("keydown", (ev) => {
    if (ev.isComposing || ev.metaKey || ev.ctrlKey || ev.altKey) return;
    const tabBtn = ev.target && ev.target.closest ? ev.target.closest('[data-doc-tabs] [role="tab"]') : null;
    if (!tabBtn) return;
    const tabsEl = tabBtn.closest("[data-doc-tabs]");
    if (!tabsEl) return;
    const buttons = Array.from(tabsEl.querySelectorAll('[role="tab"][data-doc-tab]'));
    if (!buttons.length) return;
    const idx = buttons.indexOf(tabBtn);
    if (idx < 0) return;
    let nextIdx = -1;
    if (ev.key === "ArrowRight") {
      nextIdx = (idx + 1) % buttons.length;
    } else if (ev.key === "ArrowLeft") {
      nextIdx = (idx - 1 + buttons.length) % buttons.length;
    } else if (ev.key === "Home") {
      nextIdx = 0;
    } else if (ev.key === "End") {
      nextIdx = buttons.length - 1;
    } else {
      return;
    }
    ev.preventDefault();
    const nextBtn = buttons[nextIdx];
    const nextTabID = (nextBtn.getAttribute("data-doc-tab") || "").trim();
    if (nextTabID) {
      applyDocTab(tabsEl, nextTabID, true);
    }
    if (typeof nextBtn.focus === "function") {
      nextBtn.focus();
    }
  });

  document.addEventListener("click", (ev) => {
    const dockJump = ev.target.closest("[data-dock-jump]");
    if (dockJump) {
      const dock = dockJump.closest("[data-action-dock]");
      const targetSel = (dock && dock.getAttribute("data-dock-target")) || dockJump.getAttribute("href") || "#decision-section";
      const targetEl = targetSel && targetSel.startsWith("#") ? document.querySelector(targetSel) : document.getElementById("decision-section");
      if (targetEl) {
        ev.preventDefault();
        if (typeof targetEl.scrollIntoView === "function") {
          targetEl.scrollIntoView({ behavior: "smooth", block: "start" });
        }
        focusFirstDecisionControl(targetEl);
      }
      return;
    }
    const tabBtn = ev.target.closest("[data-doc-tab]");
    if (tabBtn) {
      const tabsEl = tabBtn.closest("[data-doc-tabs]");
      const tabID = (tabBtn.getAttribute("data-doc-tab") || "").trim();
      if (tabsEl && tabID) {
        applyDocTab(tabsEl, tabID, true);
      }
      return;
    }
    const tocLink = ev.target.closest('.tg-toc a[href^="#"], .tg-toc-mobile a[href^="#"], .tg-cmdk-item[href^="#"]');
    if (tocLink) {
      const targetID = decodeHashTargetID(tocLink.getAttribute("href"));
      if (targetID) {
        const targetEl = document.getElementById(targetID);
        if (targetEl) {
          activateDocTabForElement(targetEl);
        }
      }
    }
  });

  function initArchPanZoom() {
    if (typeof window.svgPanZoom !== "function") return;
    document.querySelectorAll("svg.tg-arch-svg").forEach((svg) => {
      if (svg.dataset.panZoomInit === "1") return;
      svg.dataset.panZoomInit = "1";
      try {
        svg.__sddPanZoom = window.svgPanZoom(svg, {
          zoomEnabled: true,
          controlIconsEnabled: false,
          fit: true,
          center: true,
          minZoom: 0.4,
          maxZoom: 4,
          mouseWheelZoomEnabled: true,
        });
      } catch (_) {}
    });
  }

  document.addEventListener("click", (ev) => {
    const zoomBtn = ev.target.closest("[data-arch-zoom]");
    if (!zoomBtn) return;
    const container = zoomBtn.closest("section") || zoomBtn.parentElement && zoomBtn.parentElement.parentElement;
    const svg = container ? container.querySelector("svg.tg-arch-svg") : document.querySelector("svg.tg-arch-svg");
    const panZoomInstance = svg && svg.__sddPanZoom;
    if (!panZoomInstance) return;
    const action = zoomBtn.getAttribute("data-arch-zoom");
    if (action === "in") {
      panZoomInstance.zoomIn();
    } else if (action === "out") {
      panZoomInstance.zoomOut();
    } else if (action === "reset") {
      panZoomInstance.resetZoom();
      panZoomInstance.fit();
      panZoomInstance.center();
    }
  });

  function initTooltips() {
    const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent || "");
    let activeTarget = null;
    let showTimer = null;
    let lastVisibleAt = 0;

    function ensureTip() {
      let tip = document.getElementById("tg-tooltip");
      if (!tip) {
        tip = document.createElement("div");
        tip.id = "tg-tooltip";
        tip.setAttribute("role", "tooltip");
        const body = document.createElement("span");
        body.id = "tg-tooltip-body";
        const arrow = document.createElement("span");
        arrow.id = "tg-tooltip-arrow";
        arrow.setAttribute("aria-hidden", "true");
        tip.appendChild(body);
        tip.appendChild(arrow);
        document.body.appendChild(tip);
      }
      return {
        tip: tip,
        body: tip.querySelector("#tg-tooltip-body"),
        arrow: tip.querySelector("#tg-tooltip-arrow")
      };
    }

    function cancelTimer() {
      if (showTimer) {
        window.clearTimeout(showTimer);
        showTimer = null;
      }
    }

    function findTarget(node) {
      if (!node || !node.closest) return null;
      const el = node.closest("[data-tooltip], [title]");
      if (!el) return null;
      if (el.hasAttribute("title")) {
        const raw = (el.getAttribute("title") || "").trim();
        if (!el.hasAttribute("data-tooltip") && raw) {
          el.setAttribute("data-tooltip", raw);
        }
        el.removeAttribute("title");
      }
      return el.getAttribute("data-tooltip") ? el : null;
    }

    function show(el) {
      cancelTimer();
      const text = (el.getAttribute("data-tooltip") || "").trim();
      if (!text) return;
      const { tip, body, arrow } = ensureTip();
      activeTarget = el;
      body.textContent = "";

      const textSpan = document.createElement("span");
      textSpan.textContent = text;
      body.appendChild(textSpan);

      const kbdRaw = (el.getAttribute("data-tooltip-kbd") || "").trim();
      if (kbdRaw) {
        const kbds = document.createElement("span");
        kbds.className = "tg-tooltip-kbds";
        kbdRaw.split(/\s+/).forEach((part) => {
          if (!part) return;
          const kbd = document.createElement("kbd");
          kbd.textContent = (isMac && part === "Ctrl+K") ? "\u2318K" : part;
          kbds.appendChild(kbd);
        });
        if (kbds.childNodes.length > 0) {
          body.appendChild(kbds);
        }
      }

      const pos = el.getAttribute("data-tooltip-pos");
      const r = el.getBoundingClientRect();
      tip.style.top = "-9999px";
      tip.style.left = "-9999px";
      tip.classList.add("is-visible");

      const tipW = tip.offsetWidth;
      const tipH = tip.offsetHeight;
      const preferBottom = pos === "bottom" || (pos !== "top" && r.top < tipH + 14);
      const placement = preferBottom ? "bottom" : "top";
      tip.setAttribute("data-placement", placement);

      const top = preferBottom ? r.bottom + 8 : r.top - tipH - 8;
      const triggerCenterX = r.left + r.width / 2;
      const clampedLeft = Math.max(12 + tipW / 2, Math.min(window.innerWidth - 12 - tipW / 2, triggerCenterX));
      tip.style.top = Math.round(top) + "px";
      tip.style.left = Math.round(clampedLeft) + "px";

      if (arrow) {
        const arrowOffset = Math.max(10, Math.min(tipW - 10, triggerCenterX - (clampedLeft - tipW / 2)));
        arrow.style.left = Math.round(arrowOffset) + "px";
      }
      lastVisibleAt = Date.now();
    }

    function hide() {
      cancelTimer();
      if (activeTarget) {
        lastVisibleAt = Date.now();
      }
      activeTarget = null;
      const tip = document.getElementById("tg-tooltip");
      if (tip) {
        tip.classList.remove("is-visible");
      }
    }

    document.addEventListener("mouseover", (ev) => {
      const el = findTarget(ev.target);
      if (!el) return;
      if (el === activeTarget) return;
      cancelTimer();
      const instant = (Date.now() - lastVisibleAt) <= 250;
      if (instant) {
        show(el);
      } else {
        showTimer = window.setTimeout(() => {
          showTimer = null;
          show(el);
        }, 120);
      }
    });
    document.addEventListener("mouseout", (ev) => {
      const rel = ev.relatedTarget;
      if (activeTarget) {
        if (!rel || !activeTarget.contains(rel)) hide();
      } else if (showTimer) {
        const el = findTarget(ev.target);
        if (!el || !rel || !el.contains(rel)) cancelTimer();
      }
    });
    document.addEventListener("focusin", (ev) => {
      const el = findTarget(ev.target);
      if (el) show(el);
    });
    document.addEventListener("focusout", hide);
    document.addEventListener("pointerdown", hide);
    document.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape") hide();
    });
    window.addEventListener("scroll", hide, true);
  }

  function initCodeCopyButtons() {
    document.querySelectorAll(".tg-body pre").forEach((pre) => {
      if (pre.dataset.copyBound === "1") return;
      pre.dataset.copyBound = "1";
      pre.style.position = "relative";
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "absolute top-2 right-2 px-2 py-1 rounded-md border border-border bg-card/90 hover:bg-surface text-muted hover:text-text-strong text-[11px] font-medium cursor-pointer transition-colors";
      btn.textContent = "Копировать";
      btn.setAttribute("data-tooltip", "Скопировать блок кода");
      btn.addEventListener("click", () => {
        const code = pre.querySelector("code");
        const text = (code ? code.innerText : pre.innerText || "").trim();
        if (!text) return;
        const done = () => {
          btn.textContent = "Скопировано";
          if (typeof window.ctxToast === "function") {
            window.ctxToast("Код скопирован", "success");
          }
          window.setTimeout(() => { btn.textContent = "Копировать"; }, 1600);
        };
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(text).then(done).catch(() => {});
        }
      });
      pre.appendChild(btn);
    });
  }

  // Header Notification Center + Opt-in Desktop Push (Notification API)
  const PUSH_STORAGE_KEY = "ctx_desktop_push_enabled";

  function isDesktopPushSupported() {
    return typeof window !== "undefined" && typeof window.Notification === "function";
  }

  function isDesktopPushEnabledPref() {
    try {
      return localStorage.getItem(PUSH_STORAGE_KEY) === "true";
    } catch (_) {
      return false;
    }
  }

  function isDesktopPushActive() {
    return isDesktopPushSupported() && isDesktopPushEnabledPref() && window.Notification.permission === "granted";
  }
  window.__sddDesktopPushActive = isDesktopPushActive;

  function initNotificationCenter() {
    const rootEl = document.getElementById("tg-notif-center");
    if (!rootEl || rootEl.dataset.notifBound === "1") return;
    rootEl.dataset.notifBound = "1";

    const btn = document.getElementById("tg-notif-btn");
    const panel = document.getElementById("tg-notif-panel");
    const badge = document.getElementById("tg-notif-badge");
    const panelCount = document.getElementById("tg-notif-panel-count");
    const listEl = document.getElementById("tg-notif-list");
    const pushBtn = document.getElementById("tg-notif-push-toggle");
    const readAllBtn = document.getElementById("tg-notif-read-all");
    if (!btn || !panel || !listEl) return;

    let isOpen = false;
    let loading = false;
    let unreadCount = parseInt(rootEl.getAttribute("data-initial-unread") || "0", 10);
    if (Number.isNaN(unreadCount) || unreadCount < 0) unreadCount = 0;

    function getCSRFToken() {
      return (rootEl.getAttribute("data-csrf-token") || "").trim();
    }

    function updateBadge(count) {
      unreadCount = Math.max(0, Number(count) || 0);
      const text = unreadCount > 99 ? "99+" : String(unreadCount);
      if (badge) {
        badge.textContent = text;
        badge.classList.toggle("hidden", unreadCount === 0);
        badge.classList.toggle("inline-flex", unreadCount > 0);
      }
      if (panelCount) {
        panelCount.textContent = text;
      }
    }

    function syncPushToggleUI() {
      if (!pushBtn) return;
      const track = pushBtn.querySelector("[data-notif-push-track]");
      const thumb = pushBtn.querySelector("[data-notif-push-thumb]");
      const label = pushBtn.querySelector("[data-notif-push-label]");
      if (!isDesktopPushSupported()) {
        pushBtn.setAttribute("aria-checked", "false");
        pushBtn.disabled = true;
        if (track) {
          track.classList.remove("bg-accent");
          track.classList.add("bg-border");
        }
        if (thumb) {
          thumb.classList.remove("translate-x-3.5");
          thumb.classList.add("translate-x-0.5");
        }
        if (label) label.textContent = "Push: н/д";
        return;
      }
      const active = isDesktopPushActive();
      const denied = window.Notification.permission === "denied";
      pushBtn.setAttribute("aria-checked", active ? "true" : "false");
      if (track) {
        track.classList.toggle("bg-accent", active);
        track.classList.toggle("bg-border", !active);
      }
      if (thumb) {
        thumb.classList.toggle("translate-x-3.5", active);
        thumb.classList.toggle("translate-x-0.5", !active);
      }
      if (label) {
        if (denied) {
          label.textContent = "Push: заблок.";
        } else {
          label.textContent = "Push";
        }
      }
    }

    function tierBadgeClasses(tier) {
      const t = String(tier || "").toUpperCase();
      if (t === "L3") return "bg-danger-bg text-danger border-danger-border";
      if (t === "L2") return "bg-warn-bg text-warn-text border-warn-border";
      return "bg-accent-soft text-accent border-accent-border/60";
    }

    function renderItems(items) {
      while (listEl.firstChild) listEl.removeChild(listEl.firstChild);
      if (!Array.isArray(items) || items.length === 0) {
        const empty = document.createElement("div");
        empty.className = "px-3.5 py-6 text-center text-[12px] text-muted";
        empty.textContent = "Нет непрочитанных уведомлений";
        listEl.appendChild(empty);
        return;
      }
      items.forEach((it) => {
        const row = document.createElement("div");
        row.className = "flex items-start justify-between gap-2 px-3.5 py-2.5 hover:bg-surface/60 transition-colors";
        row.dataset.notifItemId = it.id || "";

        const link = document.createElement("a");
        link.href = it.href || "/inbox";
        link.className = "min-w-0 flex-1 no-underline group";

        const metaRow = document.createElement("div");
        metaRow.className = "flex items-center gap-1.5 mb-0.5";

        const tierEl = document.createElement("span");
        tierEl.className = "inline-flex items-center px-1.5 py-0.5 rounded text-[10px] font-semibold border leading-none " + tierBadgeClasses(it.tier);
        tierEl.textContent = it.tier || "L1";
        metaRow.appendChild(tierEl);

        if (it.task_label) {
          const taskEl = document.createElement("span");
          taskEl.className = "text-[10.5px] font-mono text-muted truncate";
          taskEl.textContent = it.task_label;
          metaRow.appendChild(taskEl);
        }

        const titleEl = document.createElement("div");
        titleEl.className = "text-[12.5px] font-medium text-text-strong group-hover:text-accent truncate";
        titleEl.textContent = it.title || it.id || "Уведомление";

        link.appendChild(metaRow);
        link.appendChild(titleEl);

        if (it.subtitle) {
          const subEl = document.createElement("div");
          subEl.className = "text-[11px] text-muted truncate mt-0.5";
          subEl.textContent = it.subtitle;
          link.appendChild(subEl);
        }

        const markBtn = document.createElement("button");
        markBtn.type = "button";
        markBtn.className = "shrink-0 px-1.5 py-1 rounded text-[10.5px] font-medium text-muted hover:text-text-strong hover:bg-surface cursor-pointer transition-colors";
        markBtn.textContent = "Прочитано";
        markBtn.setAttribute("aria-label", "Отметить как прочитанное");
        markBtn.addEventListener("click", (ev) => {
          ev.preventDefault();
          ev.stopPropagation();
          markOneRead(it.id, row);
        });

        row.appendChild(link);
        row.appendChild(markBtn);
        listEl.appendChild(row);
      });
    }

    async function fetchNotifications() {
      if (loading) return;
      loading = true;
      try {
        const res = await fetch("/api/v1/ui/notifications?unread=true&limit=20", {
          method: "GET",
          credentials: "same-origin",
          headers: { "Accept": "application/json" }
        });
        if (!res.ok) return;
        const data = await res.json();
        updateBadge(data.unread_count);
        renderItems(data.items || []);
      } catch (_) {
        // Ignore transient network errors
      } finally {
        loading = false;
      }
    }

    async function markOneRead(id, rowEl) {
      if (!id) return;
      try {
        const headers = { "Accept": "application/json" };
        const csrf = getCSRFToken();
        if (csrf) headers["X-CSRF-Token"] = csrf;
        const res = await fetch("/api/v1/ui/notifications/" + encodeURIComponent(id) + "/read", {
          method: "POST",
          credentials: "same-origin",
          headers: headers
        });
        if (!res.ok) return;
        const data = await res.json();
        if (rowEl && rowEl.parentNode) rowEl.parentNode.removeChild(rowEl);
        updateBadge(data.unread_count);
        if (!listEl.querySelector("[data-notif-item-id]")) {
          renderItems([]);
        }
      } catch (_) {}
    }

    async function markAllRead() {
      try {
        const headers = { "Accept": "application/json" };
        const csrf = getCSRFToken();
        if (csrf) headers["X-CSRF-Token"] = csrf;
        const res = await fetch("/api/v1/ui/notifications/read-all", {
          method: "POST",
          credentials: "same-origin",
          headers: headers
        });
        if (!res.ok) return;
        const data = await res.json();
        updateBadge(data.unread_count);
        renderItems([]);
      } catch (_) {}
    }

    function setOpen(next) {
      isOpen = Boolean(next);
      panel.classList.toggle("hidden", !isOpen);
      btn.setAttribute("aria-expanded", isOpen ? "true" : "false");
      if (isOpen) {
        syncPushToggleUI();
        fetchNotifications();
      }
    }

    btn.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      setOpen(!isOpen);
    });

    if (readAllBtn) {
      readAllBtn.addEventListener("click", (ev) => {
        ev.preventDefault();
        markAllRead();
      });
    }

    if (pushBtn) {
      pushBtn.addEventListener("click", async (ev) => {
        ev.preventDefault();
        if (!isDesktopPushSupported()) return;
        if (isDesktopPushActive()) {
          try { localStorage.setItem(PUSH_STORAGE_KEY, "false"); } catch (_) {}
          syncPushToggleUI();
          return;
        }
        try {
          let perm = window.Notification.permission;
          if (perm === "default") {
            perm = await window.Notification.requestPermission();
          }
          if (perm === "granted") {
            try { localStorage.setItem(PUSH_STORAGE_KEY, "true"); } catch (_) {}
          }
        } catch (_) {}
        syncPushToggleUI();
      });
    }

    document.addEventListener("click", (ev) => {
      if (isOpen && !rootEl.contains(ev.target)) {
        setOpen(false);
      }
    });

    document.addEventListener("keydown", (ev) => {
      if (isOpen && ev.key === "Escape") {
        setOpen(false);
      }
    });

    syncPushToggleUI();

    window.__sddOnSSENotification = function(info) {
      if (!info || info.silent) return;
      fetchNotifications();
      if (document.hidden === true && isDesktopPushActive()) {
        const title = (info.label && String(info.label).trim()) || "Новое уведомление CTX";
        const targetHref = (info.href && String(info.href).trim()) || "/inbox";
        try {
          const n = new window.Notification(title, {
            body: "Нажмите, чтобы открыть в CTX Hub",
            tag: "ctx-notif-" + (info.taskID || info.kind || "event")
          });
          n.onclick = function() {
            try { window.focus(); } catch (_) {}
            if (targetHref && targetHref !== window.location.pathname) {
              window.location.assign(targetHref);
            }
            try { n.close(); } catch (_) {}
          };
        } catch (_) {}
      }
    };
  }

  document.body.addEventListener("htmx:afterSwap", initArchPanZoom);
  document.body.addEventListener("htmx:afterSwap", initCodeCopyButtons);
  document.body.addEventListener("htmx:afterSwap", initNotificationCenter);
  initTooltips();
  initCodeCopyButtons();
  initArchPanZoom();
  initDocTabs();
  initTocScrollspy();
  initThreadComposer();
  initInlineAnnotations();
  initActionDock();
  initDecisionReceiptFocus();
  initNotificationCenter();
})();
