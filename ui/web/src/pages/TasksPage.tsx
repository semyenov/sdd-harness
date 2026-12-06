import { type FormEvent, useCallback, useEffect, useMemo, useRef, useState } from "react";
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
import { CopyButton } from "../components/CopyButton";
import { IconAlert, IconKanban, IconList, IconPlus, IconSearch } from "../components/Icons";
import { MarkdownView } from "../components/MarkdownView";
import type { ToastKind } from "../components/ToastStack";
import { formatBytes } from "../utils/contextTree";
import { computePackBreakdown, groupTasksByKanban, KANBAN_COLUMNS } from "../utils/uiHelpers";

const STATUS_LABELS: Record<TaskStatus, string> = {
  todo: "К выполнению",
  in_progress: "В работе",
  in_review: "На ревью",
  done: "Готово",
  archived: "Архив",
};

const PHASE_STEPS: Array<{ id: SDDPhase; label: string }> = [
  { id: "spec", label: "Spec" },
  { id: "implement", label: "Implement" },
  { id: "review", label: "Review" },
];

const REASON_LABELS: Record<string, string> = {
  pinned: "Закреплено",
  team_decision: "Решение команды",
  fts: "Точный / FTS",
  semantic: "Семантика OpenViking",
};

interface TasksPageProps {
  client: ControlPlaneClient;
  me: MeProfile;
  refreshSignal: number;
  selectedTaskId: string;
  onSelectTaskId: (id: string) => void;
  onOpenMaterial?: (uri: string) => void;
  onOpenSpec?: (slug: string) => void;
  onCreateProposalForTask?: (taskId: string, specId?: string) => void;
  onNotify?: (kind: ToastKind, text: string) => void;
}

export function TasksPage({
  client,
  me,
  refreshSignal,
  selectedTaskId,
  onSelectTaskId,
  onOpenMaterial,
  onOpenSpec,
  onCreateProposalForTask,
  onNotify,
}: TasksPageProps) {
  const canEdit = me.role === "admin" || me.role === "member";

  const [viewMode, setViewMode] = useState<"list" | "kanban">("list");
  const [tasks, setTasks] = useState<Task[]>([]);
  const [actors, setActors] = useState<PublicActor[]>([]);
  const [specs, setSpecs] = useState<SpecRecord[]>([]);
  const [detail, setDetail] = useState<TaskDetailResponse | null>(null);
  const [loadingList, setLoadingList] = useState(true);
  const [listError, setListError] = useState<{ filters: string; message: string } | null>(null);
  const [loadedFilters, setLoadedFilters] = useState("");
  const [error, setError] = useState<string | null>(null);

  // Фильтры списка
  const [filterStatus, setFilterStatus] = useState("");
  const [filterPhase, setFilterPhase] = useState("");
  const [filterAssignee, setFilterAssignee] = useState("");
  const [filterQuery, setFilterQuery] = useState("");

  const queueRef = useRef<HTMLDivElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const returnToTask = useRef("");
  const mine = filterAssignee === me.id;
  const reviewing = filterPhase === "review" && !filterStatus;
  const working = filterStatus === "in_progress" && !filterPhase;

  useEffect(() => {
    if (selectedTaskId) {
      closeRef.current?.focus({ preventScroll: true });
    } else if (returnToTask.current) {
      const row = Array.from(queueRef.current?.querySelectorAll<HTMLElement>("[data-task-id]") ?? [])
        .find(element => element.dataset.taskId === returnToTask.current);
      (row ?? queueRef.current)?.focus({ preventScroll: true });
      returnToTask.current = "";
    }
  }, [selectedTaskId]);

  const filters = useMemo(() => ({
    status: filterStatus || undefined,
    phase: filterPhase || undefined,
    assignee: filterAssignee || undefined,
    q: filterQuery.trim() || undefined,
  }), [filterStatus, filterPhase, filterAssignee, filterQuery]);
  const currentFilters = useRef(filters);
  currentFilters.current = filters;
  const filterKey = JSON.stringify(filters);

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
  const [quickPatchBusy, setQuickPatchBusy] = useState(false);
  const listReqSeqRef = useRef(0);
  const detailReqSeqRef = useRef(0);
  const selectedTaskIdRef = useRef(selectedTaskId);
  selectedTaskIdRef.current = selectedTaskId;
  const detailRef = useRef<TaskDetailResponse | null>(null);
  detailRef.current = detail;
  const dirtyFormRef = useRef(false);
  dirtyFormRef.current = dirtyForm;
  const lastRefreshSignalRef = useRef(refreshSignal);

  // Поиск материалов для закрепления в task_material_pins
  const [pinSearchQuery, setPinSearchQuery] = useState("");
  const [pinSearchHits, setPinSearchHits] = useState<SearchHit[]>([]);
  const [pinBusy, setPinBusy] = useState(false);

  // Предпросмотр сборки context/pack
  const [packMaxBytesInput, setPackMaxBytesInput] = useState("80000");
  const [packQuery, setPackQuery] = useState("");
  const [packResult, setPackResult] = useState<ContextPackResponse | null>(null);
  const [assembledMaxBytes, setAssembledMaxBytes] = useState(80000);
  const [packBusy, setPackBusy] = useState(false);
  const [expandedMaterial, setExpandedMaterial] = useState<string>("");

  const loadList = useCallback(async () => {
    const requestedFilters = currentFilters.current;
    const reqId = ++listReqSeqRef.current;
    setLoadingList(true);
    setListError(null);
    try {
      const [taskList, actorList, specList] = await Promise.all([
        client.listTasks(requestedFilters),
        client.listActors(),
        client.listSpecs(),
      ]);
      if (reqId !== listReqSeqRef.current) return;
      setLoadedFilters(JSON.stringify(requestedFilters));
      setTasks(taskList);
      setActors(actorList);
      setSpecs(specList);
    } catch (err) {
      if (reqId === listReqSeqRef.current) {
        setListError({
          filters: JSON.stringify(requestedFilters),
          message: err instanceof Error ? err.message : "Не удалось загрузить задачи",
        });
      }
    } finally {
      if (reqId === listReqSeqRef.current) {
        setLoadingList(false);
      }
    }
  }, [client]);

  const loadDetail = useCallback(
    async (taskId: string, opts: { preserveFormIfDirty?: boolean; acceptServerRevision?: boolean } = {}) => {
      if (taskId !== selectedTaskIdRef.current) return;
      const reqId = ++detailReqSeqRef.current;
      try {
        const res = await client.getTask(taskId);
        if (reqId !== detailReqSeqRef.current || selectedTaskIdRef.current !== taskId) return;
        if (opts.preserveFormIfDirty && dirtyFormRef.current) {
          const prev = detailRef.current;
          if (prev && prev.task.id === res.task.id) {
            if (!opts.acceptServerRevision && res.task.revision !== prev.task.revision) {
              setRemoteUpdateNotice(true);
            }
            setDetail({
              ...res,
              task: {
                ...res.task,
                revision: opts.acceptServerRevision ? res.task.revision : prev.task.revision,
              },
            });
            return;
          }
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
        if (reqId === detailReqSeqRef.current && selectedTaskIdRef.current === taskId) {
          setError(err instanceof Error ? err.message : "Не удалось загрузить карточку задачи");
        }
      }
    },
    [client],
  );

  useEffect(() => {
    const delay = filterQuery.trim() ? 200 : 0;
    const t = setTimeout(() => {
      void loadList();
    }, delay);
    return () => {
      clearTimeout(t);
      listReqSeqRef.current++;
    };
  }, [loadList, refreshSignal, filterKey, filterQuery]);

  useEffect(() => {
    setPackResult(null);
    dirtyFormRef.current = false;
    setDirtyForm(false);
    setRemoteUpdateNotice(false);
    setError(null);
    if (selectedTaskId) {
      void loadDetail(selectedTaskId);
    } else {
      setDetail(null);
    }
    return () => { detailReqSeqRef.current++; };
  }, [selectedTaskId, loadDetail]);

  useEffect(() => {
    if (refreshSignal !== lastRefreshSignalRef.current) {
      lastRefreshSignalRef.current = refreshSignal;
      if (refreshSignal > 0 && selectedTaskIdRef.current) {
        void loadDetail(selectedTaskIdRef.current, { preserveFormIfDirty: true });
      }
    }
  }, [refreshSignal, loadDetail]);

  const handleCreateTask = async (e: FormEvent) => {
    e.preventDefault();
    if (!canEdit) return;
    setError(null);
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
      onNotify?.("ok", `Задача "${created.title}" создана`);
      await loadList();
      onSelectTaskId(created.id);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Ошибка создания задачи";
      setError(msg);
      onNotify?.("error", msg);
    }
  };

  const handleQuickPatch = async (
    task: Task,
    patch: { status?: TaskStatus; phase?: SDDPhase },
    successText: string,
  ) => {
    if (!canEdit || quickPatchBusy) return;
    setQuickPatchBusy(true);
    setError(null);
    try {
      const updated = await client.patchTask(task.id, {
        expected_revision: task.revision,
        ...patch,
      });
      if (selectedTaskIdRef.current === updated.id) {
        if (patch.status) setEditStatus(updated.status);
        if (patch.phase) setEditPhase(updated.phase);
      }
      onNotify?.("ok", successText);
      await Promise.all([
        loadList(),
        selectedTaskIdRef.current === updated.id
          ? loadDetail(updated.id, { preserveFormIfDirty: true, acceptServerRevision: true })
          : Promise.resolve(),
      ]);
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        const msg = "Конфликт версий (409): задача изменена другим участником. Данные обновлены.";
        setError(msg);
        onNotify?.("warn", msg);
        await Promise.all([
          loadList(),
          selectedTaskIdRef.current === task.id
            ? loadDetail(task.id, { preserveFormIfDirty: true })
            : Promise.resolve(),
        ]);
      } else {
        const msg = err instanceof Error ? err.message : "Ошибка обновления задачи";
        setError(msg);
        onNotify?.("error", msg);
      }
    } finally {
      setQuickPatchBusy(false);
    }
  };

  const handleSaveTask = async (e: FormEvent) => {
    e.preventDefault();
    if (!canEdit || !detail) return;
    setSavingTask(true);
    setError(null);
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
      onNotify?.("ok", `Карточка сохранена (ревизия #${updated.revision})`);
      if (selectedTaskIdRef.current === updated.id) {
        setDirtyForm(false);
        setRemoteUpdateNotice(false);
      }
      await Promise.all([loadList(), loadDetail(updated.id)]);
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        const msg = "Конфликт версий (409): задача изменена другим участником. Загружена актуальная версия.";
        setError(msg);
        onNotify?.("warn", msg);
        await loadDetail(detail.task.id);
      } else {
        const msg = err instanceof Error ? err.message : "Ошибка сохранения задачи";
        setError(msg);
        onNotify?.("error", msg);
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
      onNotify?.("ok", nextSha ? "Материал закреплен за задачей" : "Материал откреплен от задачи");
      await Promise.all([
        loadList(),
        loadDetail(detail.task.id, { preserveFormIfDirty: true, acceptServerRevision: true }),
      ]);
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        const msg = "Конфликт версии материала или пина (409). Карточка обновлена.";
        setError(msg);
        onNotify?.("warn", msg);
        await loadDetail(detail.task.id, { preserveFormIfDirty: true });
      } else {
        const msg = err instanceof Error ? err.message : "Ошибка обновления пина";
        setError(msg);
        onNotify?.("error", msg);
      }
    } finally {
      setPinBusy(false);
    }
  };

  const handleAssemblePack = async () => {
    if (!detail) return;
    const parsedMax = Number.parseInt(packMaxBytesInput, 10);
    const effectiveMax = Number.isFinite(parsedMax) && parsedMax >= 1024 ? Math.min(parsedMax, 400000) : 80000;
    setPackMaxBytesInput(String(effectiveMax));
    setPackBusy(true);
    setError(null);
    try {
      const res = await client.assembleContextPack({
        task_id: detail.task.id,
        query: packQuery.trim() || undefined,
        max_bytes: effectiveMax,
      });
      if (selectedTaskIdRef.current !== detail.task.id) return;
      setAssembledMaxBytes(effectiveMax);
      setPackResult(res);
      onNotify?.("ok", `Пакет контекста собран: ${res.materials.length} материалов (${formatBytes(res.total_bytes)})`);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Ошибка сборки пакета контекста";
      setError(msg);
      onNotify?.("error", msg);
    } finally {
      setPackBusy(false);
    }
  };

  const packBreakdown = useMemo(
    () => computePackBreakdown(packResult, assembledMaxBytes),
    [packResult, assembledMaxBytes],
  );

  const kanbanData = useMemo(() => groupTasksByKanban(tasks), [tasks]);

  const activePhaseIndex = detail
    ? PHASE_STEPS.findIndex((s) => s.id === detail.task.phase)
    : 0;

  const taskDetailView = detail?.task.id !== selectedTaskId || !detail ? (
    <div className="panel empty-state">
      {error || "Загрузка карточки..."}
    </div>
  ) : (
    <div className="stack">
      <section className="panel stack">
        <div className="panel-header">
          <div>
            <div className="row" style={{ marginBottom: "4px" }}>
              {detail.task.ticket_key && <span className="badge badge-accent">{detail.task.ticket_key}</span>}
              <span className="badge">{STATUS_LABELS[detail.task.status] ?? detail.task.status}</span>
              <span className="badge">ревизия #{detail.task.revision}</span>
            </div>
            <h2>{detail.task.title}</h2>
            <div className="muted" style={{ marginTop: "4px" }}>
              Автор: {detail.task.created_by} | UUID: <code className="inline-code">{detail.task.id}</code>
            </div>
          </div>

          <div className="row">
            <div className="phase-stepper" role="group" aria-label="SDD-фаза задачи">
              {PHASE_STEPS.map((step, idx) => (
                <button
                  key={step.id}
                  type="button"
                  disabled={!canEdit || quickPatchBusy}
                  aria-current={detail.task.phase === step.id ? "step" : undefined}
                  className={
                    detail.task.phase === step.id
                      ? "phase-step active"
                      : idx < activePhaseIndex
                        ? "phase-step done"
                        : "phase-step"
                  }
                  onClick={() => {
                    if (detail.task.phase !== step.id) {
                      void handleQuickPatch(
                        detail.task,
                        { phase: step.id },
                        `Фаза SDD переключена на ${step.label}`,
                      );
                    }
                  }}
                >
                  {step.label}
                </button>
              ))}
            </div>

            {detail.task.spec_slug && onOpenSpec && (
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => onOpenSpec(detail.task.spec_slug!)}
              >
                Спека: {detail.task.spec_slug}
              </button>
            )}
            {canEdit && onCreateProposalForTask && (
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => onCreateProposalForTask(detail.task.id, detail.task.spec_id)}
              >
                Предложить решение
              </button>
            )}
            {canEdit && (
              <button type="submit" form="task-edit" className="btn btn-primary btn-sm" disabled={savingTask}>
                {savingTask ? "Сохранение..." : "Сохранить"}
              </button>
            )}
          </div>
        </div>

        {remoteUpdateNotice && (
          <div className="alert alert-warn row-between">
            <span>Карточка задачи обновлена другим участником. Несохраненные правки оставлены в форме.</span>
            <button type="button" className="btn btn-sm" onClick={() => void loadDetail(detail.task.id)}>
              Загрузить актуальную версию
            </button>
          </div>
        )}

      </section>

      <div className="panel stack">
        <div className="panel-header">
          <h3>Закрепленные материалы задачи ({detail.pins.length})</h3>
        </div>

        {detail.pins.length === 0 ? (
          <div className="empty-state">Пока нет закрепленных материалов.</div>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Материал</th>
                  <th>URI</th>
                  <th>Версия</th>
                  {canEdit && <th>Действия</th>}
                </tr>
              </thead>
              <tbody>
                {detail.pins.map((pin) => (
                  <tr key={pin.material_id}>
                    <td className="col-wrap">
                      {onOpenMaterial && pin.viking_uri?.startsWith("viking://resources/") ? (
                        <button className="btn btn-sm" type="button" onClick={() => onOpenMaterial(pin.viking_uri!)}>
                          {pin.title || pin.material_id}
                          {pin.outdated && " (открыть текущую версию)"}
                        </button>
                      ) : <strong>{pin.title || pin.material_id}</strong>}
                      <div className="muted">{pin.zone}</div>
                    </td>
                    <td className="col-wrap">
                      <code className="inline-code">{pin.viking_uri || pin.material_id}</code>
                    </td>
                    <td className="col-nowrap">
                      {pin.outdated ? (
                        <span className="badge badge-warn">Устарел</span>
                      ) : (
                        <span className="badge badge-ok">Актуален</span>
                      )}
                      <div className="muted">{pin.pinned_sha256.slice(0, 12)}</div>
                    </td>
                    {canEdit && (
                      <td className="col-nowrap">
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
          </div>
        )}

        {canEdit && (
          <div className="stack">
            <div className="row">
              <input
                style={{ flex: 1, minWidth: "200px" }}
                value={pinSearchQuery}
                onChange={(e) => setPinSearchQuery(e.target.value)}
                placeholder="Найти материал для закрепления (тикет, заголовок, термин)..."
              />
              <button type="button" className="btn" onClick={() => void handleSearchMaterialsForPin()}>
                <IconSearch size={14} />
                <span>Найти</span>
              </button>
            </div>
            {pinSearchHits.length > 0 && (
              <div className="stack-sm">
                {pinSearchHits.map((hit) => (
                  <div key={hit.material_id} className="row-between panel-subtle">
                    <div className="break-anywhere">
                      <strong>{hit.title}</strong>
                      <div className="muted break-anywhere">
                        <code className="inline-code">{hit.viking_uri}</code> ({hit.zone})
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

      <form id="task-edit" className="panel stack" onSubmit={handleSaveTask}>
        <h3>Карточка задачи</h3>
        <div className="grid-2">
          <label className="field">
            <span>Заголовок *</span>
            <input
              required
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
              {PHASE_STEPS.map((st) => (
                <option key={st.id} value={st.id}>
                  {st.label}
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
          <span>Закрепленные URI OpenViking (по одному на строку, префикс viking://resources/)</span>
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

      <details key={detail.task.id} className="panel">
        <summary>Пакет контекста для агента</summary>
        <div className="panel-header">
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
            <span>Бюджет размера (байт)</span>
            <input
              type="number"
              min={1024}
              max={400000}
              step={4096}
              value={packMaxBytesInput}
              onChange={(e) => setPackMaxBytesInput(e.target.value)}
            />
          </label>
        </div>

        {packResult && packBreakdown && (
          <div className="stack">
            <div className="stack-sm">
              <div className="row-between">
                <div className="row">
                  <span className={packBreakdown.overBudget ? "badge badge-danger" : "badge badge-accent"}>
                    Занято: {formatBytes(packResult.total_bytes)} из {formatBytes(assembledMaxBytes)} (
                    {packBreakdown.usedPct}%)
                  </span>
                  <span className={packResult.semantic_used ? "badge badge-ok" : "badge badge-warn"}>
                    Семантика OpenViking: {packResult.semantic_used ? "да" : "нет (FTS и пины)"}
                  </span>
                  {packResult.spec && <span className="badge">Спека: {packResult.spec.slug}</span>}
                </div>
              </div>
              <div
                className={packBreakdown.overBudget ? "budget-bar over-budget" : "budget-bar"}
                aria-label="Шкала заполнения бюджета контекста"
              >
                <div className="budget-seg-pinned" style={{ width: packBreakdown.widths.pinned }} title="Закреплено" />
                <div className="budget-seg-team" style={{ width: packBreakdown.widths.team }} title="Решения команды" />
                <div className="budget-seg-fts" style={{ width: packBreakdown.widths.fts }} title="FTS / точный поиск" />
                <div className="budget-seg-semantic" style={{ width: packBreakdown.widths.semantic }} title="Семантика" />
              </div>
              <div className="budget-legend">
                <span className="budget-legend-item">
                  <span className="budget-dot budget-seg-pinned" /> Закреплено ({formatBytes(packBreakdown.totals.pinned)})
                </span>
                <span className="budget-legend-item">
                  <span className="budget-dot budget-seg-team" /> Решения ({formatBytes(packBreakdown.totals.team_decision)})
                </span>
                <span className="budget-legend-item">
                  <span className="budget-dot budget-seg-fts" /> FTS ({formatBytes(packBreakdown.totals.fts)})
                </span>
                <span className="budget-legend-item">
                  <span className="budget-dot budget-seg-semantic" /> Семантика ({formatBytes(packBreakdown.totals.semantic)})
                </span>
              </div>
            </div>

            {packResult.materials.length === 0 ? (
              <div className="empty-state">Пакет контекста пуст для текущих параметров.</div>
            ) : (
              packResult.materials.map((m) => (
                <div key={m.viking_uri} className="panel-subtle stack-sm">
                  <div className="row-between">
                    <div className="break-anywhere">
                      <strong>{m.title}</strong>
                      <div className="muted break-anywhere">
                        <code className="inline-code">{m.viking_uri}</code> ({formatBytes(new TextEncoder().encode(m.body_text).length)})
                      </div>
                    </div>
                    <div className="row">
                      <span
                        className={
                          m.reason === "pinned"
                            ? "badge badge-accent"
                            : m.reason === "team_decision"
                              ? "badge badge-purple"
                              : m.reason === "semantic"
                                ? "badge badge-warn"
                                : "badge badge-ok"
                        }
                      >
                        {REASON_LABELS[m.reason] ?? m.reason}
                      </span>
                      <CopyButton value={m.viking_uri} title="Копировать URI" />
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={() => setExpandedMaterial((cur) => (cur === m.viking_uri ? "" : m.viking_uri))}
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
      </details>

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
                <span className="break-anywhere">{p.title}</span>
                <span className="badge">{p.status}</span>
              </div>
            ))
          )}
        </div>

        <details key={detail.task.id} className="panel">
          <summary>Допуски по спецификации ({detail.admissions.length})</summary>
          {detail.admissions.length === 0 ? (
            <div className="muted">Нет записей admissions для привязанной спецификации.</div>
          ) : (
            detail.admissions.slice(0, 6).map((a) => (
              <div key={a.id} className="row-between">
                <span>
                  <code className="inline-code">{a.commit_sha.slice(0, 8)}</code> ({a.branch_name})
                </span>
                <span className={a.checks_passed ? "badge badge-ok" : "badge badge-danger"}>
                  {a.checks_passed ? "PASS" : "FAIL"}
                </span>
              </div>
            ))
          )}
        </details>
      </div>
    </div>
  );

  return (
    <div className="stack">
      {error && (
        <div className="alert alert-error">
          <IconAlert size={16} />
          <span>{error}</span>
        </div>
      )}

      <div className="row-between">
        <div className="row">
          <h2 style={{ margin: 0, fontSize: "18px" }}>Задачи команды ({tasks.length})</h2>
          <div className="segmented" role="tablist" aria-label="Режим отображения задач">
            <button
              type="button"
              role="tab"
              aria-selected={viewMode === "list"}
              className={viewMode === "list" ? "seg-btn active" : "seg-btn"}
              onClick={() => setViewMode("list")}
            >
              <IconList size={14} />
              <span>Список</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={viewMode === "kanban"}
              className={viewMode === "kanban" ? "seg-btn active" : "seg-btn"}
              onClick={() => setViewMode("kanban")}
            >
              <IconKanban size={14} />
              <span>Канбан</span>
            </button>
          </div>
        </div>

        {canEdit && (
          <button type="button" className="btn btn-primary btn-sm" onClick={() => setShowCreate((v) => !v)}>
            <IconPlus size={14} />
            <span>{showCreate ? "Скрыть форму" : "Новая задача"}</span>
          </button>
        )}
      </div>

      {showCreate && canEdit && (
        <form className="panel stack" onSubmit={handleCreateTask}>
          <div className="panel-header">
            <h3>Создание новой задачи</h3>
          </div>
          <div className="grid-2">
            <label className="field">
              <span>Заголовок *</span>
              <input
                required
                value={newTitle}
                onChange={(e) => setNewTitle(e.target.value)}
                placeholder="Например: Реализовать интеграцию с БКИ"
              />
            </label>
            <label className="field">
              <span>Ключ тикета</span>
              <input value={newTicket} onChange={(e) => setNewTicket(e.target.value)} placeholder="RISKINT-169" />
            </label>
          </div>
          <div className="grid-3">
            <label className="field">
              <span>Фаза SDD</span>
              <select value={newPhase} onChange={(e) => setNewPhase(e.target.value as SDDPhase)}>
                <option value="spec">Spec</option>
                <option value="implement">Implement</option>
                <option value="review">Review</option>
              </select>
            </label>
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
          <div className="row">
            <button type="submit" className="btn btn-primary">
              Создать задачу
            </button>
            <button type="button" className="btn" onClick={() => setShowCreate(false)}>
              Отмена
            </button>
          </div>
        </form>
      )}

      <div className="task-shortcuts">
        <div className="segmented" role="group" aria-label="Исполнитель задачи">
          <button className="seg-btn" aria-pressed={!filterAssignee} onClick={() => setFilterAssignee("")}>Все задачи</button>
          <button className="seg-btn" aria-pressed={mine} onClick={() => setFilterAssignee(me.id)}>Мои задачи</button>
        </div>
        <div className="segmented" role="group" aria-label="Представление очереди">
          <button className="seg-btn" aria-pressed={working} onClick={() => {
            setFilterStatus(working ? "" : "in_progress");
            setFilterPhase("");
          }}>В работе</button>
          <button className="seg-btn" aria-pressed={reviewing} onClick={() => {
            setFilterPhase(reviewing ? "" : "review");
            setFilterStatus("");
          }}>На ревью</button>
        </div>
      </div>
      <div className="panel row">
        <input
          style={{ flex: 1, minWidth: "200px" }}
          value={filterQuery}
          onChange={(e) => setFilterQuery(e.target.value)}
          placeholder="Поиск по тикету, названию, описанию..."
        />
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
          {PHASE_STEPS.map((st) => (
            <option key={st.id} value={st.id}>
              {st.label}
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

      <div className={selectedTaskId ? "task-workspace has-selection" : "task-workspace"}>
      <div ref={queueRef} className="task-queue" tabIndex={-1} role="region" aria-label="Очередь задач">
      {listError?.filters === filterKey ? (
        <div className="alert alert-error" role="alert">{listError.message}</div>
      ) : loadedFilters !== filterKey || (loadingList && tasks.length === 0) ? (
        <div role="status">Загрузка списка задач...</div>
      ) : tasks.length === 0 ? (
        <div className="panel empty-state">
          {filterQuery.trim() || filterStatus || filterPhase || filterAssignee ? (
            <>
              <p>По вашему запросу ничего не найдено.</p>
              {mine && <button className="btn" onClick={() => setFilterAssignee("")}>Показать задачи команды</button>}
              <button type="button" className="btn" onClick={() => {
                setFilterQuery("");
                setFilterStatus("");
                setFilterPhase("");
                setFilterAssignee("");
              }}>Сбросить фильтры</button>
            </>
          ) : (
            <>
              <p>В команде пока нет задач.</p>
              {canEdit && <button type="button" className="btn" onClick={() => setShowCreate(true)}>Создать первую задачу</button>}
            </>
          )}
        </div>
      ) : viewMode === "kanban" ? (
        <div className="stack">
          <div className="kanban-board">
            {KANBAN_COLUMNS.map((colStatus) => {
              const colTasks = kanbanData.columns[colStatus];
              return (
                <div key={colStatus} className="kanban-col">
                  <div className="kanban-col-header">
                    <span>{STATUS_LABELS[colStatus]}</span>
                    <span className="badge">{colTasks.length}</span>
                  </div>
                  {colTasks.length === 0 ? (
                    <div className="muted" style={{ padding: "8px 4px" }}>
                      Пусто
                    </div>
                  ) : (
                    colTasks.map((t) => (
                      <div
                        key={t.id}
                        role="button"
                        tabIndex={0}
                        data-task-id={t.id}
                    className={t.id === selectedTaskId ? "kanban-card selected" : "kanban-card"}
                        onClick={() => onSelectTaskId(t.id)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            onSelectTaskId(t.id);
                          }
                        }}
                      >
                        <div className="row-between">
                          {t.ticket_key ? (
                            <span className="badge badge-accent">{t.ticket_key}</span>
                          ) : (
                            <span className="muted">#{t.revision}</span>
                          )}
                          <span className="badge">{t.phase}</span>
                        </div>
                        <strong className="break-anywhere">{t.title}</strong>
                        <div className="muted">
                          {t.assignee_actor_id || "без исполнителя"} | пины: {t.pins_count}
                        </div>
                        {canEdit && (
                          <div
                            className="row"
                            onClick={(e) => e.stopPropagation()}
                            onKeyDown={(e) => e.stopPropagation()}
                          >
                            <select
                              aria-label={`Сменить статус задачи ${t.title}`}
                              disabled={quickPatchBusy}
                              value={t.status}
                              onChange={(e) =>
                                void handleQuickPatch(
                                  t,
                                  { status: e.target.value as TaskStatus },
                                  `Статус задачи "${t.title}" обновлен`,
                                )
                              }
                            >
                              {Object.entries(STATUS_LABELS).map(([k, label]) => (
                                <option key={k} value={k}>
                                  {label}
                                </option>
                              ))}
                            </select>
                          </div>
                        )}
                      </div>
                    ))
                  )}
                </div>
              );
            })}
          </div>
          {kanbanData.archived.length > 0 && (
            <div className="panel stack-sm">
              <div className="row-between">
                <strong>Архивные задачи ({kanbanData.archived.length})</strong>
                <span className="muted">Скрыты из активных колонок Канбана</span>
              </div>
              <div className="row">
                {kanbanData.archived.map((t) => (
                  <button
                    key={t.id}
                    type="button"
                    data-task-id={t.id}
                    className={t.id === selectedTaskId ? "btn btn-sm btn-primary" : "btn btn-sm"}
                    onClick={() => onSelectTaskId(t.id)}
                  >
                    {t.ticket_key ? `${t.ticket_key}: ` : ""}
                    {t.title}
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>
      ) : (
        <div className="task-rows">
          {tasks.map(t => (
            <button type="button" key={t.id} data-task-id={t.id}
              className="task-row" aria-pressed={t.id === selectedTaskId}
              onClick={() => onSelectTaskId(t.id)}>
              <strong>{t.title}</strong>
              {t.ticket_key && <span>{t.ticket_key}</span>}
              <span>{actors.find(actor => actor.id === t.assignee_actor_id)?.name ?? t.assignee_actor_id ?? "Без исполнителя"}</span>
              <span>{t.phase}</span>
            </button>
          ))}
        </div>
      )}
      </div>
      {selectedTaskId && (
        <aside className="task-reader" aria-label="Просмотр задачи" key={selectedTaskId}>
          <div className="task-reader-actions">
            <button className="btn btn-sm" ref={closeRef} onClick={() => {
              returnToTask.current = selectedTaskId;
              onSelectTaskId("");
            }}>Закрыть карточку</button>
          </div>
          {taskDetailView}
        </aside>
      )}
      </div>
    </div>
  );
}
