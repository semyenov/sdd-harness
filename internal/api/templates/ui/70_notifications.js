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

  let notifDocClickHandler = null;
  let notifDocKeydownHandler = null;

  function cleanupNotificationCenterListeners() {
    if (notifDocClickHandler) {
      document.removeEventListener("click", notifDocClickHandler);
      notifDocClickHandler = null;
    }
    if (notifDocKeydownHandler) {
      document.removeEventListener("keydown", notifDocKeydownHandler);
      notifDocKeydownHandler = null;
    }
  }

  function initNotificationCenter() {
    const rootEl = document.getElementById("ctx-notif-center");
    if (!rootEl) {
      cleanupNotificationCenterListeners();
      window.__sddOnSSENotification = null;
      return;
    }
    if (rootEl.dataset.notifBound === "1") return;
    cleanupNotificationCenterListeners();
    rootEl.dataset.notifBound = "1";

    const btn = document.getElementById("ctx-notif-btn");
    const panel = document.getElementById("ctx-notif-panel");
    const badge = document.getElementById("ctx-notif-badge");
    const panelCount = document.getElementById("ctx-notif-panel-count");
    const listEl = document.getElementById("ctx-notif-list");
    const pushBtn = document.getElementById("ctx-notif-push-toggle");
    const readAllBtn = document.getElementById("ctx-notif-read-all");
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

    notifDocClickHandler = (ev) => {
      if (isOpen && !rootEl.contains(ev.target)) {
        setOpen(false);
      }
    };
    document.addEventListener("click", notifDocClickHandler);

    notifDocKeydownHandler = (ev) => {
      if (isOpen && ev.key === "Escape") {
        setOpen(false);
      }
    };
    document.addEventListener("keydown", notifDocKeydownHandler);

    syncPushToggleUI();

    window.__sddOnSSENotification = function(info) {
      if (!rootEl.isConnected) return;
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

