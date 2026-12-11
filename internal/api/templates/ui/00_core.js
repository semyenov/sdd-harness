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
        const btn = ev && (ev.currentTarget || (ev.target && ev.target.closest("[data-option-value]")));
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
            const form = this.$el.closest('form[data-auto-submit="true"]');
            if (form) {
              form.submit();
            }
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
    const pop = document.getElementById("ctx-more-popover");
    if (pop && typeof pop.hidePopover === "function") {
      try { pop.hidePopover(); } catch (_) {}
    }
  }

  function positionNavMore() {
    const btn = document.getElementById("ctx-nav-more-btn");
    const pop = document.getElementById("ctx-more-popover");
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
    const pop = document.getElementById("ctx-more-popover");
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
    const pop = document.getElementById("ctx-more-popover");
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

  // Global HTMX loading progress bar (#ctx-htmx-bar)
  let htmxInFlight = 0;

  function syncHtmxBar() {
    const bar = document.getElementById("ctx-htmx-bar");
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

  // Sonner-style toast helper (#ctx-toast-stack)
  let lastAutoToastAt = 0;
  window.ctxToast = function(message, tone) {
    if (!message) return;
    let stack = document.getElementById("ctx-toast-stack");
    if (!stack) {
      stack = document.createElement("div");
      stack.id = "ctx-toast-stack";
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
      const block = codeBtn.closest(".ctx-codeblock");
      const code = block ? block.querySelector("pre code") : null;
      if (code) copyText((code.textContent || "").replace(/\r?\n$/, ""), codeBtn);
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

  // Command Palette (<dialog id="ctx-cmdk">) - live lookup so hx-boost body swaps stay wired
  if (typeof navigator !== "undefined" && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent || "")) {
    document.querySelectorAll(".ctx-cmdk-trigger .ctx-kbd").forEach((el) => {
      if (el.textContent && el.textContent.trim() === "Ctrl+K") {
        el.textContent = "\u2318K";
      }
    });
  }
