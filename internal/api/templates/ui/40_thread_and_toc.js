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
    const links = Array.from(document.querySelectorAll('.ctx-toc a[href^="#"], .ctx-toc-mobile-list a[href^="#"]'));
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
    const mobileTocLink = ev.target.closest('.ctx-toc-mobile a[href^="#"]');
    if (mobileTocLink) {
      const details = mobileTocLink.closest("details.ctx-toc-mobile");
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

    const actionBtn = ev.target.closest("[data-reply-action][data-parent], .ctx-quote-btn[data-parent]");
    if (actionBtn) {
      const action = actionBtn.getAttribute("data-reply-action") || (actionBtn.classList.contains("ctx-quote-btn") ? "quote" : "reply");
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

