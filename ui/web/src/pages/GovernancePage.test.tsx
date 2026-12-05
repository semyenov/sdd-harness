import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { ControlPlaneClient } from "../api/client";
import { ShaConfirmModal } from "../components/ShaConfirmModal";
import { ContextPage } from "./ContextPage";
import { GovernancePage } from "./GovernancePage";
import { LoginPage } from "./LoginPage";
import { MonitoringPage } from "./MonitoringPage";
import { TasksPage } from "./TasksPage";

describe("RBAC and SHA-256 governance rendering", () => {
  const client = new ControlPlaneClient({
    fetchFn: async () => new Response("{}", { status: 200 }),
  });

  test("ShaConfirmModal displays full SHA-256 and revision and disables confirm until checked", () => {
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
    expect(html).toContain("disabled");
  });

  test("viewer role hides mutation buttons in TasksPage and GovernancePage", () => {
    const viewer = { id: "v1", name: "Viewer", role: "viewer" as const };
    const tasksHtml = renderToStaticMarkup(
      <TasksPage client={client} me={viewer} refreshSignal={0} selectedTaskId="" onSelectTaskId={() => {}} />,
    );
    expect(tasksHtml).not.toContain("+ Новая задача");

    const govHtml = renderToStaticMarkup(
      <GovernancePage client={client} me={viewer} refreshSignal={0} />,
    );
    expect(govHtml).not.toContain("+ Предложить");
  });

  test("member role sees create buttons in TasksPage and GovernancePage but not admin ownership transfer", () => {
    const member = { id: "m1", name: "Member", role: "member" as const };
    const tasksHtml = renderToStaticMarkup(
      <TasksPage client={client} me={member} refreshSignal={0} selectedTaskId="" onSelectTaskId={() => {}} />,
    );
    expect(tasksHtml).toContain("+ Новая задача");

    const govHtml = renderToStaticMarkup(
      <GovernancePage client={client} me={member} refreshSignal={0} />,
    );
    expect(govHtml).toContain("+ Предложить");

    const monHtml = renderToStaticMarkup(
      <MonitoringPage client={client} me={member} sseState="connected" events={[]} refreshSignal={0} />,
    );
    expect(monHtml).toContain("Живая лента SSE");
    expect(monHtml).not.toContain("Передать владение URI");
  });

  test("ContextPage renders L0/L1/L2 controls and LoginPage renders token input", () => {
    const viewer = { id: "v1", name: "Viewer", role: "viewer" as const };
    const ctxHtml = renderToStaticMarkup(
      <ContextPage client={client} me={viewer} refreshSignal={0} activeTaskId="" />,
    );
    expect(ctxHtml).toContain("L0 Abstract");
    expect(ctxHtml).toContain("L1 Overview");
    expect(ctxHtml).toContain("L2 Markdown");
    expect(ctxHtml).toContain("viking://resources");

    const loginHtml = renderToStaticMarkup(
      <LoginPage client={client} onAuthenticated={() => {}} />,
    );
    expect(loginHtml).toContain("HttpOnly");
    expect(loginHtml).toContain("Войти");
  });
});
