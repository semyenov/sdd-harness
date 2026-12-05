import { useEffect, useMemo, useState } from "react";
import { ControlPlaneClient } from "./api/client";
import { type SSEConnectionState, startRecoverySSE } from "./api/sse";
import type { HealthStatus, MeProfile, StreamEventEnvelope } from "./api/types";
import { ContextPage } from "./pages/ContextPage";
import { GovernancePage } from "./pages/GovernancePage";
import { LoginPage } from "./pages/LoginPage";
import { MonitoringPage } from "./pages/MonitoringPage";
import { TasksPage } from "./pages/TasksPage";

type Section = "tasks" | "context" | "governance" | "monitoring";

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
  const [section, setSection] = useState<Section>(() => sectionFromPath(window.location.pathname));
  const [selectedTaskId, setSelectedTaskId] = useState("");

  // SSE-состояние и счетчики обновления разделов
  const [sseState, setSseState] = useState<SSEConnectionState>("connecting");
  const [sseError, setSseError] = useState<string | undefined>(undefined);
  const [events, setEvents] = useState<StreamEventEnvelope[]>([]);
  const [tasksRefresh, setTasksRefresh] = useState(0);
  const [contextRefresh, setContextRefresh] = useState(0);
  const [govRefresh, setGovRefresh] = useState(0);
  const [monRefresh, setMonRefresh] = useState(0);

  const client = useMemo(
    () =>
      new ControlPlaneClient({
        onUnauthorized: () => {
          setMe(null);
        },
      }),
    [],
  );

  useEffect(() => {
    const onPopState = () => setSection(sectionFromPath(window.location.pathname));
    window.addEventListener("popstate", onPopState);
    return () => window.removeEventListener("popstate", onPopState);
  }, []);

  const navigate = (next: Section) => {
    setSection(next);
    const targetPath = `/${next}`;
    if (window.location.pathname !== targetPath) {
      window.history.pushState(null, "", targetPath);
    }
  };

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

  useEffect(() => {
    if (!me) {
      setSseState("closed");
      return;
    }
    const stop = startRecoverySSE({
      onUnauthorized: () => {
        setMe(null);
      },
      onStateChange: (st, msg) => {
        setSseState(st);
        setSseError(msg);
      },
      onEvent: (ev) => {
        setEvents((prev) => [ev, ...prev].slice(0, 120));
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
  }, [me]);

  const handleLogout = async () => {
    await client.logout();
    setMe(null);
    setEvents([]);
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

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="brand">
          <span>SDD Harness</span>
          <span className="badge badge-accent">Web Portal</span>
        </div>

        <nav className="nav-tabs" aria-label="Разделы портала">
          <button
            type="button"
            className={section === "tasks" ? "nav-tab active" : "nav-tab"}
            onClick={() => navigate("tasks")}
          >
            Задачи
          </button>
          <button
            type="button"
            className={section === "context" ? "nav-tab active" : "nav-tab"}
            onClick={() => navigate("context")}
          >
            Контекст (OpenViking)
          </button>
          <button
            type="button"
            className={section === "governance" ? "nav-tab active" : "nav-tab"}
            onClick={() => navigate("governance")}
          >
            Governance
          </button>
          <button
            type="button"
            className={section === "monitoring" ? "nav-tab active" : "nav-tab"}
            onClick={() => navigate("monitoring")}
          >
            Мониторинг
          </button>
        </nav>

        <div className="topbar-meta">
          <span className={health?.postgres_ok ? "badge badge-ok" : "badge badge-danger"}>
            PG: {health?.postgres_ok ? "OK" : "ERR"}
          </span>
          <span className={health?.openviking_ok ? "badge badge-ok" : "badge badge-warn"}>
            OpenViking: {health?.openviking_ok ? "OK" : "fallback"}
          </span>
          <span
            className={
              sseState === "connected"
                ? "badge badge-ok"
                : sseState === "reconnecting"
                  ? "badge badge-warn"
                  : "badge badge-danger"
            }
          >
            SSE: {sseState}
          </span>
          <span className="badge">
            {me.name || me.id} ({me.role})
          </span>
          <button type="button" className="btn btn-sm" onClick={() => void handleLogout()}>
            Выйти
          </button>
        </div>
      </header>

      <main className="main-content">
        {section === "tasks" && (
          <TasksPage
            client={client}
            me={me}
            refreshSignal={tasksRefresh}
            selectedTaskId={selectedTaskId}
            onSelectTaskId={setSelectedTaskId}
          />
        )}
        {section === "context" && (
          <ContextPage
            client={client}
            me={me}
            refreshSignal={contextRefresh}
            activeTaskId={selectedTaskId}
          />
        )}
        {section === "governance" && (
          <GovernancePage client={client} me={me} refreshSignal={govRefresh} />
        )}
        {section === "monitoring" && (
          <MonitoringPage
            client={client}
            me={me}
            sseState={sseState}
            sseError={sseError}
            events={events}
            refreshSignal={monRefresh}
          />
        )}
      </main>
    </div>
  );
}
