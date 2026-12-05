import { type FormEvent, useCallback, useEffect, useMemo, useState } from "react";
import { ApiError, type ControlPlaneClient } from "../api/client";
import type {
  MeProfile,
  ProposalKind,
  ProposalRecord,
  ProposalStatus,
  SourceRecord,
  SpecRecord,
  Task,
} from "../api/types";
import { CopyButton } from "../components/CopyButton";
import { IconAlert, IconPlus, IconRefresh } from "../components/Icons";
import { MarkdownView } from "../components/MarkdownView";
import { ShaConfirmModal } from "../components/ShaConfirmModal";
import type { ToastKind } from "../components/ToastStack";

export interface SpecFocusSeed {
  slug: string;
  nonce: number;
}

export interface ProposalDraftSeed {
  taskId: string;
  specId: string;
  nonce: number;
}

interface GovernancePageProps {
  client: ControlPlaneClient;
  me: MeProfile;
  refreshSignal: number;
  focusSpec?: SpecFocusSeed | null;
  proposalSeed?: ProposalDraftSeed | null;
  onConsumeFocusSpec?: () => void;
  onConsumeProposalSeed?: () => void;
  onNotify?: (kind: ToastKind, text: string) => void;
}

type GovTab = "specs" | "proposals" | "sources";

type ModalAction =
  | { type: "approve_spec"; spec: SpecRecord }
  | { type: "approve_proposal"; proposal: ProposalRecord }
  | { type: "reject_proposal"; proposal: ProposalRecord };

export function GovernancePage({
  client,
  me,
  refreshSignal,
  focusSpec,
  proposalSeed,
  onConsumeFocusSpec,
  onConsumeProposalSeed,
  onNotify,
}: GovernancePageProps) {
  const isAdmin = me.role === "admin";
  const canWrite = me.role === "admin" || me.role === "member";

  const [tab, setTab] = useState<GovTab>("proposals");
  const [error, setError] = useState<string | null>(null);

  // Спецификации
  const [specs, setSpecs] = useState<SpecRecord[]>([]);
  const [selectedSpecSlug, setSelectedSpecSlug] = useState("");
  const [selectedSpecDetail, setSelectedSpecDetail] = useState<SpecRecord | null>(null);

  // Предложения
  const [proposalFilter, setProposalFilter] = useState<ProposalStatus | "all">("pending");
  const [proposals, setProposals] = useState<ProposalRecord[]>([]);
  const [pendingTotal, setPendingTotal] = useState(0);
  const [selectedProposalId, setSelectedProposalId] = useState("");
  const [tasks, setTasks] = useState<Task[]>([]);

  // Создание предложения (черновик сохраняется при ошибке 422)
  const [showNewProposal, setShowNewProposal] = useState(false);
  const [editorTab, setEditorTab] = useState<"edit" | "preview">("edit");
  const [propKind, setPropKind] = useState<ProposalKind>("decision");
  const [propTitle, setPropTitle] = useState("");
  const [propBody, setPropBody] = useState("");
  const [propSpecId, setPropSpecId] = useState("");
  const [propTaskId, setPropTaskId] = useState("");
  const [propSubmitError, setPropSubmitError] = useState<string | null>(null);
  const [propSubmitting, setPropSubmitting] = useState(false);

  // Источники
  const [sources, setSources] = useState<SourceRecord[]>([]);
  const [syncBusy, setSyncBusy] = useState(false);
  const [confirmRepublish, setConfirmRepublish] = useState(false);

  // Модальное окно SHA-256
  const [modal, setModal] = useState<ModalAction | null>(null);
  const [modalBusy, setModalBusy] = useState(false);
  const [modalError, setModalError] = useState<string | null>(null);

  useEffect(() => {
    if (focusSpec?.slug) {
      setTab("specs");
      setSelectedSpecSlug(focusSpec.slug);
      setSelectedSpecDetail(null);
      onConsumeFocusSpec?.();
    }
  }, [focusSpec, onConsumeFocusSpec]);

  useEffect(() => {
    if (proposalSeed && canWrite) {
      setTab("proposals");
      setShowNewProposal(true);
      setEditorTab("edit");
      setPropSubmitError(null);
      setPropTaskId(proposalSeed.taskId);
      setPropSpecId(proposalSeed.specId);
      onConsumeProposalSeed?.();
    }
  }, [proposalSeed, canWrite, onConsumeProposalSeed]);

  const loadAll = useCallback(async () => {
    try {
      const pendingPromise =
        proposalFilter === "pending" ? null : client.listProposals("pending");
      const [specList, propList, pendingList, sourceList, taskList] = await Promise.all([
        client.listSpecs(),
        client.listProposals(proposalFilter),
        pendingPromise ?? Promise.resolve(null),
        client.listSources(),
        client.listTasks({ limit: 50 }),
      ]);
      setSpecs(specList);
      setProposals(propList);
      setPendingTotal(pendingList ? pendingList.length : propList.length);
      setSources(sourceList);
      setTasks(taskList);
      setSelectedSpecSlug((cur) => cur || (specList.length > 0 ? specList[0].slug : ""));
      setSelectedProposalId((cur) => cur || (propList.length > 0 ? propList[0].id : ""));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось загрузить данные governance");
    }
  }, [client, proposalFilter]);

  useEffect(() => {
    void loadAll();
  }, [loadAll, refreshSignal]);

  useEffect(() => {
    setSelectedSpecDetail(null);
    if (!selectedSpecSlug) {
      return;
    }
    let cancelled = false;
    void client
      .getSpec(selectedSpecSlug)
      .then((sp) => {
        if (!cancelled) setSelectedSpecDetail(sp);
      })
      .catch(() => {
        // fallback на элемент из списка
      });
    return () => {
      cancelled = true;
    };
  }, [client, selectedSpecSlug, refreshSignal]);

  const selectedProposal = proposals.find((p) => p.id === selectedProposalId) ?? proposals[0] ?? null;
  const activeSpec =
    (selectedSpecDetail?.slug === selectedSpecSlug ? selectedSpecDetail : null) ??
    specs.find((s) => s.slug === selectedSpecSlug) ??
    null;

  const approvedSpecsCount = useMemo(() => specs.filter((s) => s.status === "approved").length, [specs]);
  const errorSourcesCount = useMemo(() => sources.filter((s) => Boolean(s.last_error)).length, [sources]);

  const handleCreateProposal = async (e: FormEvent) => {
    e.preventDefault();
    if (!canWrite) return;
    if (!propBody.trim()) {
      setPropSubmitError("Заполните содержимое предложения перед отправкой.");
      setEditorTab("edit");
      return;
    }
    setPropSubmitting(true);
    setPropSubmitError(null);
    try {
      const created = await client.createProposal({
        kind: propKind,
        title: propTitle.trim(),
        body: propBody,
        spec_id: propSpecId || undefined,
        task_uuid: propTaskId || undefined,
      });
      setPropTitle("");
      setPropBody("");
      setEditorTab("edit");
      setShowNewProposal(false);
      onNotify?.("ok", `Предложение "${created.title}" отправлено в очередь на ревью`);
      setProposalFilter("pending");
      setSelectedProposalId(created.id);
      await loadAll();
    } catch (err) {
      if (err instanceof ApiError && err.status === 422) {
        setPropSubmitError(
          `Блокировка сканером секретов (HTTP 422): ${err.detail}. Черновик сохранен -- удалите чувствительные данные и повторите.`,
        );
      } else {
        setPropSubmitError(err instanceof Error ? err.message : "Не удалось создать предложение");
      }
    } finally {
      setPropSubmitting(false);
    }
  };

  const handleConfirmModal = async (reason: string) => {
    if (!modal || !isAdmin) return;
    setModalBusy(true);
    setModalError(null);
    setError(null);
    try {
      if (modal.type === "approve_spec") {
        const res = await client.approveSpec(
          modal.spec.slug,
          modal.spec.current_sha256,
          modal.spec.revision,
        );
        onNotify?.("ok", `Спецификация "${res.slug}" утверждена (rev #${res.revision})`);
      } else if (modal.type === "approve_proposal") {
        await client.approveProposal(modal.proposal.id, modal.proposal.blob_sha256);
        onNotify?.("ok", `Предложение "${modal.proposal.title}" утверждено и опубликовано`);
      } else if (modal.type === "reject_proposal") {
        await client.rejectProposal(modal.proposal.id, modal.proposal.blob_sha256, reason);
        onNotify?.("warn", `Предложение "${modal.proposal.title}" отклонено`);
      }
      setModal(null);
      await loadAll();
      if (modal.type === "approve_spec") {
        const refreshed = await client.getSpec(modal.spec.slug);
        setSelectedSpecDetail(refreshed);
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setModal(null);
        const msg = "Конфликт SHA-256 или ревизии (409): данные изменились на сервере. Загружена актуальная версия.";
        setError(msg);
        onNotify?.("warn", msg);
        await loadAll();
        if (modal.type === "approve_spec") {
          const refreshed = await client.getSpec(modal.spec.slug).catch(() => null);
          if (refreshed) setSelectedSpecDetail(refreshed);
        }
      } else {
        setModalError(err instanceof Error ? err.message : "Операция не выполнена");
      }
    } finally {
      setModalBusy(false);
    }
  };

  const handleSync = async (opts: { source_name?: string; republish_openviking?: boolean }) => {
    if (!canWrite) return;
    setSyncBusy(true);
    setError(null);
    try {
      const res = await client.syncSources(opts);
      const summary =
        typeof res.republished === "number" && opts.republish_openviking
          ? `перепубликовано материалов: ${res.republished}`
          : res.queued
            ? "поставлено в очередь"
            : "выполнено";
      onNotify?.("ok", `Синхронизация выполнена (${summary})`);
      setConfirmRepublish(false);
      await loadAll();
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Ошибка запуска синхронизации";
      setError(msg);
      onNotify?.("error", msg);
    } finally {
      setSyncBusy(false);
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

      <div className="grid-3">
        <div className="kpi-card">
          <span className="kpi-label">Предложения на ревью</span>
          <span className="kpi-value" style={{ color: pendingTotal > 0 ? "var(--warn)" : "var(--ok)" }}>
            {pendingTotal}
          </span>
          <span className="kpi-sub">Ожидают утверждения SHA-256 от admin</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Утвержденные спецификации</span>
          <span className="kpi-value">
            {approvedSpecsCount} / {specs.length}
          </span>
          <span className="kpi-sub">Синхронизированы из OpenSpec Git</span>
        </div>
        <div className="kpi-card">
          <span className="kpi-label">Источники знаний</span>
          <span className="kpi-value" style={{ color: errorSourcesCount > 0 ? "var(--danger)" : "var(--ok)" }}>
            {sources.length}
          </span>
          <span className="kpi-sub">
            {errorSourcesCount > 0 ? `С ошибками: ${errorSourcesCount}` : "Все источники исправны"}
          </span>
        </div>
      </div>

      <div className="subtabs">
        <button
          type="button"
          className={tab === "proposals" ? "subtab active" : "subtab"}
          onClick={() => setTab("proposals")}
        >
          <span>Предложения</span>
          <span className={pendingTotal > 0 ? "nav-counter nav-counter-warn" : "nav-counter"}>{pendingTotal}</span>
        </button>
        <button
          type="button"
          className={tab === "specs" ? "subtab active" : "subtab"}
          onClick={() => setTab("specs")}
        >
          <span>Спецификации</span>
          <span className="nav-counter">{specs.length}</span>
        </button>
        <button
          type="button"
          className={tab === "sources" ? "subtab active" : "subtab"}
          onClick={() => setTab("sources")}
        >
          <span>Источники</span>
          <span className="nav-counter">{sources.length}</span>
        </button>
      </div>

      {tab === "proposals" && (
        <div className="split-layout">
          <div className="panel stack">
            <div className="panel-header">
              <h2>Очередь предложений</h2>
              {canWrite && (
                <button
                  type="button"
                  className="btn btn-primary btn-sm"
                  onClick={() => setShowNewProposal((v) => !v)}
                >
                  <IconPlus size={14} />
                  <span>{showNewProposal ? "Скрыть" : "Предложить"}</span>
                </button>
              )}
            </div>

            {showNewProposal && canWrite && (
              <form className="panel-subtle stack" onSubmit={handleCreateProposal}>
                <div className="row-between">
                  <strong>Новое командное предложение</strong>
                  <div className="segmented" role="tablist" aria-label="Режим редактора предложения">
                    <button
                      type="button"
                      role="tab"
                      aria-selected={editorTab === "edit"}
                      className={editorTab === "edit" ? "seg-btn active" : "seg-btn"}
                      onClick={() => setEditorTab("edit")}
                    >
                      Редактор
                    </button>
                    <button
                      type="button"
                      role="tab"
                      aria-selected={editorTab === "preview"}
                      className={editorTab === "preview" ? "seg-btn active" : "seg-btn"}
                      onClick={() => setEditorTab("preview")}
                    >
                      Превью
                    </button>
                  </div>
                </div>

                <label className="field">
                  <span>Тип</span>
                  <select value={propKind} onChange={(e) => setPropKind(e.target.value as ProposalKind)}>
                    <option value="decision">decision (архитектурное решение)</option>
                    <option value="note">note (командная заметка)</option>
                    <option value="spec_delta">spec_delta (предложение по спеке)</option>
                  </select>
                </label>

                <label className="field">
                  <span>Заголовок *</span>
                  <input
                    required
                    value={propTitle}
                    onChange={(e) => setPropTitle(e.target.value)}
                    placeholder="ADR: единый формат таймаутов"
                  />
                </label>

                <div className="grid-2">
                  <label className="field">
                    <span>Спецификация</span>
                    <select value={propSpecId} onChange={(e) => setPropSpecId(e.target.value)}>
                      <option value="">Не привязана</option>
                      {specs.map((s) => (
                        <option key={s.id} value={s.id}>
                          {s.slug}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="field">
                    <span>Задача</span>
                    <select value={propTaskId} onChange={(e) => setPropTaskId(e.target.value)}>
                      <option value="">Не привязана</option>
                      {tasks.map((t) => (
                        <option key={t.id} value={t.id}>
                          {t.ticket_key ? `${t.ticket_key}: ` : ""}
                          {t.title}
                        </option>
                      ))}
                    </select>
                  </label>
                </div>

                {editorTab === "edit" ? (
                  <label className="field">
                    <span>Содержимое Markdown *</span>
                    <textarea
                      required
                      rows={5}
                      value={propBody}
                      onChange={(e) => setPropBody(e.target.value)}
                      placeholder="Текст решения (сканируется gitleaks fail-closed и маскируется на PII)..."
                    />
                  </label>
                ) : (
                  <div className="stack-sm">
                    <span className="kv-key">Безопасный предпросмотр Markdown:</span>
                    <MarkdownView content={propBody || "_Черновик пуст._"} />
                  </div>
                )}

                {propSubmitError && <div className="alert alert-error">{propSubmitError}</div>}
                <button type="submit" className="btn btn-primary" disabled={propSubmitting}>
                  {propSubmitting ? "Проверка и отправка..." : "Отправить на ревью"}
                </button>
              </form>
            )}

            <div className="segmented">
              {(["pending", "approved", "rejected", "all"] as const).map((st) => (
                <button
                  key={st}
                  type="button"
                  className={proposalFilter === st ? "seg-btn active" : "seg-btn"}
                  onClick={() => setProposalFilter(st)}
                >
                  {st}
                </button>
              ))}
            </div>

            {proposals.length === 0 ? (
              <div className="empty-state">Предложений со статусом "{proposalFilter}" нет.</div>
            ) : (
              <div className="stack-sm">
                {proposals.map((p) => (
                  <button
                    key={p.id}
                    type="button"
                    className={selectedProposal?.id === p.id ? "list-item selected" : "list-item"}
                    onClick={() => setSelectedProposalId(p.id)}
                  >
                    <div className="row-between">
                      <strong className="break-anywhere">{p.title}</strong>
                      <span
                        className={
                          p.status === "approved"
                            ? "badge badge-ok"
                            : p.status === "rejected"
                              ? "badge badge-danger"
                              : "badge badge-warn"
                        }
                      >
                        {p.status}
                      </span>
                    </div>
                    <div className="muted">
                      {p.kind} | автор: {p.author_actor_id} | SHA {p.blob_sha256.slice(0, 10)}
                    </div>
                  </button>
                ))}
              </div>
            )}
          </div>

          <div className="panel stack">
            {!selectedProposal ? (
              <div className="empty-state">Выберите предложение слева.</div>
            ) : (
              <>
                <div className="panel-header">
                  <div>
                    <h2>{selectedProposal.title}</h2>
                    <div className="muted" style={{ marginTop: "4px" }}>
                      ID: <code className="inline-code">{selectedProposal.id}</code> | Тип:{" "}
                      <code className="inline-code">{selectedProposal.kind}</code> | Статус:{" "}
                      <strong>{selectedProposal.status}</strong>
                    </div>
                  </div>
                  {selectedProposal.status === "pending" && (
                    <div className="row">
                      {isAdmin ? (
                        <>
                          <button
                            type="button"
                            className="btn btn-primary btn-sm"
                            onClick={() => {
                              setModalError(null);
                              setModal({ type: "approve_proposal", proposal: selectedProposal });
                            }}
                          >
                            Утвердить (SHA-256)
                          </button>
                          <button
                            type="button"
                            className="btn btn-danger btn-sm"
                            onClick={() => {
                              setModalError(null);
                              setModal({ type: "reject_proposal", proposal: selectedProposal });
                            }}
                          >
                            Отклонить
                          </button>
                        </>
                      ) : (
                        <span className="badge">Утверждение и отклонение доступны только роли admin</span>
                      )}
                    </div>
                  )}
                </div>

                <div className="kv-block">
                  <span className="kv-key">SHA-256 содержимого:</span>
                  <div className="sha-box">
                    <code className="sha-full">{selectedProposal.blob_sha256}</code>
                    <CopyButton value={selectedProposal.blob_sha256} title="Копировать SHA-256" />
                  </div>
                </div>
                {selectedProposal.reason && (
                  <div className="alert alert-warn">Причина отклонения: {selectedProposal.reason}</div>
                )}

                <MarkdownView content={selectedProposal.body_text} />
              </>
            )}
          </div>
        </div>
      )}

      {tab === "specs" && (
        <div className="split-layout">
          <div className="panel stack">
            <div className="panel-header">
              <h2>Спецификации OpenSpec</h2>
            </div>
            {specs.length === 0 ? (
              <div className="empty-state">Синхронизированных спецификаций пока нет.</div>
            ) : (
              <div className="stack-sm">
                {specs.map((s) => (
                  <button
                    key={s.id}
                    type="button"
                    className={selectedSpecSlug === s.slug ? "list-item selected" : "list-item"}
                    onClick={() => setSelectedSpecSlug(s.slug)}
                  >
                    <div className="row-between">
                      <strong className="break-anywhere">{s.slug}</strong>
                      <span className={s.status === "approved" ? "badge badge-ok" : "badge badge-warn"}>
                        {s.status}
                      </span>
                    </div>
                    <div className="muted">
                      ревизия #{s.revision} | SHA {s.current_sha256.slice(0, 12)}
                    </div>
                  </button>
                ))}
              </div>
            )}
          </div>

          <div className="panel stack">
            {!activeSpec ? (
              <div className="empty-state">Выберите спецификацию слева.</div>
            ) : (
              <>
                <div className="panel-header">
                  <div>
                    <h2>{activeSpec.title || activeSpec.slug}</h2>
                    <div className="muted" style={{ marginTop: "4px" }}>
                      slug: <code className="inline-code">{activeSpec.slug}</code> | ревизия{" "}
                      <code className="inline-code">#{activeSpec.revision}</code> | статус:{" "}
                      <strong>{activeSpec.status}</strong>
                    </div>
                  </div>
                  {isAdmin ? (
                    <button
                      type="button"
                      className="btn btn-primary btn-sm"
                      onClick={() => {
                        setModalError(null);
                        setModal({ type: "approve_spec", spec: activeSpec });
                      }}
                    >
                      Утвердить спецификацию (SHA-256)
                    </button>
                  ) : (
                    <span className="badge">Утверждение спецификаций доступно только роли admin</span>
                  )}
                </div>

                <div className="kv-block">
                  <span className="kv-key">Текущий SHA-256:</span>
                  <div className="sha-box">
                    <code className="sha-full">{activeSpec.current_sha256}</code>
                    <CopyButton value={activeSpec.current_sha256} title="Копировать SHA-256" />
                  </div>
                </div>
                {activeSpec.approved_sha256 && (
                  <div className="muted break-anywhere">
                    Утвержденный SHA-256: <code className="inline-code">{activeSpec.approved_sha256}</code> (
                    {activeSpec.approved_by})
                  </div>
                )}

                <MarkdownView content={activeSpec.body_text || "_Загрузка текста спецификации..._"} />
              </>
            )}
          </div>
        </div>
      )}

      {tab === "sources" && (
        <div className="panel stack">
          <div className="panel-header">
            <h2>Зарегистрированные источники Git и Confluence DC</h2>
            {canWrite && (
              <div className="row">
                <button
                  type="button"
                  className="btn btn-primary btn-sm"
                  disabled={syncBusy}
                  onClick={() => void handleSync({})}
                >
                  <IconRefresh size={13} />
                  <span>Синхронизировать все</span>
                </button>
                {!confirmRepublish ? (
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled={syncBusy}
                    onClick={() => setConfirmRepublish(true)}
                  >
                    Перепубликовать OpenViking
                  </button>
                ) : (
                  <div className="row">
                    <button
                      type="button"
                      className="btn btn-danger btn-sm"
                      disabled={syncBusy}
                      onClick={() => void handleSync({ republish_openviking: true })}
                    >
                      Подтвердить перепубликацию
                    </button>
                    <button type="button" className="btn btn-sm" onClick={() => setConfirmRepublish(false)}>
                      Отмена
                    </button>
                  </div>
                )}
              </div>
            )}
          </div>

          {sources.length === 0 ? (
            <div className="empty-state">Источники не зарегистрированы.</div>
          ) : (
            <div className="table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Имя</th>
                    <th>Тип</th>
                    <th>Последняя синхронизация</th>
                    <th>Статус / Ошибка</th>
                    {canWrite && <th>Действия</th>}
                  </tr>
                </thead>
                <tbody>
                  {sources.map((src) => (
                    <tr key={src.id}>
                      <td className="col-nowrap">
                        <strong>{src.name}</strong>
                      </td>
                      <td className="col-nowrap">
                        <code className="inline-code">{src.kind}</code>
                      </td>
                      <td className="muted col-nowrap">
                        {src.last_synced_at ? new Date(src.last_synced_at).toLocaleString("ru-RU") : "никогда"}
                      </td>
                      <td className="col-wrap">
                        {src.last_error ? (
                          <div className="error-cell">
                            <div className="row">
                              <span className="badge badge-danger">Ошибка</span>
                              <CopyButton value={src.last_error} label="Копировать" title="Копировать текст ошибки" />
                            </div>
                            <details className="error-details">
                              <summary title="Показать полный текст ошибки">{src.last_error}</summary>
                              <pre className="error-pre">{src.last_error}</pre>
                            </details>
                          </div>
                        ) : (
                          <span className="badge badge-ok">OK</span>
                        )}
                      </td>
                      {canWrite && (
                        <td className="col-nowrap">
                          <button
                            type="button"
                            className="btn btn-sm"
                            disabled={syncBusy}
                            onClick={() => void handleSync({ source_name: src.name })}
                          >
                            Синхронизировать
                          </button>
                        </td>
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}

      {modal && (
        <ShaConfirmModal
          title={
            modal.type === "approve_spec"
              ? "Подтверждение утверждения спецификации"
              : modal.type === "approve_proposal"
                ? "Подтверждение публикации предложения"
                : "Подтверждение отклонения предложения"
          }
          targetLabel={modal.type === "approve_spec" ? modal.spec.slug : modal.proposal.title}
          sha256={modal.type === "approve_spec" ? modal.spec.current_sha256 : modal.proposal.blob_sha256}
          revision={modal.type === "approve_spec" ? modal.spec.revision : undefined}
          confirmLabel={modal.type === "reject_proposal" ? "Отклонить предложение" : "Утвердить"}
          danger={modal.type === "reject_proposal"}
          requireReason={modal.type === "reject_proposal"}
          busy={modalBusy}
          error={modalError}
          onConfirm={(reason) => void handleConfirmModal(reason)}
          onCancel={() => setModal(null)}
        />
      )}
    </div>
  );
}
