import { type FormEvent, useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ControlPlaneClient } from "../api/client";
import type {
  ContextLayer,
  ContextNodeResponse,
  ContextSkillItem,
  ContextTreeNode,
  ContextTreeResponse,
  MeProfile,
  SearchHit,
  Task,
} from "../api/types";
import { CopyButton } from "../components/CopyButton";
import { IconAlert, IconFile, IconFolder, IconRefresh, IconSearch } from "../components/Icons";
import { MarkdownView } from "../components/MarkdownView";
import type { ToastKind } from "../components/ToastStack";
import { buildBreadcrumbs, buildResourceTree, collectDirUris, filterContextTree, resourceRoot } from "../utils/contextTree";

interface ContextPageProps {
  client: ControlPlaneClient;
  me: MeProfile;
  refreshSignal: number;
  activeTaskId: string;
  initialURI?: string;
  onNotify?: (kind: ToastKind, text: string) => void;
}

type ContextTab = "tree" | "search" | "skills";

export function ContextPage({ client, me, refreshSignal, activeTaskId, initialURI, onNotify }: ContextPageProps) {
  const canEdit = me.role === "admin" || me.role === "member";
  const [tab, setTab] = useState<ContextTab>("tree");
  const [error, setError] = useState<string | null>(null);

  // Проводник OpenViking
  const [treeData, setTreeData] = useState<ContextTreeResponse | null>(null);
  const [treeFilter, setTreeFilter] = useState("");
  const [selectedURI, setSelectedURI] = useState(initialURI || "viking://resources");
  const [layer, setLayer] = useState<ContextLayer>(initialURI ? "l2" : "l1");
  const [nodeData, setNodeData] = useState<ContextNodeResponse | null>(null);
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [treePercent, setTreePercent] = useState(34);
  const layoutRef = useRef<HTMLDivElement>(null);
  const [fullName, setFullName] = useState("");
  const treeSequence = useRef(0);
  const [treeError, setTreeError] = useState("");
  const treeScroll = useRef<HTMLDivElement>(null);
  const nodeReqSeqRef = useRef(0);

  // Список задач для быстрого закрепления материала
  const [tasks, setTasks] = useState<Task[]>([]);
  const [targetTaskId, setTargetTaskId] = useState(activeTaskId);

  // Гибридный поиск
  const [searchQuery, setSearchQuery] = useState("");
  const [searchZone, setSearchZone] = useState("all");
  const [searchHits, setSearchHits] = useState<SearchHit[]>([]);
  const [searching, setSearching] = useState(false);

  // Навыки OpenViking (read-only)
  const [skills, setSkills] = useState<ContextSkillItem[]>([]);
  const [skillsDegraded, setSkillsDegraded] = useState(false);
  const [selectedSkill, setSelectedSkill] = useState<ContextSkillItem | null>(null);

  useEffect(() => {
    if (activeTaskId) {
      setTargetTaskId(activeTaskId);
    }
  }, [activeTaskId]);

  const loadTree = useCallback(async () => {
    const request = ++treeSequence.current;
    setTreeError("");
    void client.listTasks({ limit: 50 }).then(taskList => {
      if (request !== treeSequence.current) return;
      setTasks(taskList);
      setTargetTaskId(cur => cur || taskList[0]?.id || "");
    }).catch(() => {
      if (request === treeSequence.current) setTasks([]);
    });
    try {
      const tree = await client.getContextTree(resourceRoot, 5);
      if (request === treeSequence.current) setTreeData(tree);
    } catch (err) {
      if (request === treeSequence.current) setTreeError(err instanceof Error ? err.message : "Не удалось загрузить дерево контекста");
    }
  }, [client]);

  const loadNode = useCallback(
    async (uri: string, targetLayer: ContextLayer) => {
      if (!uri) return;
      const reqId = ++nodeReqSeqRef.current;
      setError(null);
      setNodeData((prev) => (prev && prev.uri === uri ? prev : null));
      try {
        const res = await client.getContextNode(uri, targetLayer);
        if (reqId === nodeReqSeqRef.current) {
          setNodeData(res);
        }
      } catch (err) {
        if (reqId === nodeReqSeqRef.current) {
          setNodeData(null);
          setError(err instanceof Error ? err.message : "Не удалось загрузить узел контекста");
        }
      }
    },
    [client],
  );

  const loadSkills = useCallback(async () => {
    try {
      const res = await client.listContextSkills();
      setSkills(res.skills);
      setSkillsDegraded(res.degraded);
      setSelectedSkill((cur) => {
        if (cur) {
          return res.skills.find((s) => s.uri === cur.uri) ?? res.skills[0] ?? null;
        }
        return res.skills[0] ?? null;
      });
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось загрузить навыки OpenViking");
    }
  }, [client]);

  useEffect(() => {
    void loadTree();
  }, [loadTree, refreshSignal]);

  useEffect(() => {
    if (tab === "tree" && selectedURI) {
      void loadNode(selectedURI, layer);
    }
  }, [tab, selectedURI, layer, loadNode, refreshSignal]);

  useEffect(() => {
    if (tab === "skills") {
      void loadSkills();
    }
  }, [tab, loadSkills, refreshSignal]);

  const roots = useMemo(() => buildResourceTree(treeData?.nodes ?? []), [treeData]);
  const visibleNodes = useMemo(() => filterContextTree(roots, treeFilter), [roots, treeFilter]);
  const openResource = useCallback((uri: string, nextLayer: ContextLayer, includeSelf = false) => {
    const path = buildBreadcrumbs(uri);
    const ancestors = includeSelf ? path : path.slice(0, -1);
    setExpanded(prev => new Set([...prev, ...ancestors.map(item => item.uri)]));
    setSelectedURI(path.at(-1)?.uri || uri);
    setLayer(nextLayer);
    setTreeFilter("");
    setFullName("");
    setTab("tree");
  }, []);

  useEffect(() => {
    if (initialURI) openResource(initialURI, "l2");
  }, [initialURI, openResource]);

  const breadcrumbs = useMemo(() => buildBreadcrumbs(selectedURI), [selectedURI]);
  const activeNodeData = nodeData && nodeData.uri.replace(/\/+$/, "") === selectedURI ? nodeData : null;

  useEffect(() => {
    const pane = treeScroll.current;
    const row = pane?.querySelector('[aria-current="true"]');
    if (!pane || !row) return;
    const bounds = pane.getBoundingClientRect();
    const item = row.getBoundingClientRect();
    if (item.top < bounds.top) pane.scrollTop += item.top - bounds.top;
    else if (item.bottom > bounds.bottom) pane.scrollTop += item.bottom - bounds.bottom;
  }, [selectedURI, roots, tab]);

  const handleExpandAll = () => setExpanded(new Set(collectDirUris(roots)));
  const handleCollapseAll = () => setExpanded(new Set());

  function showName(button: HTMLButtonElement, name: string) {
    const label = button.querySelector(".tree-name");
    setFullName(label && label.scrollWidth > label.clientWidth ? name : "");
  }

  function resizeTree(percent: number) {
    setTreePercent(Math.max(24, Math.min(56, Math.round(percent))));
  }

  const handleSearch = async (e: FormEvent) => {
    e.preventDefault();
    if (!searchQuery.trim()) return;
    setSearching(true);
    setError(null);
    try {
      const hits = await client.searchContext(searchQuery.trim(), searchZone, 30);
      setSearchHits(hits);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Ошибка поиска по контексту");
    } finally {
      setSearching(false);
    }
  };

  const handlePinToTask = async (materialId: string, blobSha: string) => {
    if (!canEdit || !targetTaskId) return;
    setError(null);
    try {
      await client.setTaskPin(targetTaskId, materialId, "", blobSha);
      onNotify?.("ok", "Материал закреплен за выбранной задачей");
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Не удалось закрепить материал";
      setError(msg);
      onNotify?.("error", msg);
    }
  };

  const renderTreeNodes = (nodes: ContextTreeNode[]) =>
    nodes.map((n) => {
      const isOpen = Boolean(treeFilter.trim()) || expanded.has(n.uri);
      return (
        <div key={n.uri} className="tree-node">
          <button
            type="button"
            aria-expanded={n.is_dir && n.children?.length ? isOpen : undefined}
            aria-current={selectedURI === n.uri ? "true" : undefined}
            onMouseEnter={e => showName(e.currentTarget, n.name)}
            onMouseLeave={e => { if (document.activeElement !== e.currentTarget) setFullName(""); }}
            onFocus={e => showName(e.currentTarget, n.name)}
            onBlur={() => setFullName("")}
            className={selectedURI === n.uri ? "tree-row selected" : "tree-row"}
            onClick={() => {
              setSelectedURI(n.uri);
              setLayer(n.is_dir ? "l1" : "l2");
              if (n.is_dir && !treeFilter.trim()) {
                setExpanded(prev => {
                  const next = new Set(prev);
                  if (next.has(n.uri)) next.delete(n.uri);
                  else next.add(n.uri);
                  return next;
                });
              }
            }}
          >
            <span aria-hidden="true" className="folder-arrow" data-open={n.children?.length ? isOpen : undefined} />
            {n.is_dir ? <IconFolder size={14} /> : <IconFile size={14} />}
            <span className="tree-name">{n.name}</span>
            {n.zone && (
              <span className={n.zone === "team" ? "badge badge-purple" : "badge"}>{n.zone}</span>
            )}
          </button>
          {n.is_dir && isOpen && n.children && n.children.length > 0 && (
            <div className="tree-children">{renderTreeNodes(n.children)}</div>
          )}
        </div>
      );
    });

  return (
    <div className="stack">
      {error && (
        <div className="alert alert-error">
          <IconAlert size={16} />
          <span>{error}</span>
        </div>
      )}

      {(treeData?.degraded || nodeData?.degraded || skillsDegraded) && (
        <div className="alert alert-warn">
          <IconAlert size={16} />
          <span>
            Режим деградации OpenViking: отображается авторитетная проекция PostgreSQL (
            <code className="inline-code">postgres_fallback</code>).
          </span>
        </div>
      )}

      <div className="subtabs">
        <button
          type="button"
          className={tab === "tree" ? "subtab active" : "subtab"}
          onClick={() => setTab("tree")}
        >
          <IconFolder size={14} />
          <span>Проводник ресурсов</span>
        </button>
        <button
          type="button"
          className={tab === "search" ? "subtab active" : "subtab"}
          onClick={() => setTab("search")}
        >
          <IconSearch size={14} />
          <span>Гибридный поиск</span>
        </button>
        <button
          type="button"
          className={tab === "skills" ? "subtab active" : "subtab"}
          onClick={() => setTab("skills")}
        >
          <IconFile size={14} />
          <span>Навыки агентов (read-only)</span>
        </button>
      </div>

      {tab === "tree" && (
        <div className="materials-explorer" ref={layoutRef}
          style={{ "--tree-width": treePercent + "%" } as React.CSSProperties}>
          <div className="panel stack">
            <div className="panel-header">
              <h2>Дерево ресурсов</h2>
              <div className="row">
                <span className={treeData?.degraded ? "badge badge-warn" : "badge badge-ok"}>
                  {treeData?.source === "openviking" ? "OpenViking" : treeData?.source ?? "..."}
                </span>
                <button
                  type="button"
                  className="btn btn-icon btn-sm"
                  title="Обновить дерево"
                  onClick={() => void loadTree()}
                >
                  <IconRefresh size={13} />
                </button>
              </div>
            </div>

            <input
              value={treeFilter}
              onChange={(e) => setTreeFilter(e.target.value)}
              placeholder="Фильтр по дереву (имя файла, тикет, путь)..."
              aria-label="Фильтр дерева контекста"
            />

            <div className="row-between">
              <button
                type="button"
                className={selectedURI === "viking://resources" ? "btn btn-sm btn-primary" : "btn btn-sm"}
                onClick={() => {
                  setSelectedURI("viking://resources");
                  setLayer("l1");
                }}
              >
                Корень ресурсов
              </button>
              <div className="row">
                <button type="button" className="btn-ghost btn-sm" onClick={handleExpandAll}>
                  Развернуть все
                </button>
                <button type="button" className="btn-ghost btn-sm" onClick={handleCollapseAll}>
                  Свернуть
                </button>
              </div>
            </div>

            {treeError && <div role="alert" className="alert alert-error">{treeError}</div>}
            <div className="tree-viewport">
              <div className="tree-scroll" ref={treeScroll}>
                {visibleNodes.length > 0 ? renderTreeNodes(visibleNodes) : !treeError && (
                  <div className="empty-state">
                    {treeFilter.trim()
                      ? `Ничего не найдено по фильтру "${treeFilter}".`
                      : treeData ? "Опубликованных материалов пока нет." : "Загрузка дерева..."}
                  </div>
                )}
              </div>
              {fullName && <span className="tree-full-name" aria-hidden="true">{fullName}</span>}
            </div>
          </div>

          <div className="tree-divider" role="separator" aria-label="Ширина дерева"
            aria-orientation="vertical" aria-valuemin={24} aria-valuemax={56} aria-valuenow={treePercent} tabIndex={0}
            onKeyDown={e => {
              if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
              e.preventDefault();
              resizeTree(treePercent + (e.key === "ArrowLeft" ? -2 : 2));
            }}
            onPointerDown={e => e.currentTarget.setPointerCapture(e.pointerId)}
            onPointerMove={e => {
              const bounds = layoutRef.current?.getBoundingClientRect();
              if (bounds?.width && e.currentTarget.hasPointerCapture(e.pointerId)) {
                resizeTree(100 * (e.clientX - bounds.left) / bounds.width);
              }
            }}
          />
          <div className="panel stack">
            <nav className="breadcrumbs" aria-label="Путь ресурса">
              {breadcrumbs.map((crumb, idx) => (
                <span key={crumb.uri} className="row" style={{ gap: "4px" }}>
                  {idx > 0 && <span className="crumb-sep">/</span>}
                  <button
                    type="button"
                    className={idx === breadcrumbs.length - 1 ? "crumb-btn current" : "crumb-btn"}
                    onClick={() => {
                      openResource(crumb.uri, idx < breadcrumbs.length - 1 ? "l1" : layer, idx < breadcrumbs.length - 1);
                    }}
                  >
                    {idx === 0 && crumb.uri === resourceRoot ? "Ресурсы" : crumb.label}
                  </button>
                </span>
              ))}
            </nav>

            <div className="panel-header">
              <div>
                <h2 className="break-anywhere">{selectedURI === resourceRoot ? "Материалы команды" : activeNodeData?.material?.title || breadcrumbs.at(-1)?.label}</h2>
                <div className="row" style={{ marginTop: "6px" }}>
                  <CopyButton value={selectedURI} label="Скопировать URI" />
                </div>
              </div>

              <div className="segmented" role="tablist" aria-label="Слой детализации OpenViking">
                {(
                  [
                    { id: "l0", label: "L0 Сводка" },
                    { id: "l1", label: "L1 Обзор" },
                    { id: "l2", label: "L2 Документ" },
                  ] as const
                ).map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    role="tab"
                    aria-selected={layer === item.id}
                    className={layer === item.id ? "seg-btn active" : "seg-btn"}
                    onClick={() => setLayer(item.id)}
                  >
                    {item.label}
                  </button>
                ))}
              </div>
            </div>

            {activeNodeData?.material && (
              <div className="panel-subtle row-between">
                <div className="row">
                  <span
                    className={
                      activeNodeData.material.zone === "team" ? "badge badge-purple" : "badge badge-accent"
                    }
                  >
                    зона: {activeNodeData.material.zone}
                  </span>
                  <span className="badge">ревизия #{activeNodeData.material.revision}</span>
                  {activeNodeData.material.source_version && (
                    <span className="badge">
                      версия: {activeNodeData.material.source_version.slice(0, 12)}
                    </span>
                  )}
                  <CopyButton
                    value={activeNodeData.material.blob_sha256}
                    label={`SHA ${activeNodeData.material.blob_sha256.slice(0, 8)}`}
                    title="Копировать полный SHA-256 материала"
                  />
                </div>

                {canEdit && tasks.length > 0 && (
                  <div className="row">
                    <select
                      value={targetTaskId}
                      onChange={(e) => setTargetTaskId(e.target.value)}
                      aria-label="Целевая задача для закрепления"
                    >
                      {tasks.map((t) => (
                        <option key={t.id} value={t.id}>
                          {t.ticket_key ? `${t.ticket_key}: ` : ""}
                          {t.title}
                        </option>
                      ))}
                    </select>
                    <button
                      type="button"
                      className="btn btn-sm btn-primary"
                      onClick={() =>
                        void handlePinToTask(
                          activeNodeData.material!.id,
                          activeNodeData.material!.blob_sha256,
                        )
                      }
                    >
                      Закрепить к задаче
                    </button>
                  </div>
                )}
              </div>
            )}

            {activeNodeData?.material?.toc && activeNodeData.material.toc.length > 0 && (
              <div className="toc-box">
                <div className="muted" style={{ fontWeight: 600 }}>
                  Оглавление документа ({activeNodeData.material.toc.length} секций)
                </div>
                <div className="toc-list">
                  {activeNodeData.material.toc.slice(0, 16).map((item, idx) => (
                    <span key={`${item.slug}-${item.line}-${idx}`} className="badge">
                      {item.title}
                    </span>
                  ))}
                  {activeNodeData.material.toc.length > 16 && (
                    <span className="muted">+{activeNodeData.material.toc.length - 16} еще</span>
                  )}
                </div>
              </div>
            )}

            {selectedURI === resourceRoot && (
              <div className="root-entries">
                {roots.map(node => (
                  <button className="tree-row" type="button" key={node.uri}
                    onClick={() => openResource(node.uri, node.is_dir ? "l1" : "l2", node.is_dir)}>
                    {node.is_dir ? <IconFolder size={16} /> : <IconFile size={16} />}
                    {node.name}
                  </button>
                ))}
                {treeData && roots.length === 0 && <p>В корне пока нет материалов.</p>}
              </div>
            )}
            <MarkdownView content={activeNodeData?.content || "_Содержимое слоя пусто._"} />
          </div>
        </div>
      )}

      {tab === "search" && (
        <div className="panel stack">
          <form className="row" onSubmit={handleSearch}>
            <input
              style={{ flex: 1, minWidth: "220px" }}
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="Точный ID тикета (RISKINT-168) или запрос на русском..."
            />
            <select value={searchZone} onChange={(e) => setSearchZone(e.target.value)}>
              <option value="all">Все зоны</option>
              <option value="confirmed">Подтвержденные (confirmed)</option>
              <option value="team">Командные решения (team)</option>
            </select>
            <button type="submit" className="btn btn-primary" disabled={searching}>
              <IconSearch size={14} />
              <span>{searching ? "Поиск..." : "Найти"}</span>
            </button>
          </form>

          {searchHits.length === 0 ? (
            <div className="empty-state">
              Введите запрос для гибридного поиска по подтвержденным и командным материалам.
            </div>
          ) : (
            <div className="stack">
              {searchHits.map((hit) => (
                <div key={hit.material_id} className="panel-subtle stack-sm">
                  <div className="row-between">
                    <div className="break-anywhere">
                      <strong>{hit.title}</strong>
                      <div className="muted break-anywhere">
                        <code className="inline-code">{hit.viking_uri}</code> | версия:{" "}
                        {hit.source_version.slice(0, 12)} | релевантность: {hit.score.toFixed(2)}
                      </div>
                    </div>
                    <div className="row">
                      <span className={hit.zone === "team" ? "badge badge-purple" : "badge"}>{hit.zone}</span>
                      <CopyButton value={hit.viking_uri} title="Копировать URI" />
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={() => {
                          openResource(hit.viking_uri, "l2");
                        }}
                      >
                        Открыть в дереве
                      </button>
                      {canEdit && targetTaskId && (
                        <button
                          type="button"
                          className="btn btn-sm btn-primary"
                          onClick={() => void handlePinToTask(hit.material_id, hit.blob_sha256)}
                        >
                          Закрепить к задаче
                        </button>
                      )}
                    </div>
                  </div>
                  <div className="muted break-anywhere">{hit.snippet}</div>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {tab === "skills" && (
        <div className="split-layout">
          <div className="panel stack">
            <div className="panel-header">
              <h2>Общие навыки агентов ({skills.length})</h2>
            </div>
            {skills.length === 0 ? (
              <div className="empty-state">Навыки не найдены.</div>
            ) : (
              skills.map((sk) => (
                <button
                  key={sk.uri}
                  type="button"
                  className={selectedSkill?.uri === sk.uri ? "list-item selected" : "list-item"}
                  onClick={() => setSelectedSkill(sk)}
                >
                  <strong>{sk.name}</strong>
                  <div className="muted">{sk.description}</div>
                </button>
              ))
            )}
          </div>
          <div className="panel stack">
            {selectedSkill ? (
              <>
                <div className="panel-header">
                  <div>
                    <h2>{selectedSkill.name}</h2>
                    <div className="row" style={{ marginTop: "6px" }}>
                      <code className="inline-code">{selectedSkill.uri}</code>
                      <CopyButton value={selectedSkill.uri} label="URI" />
                    </div>
                  </div>
                </div>
                <MarkdownView content={selectedSkill.content} />
              </>
            ) : (
              <div className="empty-state">Выберите навык слева для просмотра.</div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
