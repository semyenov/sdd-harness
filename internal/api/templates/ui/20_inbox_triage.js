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
    return Array.from(document.querySelectorAll(".ctx-mail-list > .ctx-mail-item"));
  }

  function clearListFocus() {
    document.querySelectorAll("[data-inbox-item].is-kbd-focus, .ctx-mail-list > .ctx-mail-item.is-kbd-focus").forEach((el) => {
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
      const codeSectionMap = {
        KeyI: "inbox", KeyT: "tasks", KeyA: "agents", KeyL: "timeline", KeyP: "proposals",
        KeyS: "specs", KeyD: "adrs", KeyR: "architecture", KeyE: "events", KeyM: "team", KeyO: "projects"
      };
      const keySectionMap = {
        i: "inbox", t: "tasks", a: "agents", l: "timeline", p: "proposals",
        s: "specs", d: "adrs", r: "architecture", e: "events", m: "team", o: "projects"
      };
      const section = codeSectionMap[code] || keySectionMap[keyLower];
      if (section) {
        const dest = resolveScopedNavHref(section);
        if (isSafeCmdkHref(dest)) {
          ev.preventDefault();
          window.location.href = dest;
          return;
        }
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
      const link = item ? item.querySelector("a.ctx-mail-title, a[href]") : null;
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

