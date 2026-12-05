import { type FormEvent, useCallback, useEffect, useState } from "react";
import type { ControlPlaneClient } from "../api/client";
import type { SSEConnectionState } from "../api/sse";
import type {
  Admission,
  AuditEvent,
  MeProfile,
  StreamEventEnvelope,
  URIOwnershipConflict,
  URIOwnershipRecord,
} from "../api/types";

interface MonitoringPageProps {
  client: ControlPlaneClient;
  me: MeProfile;
  sseState: SSEConnectionState;
  sseError?: string;
  events: StreamEventEnvelope[];
  refreshSignal: number;
}

type MonTab = "events" | "admissions" | "audit" | "ownership";

export function MonitoringPage({
  client,
  me,
  sseState,
  sseError,
  events,
  refreshSignal,
}: MonitoringPageProps) {
  const isAdmin = me.role === "admin";
  const [tab, setTab] = useState<MonTab>("events");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Admissions
  const [admissions, setAdmissions] = useState<Admission[]>([]);
  const [admSpecFilter, setAdmSpecFilter] = useState("");
  const [expandedAdm, setExpandedAdm] = useState("");

  // Audit
  const [auditEvents, setAuditEvents] = useState<AuditEvent[]>([]);
  const [auditDecision, setAuditDecision] = useState("");
  const [auditSession, setAuditSession] = useState("");

  // Ownership
  const [ownership, setOwnership] = useState<URIOwnershipRecord[]>([]);
  const [conflicts, setConflicts] = useState<URIOwnershipConflict[]>([]);
  const [transferURI, setTransferURI] = useState("");
  const [transferSourceId, setTransferSourceId] = useState("");
  const [transferExtKey, setTransferExtKey] = useState("");
  const [transferMaterialId, setTransferMaterialId] = useState("");
  const [transferTransitionKey, setTransferTransitionKey] = useState("");
  const [transferBusy, setTransferBusy] = useState(false);

  const loadAdmissions = useCallback(async () => {
    try {
      const list = await client.listAdmissions(admSpecFilter.trim(), 50);
      setAdmissions(list);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось загрузить admissions");
    }
  }, [client, admSpecFilter]);

  const loadAudit = useCallback(async () => {
    try {
      const list = await client.listAudit({
        decision: auditDecision || undefined,
        session_id: auditSession.trim() || undefined,
        limit: 100,
      });
      setAuditEvents(list);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось загрузить телеметрию аудита");
    }
  }, [client, auditDecision, auditSession]);

  const loadOwnership = useCallback(async () => {
    try {
      const [recs, confs] = await Promise.all([
        client.listOwnership(),
        client.listOwnershipConflicts(100),
      ]);
      setOwnership(recs);
      setConflicts(confs);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось загрузить владение URI");
    }
  }, [client]);

  useEffect(() => {
    if (tab === "admissions") void loadAdmissions();
    if (tab === "audit") void loadAudit();
    if (tab === "ownership") void loadOwnership();
  }, [tab, loadAdmissions, loadAudit, loadOwnership, refreshSignal]);

  const handleTransferOwnership = async (e: FormEvent) => {
    e.preventDefault();
    if (!isAdmin) return;
    setTransferBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await client.transferOwnership({
        viking_uri: transferURI.trim(),
        new_source_id: transferSourceId.trim(),
        new_external_key: transferExtKey.trim(),
        new_material_id: transferMaterialId.trim(),
        transition_key: transferTransitionKey.trim() || undefined,
      });
      setNotice(`Владение URI ${res.ownership.viking_uri} передано источнику ${res.ownership.source_id}`);
      setTransferTransitionKey("");
      await loadOwnership();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Ошибка передачи владения URI");
    } finally {
      setTransferBusy(false);
    }
  };

  return (
    <div className="stack">
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-ok">{notice}</div>}

      <div className="subtabs">
        <button
          type="button"
          className={tab === "events" ? "nav-tab active" : "nav-tab"}
          onClick={() => setTab("events")}
        >
          Живая лента SSE ({events.length})
        </button>
        <button
          type="button"
          className={tab === "admissions" ? "nav-tab active" : "nav-tab"}
          onClick={() => setTab("admissions")}
        >
          Допуски (`admissions`)
        </button>
        <button
          type="button"
          className={tab === "audit" ? "nav-tab active" : "nav-tab"}
          onClick={() => setTab("audit")}
        >
          Аудит хуков (`audit`)
        </button>
        <button
          type="button"
          className={tab === "ownership" ? "nav-tab active" : "nav-tab"}
          onClick={() => setTab("ownership")}
        >
          Владение URI (`ownership`)
        </button>
      </div>

      {tab === "events" && (
        <div className="panel stack">
          <div className="panel-header">
            <h2>Поток событий `GET /api/v1/events` (`recovery.v1`)</h2>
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
              {sseError ? ` (${sseError})` : ""}
            </span>
          </div>

          {events.length === 0 ? (
            <div className="muted">Ожидание событий в потоке...</div>
          ) : (
            <table className="data-table">
              <thead>
                <tr>
                  <th>Seq</th>
                  <th>Событие</th>
                  <th>Сущность</th>
                  <th>Сводка</th>
                  <th>Время</th>
                </tr>
              </thead>
              <tbody>
                {events.map((ev) => (
                  <tr key={`${ev.seq}-${ev.kind}`}>
                    <td>
                      <code>#{ev.seq}</code>
                    </td>
                    <td>
                      <span className="badge badge-accent">{ev.kind}</span>
                    </td>
                    <td>
                      <code>{ev.entity_id}</code>
                    </td>
                    <td>{ev.summary}</td>
                    <td className="muted">{ev.created_at ? new Date(ev.created_at).toLocaleTimeString("ru-RU") : ""}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}

      {tab === "admissions" && (
        <div className="panel stack">
          <div className="panel-header">
            <h2>Детерминированные Stop-gate допуски</h2>
            <div className="row">
              <input
                value={admSpecFilter}
                onChange={(e) => setAdmSpecFilter(e.target.value)}
                placeholder="Фильтр по spec_id..."
              />
              <button type="button" className="btn btn-sm" onClick={() => void loadAdmissions()}>
                Обновить
              </button>
            </div>
          </div>

          {admissions.length === 0 ? (
            <div className="muted">Записей admissions не найдено.</div>
          ) : (
            <div className="stack">
              {admissions.map((adm) => (
                <div key={adm.id} className="panel stack" style={{ background: "var(--bg)" }}>
                  <div className="row-between">
                    <div>
                      <strong>
                        {adm.repo_name} / {adm.branch_name}
                      </strong>
                      <div className="muted">
                        commit: <code>{adm.commit_sha.slice(0, 10)}</code> | spec: <code>{adm.spec_id}</code> | sha:{" "}
                        <code>{adm.spec_sha256.slice(0, 12)}</code> | актор: {adm.actor_id}
                      </div>
                    </div>
                    <div className="row">
                      <span className={adm.checks_passed ? "badge badge-ok" : "badge badge-danger"}>
                        {adm.checks_passed ? "PASS" : "FAIL"}
                      </span>
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={() => setExpandedAdm((cur) => (cur === adm.id ? "" : adm.id))}
                      >
                        {expandedAdm === adm.id ? "Скрыть шаги" : `Шаги (${adm.checks?.length ?? 0})`}
                      </button>
                    </div>
                  </div>

                  {expandedAdm === adm.id && adm.checks && (
                    <table className="data-table">
                      <thead>
                        <tr>
                          <th>Шаг</th>
                          <th>Статус</th>
                          <th>Код возврата</th>
                          <th>Длительность</th>
                        </tr>
                      </thead>
                      <tbody>
                        {adm.checks.map((ch) => (
                          <tr key={ch.name}>
                            <td>
                              <code>{ch.name}</code>
                            </td>
                            <td>
                              <span className={ch.passed ? "badge badge-ok" : "badge badge-danger"}>
                                {ch.passed ? "PASS" : "FAIL"}
                              </span>
                            </td>
                            <td>{ch.exit_code}</td>
                            <td>{ch.duration_ms} ms</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {tab === "audit" && (
        <div className="panel stack">
          <div className="panel-header">
            <h2>Очищенная телеметрия аудита хуков</h2>
            <div className="row">
              <select value={auditDecision} onChange={(e) => setAuditDecision(e.target.value)}>
                <option value="">Все решения</option>
                <option value="allow">allow</option>
                <option value="deny">deny</option>
                <option value="warn">warn</option>
              </select>
              <input
                value={auditSession}
                onChange={(e) => setAuditSession(e.target.value)}
                placeholder="Фильтр по session_id..."
              />
              <button type="button" className="btn btn-sm" onClick={() => void loadAudit()}>
                Обновить
              </button>
            </div>
          </div>

          {auditEvents.length === 0 ? (
            <div className="muted">Записей аудита не найдено.</div>
          ) : (
            <table className="data-table">
              <thead>
                <tr>
                  <th>Время</th>
                  <th>Актор / Агент</th>
                  <th>Фаза / Хук</th>
                  <th>Решение</th>
                  <th>Путь / Хеш</th>
                </tr>
              </thead>
              <tbody>
                {auditEvents.map((ev, idx) => (
                  <tr key={`${ev.occurred_at}-${ev.session_id}-${idx}`}>
                    <td className="muted">{new Date(ev.occurred_at).toLocaleString("ru-RU")}</td>
                    <td>
                      {ev.actor_id} <span className="muted">({ev.agent_kind})</span>
                    </td>
                    <td>
                      <code>{ev.phase}</code> / <code>{ev.hook_event}</code>
                      {ev.tool_name && <div className="muted">{ev.tool_name}</div>}
                    </td>
                    <td>
                      <span
                        className={
                          ev.decision === "deny"
                            ? "badge badge-danger"
                            : ev.decision === "warn"
                              ? "badge badge-warn"
                              : "badge badge-ok"
                        }
                      >
                        {ev.decision}
                      </span>
                      {ev.reason && <div className="muted">{ev.reason}</div>}
                    </td>
                    <td>
                      {ev.file_path && <div><code>{ev.file_path}</code></div>}
                      {ev.file_sha256 && <div className="muted">file: {ev.file_sha256.slice(0, 12)}</div>}
                      {ev.command_sha256 && <div className="muted">cmd: {ev.command_sha256.slice(0, 12)}</div>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}

      {tab === "ownership" && (
        <div className="stack">
          <div className="panel stack">
            <div className="panel-header">
              <h2>Владение каноническими URI ({ownership.length})</h2>
              <button type="button" className="btn btn-sm" onClick={() => void loadOwnership()}>
                Обновить
              </button>
            </div>
            {ownership.length === 0 ? (
              <div className="muted">Записей владения URI пока нет.</div>
            ) : (
              <table className="data-table">
                <thead>
                  <tr>
                    <th>URI</th>
                    <th>Владелец (source / external_key)</th>
                    <th>Поколение</th>
                    <th>Статус публикации</th>
                  </tr>
                </thead>
                <tbody>
                  {ownership.map((rec) => (
                    <tr key={rec.viking_uri}>
                      <td>
                        <code>{rec.viking_uri}</code>
                      </td>
                      <td>
                        <code>{rec.source_id}</code> / <code>{rec.external_key}</code>
                      </td>
                      <td>
                        {rec.confirmed_generation} / {rec.desired_generation}
                      </td>
                      <td>
                        <span
                          className={
                            rec.publication_status === "confirmed"
                              ? "badge badge-ok"
                              : rec.publication_status === "degraded"
                                ? "badge badge-danger"
                                : "badge badge-warn"
                          }
                        >
                          {rec.publication_status}
                        </span>
                        {rec.last_error && <div className="muted">{rec.last_error}</div>}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>

          <div className="panel stack">
            <div className="panel-header">
              <h3>Конфликты владения URI ({conflicts.length})</h3>
            </div>
            {conflicts.length === 0 ? (
              <div className="muted">Конфликтов владения URI нет.</div>
            ) : (
              <table className="data-table">
                <thead>
                  <tr>
                    <th>URI</th>
                    <th>Текущий владелец</th>
                    <th>Претендент</th>
                    <th>Причина</th>
                  </tr>
                </thead>
                <tbody>
                  {conflicts.map((c) => (
                    <tr key={c.id}>
                      <td>
                        <code>{c.viking_uri}</code>
                      </td>
                      <td>
                        <code>{c.owner_source_id}</code> ({c.owner_external_key})
                      </td>
                      <td>
                        <code>{c.claimant_source_id}</code> ({c.claimant_external_key})
                      </td>
                      <td>{c.reason}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>

          {isAdmin ? (
            <form className="panel stack" onSubmit={handleTransferOwnership}>
              <div className="panel-header">
                <h3>Административная передача владения URI</h3>
              </div>
              <div className="grid-2">
                <label className="field">
                  <span>Канонический URI (`viking://resources/...`) *</span>
                  <input required value={transferURI} onChange={(e) => setTransferURI(e.target.value)} />
                </label>
                <label className="field">
                  <span>ID нового источника (`new_source_id`) *</span>
                  <input required value={transferSourceId} onChange={(e) => setTransferSourceId(e.target.value)} />
                </label>
                <label className="field">
                  <span>Внешний ключ (`new_external_key`) *</span>
                  <input required value={transferExtKey} onChange={(e) => setTransferExtKey(e.target.value)} />
                </label>
                <label className="field">
                  <span>ID материала (`new_material_id`) *</span>
                  <input required value={transferMaterialId} onChange={(e) => setTransferMaterialId(e.target.value)} />
                </label>
              </div>
              <label className="field">
                <span>Ключ идемпотентности (`transition_key`, необязательно)</span>
                <input value={transferTransitionKey} onChange={(e) => setTransferTransitionKey(e.target.value)} />
              </label>
              <div>
                <button type="submit" className="btn btn-primary" disabled={transferBusy}>
                  {transferBusy ? "Передача..." : "Передать владение URI"}
                </button>
              </div>
            </form>
          ) : (
            <div className="panel muted">Передача владения каноническим URI доступна только роли `admin`.</div>
          )}
        </div>
      )}
    </div>
  );
}
