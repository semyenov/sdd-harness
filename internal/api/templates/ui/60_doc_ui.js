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
    const rows = Array.from(document.querySelectorAll(".ctx-ann-box .ctx-ann-row"));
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
    const controls = targetEl.querySelectorAll(
      'input[name="option_id"]:not([disabled]), input[name="selected_ids"]:not([disabled]), input[name="confirm_l3"]:not([disabled]), button[type="submit"]:not([disabled]), textarea:not([disabled]), #confirm-btn:not([disabled])'
    );
    const focusTarget = Array.from(controls).find((control) => control.getClientRects().length > 0) || targetEl;
    if (typeof focusTarget.focus === "function") {
      try {
        focusTarget.focus({ preventScroll: true });
      } catch (_) {
        focusTarget.focus();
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
    const container = tabsEl.closest(".ctx-body-tabbed") || document;
    const panels = Array.from(container.querySelectorAll("[data-doc-panel]"));
    const buttons = Array.from(container.querySelectorAll("[data-doc-tabs] [data-doc-tab]"));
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
    const container = panel.closest(".ctx-body-tabbed") || document;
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
    const container = tabsEl.closest(".ctx-body-tabbed") || document;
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
    const tocLink = ev.target.closest('.ctx-toc a[href^="#"], .ctx-toc-mobile a[href^="#"], .ctx-cmdk-item[href^="#"]');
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
    document.querySelectorAll("svg.ctx-arch-svg").forEach((svg) => {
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
    const svg = container ? container.querySelector("svg.ctx-arch-svg") : document.querySelector("svg.ctx-arch-svg");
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
      let tip = document.getElementById("ctx-tooltip");
      if (!tip) {
        tip = document.createElement("div");
        tip.id = "ctx-tooltip";
        tip.setAttribute("role", "tooltip");
        const body = document.createElement("span");
        body.id = "ctx-tooltip-body";
        const arrow = document.createElement("span");
        arrow.id = "ctx-tooltip-arrow";
        arrow.setAttribute("aria-hidden", "true");
        tip.appendChild(body);
        tip.appendChild(arrow);
        document.body.appendChild(tip);
      }
      return {
        tip: tip,
        body: tip.querySelector("#ctx-tooltip-body"),
        arrow: tip.querySelector("#ctx-tooltip-arrow")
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
        kbds.className = "ctx-tooltip-kbds";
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
      const tip = document.getElementById("ctx-tooltip");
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

  const INLINE_CMD_RE = /^(?:ctx|make|git|sh|bash|go|rsync|docker)\s+\S/;

  function initCodeCopyButtons() {
    document.querySelectorAll(".ctx-body pre, main pre").forEach((pre) => {
      if (pre.dataset.copyBound === "1") return;
      pre.dataset.copyBound = "1";
      const codeblock = pre.closest(".ctx-codeblock");
      if (codeblock && codeblock.querySelector("[data-copy-code]")) {
        return;
      }
      pre.style.position = "relative";
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "absolute top-2 right-2 px-2 py-1 rounded-md border border-border bg-card/90 hover:bg-surface text-muted hover:text-text-strong text-[11px] font-medium cursor-pointer transition-colors";
      btn.textContent = "Копировать";
      btn.setAttribute("data-tooltip", "Скопировать блок кода");
      btn.addEventListener("click", () => {
        const code = pre.querySelector("code");
        const text = (code ? code.textContent : pre.textContent || "").replace(/\r?\n$/, "");
        if (!text.trim()) return;
        copyText(text, btn);
      });
      pre.appendChild(btn);
    });

    document.querySelectorAll("main code").forEach((code) => {
      if (code.dataset.inlineCopyBound === "1") return;
      if (code.closest("pre, button, a, h1, h2, h3, h4, summary, .ctx-codehead, .ctx-codeblock")) return;
      const text = (code.textContent || "").trim();
      if (!text || text.length > 240 || text.includes("\n") || !INLINE_CMD_RE.test(text)) {
        return;
      }
      code.dataset.inlineCopyBound = "1";
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "ctx-inline-copy-btn ml-1 inline-flex items-center px-1.5 py-0.5 rounded border border-border bg-card/90 hover:bg-surface text-muted hover:text-text-strong text-[10px] font-sans font-medium align-middle cursor-pointer transition-colors";
      btn.setAttribute("data-copy-text", text);
      btn.setAttribute("data-tooltip", "Скопировать команду");
      btn.setAttribute("aria-label", "Скопировать команду");
      btn.textContent = "Копировать";
      code.insertAdjacentElement("afterend", btn);
    });
  }

