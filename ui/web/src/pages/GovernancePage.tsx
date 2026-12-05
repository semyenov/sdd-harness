import { type FormEvent, useCallback, useEffect, useState } from "react";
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
import { MarkdownView } from "../components/MarkdownView";
import { ShaConfirmModal } from "../components/ShaConfirmModal";

interface GovernancePageProps {
  client: ControlPlaneClient;
  me: MeProfile;
  refreshSignal: number;
}

type GovTab = "specs" | "proposals" | "sources";

type ModalAction =
  | { type: "approve_spec"; spec: SpecRecord }
  | { type: "approve_proposal"; proposal: ProposalRecord }
  | { type: "reject_proposal"; proposal: ProposalRecord };

export function GovernancePage({ client, me, refreshSignal }: GovernancePageProps) {
  const isAdmin = me.role === "admin";
  const canWrite = me.role === "admin" || me.role === "member";

  const [tab, setTab] = useState<GovTab>("proposals");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Спецификации
  const [specs, setSpecs] = useState<SpecRecord[]>([]);
  const [selectedSpecSlug, setSelectedSpecSlug] = useState("");
  const [selectedSpecDetail, setSelectedSpecDetail] = useState<SpecRecord | null>(null);

  // Предложения
  const [proposalFilter, setProposalFilter] = useState<ProposalStatus | "all">("pending");
  const [proposals, setProposals] = useState<ProposalRecord[]>([]);
  const [selectedProposalId, setSelectedProposalId] = useState("");
  const [tasks, setTasks] = useState<Task[]>([]);

  // Создание предложения (черновик сохраняется при ошибке 422)
  const [showNewProposal, setShowNewProposal] = useState(false);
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

  const loadAll = useCallback(async () => {
    try {
      const [specList, propList, sourceList, taskList] = await Promise.all([
        client.listSpecs(),
        client.listProposals(proposalFilter),
        client.listSources(),
        client.listTasks({ limit: 50 }),
      ]);
      setSpecs(specList);
      setProposals(propList);
      setSources(sourceList);
      setTasks(taskList);
      if (!selectedSpecSlug && specList.length > 0) {
        setSelectedSpecSlug(specList[0].slug);
      }
      if (!selectedProposalId && propList.length > 0) {
        setSelectedProposalId(propList[0].id);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось загрузить данные governance");
    }
  }, [client, proposalFilter, selectedSpecSlug, selectedProposalId]);

  useEffect(() => {
    void loadAll();
  }, [loadAll, refreshSignal]);

  useEffect(() => {
    if (!selectedSpecSlug) {
      setSelectedSpecDetail(null);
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
  const activeSpec = selectedSpecDetail ?? specs.find((s) => s.slug === selectedSpecSlug) ?? null;

  const handleCreateProposal = async (e: FormEvent) => {
    e.preventDefault();
    if (!canWrite) return;
    setPropSubmitting(true);
    setPropSubmitError(null);
    setNotice(null);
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
      setShowNewProposal(false);
      setNotice(`Предложение «${created.title}» отправлено в очередь pending`);
      setProposalFilter("pending");
      setSelectedProposalId(created.id);
      await loadAll();
    } catch (err) {
      if (err instanceof ApiError && err.status === 422) {
        // Fail-closed: черновик propTitle / propBody намеренно сохраняется.
        setPropSubmitError(
          `Блокировка сканером секретов (HTTP 422): ${err.detail}. Удалите чувствительные данные из черновика и повторите.`,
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
    setNotice(null);
    try {
      if (modal.type === "approve_spec") {
        const res = await client.approveSpec(
          modal.spec.slug,
          modal.spec.current_sha256,
          modal.spec.revision,
        );
        setNotice(`Спецификация «${res.slug}» утверждена (rev #${res.revision})`);
      } else if (modal.type === "approve_proposal") {
        await client.approveProposal(modal.proposal.id, modal.proposal.blob_sha256);
        setNotice(`Предложение «${modal.proposal.title}» утверждено и опубликовано в viking://resources/team/`);
      } else if (modal.type === "reject_proposal") {
        await client.rejectProposal(modal.proposal.id, modal.proposal.blob_sha256, reason);
        setNotice(`Предложение «${modal.proposal.title}» отклонено`);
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
        setError("Конфликт SHA-256 или ревизии (409 Conflict): данные изменились на сервере. Загружена актуальная версия.");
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
    setNotice(null);
    try {
      const res = await client.syncSources(opts);
      const summary =
        typeof res.republished === "number" && opts.republish_openviking
          ? `перепубликовано материалов: ${res.republished}`
          : res.queued
            ? "поставлено в очередь"
            : "выполнено";
      setNotice(`Синхронизация выполнена (${summary})`);
      setConfirmRepublish(false);
      await loadAll();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Ошибка запуска синхронизации");
    } finally {
      setSyncBusy(false);
    }
  };

  return (
    <div className="stack">
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-ok">{notice}</div>}

      <div className="subtabs">
        <button
          type="button"
          className={tab === "proposals" ? "nav-tab active" : "nav-tab"}
          onClick={() => setTab("proposals")}
        >
          Предложения ({proposals.length})
        </button>
        <button
          type="button"
          className={tab === "specs" ? "nav-tab active" : "nav-tab"}
          onClick={() => setTab("specs")}
        >
          Спецификации ({specs.length})
        </button>
        <button
          type="button"
          className={tab === "sources" ? "nav-tab active" : "nav-tab"}
          onClick={() => setTab("sources")}
        >
          Источники ({sources.length})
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
                  {showNewProposal ? "Скрыть форму" : "+ Предложить"}
                </button>
              )}
            </div>

            {showNewProposal && canWrite && (
              <form className="panel stack" style={{ background: "var(--bg)" }} onSubmit={handleCreateProposal}>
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
                {propSubmitError && <div className="alert alert-error">{propSubmitError}</div>}
                <button type="submit" className="btn btn-primary" disabled={propSubmitting}>
                  {propSubmitting ? "Проверка и отправка..." : "Отправить в pending"}
                </button>
              </form>
            )}

            <div className="row">
              {(["pending", "approved", "rejected", "all"] as const).map((st) => (
                <button
                  key={st}
                  type="button"
                  className={proposalFilter === st ? "btn btn-primary btn-sm" : "btn btn-sm"}
                  onClick={() => setProposalFilter(st)}
                >
                  {st}
                </button>
              ))}
            </div>

            {proposals.length === 0 ? (
              <div className="muted">Предложений со статусом «{proposalFilter}» нет.</div>
            ) : (
              <div className="stack">
                {proposals.map((p) => (
                  <button
                    key={p.id}
                    type="button"
                    className={selectedProposal?.id === p.id ? "list-item selected" : "list-item"}
                    onClick={() => setSelectedProposalId(p.id)}
                  >
                    <div className="row-between">
                      <strong>{p.title}</strong>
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
                      {p.kind} | автор: {p.author_actor_id} | sha: <code>{p.blob_sha256.slice(0, 10)}</code>
                    </div>
                  </button>
                ))}
              </div>
            )}
          </div>

          <div className="panel stack">
            {!selectedProposal ? (
              <div className="muted">Выберите предложение слева.</div>
            ) : (
              <>
                <div className="panel-header">
                  <div>
                    <h2>{selectedProposal.title}</h2>
                    <div className="muted">
                      ID: <code>{selectedProposal.id}</code> | Тип: <code>{selectedProposal.kind}</code> | Статус:{" "}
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
                  <code className="sha-full">{selectedProposal.blob_sha256}</code>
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
              <div className="muted">Синхронизированных спецификаций пока нет.</div>
            ) : (
              <div className="stack">
                {specs.map((s) => (
                  <button
                    key={s.id}
                    type="button"
                    className={selectedSpecSlug === s.slug ? "list-item selected" : "list-item"}
                    onClick={() => setSelectedSpecSlug(s.slug)}
                  >
                    <div className="row-between">
                      <strong>{s.slug}</strong>
                      <span className={s.status === "approved" ? "badge badge-ok" : "badge badge-warn"}>
                        {s.status}
                      </span>
                    </div>
                    <div className="muted">
                      rev #{s.revision} | sha: <code>{s.current_sha256.slice(0, 12)}</code>
                    </div>
                  </button>
                ))}
              </div>
            )}
          </div>

          <div className="panel stack">
            {!activeSpec ? (
              <div className="muted">Выберите спецификацию слева.</div>
            ) : (
              <>
                <div className="panel-header">
                  <div>
                    <h2>{activeSpec.title || activeSpec.slug}</h2>
                    <div className="muted">
                      slug: <code>{activeSpec.slug}</code> | rev <code>#{activeSpec.revision}</code> | статус:{" "}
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
                  <code className="sha-full">{activeSpec.current_sha256}</code>
                </div>
                {activeSpec.approved_sha256 && (
                  <div className="muted">
                    Утвержденный SHA-256: <code>{activeSpec.approved_sha256}</code> ({activeSpec.approved_by})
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
                  Синхронизировать все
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
            <div className="muted">Источники не зарегистрированы.</div>
          ) : (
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
                    <td>
                      <strong>{src.name}</strong>
                    </td>
                    <td>
                      <code>{src.kind}</code>
                    </td>
                    <td className="muted">{src.last_synced_at ? new Date(src.last_synced_at).toLocaleString("ru-RU") : "никогда"}</td>
                    <td>
                      {src.last_error ? (
                        <span className="badge badge-danger">{src.last_error}</span>
                      ) : (
                        <span className="badge badge-ok">OK</span>
                      )}
                    </td>
                    {canWrite && (
                      <td>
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
