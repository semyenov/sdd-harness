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
      cmdk: document.getElementById("ctx-cmdk"),
      cmdkInput: document.getElementById("ctx-cmdk-input"),
      cmdkList: document.getElementById("ctx-cmdk-list")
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

  function isSafeScopePrefix(prefix) {
    if (typeof prefix !== "string") return false;
    const p = prefix.trim();
    if (!p) return false;
    return /^\/[a-z0-9][a-z0-9._-]{0,63}(\/[a-z0-9][a-z0-9._-]{0,63})?$/.test(p);
  }

  function resolveScopedNavHref(section) {
    const sec = String(section || "").trim().toLowerCase();
    if (sec === "inbox") return "/inbox";
    if (sec === "projects") return "/projects";
    if (sec === "team") return "/team";
    const mainEl = document.querySelector("main");
    const rawScope = mainEl ? (mainEl.getAttribute("data-scope-prefix") || "").trim() : "";
    const rawProj = mainEl ? (mainEl.getAttribute("data-project-prefix") || "").trim() : "";
    const safeScope = isSafeScopePrefix(rawScope) ? rawScope : "";
    const safeProj = isSafeScopePrefix(rawProj) ? rawProj : "";
    if (sec === "timeline") {
      return (safeProj || "") + "/timeline";
    }
    if (sec === "tasks" || sec === "proposals" || sec === "specs" || sec === "adrs" || sec === "agents" || sec === "architecture" || sec === "events") {
      return (safeScope || "") + "/" + sec;
    }
    return "/inbox";
  }

  function collectCmdkItems() {
    const tasksHref = resolveScopedNavHref("tasks");
    const agentsHref = resolveScopedNavHref("agents");
    const timelineHref = resolveScopedNavHref("timeline");
    const proposalsHref = resolveScopedNavHref("proposals");
    const specsHref = resolveScopedNavHref("specs");
    const adrsHref = resolveScopedNavHref("adrs");
    const archHref = resolveScopedNavHref("architecture");
    const eventsHref = resolveScopedNavHref("events");
    const base = [
      { title: "Входящие", meta: "g i · /inbox", href: "/inbox", group: "nav" },
      { title: "Входящие: Вся почта", meta: "/inbox?scope=all", href: "/inbox?scope=all", group: "nav" },
      { title: "Проекты", meta: "g o · /projects", href: "/projects", group: "nav" },
      { title: "Командные задачи", meta: "g t · " + tasksHref, href: tasksHref, group: "nav" },
      { title: "Агенты", meta: "g a · " + agentsHref, href: agentsHref, group: "nav" },
      { title: "Таймлайн", meta: "g l · " + timelineHref, href: timelineHref, group: "nav" },
      { title: "Предложения и решения", meta: "g p · " + proposalsHref, href: proposalsHref, group: "nav" },
      { title: "Спецификации OpenSpec", meta: "g s · " + specsHref, href: specsHref, group: "nav" },
      { title: "Решения (ADR)", meta: "g d · " + adrsHref, href: adrsHref, group: "nav" },
      { title: "Архитектура", meta: "g r · " + archHref, href: archHref, group: "nav" },
      { title: "Лента событий", meta: "g e · " + eventsHref, href: eventsHref, group: "nav" },
      { title: "Команда", meta: "g m · /team", href: "/team", group: "nav" },
      { title: "Сменить тему (светлая / тёмная / система)", meta: "Оформление", action: "theme:cycle", group: "actions", keywords: "theme dark light system cycle тема темная тёмная светлая система оформление" },
      { title: "Открыть Таймлайн", meta: "g l · " + timelineHref, href: timelineHref, group: "actions", keywords: "timeline open таймлайн открыть вехи события" },
      { title: "Открыть Входящие", meta: "g i · /inbox", href: "/inbox", group: "actions", keywords: "inbox open входящие открыть запросы согласования" },
      { title: "Открыть Предложения", meta: "g p · " + proposalsHref, href: proposalsHref, group: "actions", keywords: "proposals open предложения открыть решения" },
      { title: "Следующий открытый запрос во входящих", meta: "/inbox", action: "next-inbox", group: "actions", keywords: "next inbox blocker следующий входящие блокер" }
    ];
    const seen = new Set(base.filter((x) => x.href).map((x) => x.href));
    document.querySelectorAll("a.ctx-mail-title, .ctx-mail-item a[href*='/pages/'], .ctx-toc a").forEach((a) => {
      const href = a.getAttribute("href");
      let title = (a.textContent || "").trim();
      const card = a.closest(".ctx-mail-item");
      if (card && !a.classList.contains("ctx-mail-title")) {
        const plain = card.querySelector(".ctx-mail-title-plain");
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
    mark.className = "ctx-cmdk-mark";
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
    header.className = "ctx-cmdk-group";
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
        el.className = "ctx-cmdk-item";
        el.addEventListener("click", () => {
          runCmdkAction(it.action);
        });
      } else {
        const safeHref = it.href.trim();
        el = document.createElement("a");
        el.className = "ctx-cmdk-item";
        el.setAttribute("href", safeHref);
        el.addEventListener("click", () => {
          cancelCmdkPending();
          if (safeHref.startsWith("#") && cmdk && cmdk.open) cmdk.close();
        });
      }
      el.addEventListener("mouseenter", () => {
        const all = Array.from(cmdkList.querySelectorAll("a.ctx-cmdk-item, button.ctx-cmdk-item"));
        const idx = all.indexOf(el);
        if (idx >= 0) {
          cmdkActive = idx;
          all.forEach((node, i) => node.classList.toggle("is-active", i === cmdkActive));
        }
      });
      const main = document.createElement("span");
      main.className = "ctx-cmdk-main";
      const t = document.createElement("span");
      t.className = "ctx-cmdk-title";
      appendHighlightedText(t, it.title || "", query);
      main.appendChild(t);
      if (it.subtitle) {
        const sub = document.createElement("span");
        sub.className = "ctx-cmdk-subtitle";
        appendHighlightedText(sub, it.subtitle, query);
        main.appendChild(sub);
      }
      el.appendChild(main);
      if (it.meta) {
        const m = document.createElement("span");
        m.className = it.match_type === "semantic" ? "ctx-cmdk-meta ctx-cmdk-meta--semantic" : "ctx-cmdk-meta";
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
      st.className = "ctx-cmdk-status";
      st.setAttribute("role", "status");
      st.textContent = cmdkStatusText;
      cmdkList.appendChild(st);
    } else if (total === 0) {
      const empty = document.createElement("li");
      empty.className = "ctx-cmdk-status";
      empty.textContent = "Ничего не найдено";
      cmdkList.appendChild(empty);
    }

    const interactive = cmdkList.querySelectorAll("a.ctx-cmdk-item, button.ctx-cmdk-item");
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
    const params = new URLSearchParams();
    if (query) {
      params.set("q", query);
    }
    const mainEl = document.querySelector("main[data-active-scope]");
    const activeScope = mainEl ? (mainEl.getAttribute("data-active-scope") || "").trim() : "";
    if (activeScope && activeScope !== "all") {
      params.set("repo", activeScope);
    }
    const qs = params.toString();
    const url = qs ? "/api/v1/ui/search?" + qs : "/api/v1/ui/search";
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
    if (ev.target.closest("#ctx-more-popover a")) {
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
    if (ev.target && ev.target.id === "ctx-cmdk-input") {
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
    if (!ev.target || ev.target.id !== "ctx-cmdk-input") return;
    if (ev.isComposing) return;
    const { cmdkList } = getCmdkEls();
    if (!cmdkList) return;
    const items = Array.from(cmdkList.querySelectorAll("a.ctx-cmdk-item, button.ctx-cmdk-item"));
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

