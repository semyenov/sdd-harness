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
    clone.querySelectorAll(".ctx-inline-ann-controls, [data-ann-trigger], [data-ann-target-count]").forEach((el) => {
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
    const actions = row.querySelector(".ctx-ann-row-actions");
    if (!actions) return;
    let jumpBtn = actions.querySelector("[data-ann-jump]");
    if (!sourceID) {
      if (jumpBtn) jumpBtn.remove();
      return;
    }
    if (!jumpBtn) {
      jumpBtn = document.createElement("button");
      jumpBtn.type = "button";
      jumpBtn.className = "ctx-btn secondary ctx-ann-jump";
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
    wrap.className = "ctx-inline-ann-controls";

    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = opts.extraClass ? opts.extraClass + " ctx-inline-ann-btn" : "ctx-inline-ann-btn";
    btn.setAttribute("data-ann-trigger", opts.kind || "item");
    if (opts.sourceID) btn.setAttribute("data-ann-source-id", opts.sourceID);
    if (opts.reqRef) btn.setAttribute("data-ann-req", opts.reqRef);
    if (opts.filePath) btn.setAttribute("data-ann-file", opts.filePath);
    if (opts.ariaLabel) btn.setAttribute("aria-label", opts.ariaLabel);
    btn.textContent = "+ Замечание";

    const badge = document.createElement("button");
    badge.type = "button";
    badge.className = "ctx-pill ctx-ann-target-badge";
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
    const rows = Array.from(rowsEl.querySelectorAll(".ctx-ann-row"));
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
    const box = (annotatable && annotatable.querySelector(".ctx-ann-box")) || document.querySelector(".ctx-ann-box");
    const rowsEl = box ? box.querySelector("[data-ann-rows]") : null;
    if (!box || !rowsEl) return;

    box.open = true;
    const max = parseInt(rowsEl.getAttribute("data-ann-max") || "50", 10) || 50;
    const rows = Array.from(rowsEl.querySelectorAll(".ctx-ann-row"));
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
    const box = annotatable.querySelector(".ctx-ann-box");
    const rowsEl = box ? box.querySelector("[data-ann-rows]") : null;
    if (!box || !rowsEl) return;

    // 1. Requirements (.ctx-req-item[data-ann-req])
    const reqItems = Array.from(annotatable.querySelectorAll(".ctx-req-item[data-ann-req]"));
    reqItems.forEach((item, idx) => {
      const reqKey = (item.getAttribute("data-ann-req") || "").trim();
      if (!reqKey) return;
      if (!item.id) {
        item.id = "ann-req-" + idx;
      }
      const header = item.querySelector(".ctx-req-key");
      if (!header || header.querySelector("[data-ann-trigger]")) return;
      const controls = createInlineAnnControls({
        kind: "req",
        sourceID: item.id,
        reqRef: truncateRunes(reqKey, ANN_REQ_MAX_RUNES),
        ariaLabel: "Добавить замечание к требованию " + reqKey
      });
      header.appendChild(controls);
    });

    // 2. Section headings (h2[id], h3[id] inside .ctx-body and .ctx-section, excluding decision/sign/sources)
    const eligibleHeadings = [];
    const headingNodes = Array.from(annotatable.querySelectorAll(".ctx-body h2[id], .ctx-body h3[id], .ctx-section h2[id], .ctx-section h3[id]"));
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

    // 3. Code blocks (.ctx-codeblock)
    const codeBlocks = Array.from(annotatable.querySelectorAll(".ctx-codeblock"));
    codeBlocks.forEach((block, idx) => {
      if (block.closest("#decision-section, #sign-section, #sources-section")) return;
      if (!block.id) {
        block.id = "ann-code-" + idx;
      }
      const actions = block.querySelector(".ctx-codehead-actions") || block.querySelector(".ctx-codehead");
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
        extraClass: "ctx-copy-btn",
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
      const box = ev.target.closest(".ctx-ann-box");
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
      const box = document.querySelector(".ctx-ann-box");
      const rowsEl = box ? box.querySelector("[data-ann-rows]") : null;
      if (!box || !rowsEl || !sourceID) return;
      box.open = true;
      const rows = Array.from(rowsEl.querySelectorAll(".ctx-ann-row"));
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
      const row = jumpBtn.closest(".ctx-ann-row");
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
      const box = addBtn.closest(".ctx-ann-box") || addBtn.parentElement;
      const rowsEl = box ? box.querySelector("[data-ann-rows]") : null;
      if (!rowsEl) return;
      const max = parseInt(rowsEl.getAttribute("data-ann-max") || "50", 10) || 50;
      const rows = rowsEl.querySelectorAll(".ctx-ann-row");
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
      const row = removeBtn.closest(".ctx-ann-row");
      const rowsEl = removeBtn.closest("[data-ann-rows]");
      const box = removeBtn.closest(".ctx-ann-box");
      if (!row || !rowsEl) return;
      const rows = rowsEl.querySelectorAll(".ctx-ann-row");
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

