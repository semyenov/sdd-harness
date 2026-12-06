import { useEffect, useState } from "react";
import { ApiError, type ControlPlaneClient } from "../api/client";
import "../styles/review.css";
import type { MeProfile } from "../api/types";
import { asBase64, reviewerKey } from "../utils/reviewerKey";
import { DecisionSummary, readSnapshot, type Snapshot } from "./DecisionSummary";

const utf8 = new TextEncoder();
type Preview = { text: string; data: Snapshot; title: string; closed?: "draft" | "approved"; description?: string; privateKey?: CryptoKey; registration?: string };

export function DecisionPage({ client, me, id, snapshot }: {
  client: ControlPlaneClient; me: MeProfile; id: string; snapshot: string;
}) {
  const [preview, setPreview] = useState<Preview>();
  const [error, setError] = useState("");
  const [receipt, setReceipt] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let active = true;
    setPreview(undefined);
    setError("");
    setReceipt("");
    async function read() {
      if (!/^[0-9a-f-]{36}$/.test(id) || !/^[0-9a-f]{64}$/.test(snapshot))
        throw new Error("Ссылка на решение неполная.");
      let record;
      try {
        record = await client.workflowDecision(id);
      } catch (e) {
        if (!(e instanceof ApiError) || e.status !== 409) throw e;
        const [workflow, { task }] = await Promise.all([client.workflowDraft(id), client.getTask(id)]);
        const event = workflow.events.find(e => e.decision_id === "chat/" + snapshot);
        if (event) {
          const outcome = { approve: "Версия утверждена", accept: "Сдача " + event.submission_id + " принята",
            return: "Сдача " + event.submission_id + " возвращена: " + event.reason }[event.operation];
          if (active) setReceipt([task.ticket_key, outcome, "Ревизия " + event.revision].filter(Boolean).join(" · "));
          return;
        }
        if (workflow.draft === workflow.approved) throw new Error("Запрос закрыт. Решение для этой ссылки не зарегистрировано.");
        const spec = workflow.versions?.[workflow.draft];
        if (!spec) throw new Error("Запрос закрыт. Актуального черновика нет.");
        if (active) setPreview({ closed: workflow.approved === workflow.draft ? "approved" : "draft", text: JSON.stringify(spec, null, 2),
          title: [task.ticket_key, task.title].filter(Boolean).join(" · "), description: task.description,
          data: { task: id, revision: workflow.revision, decision: { action: "approve", reviewer: "", version: workflow.draft }, requirements: spec } });
        return;
      }
      const digest = await crypto.subtle.digest("SHA-256", utf8.encode(record.text));
      const actual = Array.from(new Uint8Array(digest), b => b.toString(16).padStart(2, "0")).join("");
      if (actual !== snapshot) throw new Error("Версия изменилась. Попросите агента открыть актуальное решение.");
      if (me.role !== "admin" || record.reviewer !== me.id)
        throw new Error("Это решение назначено другому принимающему.");
      const data = readSnapshot(record.text, id);
      const { task } = await client.getTask(id);
      const details = { text: record.text, data, title: [task.ticket_key, task.title].filter(Boolean).join(" · "), description: task.description };
      const key = await reviewerKey(me.id);
      const pub = asBase64(await crypto.subtle.exportKey("raw", key.publicKey));
      if (active) setPreview(pub === record.reviewer_public_key
        ? { ...details, privateKey: key.privateKey }
        : { ...details, registration: pub });
    }
    void read().catch(e => { if (active) setError(String(e.message ?? e)); });
    return () => { active = false; };
  }, [client, id, me.id, me.role, snapshot]);

  async function confirm() {
    if (!preview?.privateKey || busy || receipt) return;
    setBusy(true);
    setError("");
    try {
      const message = utf8.encode(["sdd-harness/chat-confirmation/v1", id, snapshot].join("\n"));
      const sig = await crypto.subtle.sign("Ed25519", preview.privateKey, message);
      const result = await client.confirmWorkflowDecision(id, snapshot, asBase64(sig));
      setReceipt("Решение записано. Ревизия " + result.revision + ". Можно вернуться в чат.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Не удалось записать решение.");
    } finally { setBusy(false); }
  }
  return <main className="workflow-review">
    <header><span>Командный портал</span><a href="/">Все задачи</a></header>
    <article>
    <div className="review-meta">{preview?.closed === "approved" ? "Версия утверждена" : preview?.closed === "draft" ? "Текущий черновик · прежний запрос закрыт" : "Согласование"}{preview && " / Ревизия " + preview.data.revision}</div>
    <h1>{preview?.title || "Решение по задаче"}</h1>
    {!preview?.closed && <p>Принимающий: {me.name}</p>}
    {!error && !preview && !receipt && <p>Загрузка версии…</p>}
    {preview && <>
      {preview.description && <p>{preview.description}</p>}
      <DecisionSummary data={preview.data} closed={preview.closed} />
      <details><summary>Данные версии</summary><code>{preview.data.decision.version}</code>
        <pre>{preview.text}</pre></details>
    </>}
    {preview?.registration && <p>Для первого подтверждения администратор должен привязать открытый ключ этого браузера к учётной записи {me.id}. Открытый ключ: <code>{preview.registration}</code></p>}
    {error && <p role="alert">{error}</p>}
    {receipt ? <p role="status">{receipt}</p> : preview?.privateKey &&
      <button disabled={busy} onClick={confirm}>Подтвердить показанное решение</button>}
    </article>
  </main>;
}
