  // Live SSE Update Stream & Soft HTMX List Refresh:
  // - Single leader per browser via Web Locks API + BroadcastChannel (avoids HTTP/1.1 & pgxpool starvation)
  // - Continuous stream (does not abort after the first event); pauses on hidden/pagehide and stops on 401/403/409
  function getStreamMainEl() {
    return document.querySelector("main[data-stream-epoch]");
  }

  function getSSEToastEl() {
    return document.getElementById("ctx-sse-toast");
  }

  const SOFT_REFRESH_BY_KIND = {
    "inbox": "#inbox-list-wrap",
    "timeline": "#timeline-list-wrap",
    "events": "#events-list-wrap",
    "tasks": "#tasks-list-wrap",
    "agents": "#agents-list-wrap",
    "proposals": "#proposals-list-wrap",
    "task_detail": "#task-live-region"
  };

  function getSoftRefreshTarget() {
    const mainEl = getStreamMainEl();
    const kind = mainEl ? (mainEl.getAttribute("data-page-kind") || "").trim().toLowerCase() : "";
    const sel = SOFT_REFRESH_BY_KIND[kind];
    if (sel) {
      return document.querySelector(sel) ? sel : null;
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
      if (document.querySelector("#ctx-prefs-popover:popover-open")) return false;
    } catch (_) {}
    return true;
  }

  function syncNavCountersFromHTML(htmlText) {
    if (!htmlText || typeof DOMParser === "undefined") return;
    try {
      const doc = new DOMParser().parseFromString(htmlText, "text/html");
      ["ctx-nav-inbox", "ctx-nav-proposals", "ctx-nav-agents", "ctx-nav-more-btn"].forEach((id) => {
        const nextEl = doc.getElementById(id);
        const curEl = document.getElementById(id);
        if (!nextEl || !curEl) return;
        const nextCount = nextEl.getAttribute("data-count");
        if (nextCount) {
          curEl.setAttribute("data-count", nextCount);
        } else {
          curEl.removeAttribute("data-count");
        }
        if (id === "ctx-nav-agents") {
          const nextState = nextEl.getAttribute("data-agents-state");
          if (nextState) {
            curEl.setAttribute("data-agents-state", nextState);
          } else {
            curEl.removeAttribute("data-agents-state");
          }
        }
        const importedNavChildren = Array.from(nextEl.childNodes).map((node) => document.importNode(node, true));
        curEl.replaceChildren(...importedNavChildren);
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
      isTitle: Boolean(active.classList && active.classList.contains("ctx-mail-title"))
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
            match = (key.isTitle ? links.find((a) => a.classList.contains("ctx-mail-title")) : null) || links[0];
          }
        }
        if (!match) {
          match = item.querySelector("a.ctx-mail-title, a[href], button, input, summary");
        }
      }
    }
    if (!match && key.href) {
      const links = Array.from(container.querySelectorAll("a[href]")).filter((a) => a.getAttribute("href") === key.href);
      if (links.length > 0) {
        match = (key.isTitle ? links.find((a) => a.classList.contains("ctx-mail-title")) : null) || links[0];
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
      swap: "morph:outerHTML"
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

  function extractSafeEventHref(payload, fallbackHref) {
    if (payload && typeof payload === "object") {
      const candidates = [payload.web_url, payload.url_path, payload.page_path, payload.thread_path];
      for (const raw of candidates) {
        if (typeof raw === "string") {
          const trimmed = raw.trim();
          if (trimmed && isSafeCmdkHref(trimmed)) {
            return trimmed;
          }
        }
      }
    }
    return isSafeCmdkHref(fallbackHref) ? fallbackHref : "/inbox";
  }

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
        return { label: "Новый запрос агента", href: extractSafeEventHref(payload, entityID ? "/pages/" + encodeURIComponent(entityID) : "/inbox"), taskID: payloadTaskID, kind: "action_page.created" };
      case "action_page.responded":
        return { label: "Записан ответ по запросу", href: extractSafeEventHref(payload, entityID ? "/pages/" + encodeURIComponent(entityID) : "/inbox"), taskID: payloadTaskID, kind: "action_page.responded" };
      case "action_page.closed":
        return { label: "", href: "", taskID: payloadTaskID, kind: "action_page.closed", silent: true };
      case "task_message.posted":
        return { label: "Новое сообщение в треде", href: extractSafeEventHref(payload, taskID ? "/tasks/" + encodeURIComponent(taskID) : "/inbox"), taskID: taskID, kind: "task_message.posted" };
      case "workflow.decision_recorded":
        return { label: "Записано решение по задаче", href: extractSafeEventHref(payload, taskID ? "/tasks/" + encodeURIComponent(taskID) : resolveScopedNavHref("tasks")), taskID: taskID, kind: "workflow.decision_recorded" };
      case "task_handoff_updated":
        return { label: "", href: "", taskID: payloadTaskID, kind: "task_handoff_updated", silent: true };
      case "agent_lease.updated":
        return { label: "", href: resolveScopedNavHref("agents"), taskID: payloadTaskID, kind: "agent_lease.updated", silent: true };
      case "proposal.created":
      case "proposal.rejected":
        return { label: "Обновились предложения", href: extractSafeEventHref(payload, resolveScopedNavHref("proposals")) };
      case "spec.updated":
        return { label: "Обновилась спецификация", href: extractSafeEventHref(payload, specID ? "/specs/" + encodeURIComponent(specID) : resolveScopedNavHref("specs")) };
      case "task.created":
      case "task.updated":
        return { label: "Обновилась задача", href: extractSafeEventHref(payload, entityID ? "/tasks/" + encodeURIComponent(entityID) : resolveScopedNavHref("tasks")), taskID: taskID };
      default:
        // Фоновые события (admission.recorded, context.updated и т.п.) не спамят баннером.
        return null;
    }
  }

  if (typeof fetch === "function" && typeof ReadableStream !== "undefined") {
    let epoch = "";
    let cursor = 0;
    let activeScope = "";
    let scopeKey = "all";
    let initialized = false;
    let streamGeneration = 0;

    function resolveActiveScope(liveMain) {
      let raw = "";
      try {
        const params = new URLSearchParams(window.location.search || "");
        if (params.has("repo")) {
          raw = (params.get("repo") || "").trim().toLowerCase();
          return raw === "all" ? "" : raw;
        }
      } catch (_) {}
      const mainNode = liveMain || getStreamMainEl();
      if (!mainNode) return "";
      raw = (mainNode.getAttribute("data-active-scope") || "").trim().toLowerCase();
      return raw === "all" ? "" : raw;
    }

    let backoffMs = 2000;
    let streamHalted = false;
    let epochMismatch = false;
    let paused = document.visibilityState === "hidden";
    let activeCtrl = null;
    let retryTimer = null;
    let streamRunning = false;
    let bc = null;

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

    function closeBroadcastChannel() {
      if (bc) {
        try { bc.close(); } catch (_) {}
        bc = null;
      }
    }

    function showToast(info) {
      const label = (info && info.label) ? info.label : "Появились новые обновления";
      const href = (info && info.href) ? info.href : "";
      const liveToast = getSSEToastEl();
      const liveText = document.getElementById("ctx-sse-text");
      const liveOpen = document.getElementById("ctx-sse-open");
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
        try { bc.postMessage({ type: "update", scope: scopeKey, epoch: epoch, cursor: cursor, label: label, href: href, taskID: eventTaskID, kind: eventKind, silent: isSilent }); } catch (_) {}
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
        const liveToast = getSSEToastEl();
        if (liveToast) liveToast.classList.remove("is-visible");
        scheduleSoftRefresh(target, { label: label, href: href, taskID: eventTaskID, silent: false }, showToast);
        return;
      }
      showToast({ label: label, href: href });
    }

    function openBroadcastChannel() {
      closeBroadcastChannel();
      if (typeof BroadcastChannel !== "function") return;
      const channel = new BroadcastChannel("sdd-sse-v1:" + scopeKey);
      const boundGen = streamGeneration;
      channel.addEventListener("message", (ev) => {
        if (boundGen !== streamGeneration || bc !== channel) return;
        const msg = ev.data;
        if (!msg || msg.type !== "update") return;
        if (msg.scope && msg.scope !== scopeKey) return;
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
      bc = channel;
    }

    document.addEventListener("click", (ev) => {
      if (ev.target && ev.target.id === "ctx-sse-reload") {
        const liveToast = getSSEToastEl();
        const target = getSoftRefreshTarget();
        if (!epochMismatch && target && softRefreshList(target)) {
          if (liveToast) liveToast.classList.remove("is-visible");
          return;
        }
        window.location.reload();
        return;
      }
      if (ev.target && ev.target.id === "ctx-sse-dismiss") {
        const liveToast = getSSEToastEl();
        if (liveToast) liveToast.classList.remove("is-visible");
      }
    });

    async function runStreamOnce(gen) {
      if (gen !== streamGeneration || paused || streamHalted || !epoch || streamRunning) return;
      streamRunning = true;
      const ctrl = new AbortController();
      activeCtrl = ctrl;
      try {
        const eventsURL = activeScope ? ("/api/v1/events?repo=" + encodeURIComponent(activeScope)) : "/api/v1/events";
        const res = await fetch(eventsURL, {
          method: "GET",
          credentials: "same-origin",
          headers: {
            "Accept": "text/event-stream",
            "Recovery-Version": "recovery.v1",
            "Stream-Epoch": epoch,
            "Last-Event-ID": String(cursor)
          },
          signal: ctrl.signal
        });
        if (gen !== streamGeneration) return;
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
          if (gen !== streamGeneration) return;
          for (const line of lines) {
            if (gen !== streamGeneration) return;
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

        while (!paused && !streamHalted && gen === streamGeneration) {
          const { value, done } = await reader.read();
          if (gen !== streamGeneration) break;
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
        if (activeCtrl === ctrl) {
          activeCtrl = null;
        }
        if (gen === streamGeneration) {
          streamRunning = false;
        }
      }
      if (gen === streamGeneration && !paused && !streamHalted) {
        const wait = backoffMs;
        backoffMs = Math.min(backoffMs * 2, 30000);
        scheduleStart(wait, gen);
      }
    }

    function startAsLeader(gen) {
      const targetGen = typeof gen === "number" ? gen : streamGeneration;
      if (targetGen !== streamGeneration || paused || streamHalted || !epoch || streamRunning) return;
      if (navigator.locks && typeof navigator.locks.request === "function") {
        navigator.locks.request("sdd-sse-stream:" + scopeKey, { ifAvailable: true }, async (lock) => {
          if (targetGen !== streamGeneration) return;
          if (!lock) {
            // Another visible tab already holds the single browser SSE stream.
            if (!paused && !streamHalted) scheduleStart(8000, targetGen);
            return;
          }
          await runStreamOnce(targetGen);
        }).catch(() => {});
      } else {
        runStreamOnce(targetGen);
      }
    }

    function scheduleStart(delayMs, gen) {
      const targetGen = typeof gen === "number" ? gen : streamGeneration;
      if (targetGen !== streamGeneration || paused || streamHalted || !epoch) return;
      if (retryTimer) window.clearTimeout(retryTimer);
      retryTimer = window.setTimeout(() => {
        retryTimer = null;
        if (targetGen !== streamGeneration) return;
        startAsLeader(targetGen);
      }, delayMs);
    }

    function syncSSEStreamFromDOM() {
      const liveMain = getStreamMainEl();
      const liveToast = getSSEToastEl();
      if (!liveMain || !liveToast) {
        streamGeneration += 1;
        abortStream();
        closeBroadcastChannel();
        epoch = "";
        cursor = 0;
        activeScope = "";
        scopeKey = "all";
        initialized = false;
        return;
      }

      const nextEpoch = liveMain.getAttribute("data-stream-epoch") || "";
      let nextCursor = parseInt(liveMain.getAttribute("data-stream-cursor") || "0", 10);
      if (Number.isNaN(nextCursor) || nextCursor < 0) nextCursor = 0;
      const nextScope = resolveActiveScope(liveMain);
      const nextScopeKey = nextScope || "all";

      if (initialized && nextScopeKey === scopeKey && nextEpoch === epoch) {
        if (nextCursor > cursor) {
          cursor = nextCursor;
        }
        if (!paused && !streamHalted && epoch && !streamRunning && !retryTimer) {
          scheduleStart(150, streamGeneration);
        }
        return;
      }

      streamGeneration += 1;
      abortStream();
      closeBroadcastChannel();
      activeScope = nextScope;
      scopeKey = nextScopeKey;
      epoch = nextEpoch;
      cursor = nextCursor;
      backoffMs = 2000;
      epochMismatch = false;
      streamHalted = false;
      initialized = true;
      if (epoch) {
        openBroadcastChannel();
        if (!paused) scheduleStart(150, streamGeneration);
      }
    }

    document.addEventListener("htmx:afterSwap", syncSSEStreamFromDOM);
    document.addEventListener("htmx:historyRestore", syncSSEStreamFromDOM);

    document.addEventListener("visibilitychange", () => {
      const keepAlive = typeof window.__sddDesktopPushActive === "function" && window.__sddDesktopPushActive();
      if (document.visibilityState === "hidden" && !keepAlive) {
        paused = true;
        abortStream();
      } else {
        paused = false;
        if (!streamHalted && !streamRunning && epoch) scheduleStart(250, streamGeneration);
      }
    });

    window.addEventListener("pagehide", () => {
      paused = true;
      abortStream();
    });

    window.addEventListener("pageshow", (ev) => {
      if (ev.persisted) {
        paused = document.visibilityState === "hidden";
        if (!paused && !streamHalted && epoch) scheduleStart(300, streamGeneration);
      }
    });

    syncSSEStreamFromDOM();
  }

