import { expect, test, spyOn } from "bun:test";
import { Window } from "happy-dom";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { DecisionPage } from "./DecisionPage";
import { ControlPlaneClient } from "../api/client";
import * as keys from "../utils/reviewerKey";

const id = "4b8191ee-37a2-46e0-8a18-95a89f87f74b";
const me = { id: "alice", name: "Alice", role: "admin" as const };
const text = "Подтверждение действия по командной задаче\n\n" + JSON.stringify({
  task: id, revision: 2, decision: { action: "approve", version: "v1", reviewer: "alice" },
  requirements: { requirements: { R1: "Правило возврата" }, questions: [{ text: "Как проверить?", blocking: true, requirements: ["R1"] }] }
});
const snapshot = Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text))),
  byte => byte.toString(16).padStart(2, "0")).join("");

for (const scenario of ["confirm", "stale", "other reviewer", "unregistered browser", "leave"] as const) {
  test("portal review: " + scenario, async () => {
    const browser = new Window({ url: "http://localhost/review/" + id });
    const restore: (() => void)[] = [];
    for (const [key, value] of Object.entries({ window: browser, document: browser.document, IS_REACT_ACT_ENVIRONMENT: true })) {
      const old = Object.getOwnPropertyDescriptor(globalThis, key);
      Object.defineProperty(globalThis, key, { configurable: true, value });
      restore.push(() => old ? Object.defineProperty(globalThis, key, old) : Reflect.deleteProperty(globalThis, key));
    }
    const root = createRoot(document.body);
    const client = new ControlPlaneClient();
    spyOn(client, "getTask").mockResolvedValue({ task: { id, ticket_key: "CA-14", title: "Сверка возврата",
      description: "", status: "todo", phase: "spec", created_by: "alice", pinned_uris: [], pins_count: 0,
      proposals_count: 0, revision: 1, created_at: "", updated_at: "" }, proposals: [], admissions: [], pins: [] });
    const pair = await crypto.subtle.generateKey("Ed25519", false, ["sign", "verify"]) as CryptoKeyPair;
    const pub = keys.asBase64(await crypto.subtle.exportKey("raw", pair.publicKey));
    const keyMock = spyOn(keys, "reviewerKey").mockResolvedValue(pair);
    spyOn(client, "workflowDecision").mockResolvedValue({text, reviewer: scenario === "other reviewer" ? "bob" : "alice",
      reviewer_public_key: scenario === "unregistered browser" ? undefined : pub});
    const post = spyOn(client, "confirmWorkflowDecision").mockImplementation(async (task, sha, signature) => {
      expect(task).toBe(id);
      expect(sha).toBe(snapshot);
      const bytes = Uint8Array.from(atob(signature), c => c.charCodeAt(0));
      expect(await crypto.subtle.verify("Ed25519", pair.publicKey, bytes,
        new TextEncoder().encode(["sdd-harness/chat-confirmation/v1", id, sha].join("\n")))).toBe(true);
      return { revision: 3 };
    });
    try {
      await act(async () => {root.render(<DecisionPage client={client} me={me} id={id} snapshot={scenario === "stale" ? "0".repeat(64) : snapshot} />);});
      for (let i = 0; i < 80 && document.body.textContent?.includes("Загрузка версии"); i++)
        await act(async () => {await new Promise(resolve => setTimeout(resolve, 5));});
      const button = document.querySelector("button");
      expect(post).not.toHaveBeenCalled();
      if (scenario === "confirm" || scenario === "leave") {
        expect(document.querySelector("h1")?.textContent).toContain("CA-14");
        expect(document.body.textContent).toContain("Как проверить?");
        expect(document.body.textContent).toContain("Происхождение правила не подтверждено");
        expect(button).toBeTruthy();
        if (scenario === "confirm") {
          await act(async () => {button!.click();});
          for (let i = 0; i < 80 && !document.querySelector('[role="status"]'); i++)
            await act(async () => {await new Promise(resolve => setTimeout(resolve, 5));});
          expect(document.body.textContent).toContain("Ревизия 3");
          expect(post).toHaveBeenCalledTimes(1);
        }
      } else {
        expect(button).toBeNull();
        expect(document.body.textContent).toContain(scenario === "stale" ? "Версия изменилась" :
          scenario === "other reviewer" ? "другому принимающему" : pub);
      }
    } finally {
      await act(async () => root.unmount());
      keyMock.mockRestore();
      await browser.happyDOM.close();
      for (const fn of restore.reverse()) fn();
    }
  });
}
