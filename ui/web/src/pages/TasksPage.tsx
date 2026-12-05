import { type FormEvent, useCallback, useEffect, useRef, useState } from "react";
import { ApiError, type ControlPlaneClient } from "../api/client";
import type {
  ContextPackResponse,
  MeProfile,
  PublicActor,
  SDDPhase,
  SearchHit,
  SpecRecord,
  Task,
  TaskDetailResponse,
  TaskStatus,
} from "../api/types";
import { MarkdownView } from "../components/MarkdownView";

const STATUS_LABELS: Record<TaskStatus, string> = {
  todo: "К выполнению",
  in_progress: "В работе",
  in_review: "На ревью",
  done: "Готово",
  archived: "Архив",
};

const PHASE_LABELS: Record<SDDPhase, string> = {
  spec: "Spec",
  implement: "Implement",
  review: "Review",
};

interface TasksPageProps {
  client: ControlPlaneClient;
  me: MeProfile;
  refreshSignal: number;
  selectedTaskId: string;
  onSelectTaskId: (id: string) => void;
}

export function TasksPage({
  client,
  me,
  refreshSignal,
  selectedTaskId,
  onSelectTaskId,
}: TasksPageProps) {
  const canEdit = me.role === "admin" || me.role === "member";

  const [tasks, setTasks] = useState<Task[]>([]);
  const [actors, setActors] = useState<PublicActor[]>([]);
  const [specs, setSpecs] = useState<SpecRecord[]>([]);
  const [detail, setDetail] = useState<TaskDetailResponse | null>(null);
  const [loadingList, setLoadingList] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Фильтры списка
  const [filterStatus, setFilterStatus] = useState("");
  const [filterPhase, setFilterPhase] = useState("");
  const [filterAssignee, setFilterAssignee] = useState("");
  const [filterQuery, setFilterQuery] = useState("");

  // Создание новой задачи
  const [showCreate, setShowCreate] = useState(false);
  const [newTitle, setNewTitle] = useState("");
  const [newTicket, setNewTicket] = useState("");
  const [newDesc, setNewDesc] = useState("");
  const [newAssignee, setNewAssignee] = useState("");
  const [newSpecId, setNewSpecId] = useState("");
  const [newPhase, setNewPhase] = useState<SDDPhase>("spec");

  // Редактирование карточки
  const [editTitle, setEditTitle] = useState("");
  const [editTicket, setEditTicket] = useState("");
  const [editDesc, setEditDesc] = useState("");
  const [editStatus, setEditStatus] = useState<TaskStatus>("todo");
  const [editPhase, setEditPhase] = useState<SDDPhase>("spec");
  const [editAssignee, setEditAssignee] = useState("");
  const [editSpecId, setEditSpecId] = useState("");
  const [editPinnedURIs, setEditPinnedURIs] = useState("");
  const [dirtyForm, setDirtyForm] = useState(false);
  const [remoteUpdateNotice, setRemoteUpdateNotice] = useState(false);
  const [savingTask, setSavingTask] = useState(false);
  const detailReqSeqRef = useRef(0);
  const dirtyFormRef = useRef(false);
  dirtyFormRef.current = dirtyForm;

  // Поиск материалов для закрепления в task_material_pins
  const [pinSearchQuery, setPinSearchQuery] = useState("");
  const [pinSearchHits, setPinSearchHits] = useState<SearchHit[]>([]);
  const [pinBusy, setPinBusy] = useState(false);

  // Предпросмотр сборки context/pack
  const [packMaxBytes, setPackMaxBytes] = useState(80000);
  const [packQuery, setPackQuery] = useState("");
  const [packResult, setPackResult] = useState<ContextPackResponse | null>(null);
  const [packBusy, setPackBusy] = useState(false);
  const [expandedMaterial, setExpandedMaterial] = useState<string>("");

  const loadList = useCallback(async () => {
    setLoadingList(true);
    try {
      const [taskList, actorList, specList] = await Promise.all([
        client.listTasks({
          status: filterStatus || undefined,
          phase: filterPhase || undefined,
          assignee: filterAssignee || undefined,
          q: filterQuery.trim() || undefined,
        }),
        client.listActors(),
        client.listSpecs(),
      ]);
      setTasks(taskList);
      setActors(actorList);
      setSpecs(specList);
      if (!selectedTaskId && taskList.length > 0) {
        onSelectTaskId(taskList[0].id);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось загрузить задачи");
    } finally {
      setLoadingList(false);
    }
  }, [client, filterStatus, filterPhase, filterAssignee, filterQuery, selectedTaskId, onSelectTaskId]);

  const loadDetail = useCallback(
    async (taskId: string, opts: { preserveFormIfDirty?: boolean } = {}) => {
      if (!taskId) {
        setDetail(null);
        return;
      }
      const reqId = ++detailReqSeqRef.current;
      try {
        const res = await client.getTask(taskId);
        if (reqId !== detailReqSeqRef.current) return;
        if (opts.preserveFormIfDirty && dirtyFormRef.current) {
          setDetail((prev) => {
            if (!prev) return res;
            if (res.task.revision !== prev.task.revision) {
              setRemoteUpdateNotice(true);
            }
            return {
              ...res,
              // Сохраняем прежнюю ревизию карточки, чтобы при сохранении сработал честный 409 Conflict.
              task: { ...res.task, revision: prev.task.revision },
            };
          });
          return;
        }
        setDetail(res);
        setEditTitle(res.task.title);
        setEditTicket(res.task.ticket_key ?? "");
        setEditDesc(res.task.description ?? "");
        setEditStatus(res.task.status);
        setEditPhase(res.task.phase);
        setEditAssignee(res.task.assignee_actor_id ?? "");
        setEditSpecId(res.task.spec_id ?? "");
        setEditPinnedURIs((res.task.pinned_uris ?? []).join("\n"));
        setDirtyForm(false);
        setRemoteUpdateNotice(false);
      } catch (err) {
        if (reqId === detailReqSeqRef.current) {
          setError(err instanceof Error ? err.message : "Не удалось загрузить карточку задачи");
        }
      }
    },
    [client],
  );

  useEffect(() => {
    void loadList();
  }, [loadList, refreshSignal]);

  useEffect(() => {
    setPackResult(null);
    setDirtyForm(false);
    setRemoteUpdateNotice(false);
    if (selectedTaskId) {
      void loadDetail(selectedTaskId);
    } else {
      setDetail(null);
    }
  }, [selectedTaskId, loadDetail]);

  useEffect(() => {
    if (refreshSignal > 0 && selectedTaskId) {
      void loadDetail(selectedTaskId, { preserveFormIfDirty: true });
    }
  }, [refreshSignal, selectedTaskId, loadDetail]);

  const handleCreateTask = async (e: FormEvent) => {
    e.preventDefault();
    if (!canEdit) return;
    setError(null);
    setNotice(null);
    try {
      const created = await client.createTask({
        title: newTitle.trim(),
        ticket_key: newTicket.trim() || undefined,
        description: newDesc,
        phase: newPhase,
        assignee_actor_id: newAssignee || undefined,
        spec_id: newSpecId || undefined,
      });
      setNewTitle("");
      setNewTicket("");
      setNewDesc("");
      setShowCreate(false);
      setNotice(`Задача «${created.title}» создана`);
      await loadList();
      onSelectTaskId(created.id);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Ошибка создания задачи");
    }
  };

  const handleSaveTask = async (e: FormEvent) => {
    e.preventDefault();
    if (!canEdit || !detail) return;
    setSavingTask(true);
    setError(null);
    setNotice(null);
    const uris = editPinnedURIs
      .split("\n")
      .map((s) => s.trim())
      .filter(Boolean);
    try {
      const updated = await client.patchTask(detail.task.id, {
        expected_revision: detail.task.revision,
        title: editTitle.trim(),
        ticket_key: editTicket.trim(),
        description: editDesc,
        status: editStatus,
        phase: editPhase,
        assignee_actor_id: editAssignee,
        spec_id: editSpecId,
        pinned_uris: uris,
      });
      setNotice(`Сохранено (ревизия #${updated.revision})`);
      setDirtyForm(false);
      setRemoteUpdateNotice(false);
      await Promise.all([loadList(), loadDetail(updated.id)]);
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setError("Конфликт версий (409): задача была изменена другим участником. Загружена актуальная версия.");
        await loadDetail(detail.task.id);
      } else {
        setError(err instanceof Error ? err.message : "Ошибка сохранения задачи");
      }
    } finally {
      setSavingTask(false);
    }
  };

  const handleSearchMaterialsForPin = async () => {
    if (!pinSearchQuery.trim()) return;
    try {
      const hits = await client.searchContext(pinSearchQuery.trim(), "all", 10);
      setPinSearchHits(hits);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Ошибка поиска материалов");
    }
  };

  const handlePinMaterial = async (materialId: string, expectedSha: string, nextSha: string) => {
    if (!canEdit || !detail) return;
    setPinBusy(true);
    setError(null);
    try {
      await client.setTaskPin(detail.task.id, materialId, expectedSha, nextSha);
      setNotice(nextSha ? "Материал закреплен за задачей" : "Материал откреплен от задачи");
      await Promise.all([loadList(), loadDetail(detail.task.id)]);
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setError("Конфликт версии материала или пина (409). Обновите карточку и повторите.");
        await loadDetail(detail.task.id);
      } else {
        setError(err instanceof Error ? err.message : "Ошибка обновления пина");
      }
    } finally {
      setPinBusy(false);
    }
  };

  const handleAssemblePack = async () => {
    if (!detail) return;
    setPackBusy(true);
    setError(null);
    try {
      const res = await client.assembleContextPack({
        task_id: detail.task.id,
        query: packQuery.trim() || undefined,
        max_bytes: packMaxBytes,
      });
      setPackResult(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Ошибка сборки context/pack");
    } finally {
      setPackBusy(false);
    }
  };

  return (
    <div className="stack">
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-ok">{notice}</div>}

      <div className="split-layout">
        <div className="panel stack">
          <div className="panel-header">
            <h2>Задачи команды ({tasks.length})</h2>
            {canEdit && (
              <button type="button" className="btn btn-primary btn-sm" onClick={() => setShowCreate((v) => !v)}>
                {showCreate ? "Скрыть форму" : "+ Новая задача"}
              </button>
            )}
          </div>

          {showCreate && canEdit && (
            <form className="panel stack" style={{ background: "var(--bg)" }} onSubmit={handleCreateTask}>
              <label className="field">
                <span>Заголовок *</span>
                <input
                  required
                  value={newTitle}
                  onChange={(e) => setNewTitle(e.target.value)}
                  placeholder="Например: Реализовать интеграцию с БКИ"
                />
              </label>
              <div className="grid-2">
                <label className="field">
                  <span>Ключ тикета</span>
                  <input value={newTicket} onChange={(e) => setNewTicket(e.target.value)} placeholder="RISKINT-169" />
                </label>
                <label className="field">
                  <span>Фаза SDD</span>
                  <select value={newPhase} onChange={(e) => setNewPhase(e.target.value as SDDPhase)}>
                    <option value="spec">Spec</option>
                    <option value="implement">Implement</option>
                    <option value="review">Review</option>
                  </select>
                </label>
              </div>
              <div className="grid-2">
                <label className="field">
                  <span>Исполнитель</span>
                  <select value={newAssignee} onChange={(e) => setNewAssignee(e.target.value)}>
                    <option value="">Не назначен</option>
                    {actors.map((a) => (
                      <option key={a.id} value={a.id}>
                        {a.name} ({a.id})
                      </option>
                    ))}
                  </select>
                </label>
                <label className="field">
                  <span>Спецификация</span>
                  <select value={newSpecId} onChange={(e) => setNewSpecId(e.target.value)}>
                    <option value="">Без спеки</option>
                    {specs.map((s) => (
                      <option key={s.id} value={s.id}>
                        {s.slug}
                      </option>
                    ))}
                  </select>
                </label>
              </div>
              <label className="field">
                <span>Описание</span>
                <textarea rows={2} value={newDesc} onChange={(e) => setNewDesc(e.target.value)} />
              </label>
              <button type="submit" className="btn btn-primary">
                Создать задачу
              </button>
            </form>
          )}

          <div className="stack">
            <input
              value={filterQuery}
              onChange={(e) => setFilterQuery(e.target.value)}
              placeholder="Поиск по тикету, названию, описанию..."
            />
            <div className="grid-3">
              <select value={filterStatus} onChange={(e) => setFilterStatus(e.target.value)}>
                <option value="">Все статусы</option>
                {Object.entries(STATUS_LABELS).map(([k, label]) => (
                  <option key={k} value={k}>
                    {label}
                  </option>
                ))}
              </select>
              <select value={filterPhase} onChange={(e) => setFilterPhase(e.target.value)}>
                <option value="">Все фазы</option>
                {Object.entries(PHASE_LABELS).map(([k, label]) => (
                  <option key={k} value={k}>
                    {label}
                  </option>
                ))}
              </select>
              <select value={filterAssignee} onChange={(e) => setFilterAssignee(e.target.value)}>
                <option value="">Все исполнители</option>
                {actors.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
              </select>
            </div>
          </div>

          {loadingList && tasks.length === 0 ? (
            <div className="muted">Загрузка списка задач...</div>
          ) : tasks.length === 0 ? (
            <div className="muted">Задачи не найдены. Создайте первую задачу команды.</div>
          ) : (
            <div className="stack">
              {tasks.map((t) => (
                <button
                  key={t.id}
                  type="button"
                  className={t.id === selectedTaskId ? "list-item selected" : "list-item"}
                  onClick={() => onSelectTaskId(t.id)}
                >
                  <div className="row-between">
                    <strong>{t.title}</strong>
                    <span className="badge">{STATUS_LABELS[t.status] ?? t.status}</span>
                  </div>
                  <div className="row">
                    {t.ticket_key && <span className="badge badge-accent">{t.ticket_key}</span>}
                    <span className="badge">фаза: {PHASE_LABELS[t.phase] ?? t.phase}</span>
                    {t.spec_slug && <span className="badge">spec: {t.spec_slug}</span>}
                  </div>
                  <div className="muted">
                    Исполнитель: {t.assignee_actor_id || "не назначен"} | пины: {t.pins_count} | предложения:{" "}
                    {t.proposals_count} | rev #{t.revision}
                  </div>
                </button>
              ))}
            </div>
          )}
        </div>

        <div className="stack">
          {!detail ? (
            <div className="panel muted">Выберите задачу слева, чтобы открыть карточку, пины и сборку контекста.</div>
          ) : (
            <>
              <form className="panel stack" onSubmit={handleSaveTask}>
                <div className="panel-header">
                  <div>
                    <h2>{detail.task.title}</h2>
                    <div className="muted">
                      UUID: <code>{detail.task.id}</code> | Ревизия: <code>#{detail.task.revision}</code> | Автор:{" "}
                      {detail.task.created_by}
                    </div>
                  </div>
                  {canEdit && (
                    <button type="submit" className="btn btn-primary" disabled={savingTask}>
                      {savingTask ? "Сохранение..." : "Сохранить карточку"}
                    </button>
                  )}
                </div>

                {remoteUpdateNotice && (
                  <div className="alert alert-warn row-between">
                    <span>Карточка задачи обновлена другим участником. Несохраненные правки оставлены в форме.</span>
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={() => void loadDetail(detail.task.id)}
                    >
                      Загрузить актуальную версию
                    </button>
                  </div>
                )}

                <div className="grid-2">
                  <label className="field">
                    <span>Заголовок</span>
                    <input
                      value={editTitle}
                      onChange={(e) => {
                        setEditTitle(e.target.value);
                        setDirtyForm(true);
                      }}
                      disabled={!canEdit}
                    />
                  </label>
                  <label className="field">
                    <span>Ключ тикета</span>
                    <input
                      value={editTicket}
                      onChange={(e) => {
                        setEditTicket(e.target.value);
                        setDirtyForm(true);
                      }}
                      disabled={!canEdit}
                    />
                  </label>
                </div>

                <div className="grid-3">
                  <label className="field">
                    <span>Статус</span>
                    <select
                      value={editStatus}
                      onChange={(e) => {
                        setEditStatus(e.target.value as TaskStatus);
                        setDirtyForm(true);
                      }}
                      disabled={!canEdit}
                    >
                      {Object.entries(STATUS_LABELS).map(([k, label]) => (
                        <option key={k} value={k}>
                          {label}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="field">
                    <span>Фаза SDD</span>
                    <select
                      value={editPhase}
                      onChange={(e) => {
                        setEditPhase(e.target.value as SDDPhase);
                        setDirtyForm(true);
                      }}
                      disabled={!canEdit}
                    >
                      {Object.entries(PHASE_LABELS).map(([k, label]) => (
                        <option key={k} value={k}>
                          {label}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="field">
                    <span>Исполнитель</span>
                    <select
                      value={editAssignee}
                      onChange={(e) => {
                        setEditAssignee(e.target.value);
                        setDirtyForm(true);
                      }}
                      disabled={!canEdit}
                    >
                      <option value="">Не назначен</option>
                      {actors.map((a) => (
                        <option key={a.id} value={a.id}>
                          {a.name} ({a.id})
                        </option>
                      ))}
                    </select>
                  </label>
                </div>

                <label className="field">
                  <span>Связанная спецификация</span>
                  <select
                    value={editSpecId}
                    onChange={(e) => {
                      setEditSpecId(e.target.value);
                      setDirtyForm(true);
                    }}
                    disabled={!canEdit}
                  >
                    <option value="">Без привязанной спецификации</option>
                    {specs.map((s) => (
                      <option key={s.id} value={s.id}>
                        {s.slug} ({s.status}, rev #{s.revision})
                      </option>
                    ))}
                  </select>
                </label>

                <label className="field">
                  <span>Описание задачи</span>
                  <textarea
                    rows={3}
                    value={editDesc}
                    onChange={(e) => {
                      setEditDesc(e.target.value);
                      setDirtyForm(true);
                    }}
                    disabled={!canEdit}
                  />
                </label>

                <label className="field">
                  <span>Закрепленные URI OpenViking (по одному на строку, только viking://resources/...)</span>
                  <textarea
                    rows={2}
                    value={editPinnedURIs}
                    onChange={(e) => {
                      setEditPinnedURIs(e.target.value);
                      setDirtyForm(true);
                    }}
                    placeholder="viking://resources/specs/auth/spec.md"
                    disabled={!canEdit}
                  />
                </label>
              </form>

              <div className="panel stack">
                <div className="panel-header">
                  <h3>Закрепленные материалы задачи ({detail.pins.length})</h3>
                </div>

                {detail.pins.length === 0 ? (
                  <div className="muted">Пока нет закрепленных материалов (`task_material_pins`).</div>
                ) : (
                  <table className="data-table">
                    <thead>
                      <tr>
                        <th>Материал</th>
                        <th>URI</th>
                        <th>Статус версии</th>
                        {canEdit && <th>Действия</th>}
                      </tr>
                    </thead>
                    <tbody>
                      {detail.pins.map((pin) => (
                        <tr key={pin.material_id}>
                          <td>
                            <strong>{pin.title || pin.material_id}</strong>
                            <div className="muted">{pin.zone}</div>
                          </td>
                          <td>
                            <code>{pin.viking_uri || pin.material_id}</code>
                          </td>
                          <td>
                            {pin.outdated ? (
                              <span className="badge badge-warn">Устарел</span>
                            ) : (
                              <span className="badge badge-ok">Актуален</span>
                            )}
                            <div className="muted">
                              <code>{pin.pinned_sha256.slice(0, 12)}</code>
                            </div>
                          </td>
                          {canEdit && (
                            <td>
                              <div className="row">
                                {pin.outdated && (
                                  <button
                                    type="button"
                                    className="btn btn-sm btn-primary"
                                    disabled={pinBusy}
                                    onClick={() =>
                                      void handlePinMaterial(pin.material_id, pin.pinned_sha256, pin.latest_sha256)
                                    }
                                  >
                                    Обновить SHA
                                  </button>
                                )}
                                <button
                                  type="button"
                                  className="btn btn-sm"
                                  disabled={pinBusy}
                                  onClick={() => void handlePinMaterial(pin.material_id, pin.pinned_sha256, "")}
                                >
                                  Открепить
                                </button>
                              </div>
                            </td>
                          )}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}

                {canEdit && (
                  <div className="stack">
                    <div className="row">
                      <input
                        style={{ flex: 1 }}
                        value={pinSearchQuery}
                        onChange={(e) => setPinSearchQuery(e.target.value)}
                        placeholder="Найти материал для закрепления (тикет, заголовок, термин)..."
                      />
                      <button type="button" className="btn" onClick={() => void handleSearchMaterialsForPin()}>
                        Найти
                      </button>
                    </div>
                    {pinSearchHits.length > 0 && (
                      <div className="stack">
                        {pinSearchHits.map((hit) => (
                          <div key={hit.material_id} className="row-between panel" style={{ padding: "8px 10px" }}>
                            <div>
                              <strong>{hit.title}</strong>
                              <div className="muted">
                                <code>{hit.viking_uri}</code> ({hit.zone})
                              </div>
                            </div>
                            <button
                              type="button"
                              className="btn btn-sm btn-primary"
                              disabled={pinBusy}
                              onClick={() => void handlePinMaterial(hit.material_id, "", hit.blob_sha256)}
                            >
                              Закрепить
                            </button>
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                )}
              </div>

              <div className="panel stack">
                <div className="panel-header">
                  <h3>Интерактивный пакет контекста (`POST /api/v1/context/pack`)</h3>
                  <button
                    type="button"
                    className="btn btn-primary btn-sm"
                    disabled={packBusy}
                    onClick={() => void handleAssemblePack()}
                  >
                    {packBusy ? "Сборка..." : "Собрать пакет контекста"}
                  </button>
                </div>

                <div className="grid-2">
                  <label className="field">
                    <span>Дополнительный поисковый запрос (необязательно)</span>
                    <input
                      value={packQuery}
                      onChange={(e) => setPackQuery(e.target.value)}
                      placeholder="По умолчанию используется ключ тикета и название задачи"
                    />
                  </label>
                  <label className="field">
                    <span>Бюджет размера (`max_bytes`)</span>
                    <input
                      type="number"
                      min={1024}
                      max={400000}
                      step={4096}
                      value={packMaxBytes}
                      onChange={(e) => setPackMaxBytes(Number(e.target.value) || 80000)}
                    />
                  </label>
                </div>

                {packResult && (
                  <div className="stack">
                    <div className="row">
                      <span className="badge badge-accent">
                        Бюджет: {packResult.total_bytes} / {packMaxBytes} байт
                      </span>
                      <span className={packResult.semantic_used ? "badge badge-ok" : "badge badge-warn"}>
                        OpenViking semantic: {packResult.semantic_used ? "да" : "нет (FTS/pins)"}
                      </span>
                      {packResult.spec && <span className="badge">Спека: {packResult.spec.slug}</span>}
                    </div>
                    {packResult.materials.length === 0 ? (
                      <div className="muted">Пакет контекста пуст для текущих параметров.</div>
                    ) : (
                      packResult.materials.map((m) => (
                        <div key={m.viking_uri} className="panel stack" style={{ background: "var(--bg)" }}>
                          <div className="row-between">
                            <div>
                              <strong>{m.title}</strong>
                              <div className="muted">
                                <code>{m.viking_uri}</code> ({new TextEncoder().encode(m.body_text).length} байт)
                              </div>
                            </div>
                            <div className="row">
                              <span className="badge badge-accent">{m.reason}</span>
                              <button
                                type="button"
                                className="btn btn-sm"
                                onClick={() =>
                                  setExpandedMaterial((cur) => (cur === m.viking_uri ? "" : m.viking_uri))
                                }
                              >
                                {expandedMaterial === m.viking_uri ? "Свернуть" : "Просмотр"}
                              </button>
                            </div>
                          </div>
                          {expandedMaterial === m.viking_uri && <MarkdownView content={m.body_text} />}
                        </div>
                      ))
                    )}
                  </div>
                )}
              </div>

              <div className="grid-2">
                <div className="panel stack">
                  <div className="panel-header">
                    <h3>Связанные предложения ({detail.proposals.length})</h3>
                  </div>
                  {detail.proposals.length === 0 ? (
                    <div className="muted">Нет предложений, привязанных к этой задаче.</div>
                  ) : (
                    detail.proposals.map((p) => (
                      <div key={p.id} className="row-between">
                        <span>{p.title}</span>
                        <span className="badge">{p.status}</span>
                      </div>
                    ))
                  )}
                </div>

                <div className="panel stack">
                  <div className="panel-header">
                    <h3>Допуски по спеке ({detail.admissions.length})</h3>
                  </div>
                  {detail.admissions.length === 0 ? (
                    <div className="muted">Нет записей admissions для привязанной спецификации.</div>
                  ) : (
                    detail.admissions.slice(0, 6).map((a) => (
                      <div key={a.id} className="row-between">
                        <span>
                          <code>{a.commit_sha.slice(0, 8)}</code> ({a.branch_name})
                        </span>
                        <span className={a.checks_passed ? "badge badge-ok" : "badge badge-danger"}>
                          {a.checks_passed ? "PASS" : "FAIL"}
                        </span>
                      </div>
                    ))
                  )}
                </div>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}
