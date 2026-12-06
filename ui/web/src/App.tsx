import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ControlPlaneClient } from "./api/client";
import { type SSEConnectionState, startRecoverySSE } from "./api/sse";
import type { HealthStatus, MeProfile, SpecRecord, StreamEventEnvelope, Task } from "./api/types";
import { CommandPalette, type PaletteCommand } from "./components/CommandPalette";
import {
  IconContext,
  IconGovernance,
  IconMonitoring,
  IconMoon,
  IconSearch,
  IconSun,
  IconTasks,
} from "./components/Icons";
import { type ToastKind, type ToastMessage, ToastStack } from "./components/ToastStack";
import { ContextPage } from "./pages/ContextPage";
import { GovernancePage, type ProposalDraftSeed, type SpecFocusSeed } from "./pages/GovernancePage";
import { LoginPage } from "./pages/LoginPage";
import { DecisionPage } from "./pages/DecisionPage";
import { MonitoringPage } from "./pages/MonitoringPage";
import { TasksPage } from "./pages/TasksPage";
import { loadInitialTheme, THEME_STORAGE_KEY, type ThemeMode } from "./utils/uiHelpers";

type Section = "tasks" | "context" | "governance" | "monitoring";

const CONTEXT_LABEL = "Материалы команды";
const GOVERNANCE_LABEL = "Предложения и согласования";

function sectionFromPath(pathname: string): Section {
  if (pathname.startsWith("/context")) return "context";
  if (pathname.startsWith("/governance")) return "governance";
  if (pathname.startsWith("/monitoring")) return "monitoring";
  return "tasks";
}

export function App() {
  const [me, setMe] = useState<MeProfile | null>(null);
  const [authChecked, setAuthChecked] = useState(false);
  const [health, setHealth] = useState<HealthStatus | null>(null);
  const [theme, setTheme] = useState<ThemeMode>(loadInitialTheme);
  const [section, setSection] = useState<Section>(() =>
    typeof window !== "undefined" ? sectionFromPath(window.location.pathname) : "tasks",
  );
  const [selectedTaskId, setSelectedTaskId] = useState("");
  const [paletteOpen, setPaletteOpen] = useState(false);

  // Межуровневые переходы в Governance
  const [govFocusSpec, setGovFocusSpec] = useState<SpecFocusSeed | null>(null);
  const [govProposalSeed, setGovProposalSeed] = useState<ProposalDraftSeed | null>(null);
  const handoffNonceRef = useRef(1);

  // Счетчики сайдбара и быстрый индекс для CommandPalette
  const [navTasks, setNavTasks] = useState<Task[]>([]);
  const [navSpecs, setNavSpecs] = useState<SpecRecord[]>([]);
  const [pendingProposalsCount, setPendingProposalsCount] = useState(0);

  // Глобальные toast-уведомления
  const [toasts, setToasts] = useState<ToastMessage[]>([]);
  const nextToastId = useRef(1);
  const toastTimersRef = useRef<Map<number, ReturnType<typeof setTimeout>>>(new Map());

  const clearAllToasts = useCallback(() => {
    for (const timer of toastTimersRef.current.values()) {
      clearTimeout(timer);
    }
    toastTimersRef.current.clear();
    setToasts([]);
  }, []);

  useEffect(() => clearAllToasts, [clearAllToasts]);

  const dismissToast = useCallback((id: number) => {
    const timer = toastTimersRef.current.get(id);
    if (timer !== undefined) {
      clearTimeout(timer);
      toastTimersRef.current.delete(id);
    }
    setToasts((prev) => prev.filter((t) => t.id !== id));
  }, []);

  const pushToast = useCallback(
    (kind: ToastKind, text: string) => {
      const id = nextToastId.current++;
      setToasts((prev) => [...prev.slice(-3), { id, kind, text }]);
      const timer = setTimeout(() => {
        toastTimersRef.current.delete(id);
        setToasts((prev) => prev.filter((t) => t.id !== id));
      }, 4500);
      toastTimersRef.current.set(id, timer);
    },
    [],
  );

  // SSE-состояние и счетчики обновления разделов
  const [sseState, setSseState] = useState<SSEConnectionState>("connecting");
  const [sseError, setSseError] = useState<string | undefined>(undefined);
  const [ssePaused, setSsePaused] = useState(false);
  const [sseBufferedCount, setSseBufferedCount] = useState(0);
  const ssePausedRef = useRef(false);
  const sseBufferRef = useRef<StreamEventEnvelope[]>([]);
  ssePausedRef.current = ssePaused;
  const [events, setEvents] = useState<StreamEventEnvelope[]>([]);
  const [tasksRefresh, setTasksRefresh] = useState(0);
  const [contextRefresh, setContextRefresh] = useState(0);
  const [govRefresh, setGovRefresh] = useState(0);
  const [monRefresh, setMonRefresh] = useState(0);

  const [materialURI, setMaterialURI] = useState("");

  const resetSessionUI = useCallback(() => {
    setMaterialURI("");
    setMe(null);
    setPaletteOpen(false);
    setSelectedTaskId("");
    setGovFocusSpec(null);
    setGovProposalSeed(null);
    setSsePaused(false);
    sseBufferRef.current = [];
    setSseBufferedCount(0);
    setEvents([]);
    clearAllToasts();
  }, [clearAllToasts]);

  const client = useMemo(
    () =>
      new ControlPlaneClient({
        onUnauthorized: resetSessionUI,
      }),
    [resetSessionUI],
  );

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      window.localStorage?.setItem(THEME_STORAGE_KEY, theme);
    } catch {
      // ignore storage restrictions
    }
  }, [theme]);

  const toggleTheme = useCallback(() => {
    setTheme((prev) => (prev === "dark" ? "light" : "dark"));
  }, []);

  useEffect(() => {
    const onPopState = (event: PopStateEvent) => {
      setMaterialURI(event.state?.materialURI || "");
      setSection(sectionFromPath(window.location.pathname));
    };
    window.addEventListener("popstate", onPopState);
    return () => window.removeEventListener("popstate", onPopState);
  }, []);

  useEffect(() => {
    if (!me) {
      setPaletteOpen(false);
      return;
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && (e.key.toLowerCase() === "k" || e.code === "KeyK")) {
        e.preventDefault();
        setPaletteOpen((v) => !v);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [me]);

  const navigate = useCallback((next: Section, uri = "") => {
    setMaterialURI(uri);
    setSection(next);
    const targetPath = `/${next}`;
    if (window.location.pathname !== targetPath) {
      window.history.pushState(uri ? { materialURI: uri } : null, "", targetPath);
    }
  }, []);

  const handleOpenSpec = useCallback(
    (slug: string) => {
      setGovFocusSpec({ slug, nonce: handoffNonceRef.current++ });
      setGovProposalSeed(null);
      navigate("governance");
    },
    [navigate],
  );

  const handleCreateProposalForTask = useCallback(
    (taskId: string, specId?: string) => {
      setGovFocusSpec(null);
      setGovProposalSeed({ taskId, specId: specId || "", nonce: handoffNonceRef.current++ });
      navigate("governance");
    },
    [navigate],
  );

  const handleTogglePauseSSE = useCallback(() => {
    setSsePaused((wasPaused) => {
      if (wasPaused && sseBufferRef.current.length > 0) {
        const flushed = sseBufferRef.current;
        sseBufferRef.current = [];
        setSseBufferedCount(0);
        setEvents((prev) => [...flushed, ...prev].slice(0, 150));
      }
      return !wasPaused;
    });
  }, []);

  const handleClearEvents = useCallback(() => {
    setEvents([]);
    sseBufferRef.current = [];
    setSseBufferedCount(0);
  }, []);

  useEffect(() => {
    let active = true;
    const bootstrap = async () => {
      try {
        const h = await client.health();
        if (active) setHealth(h);
      } catch {
        // health может быть временно недоступен
      }
      try {
        const profile = await client.me();
        if (active) setMe(profile);
      } catch {
        if (active) setMe(null);
      } finally {
        if (active) setAuthChecked(true);
      }
    };
    void bootstrap();

    const healthTimer = setInterval(() => {
      void client
        .health()
        .then((h) => {
          if (active) setHealth(h);
        })
        .catch(() => {
          if (active) setHealth({ status: "offline", postgres_ok: false, openviking_ok: false });
        });
    }, 30000);

    return () => {
      active = false;
      clearInterval(healthTimer);
    };
  }, [client]);

  // Загружаем легкие метаданные для бейджей сайдбара и Command Palette
  useEffect(() => {
    if (!me) {
      setNavTasks([]);
      setNavSpecs([]);
      setPendingProposalsCount(0);
      return;
    }
    let active = true;
    void Promise.all([
      client.listTasks({ limit: 50 }).catch(() => [] as Task[]),
      client.listSpecs().catch(() => [] as SpecRecord[]),
      client.listProposals("pending").catch(() => []),
    ]).then(([tList, sList, pList]) => {
      if (!active) return;
      setNavTasks(tList);
      setNavSpecs(sList);
      setPendingProposalsCount(pList.length);
    });
    return () => {
      active = false;
    };
  }, [client, me, tasksRefresh, govRefresh]);

  useEffect(() => {
    if (!me) {
      setSseState("closed");
      return;
    }
    const stop = startRecoverySSE({
      onUnauthorized: resetSessionUI,
      onStateChange: (st, msg) => {
        setSseState(st);
        setSseError(msg);
      },
      onEvent: (ev) => {
        if (ssePausedRef.current) {
          sseBufferRef.current = [ev, ...sseBufferRef.current].slice(0, 150);
          setSseBufferedCount(sseBufferRef.current.length);
        } else {
          setEvents((prev) => [ev, ...prev].slice(0, 150));
        }
        if (ev.kind.startsWith("task.")) {
          setTasksRefresh((n) => n + 1);
        } else if (ev.kind === "spec.updated" || ev.kind.startsWith("proposal.")) {
          setGovRefresh((n) => n + 1);
          setContextRefresh((n) => n + 1);
          setTasksRefresh((n) => n + 1);
        } else if (ev.kind === "context.updated") {
          setGovRefresh((n) => n + 1);
          setContextRefresh((n) => n + 1);
          setMonRefresh((n) => n + 1);
        } else if (ev.kind === "admission.recorded") {
          setMonRefresh((n) => n + 1);
          setTasksRefresh((n) => n + 1);
        }
      },
    });
    return stop;
  }, [me, resetSessionUI]);

  const openTasksCount = useMemo(
    () => navTasks.filter((t) => t.status !== "done" && t.status !== "archived").length,
    [navTasks],
  );

  const paletteCommands = useMemo<PaletteCommand[]>(() => {
    const cmds: PaletteCommand[] = [
      {
        id: "nav-tasks",
        group: "Раздел",
        title: "Задачи команды",
        subtitle: "Список, Канбан, пины материалов и пакет контекста",
        keywords: "tasks kanban board",
        action: () => navigate("tasks"),
      },
      {
        id: "nav-context",
        group: "Раздел",
        title: CONTEXT_LABEL,
        subtitle: "Дерево viking://resources, слои L0/L1/L2, поиск и навыки",
        keywords: "context openviking tree search skills",
        action: () => navigate("context"),
      },
      {
        id: "nav-governance",
        group: "Раздел",
        title: GOVERNANCE_LABEL,
        subtitle: "Предложения, спецификации SHA-256 и синхронизация источников",
        keywords: "governance specs proposals sources",
        action: () => navigate("governance"),
      },
      {
        id: "nav-monitoring",
        group: "Раздел",
        title: "Мониторинг и аудит",
        subtitle: "Живая лента SSE, admissions, audit и ownership",
        keywords: "monitoring sse events admissions audit ownership",
        action: () => navigate("monitoring"),
      },
      {
        id: "act-theme",
        group: "Интерфейс",
        title: theme === "dark" ? "Переключить на светлую тему" : "Переключить на темную тему",
        keywords: "theme dark light",
        action: toggleTheme,
      },
    ];

    for (const t of navTasks) {
      cmds.push({
        id: `task-${t.id}`,
        group: "Задача",
        title: t.ticket_key ? `${t.ticket_key}: ${t.title}` : t.title,
        subtitle: `Статус: ${t.status} | Фаза: ${t.phase}`,
        keywords: `${t.ticket_key ?? ""} ${t.spec_slug ?? ""}`,
        action: () => {
          setSelectedTaskId(t.id);
          navigate("tasks");
        },
      });
    }

    for (const s of navSpecs) {
      cmds.push({
        id: `spec-${s.slug}`,
        group: "Спецификация",
        title: s.slug,
        subtitle: `${s.title} (${s.status}, rev #${s.revision})`,
        keywords: s.slug,
        action: () => handleOpenSpec(s.slug),
      });
    }

    return cmds;
  }, [navigate, theme, toggleTheme, navTasks, navSpecs, handleOpenSpec]);

  const handleLogout = async () => {
    try {
      await client.logout();
    } catch {
      // Клиент уже сбросил CSRF-токен в finally; принудительно очищаем локальную сессию UI.
    } finally {
      resetSessionUI();
    }
  };

  if (!authChecked) {
    return (
      <div className="login-wrapper">
        <div className="muted">Проверка сессии control-plane...</div>
      </div>
    );
  }

  if (!me) {
    return <LoginPage client={client} onAuthenticated={setMe} />;
  }
  if (window.location.pathname.startsWith("/review/")) {
    return <DecisionPage client={client} me={me} id={window.location.pathname.slice(8)}
      snapshot={new URLSearchParams(window.location.search).get("snapshot") ?? ""} />;
  }

  const avatarLetters = (me.name || me.id).slice(0, 2).toUpperCase();

  return (
    <div className="app-shell">
      <aside className="sidebar" aria-label="Навигация портала">
        <div className="sidebar-brand">
          <div className="brand-mark">SDD</div>
          <div style={{ minWidth: 0 }}>
            <div className="brand-title">SDD Harness</div>
            <div className="brand-sub">Командный портал</div>
          </div>
        </div>

        <nav className="sidebar-nav">
          <div className="sidebar-section-label">Рабочее пространство</div>
          <button
            type="button"
            className={section === "tasks" ? "nav-item active" : "nav-item"}
            onClick={() => navigate("tasks")}
          >
            <IconTasks />
            <span className="nav-item-label">Задачи</span>
            {openTasksCount > 0 && <span className="nav-counter">{openTasksCount}</span>}
          </button>

          <button
            type="button"
            className={section === "context" ? "nav-item active" : "nav-item"}
            onClick={() => navigate("context")}
          >
            <IconContext />
            <span className="nav-item-label">{CONTEXT_LABEL}</span>
          </button>

          <button
            type="button"
            className={section === "governance" ? "nav-item active" : "nav-item"}
            onClick={() => navigate("governance")}
          >
            <IconGovernance />
            <span className="nav-item-label">{GOVERNANCE_LABEL}</span>
            {pendingProposalsCount > 0 && (
              <span className="nav-counter nav-counter-warn" title="Ожидают ревью">
                {pendingProposalsCount}
              </span>
            )}
          </button>

          <button
            type="button"
            className={section === "monitoring" ? "nav-item active" : "nav-item"}
            onClick={() => navigate("monitoring")}
          >
            <IconMonitoring />
            <span className="nav-item-label">Мониторинг</span>
          </button>
        </nav>

        <div className="sidebar-footer">
          <div className="actor-card">
            <div className="actor-avatar">{avatarLetters}</div>
            <div className="actor-meta">
              <div className="actor-name">{me.name || me.id}</div>
              <div className="muted">Роль: {me.role}</div>
            </div>
          </div>
          <button type="button" className="btn btn-sm" onClick={() => void handleLogout()}>
            Выйти из сессии
          </button>
        </div>
      </aside>

      <div className="workspace-col">
        <header className="topbar">
          <div className="topbar-left">
            <button
              type="button"
              className="cmd-trigger"
              onClick={() => setPaletteOpen(true)}
              aria-label="Открыть быстрый переход"
            >
              <span className="row" style={{ gap: "7px" }}>
                <IconSearch size={14} />
                <span>Быстрый переход...</span>
              </span>
              <span className="kbd-hint">Cmd+K</span>
            </button>
          </div>

          <div className="topbar-right">
            <span className="status-pill" title="Состояние PostgreSQL 17">
              <span className={`status-dot ${health === null ? "warn" : health.postgres_ok ? "ok" : "danger"}`} />
              PostgreSQL
            </span>
            <span className="status-pill" title="Состояние OpenViking">
              <span className={`status-dot ${health === null ? "warn" : health.openviking_ok ? "ok" : "warn"}`} />
              {health === null ? "OpenViking..." : health.openviking_ok ? "OpenViking" : "OpenViking (fallback)"}
            </span>
            <span className="status-pill" title={sseError || "Поток событий SSE recovery.v1"}>
              <span
                className={`status-dot ${
                  sseState === "connected" ? "ok" : sseState === "reconnecting" ? "warn" : "danger"
                }`}
              />
              SSE: {sseState === "connected" ? "живой" : sseState === "reconnecting" ? "повтор" : "откл."}
            </span>
            <button
              type="button"
              className="btn btn-icon"
              onClick={toggleTheme}
              title={theme === "dark" ? "Светлая тема" : "Темная тема"}
              aria-label="Переключить тему оформления"
            >
              {theme === "dark" ? <IconSun size={15} /> : <IconMoon size={15} />}
            </button>
          </div>
        </header>

        <main className="main-content">
          {(section === "tasks" || (section === "context" && materialURI) || (section === "governance" && selectedTaskId)) && (
            <div hidden={section !== "tasks"}>
            <TasksPage
              client={client}
              me={me}
              refreshSignal={tasksRefresh}
              selectedTaskId={selectedTaskId}
              onSelectTaskId={setSelectedTaskId}
              onOpenMaterial={(uri) => navigate("context", uri)}
              onOpenSpec={handleOpenSpec}
              onCreateProposalForTask={handleCreateProposalForTask}
              onNotify={pushToast}
            />
            </div>
          )}
          {section === "context" && (
            <ContextPage
              client={client}
              me={me}
              initialURI={materialURI}
              refreshSignal={contextRefresh}
              activeTaskId={selectedTaskId}
              onNotify={pushToast}
            />
          )}
          {section === "governance" && (
            <GovernancePage
              client={client}
              me={me}
              refreshSignal={govRefresh}
              focusSpec={govFocusSpec}
              proposalSeed={govProposalSeed}
              onConsumeFocusSpec={() => setGovFocusSpec(null)}
              onConsumeProposalSeed={() => setGovProposalSeed(null)}
              onNotify={pushToast}
            />
          )}
          {section === "monitoring" && (
            <MonitoringPage
              client={client}
              me={me}
              sseState={sseState}
              sseError={sseError}
              ssePaused={ssePaused}
              sseBufferedCount={sseBufferedCount}
              onTogglePauseSSE={handleTogglePauseSSE}
              onClearEvents={handleClearEvents}
              events={events}
              refreshSignal={monRefresh}
              onNotify={pushToast}
            />
          )}
        </main>
      </div>

      <CommandPalette
        open={paletteOpen}
        commands={paletteCommands}
        onClose={() => setPaletteOpen(false)}
      />
      <ToastStack toasts={toasts} onDismiss={dismissToast} />
    </div>
  );
}
