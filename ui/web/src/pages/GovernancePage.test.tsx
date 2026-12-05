import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { ControlPlaneClient } from "../api/client";
import { CommandPalette } from "../components/CommandPalette";
import { ShaConfirmModal } from "../components/ShaConfirmModal";
import { ToastStack } from "../components/ToastStack";
import { ContextPage } from "./ContextPage";
import { GovernancePage } from "./GovernancePage";
import { LoginPage } from "./LoginPage";
import { MonitoringPage } from "./MonitoringPage";
import { TasksPage } from "./TasksPage";

describe("RBAC, redesign UX, and SHA-256 governance rendering", () => {
  const client = new ControlPlaneClient({
    fetchFn: async () => new Response("{}", { status: 200 }),
  });

  test("ShaConfirmModal displays full SHA-256, copy action, revision and disables confirm until checked", () => {
    const sha = "a".repeat(64);
    const html = renderToStaticMarkup(
      <ShaConfirmModal
        title="Подтверждение утверждения спецификации"
        targetLabel="team-web-ui"
        sha256={sha}
        revision={4}
        confirmLabel="Утвердить"
        onConfirm={() => {}}
        onCancel={() => {}}
      />,
    );
    expect(html).toContain(sha);
    expect(html).toContain("#4");
    expect(html).toContain("Копировать SHA-256");
    expect(html).toContain("disabled");
  });

  test("viewer role hides mutation buttons in TasksPage and GovernancePage", () => {
    const viewer = { id: "v1", name: "Viewer", role: "viewer" as const };
    const tasksHtml = renderToStaticMarkup(
      <TasksPage client={client} me={viewer} refreshSignal={0} selectedTaskId="" onSelectTaskId={() => {}} />,
    );
    expect(tasksHtml).toContain("Список");
    expect(tasksHtml).toContain("Канбан");
    expect(tasksHtml).not.toContain("Новая задача");

    const govHtml = renderToStaticMarkup(
      <GovernancePage client={client} me={viewer} refreshSignal={0} />,
    );
    expect(govHtml).toContain("Предложения на ревью");
    expect(govHtml).toContain("Утвержденные спецификации");
    expect(govHtml).not.toContain("Предложить");
  });

  test("member role sees create buttons and MonitoringPage renders SSE category filters, pause banner, and events", () => {
    const member = { id: "m1", name: "Member", role: "member" as const };
    const tasksHtml = renderToStaticMarkup(
      <TasksPage client={client} me={member} refreshSignal={0} selectedTaskId="" onSelectTaskId={() => {}} />,
    );
    expect(tasksHtml).toContain("Новая задача");

    const govHtml = renderToStaticMarkup(
      <GovernancePage client={client} me={member} refreshSignal={0} />,
    );
    expect(govHtml).toContain("Предложить");

    const monHtml = renderToStaticMarkup(
      <MonitoringPage
        client={client}
        me={member}
        sseState="connected"
        ssePaused={true}
        sseBufferedCount={3}
        onTogglePauseSSE={() => {}}
        onClearEvents={() => {}}
        events={[
          {
            seq: 42,
            epoch: "ep-1",
            kind: "task.updated",
            entity_id: "task-123",
            revision: 3,
            summary: "Статус изменен на in_progress",
            created_at: "2026-12-05T10:00:00Z",
          },
        ]}
        refreshSignal={0}
      />,
    );
    expect(monHtml).toContain("Живая лента SSE");
    expect(monHtml).toContain("role=\"tab\"");
    expect(monHtml).toContain("Задачи");
    expect(monHtml).toContain("Возобновить (+3)");
    expect(monHtml).toContain("Лента событий на паузе");
    expect(monHtml).toContain("#42");
    expect(monHtml).toContain("task.updated");
    expect(monHtml).toContain("Stop-gate допуски");
    expect(monHtml).not.toContain("Передать владение URI");
    expect(monHtml).not.toContain("`admissions`");
  });

  test("ContextPage renders breadcrumbs, tree filter, L0/L1/L2 without raw backticks, and LoginPage renders HttpOnly info", () => {
    const viewer = { id: "v1", name: "Viewer", role: "viewer" as const };
    const ctxHtml = renderToStaticMarkup(
      <ContextPage client={client} me={viewer} refreshSignal={0} activeTaskId="" />,
    );
    expect(ctxHtml).toContain("L0 Сводка");
    expect(ctxHtml).toContain("L1 Обзор");
    expect(ctxHtml).toContain("L2 Документ");
    expect(ctxHtml).toContain("Проводник ресурсов");
    expect(ctxHtml).toContain("Фильтр по дереву");
    expect(ctxHtml).toContain("viking://resources");
    expect(ctxHtml).toContain("break-anywhere");
    expect(ctxHtml).not.toContain("`viking://resources`");

    const loginHtml = renderToStaticMarkup(
      <LoginPage client={client} onAuthenticated={() => {}} />,
    );
    expect(loginHtml).toContain("HttpOnly");
    expect(loginHtml).toContain("Войти в портал");
  });

  test("CommandPalette and ToastStack render accessible overlays without non-ASCII guillemets", () => {
    const paletteHtml = renderToStaticMarkup(
      <CommandPalette
        open={true}
        commands={[
          { id: "1", group: "Раздел", title: "Задачи команды", action: () => {} },
          { id: "2", group: "Интерфейс", title: "Переключить на светлую тему", action: () => {} },
        ]}
        onClose={() => {}}
      />,
    );
    expect(paletteHtml).toContain("Задачи команды");
    expect(paletteHtml).toContain("Переключить на светлую тему");
    expect(paletteHtml).not.toContain("«");

    const emptyPaletteHtml = renderToStaticMarkup(
      <CommandPalette open={true} commands={[]} onClose={() => {}} />,
    );
    expect(emptyPaletteHtml).toContain("Ничего не найдено");
    expect(emptyPaletteHtml).not.toContain("«");

    const toastHtml = renderToStaticMarkup(
      <ToastStack toasts={[{ id: 1, kind: "ok", text: "Сохранено" }]} onDismiss={() => {}} />,
    );
    expect(toastHtml).toContain("Сохранено");
  });
});
