import { type FormEvent, useCallback, useEffect, useMemo, useState } from "react";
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
import { CopyButton } from "../components/CopyButton";
import { IconAlert, IconRefresh } from "../components/Icons";
import type { ToastKind } from "../components/ToastStack";
import { type EventCategory, filterStreamEvents } from "../utils/uiHelpers";

interface MonitoringPageProps {
  client: ControlPlaneClient;
  me: MeProfile;
  sseState: SSEConnectionState;
  sseError?: string;
  ssePaused?: boolean;
  sseBufferedCount?: number;
  onTogglePauseSSE?: () => void;
  onClearEvents?: () => void;
  events: StreamEventEnvelope[];
  refreshSignal: number;
  onNotify?: (kind: ToastKind, text: string) => void;
}

type MonTab = "events" | "admissions" | "audit" | "ownership";

export function MonitoringPage({
  client,
  me,
  sseState,
  sseError,
  ssePaused = false,
  sseBufferedCount = 0,
  onTogglePauseSSE,
  onClearEvents,
  events,
  refreshSignal,
  onNotify,
}: MonitoringPageProps) {
  const isAdmin = me.role === "admin";
  const [tab, setTab] = useState<MonTab>("events");
  const [eventCategory, setEventCategory] = useState<EventCategory>("all");
  const [error, setError] = useState<string | null>(null);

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
      setError(err instanceof Error ? err.message : "Не удалось загрузить допуски");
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
    const t = setTimeout(() => {
      void loadAdmissions();
    }, 250);
    return () => clearTimeout(t);
  }, [loadAdmissions, refreshSignal]);

  useEffect(() => {
    const t = setTimeout(() => {
      void loadAudit();
    }, 250);
    return () => clearTimeout(t);
  }, [loadAudit, refreshSignal]);

  useEffect(() => {
    void loadOwnership();
  }, [loadOwnership, refreshSignal]);

  const filteredEvents = useMemo(
    () => filterStreamEvents(events, eventCategory),
    [events, eventCategory],
  );

  const passedAdmissionsCount = useMemo(
    () => admissions.filter((a) => a.checks_passed).length,
    [admissions],
  );
  const denyAuditCount = useMemo(
    () => auditEvents.filter((e) => e.decision === "deny").length,
    [auditEvents],
  );

  const handleTransferOwnership = async (e: FormEvent) => {
    e.preventDefault();
    if (!isAdmin) return;
    setTransferBusy(true);
    setError(null);
    try {
      const res = await client.transferOwnership({
        viking_uri: transferURI.trim(),
        new_source_id: transferSourceId.trim(),
        new_external_key: transferExtKey.trim(),
        new_material_id: transferMaterialId.trim(),
        transition_key: transferTransitionKey.trim() || undefined,
      });
      onNotify?.("ok", `Владение URI ${res.ownership.viking_uri} передано источнику ${res.ownership.source_id}`);
      setTransferTransitionKey("");
      await loadOwnership();
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Ошибка передачи владения URI";
      setError(msg);
      onNotify?.("error", msg);
    } finally {
      setTransferBusy(false);
    }
  };

  return (
    <div className="stack">
      {error && (
        <div className="alert alert-error">
          <IconAlert size={16} />
          <span>{error}</span>
        </div>
      )}

      <div className="grid-4">
        <div className="kpi-card">
          <span className="kpi-label">Поток SSE (recovery.v1)</span>
          <span
            className="kpi-value"
            style={{
              color:
                sseState === "connected"
                  ? "var(--ok)"
                  : sseState === "reconnecting"
                    ? "var(--warn)"
                    : "var(--danger)",
            }}
          >
            {events.length}
          </span>
          <span className="kpi-sub">
            Статус: {sseState}
            {ssePaused ? " (пауза)" : ""}
          </span>
        </div>

        <div className="kpi-card">
          <span className="kpi-label">Stop-gate допуски</span>
          <span className="kpi-value">
            {passedAdmissionsCount} / {admissions.length}
          </span>
          <span className="kpi-sub">Успешных проверок</span>
        </div>

        <div className="kpi-card">
          <span className="kpi-label">Отказы хуков (deny)</span>
          <span className="kpi-value" style={{ color: denyAuditCount > 0 ? "var(--warn)" : "var(--ok)" }}>
            {denyAuditCount}
          </span>
          <span className="kpi-sub">Из {auditEvents.length} событий аудита</span>
        </div>

        <div className="kpi-card">
          <span className="kpi-label">Конфликты владения URI</span>
          <span className="kpi-value" style={{ color: conflicts.length > 0 ? "var(--danger)" : "var(--ok)" }}>
            {conflicts.length}
          </span>
          <span className="kpi-sub">Владельцев URI: {ownership.length}</span>
        </div>
      </div>

      <div className="subtabs">
        <button
          type="button"
          className={tab === "events" ? "subtab active" : "subtab"}
          onClick={() => setTab("events")}
        >
          <span>Живая лента SSE</span>
          <span className="nav-counter">{events.length}</span>
        </button>
        <button
          type="button"
          className={tab === "admissions" ? "subtab active" : "subtab"}
          onClick={() => setTab("admissions")}
        >
          <span>Допуски (admissions)</span>
          <span className="nav-counter">{admissions.length}</span>
        </button>
        <button
          type="button"
          className={tab === "audit" ? "subtab active" : "subtab"}
          onClick={() => setTab("audit")}
        >
          <span>Аудит хуков</span>
          <span className="nav-counter">{auditEvents.length}</span>
        </button>
        <button
          type="button"
          className={tab === "ownership" ? "subtab active" : "subtab"}
          onClick={() => setTab("ownership")}
        >
          <span>Владение URI</span>
          <span className={conflicts.length > 0 ? "nav-counter nav-counter-warn" : "nav-counter"}>
            {ownership.length}
          </span>
        </button>
      </div>

      {tab === "events" && (
        <div className="panel stack">
          <div className="panel-header">
            <div>
              <h2>Поток событий в реальном времени</h2>
              {sseError && <div className="muted">Последняя ошибка: {sseError}</div>}
            </div>
            <div className="row">
              <div className="segmented" role="tablist" aria-label="Фильтр категорий SSE">
                {(
                  [
                    { id: "all", label: "Все" },
                    { id: "task", label: "Задачи" },
                    { id: "spec", label: "Спеки" },
                    { id: "proposal", label: "Предложения" },
                    { id: "context", label: "Контекст" },
                    { id: "admission", label: "Допуски" },
                  ] as const
                ).map((c) => (
                  <button
                    key={c.id}
                    type="button"
                    role="tab"
                    aria-selected={eventCategory === c.id}
                    className={eventCategory === c.id ? "seg-btn active" : "seg-btn"}
                    onClick={() => setEventCategory(c.id)}
                  >
                    {c.label}
                  </button>
                ))}
              </div>
              {onTogglePauseSSE && (
                <button type="button" className="btn btn-sm" onClick={onTogglePauseSSE}>
                  {ssePaused
                    ? sseBufferedCount > 0
                      ? `Возобновить (+${sseBufferedCount})`
                      : "Возобновить"
                    : "Пауза"}
                </button>
              )}
              {onClearEvents && (
                <button type="button" className="btn btn-sm" onClick={onClearEvents}>
                  Очистить
                </button>
              )}
            </div>
          </div>

          {ssePaused && (
            <div className="alert alert-warn">
              Лента событий на паузе.
              {sseBufferedCount > 0
                ? ` В буфере ожидают ${sseBufferedCount} событий -- нажмите "Возобновить", чтобы показать их.`
                : " Новые события будут накоплены в буфере до возобновления."}
            </div>
          )}

          {filteredEvents.length === 0 ? (
            <div className="empty-state">
              {events.length === 0
                ? "Ожидание событий в потоке..."
                : "Нет событий выбранной категории."}
            </div>
          ) : (
            <div className="table-wrap">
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
                  {filteredEvents.map((ev, idx) => (
                    <tr key={`${ev.epoch ?? ""}-${ev.seq}-${ev.kind}-${idx}`}>
                      <td className="col-nowrap">
                        <code className="inline-code">#{ev.seq}</code>
                      </td>
                      <td className="col-nowrap">
                        <span className="badge badge-accent">{ev.kind}</span>
                      </td>
                      <td className="col-wrap">
                        <code className="inline-code">{ev.entity_id}</code>
                      </td>
                      <td className="col-wrap">{ev.summary}</td>
                      <td className="muted col-nowrap">
                        {ev.created_at ? new Date(ev.created_at).toLocaleTimeString("ru-RU") : ""}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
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
                <IconRefresh size={13} />
                <span>Обновить</span>
              </button>
            </div>
          </div>

          {admissions.length === 0 ? (
            <div className="empty-state">Записей admissions не найдено.</div>
          ) : (
            <div className="stack">
              {admissions.map((adm) => (
                <div key={adm.id} className="panel-subtle stack-sm">
                  <div className="row-between">
                    <div className="break-anywhere">
                      <strong>
                        {adm.repo_name} / {adm.branch_name}
                      </strong>
                      <div className="muted row" style={{ marginTop: "4px" }}>
                        <span>commit: {adm.commit_sha.slice(0, 10)}</span>
                        <CopyButton value={adm.commit_sha} title="Копировать commit SHA" />
                        <span>spec: {adm.spec_id}</span>
                        <span>актор: {adm.actor_id}</span>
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
                    <div className="stack-sm">
                      <div className="table-wrap">
                        <table className="data-table">
                          <thead>
                            <tr>
                              <th>Шаг</th>
                              <th>Статус</th>
                              <th>Код</th>
                              <th>Длительность</th>
                            </tr>
                          </thead>
                          <tbody>
                            {adm.checks.map((ch, idx) => (
                              <tr key={`${ch.name}-${idx}`}>
                                <td>
                                  <code className="inline-code">{ch.name}</code>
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
                      </div>
                      {adm.checks
                        .filter((ch) => Boolean(ch.output))
                        .map((ch, idx) => (
                          <div key={`out-${ch.name}-${idx}`} className="stack-sm">
                            <span className="kv-key">Вывод шага {ch.name}:</span>
                            <pre style={{ margin: 0, maxHeight: "180px", overflow: "auto" }}>{ch.output}</pre>
                          </div>
                        ))}
                    </div>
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
                <IconRefresh size={13} />
                <span>Обновить</span>
              </button>
            </div>
          </div>

          {auditEvents.length === 0 ? (
            <div className="empty-state">Записей аудита не найдено.</div>
          ) : (
            <div className="table-wrap">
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
                      <td className="muted col-nowrap">{new Date(ev.occurred_at).toLocaleString("ru-RU")}</td>
                      <td className="col-nowrap">
                        {ev.actor_id} <span className="muted">({ev.agent_kind})</span>
                      </td>
                      <td className="col-nowrap">
                        <code className="inline-code">{ev.phase}</code> /{" "}
                        <code className="inline-code">{ev.hook_event}</code>
                        {ev.tool_name && <div className="muted">{ev.tool_name}</div>}
                      </td>
                      <td className="col-wrap">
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
                      <td className="col-wrap">
                        {ev.file_path && (
                          <div>
                            <code className="inline-code">{ev.file_path}</code>
                          </div>
                        )}
                        {ev.file_sha256 && <div className="muted">file: {ev.file_sha256.slice(0, 12)}</div>}
                        {ev.command_sha256 && <div className="muted">cmd: {ev.command_sha256.slice(0, 12)}</div>}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}

      {tab === "ownership" && (
        <div className="stack">
          <div className="panel stack">
            <div className="panel-header">
              <h2>Владение каноническими URI ({ownership.length})</h2>
              <button type="button" className="btn btn-sm" onClick={() => void loadOwnership()}>
                <IconRefresh size={13} />
                <span>Обновить</span>
              </button>
            </div>
            {ownership.length === 0 ? (
              <div className="empty-state">Записей владения URI пока нет.</div>
            ) : (
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>URI</th>
                      <th>Владелец (источник / ключ)</th>
                      <th>Поколение</th>
                      <th>Статус публикации</th>
                    </tr>
                  </thead>
                  <tbody>
                    {ownership.map((rec) => (
                      <tr key={rec.viking_uri}>
                        <td className="col-wrap">
                          <code className="inline-code">{rec.viking_uri}</code>
                        </td>
                        <td className="col-wrap">
                          <code className="inline-code">{rec.source_id}</code> /{" "}
                          <code className="inline-code">{rec.external_key}</code>
                        </td>
                        <td className="col-nowrap">
                          {rec.confirmed_generation} / {rec.desired_generation}
                        </td>
                        <td className="col-wrap">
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
                          {rec.last_error && (
                            <details className="error-details" style={{ marginTop: "6px" }}>
                              <summary title="Показать текст ошибки">{rec.last_error}</summary>
                              <pre className="error-pre">{rec.last_error}</pre>
                            </details>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>

          <div className="panel stack">
            <div className="panel-header">
              <h3>Конфликты владения URI ({conflicts.length})</h3>
            </div>
            {conflicts.length === 0 ? (
              <div className="muted">Конфликтов владения URI нет.</div>
            ) : (
              <div className="table-wrap">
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
                        <td className="col-wrap">
                          <code className="inline-code">{c.viking_uri}</code>
                        </td>
                        <td className="col-wrap">
                          <code className="inline-code">{c.owner_source_id}</code> ({c.owner_external_key})
                        </td>
                        <td className="col-wrap">
                          <code className="inline-code">{c.claimant_source_id}</code> ({c.claimant_external_key})
                        </td>
                        <td className="col-wrap">{c.reason}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>

          {isAdmin ? (
            <form className="panel stack" onSubmit={handleTransferOwnership}>
              <div className="panel-header">
                <h3>Административная передача владения URI</h3>
              </div>
              <div className="grid-2">
                <label className="field">
                  <span>Канонический URI (viking://resources/...) *</span>
                  <input required value={transferURI} onChange={(e) => setTransferURI(e.target.value)} />
                </label>
                <label className="field">
                  <span>ID нового источника (new_source_id) *</span>
                  <input required value={transferSourceId} onChange={(e) => setTransferSourceId(e.target.value)} />
                </label>
                <label className="field">
                  <span>Внешний ключ (new_external_key) *</span>
                  <input required value={transferExtKey} onChange={(e) => setTransferExtKey(e.target.value)} />
                </label>
                <label className="field">
                  <span>ID материала (new_material_id) *</span>
                  <input required value={transferMaterialId} onChange={(e) => setTransferMaterialId(e.target.value)} />
                </label>
              </div>
              <label className="field">
                <span>Ключ идемпотентности (transition_key, необязательно)</span>
                <input
                  value={transferTransitionKey}
                  onChange={(e) => setTransferTransitionKey(e.target.value)}
                />
              </label>
              <div>
                <button type="submit" className="btn btn-primary" disabled={transferBusy}>
                  {transferBusy ? "Передача..." : "Передать владение URI"}
                </button>
              </div>
            </form>
          ) : (
            <div className="panel muted">Передача владения каноническим URI доступна только роли admin.</div>
          )}
        </div>
      )}
    </div>
  );
}
