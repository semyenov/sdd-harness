import { type FormEvent, useCallback, useEffect, useRef, useState } from "react";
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
import { MarkdownView } from "../components/MarkdownView";

interface ContextPageProps {
  client: ControlPlaneClient;
  me: MeProfile;
  refreshSignal: number;
  activeTaskId: string;
}

type ContextTab = "tree" | "search" | "skills";

export function ContextPage({ client, me, refreshSignal, activeTaskId }: ContextPageProps) {
  const canEdit = me.role === "admin" || me.role === "member";
  const [tab, setTab] = useState<ContextTab>("tree");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Проводник OpenViking
  const [treeData, setTreeData] = useState<ContextTreeResponse | null>(null);
  const [selectedURI, setSelectedURI] = useState<string>("viking://resources");
  const [layer, setLayer] = useState<ContextLayer>("l1");
  const [nodeData, setNodeData] = useState<ContextNodeResponse | null>(null);
  const [collapsedDirs, setCollapsedDirs] = useState<Record<string, boolean>>({});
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
    try {
      const [tree, taskList] = await Promise.all([
        client.getContextTree("viking://resources", 5),
        client.listTasks({ limit: 50 }),
      ]);
      setTreeData(tree);
      setTasks(taskList);
      if (!targetTaskId && taskList.length > 0) {
        setTargetTaskId(taskList[0].id);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось загрузить дерево контекста");
    }
  }, [client, targetTaskId]);

  const loadNode = useCallback(
    async (uri: string, targetLayer: ContextLayer) => {
      if (!uri) return;
      const reqId = ++nodeReqSeqRef.current;
      setError(null);
      try {
        const res = await client.getContextNode(uri, targetLayer);
        if (reqId === nodeReqSeqRef.current) {
          setNodeData(res);
        }
      } catch (err) {
        if (reqId === nodeReqSeqRef.current) {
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
      if (!selectedSkill && res.skills.length > 0) {
        setSelectedSkill(res.skills[0]);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось загрузить навыки OpenViking");
    }
  }, [client, selectedSkill]);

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
    setNotice(null);
    try {
      await client.setTaskPin(targetTaskId, materialId, "", blobSha);
      setNotice("Материал закреплен за выбранной задачей");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось закрепить материал (возможно, он уже закреплен)");
    }
  };

  const renderTreeNodes = (nodes: ContextTreeNode[]) =>
    nodes.map((n) => {
      const isCollapsed = collapsedDirs[n.uri];
      return (
        <div key={n.uri} className="tree-node">
          <button
            type="button"
            className={selectedURI === n.uri ? "tree-row selected" : "tree-row"}
            onClick={() => {
              setSelectedURI(n.uri);
              setLayer(n.is_dir ? "l1" : "l2");
              if (n.is_dir) {
                setCollapsedDirs((prev) => ({ ...prev, [n.uri]: !prev[n.uri] }));
              }
            }}
          >
            <span>{n.is_dir ? (isCollapsed ? "[+]" : "[-]") : "-"}</span>
            <span style={{ flex: 1, overflow: "hidden", textOverflow: "ellipsis" }}>{n.name}</span>
            {n.zone && <span className="badge">{n.zone}</span>}
          </button>
          {n.is_dir && !isCollapsed && n.children && n.children.length > 0 && (
            <div className="tree-children">{renderTreeNodes(n.children)}</div>
          )}
        </div>
      );
    });

  return (
    <div className="stack">
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-ok">{notice}</div>}

      {(treeData?.degraded || nodeData?.degraded || skillsDegraded) && (
        <div className="alert alert-warn">
          Режим деградации OpenViking: отображается авторитетная проекция PostgreSQL (`postgres_fallback`).
        </div>
      )}

      <div className="subtabs">
        <button
          type="button"
          className={tab === "tree" ? "nav-tab active" : "nav-tab"}
          onClick={() => setTab("tree")}
        >
          Проводник `viking://resources`
        </button>
        <button
          type="button"
          className={tab === "search" ? "nav-tab active" : "nav-tab"}
          onClick={() => setTab("search")}
        >
          Гибридный поиск
        </button>
        <button
          type="button"
          className={tab === "skills" ? "nav-tab active" : "nav-tab"}
          onClick={() => setTab("skills")}
        >
          Навыки `viking://agent/skills` (read-only)
        </button>
      </div>

      {tab === "tree" && (
        <div className="split-layout">
          <div className="panel stack">
            <div className="panel-header">
              <h2>Дерево OpenViking</h2>
              <span className={treeData?.degraded ? "badge badge-warn" : "badge badge-ok"}>
                {treeData?.source ?? "..."}
              </span>
            </div>

            <button
              type="button"
              className={selectedURI === "viking://resources" ? "tree-row selected" : "tree-row"}
              onClick={() => setSelectedURI("viking://resources")}
            >
              <strong>viking://resources</strong>
            </button>

            {treeData && treeData.nodes.length > 0 ? (
              <div className="tree-children">{renderTreeNodes(treeData.nodes)}</div>
            ) : (
              <div className="muted">В `viking://resources/` пока нет опубликованных материалов.</div>
            )}
          </div>

          <div className="panel stack">
            <div className="panel-header">
              <div>
                <h2>{nodeData?.material?.title || selectedURI}</h2>
                <div className="muted">
                  <code>{selectedURI}</code>
                </div>
              </div>
              <div className="row">
                {(["l0", "l1", "l2"] as ContextLayer[]).map((l) => (
                  <button
                    key={l}
                    type="button"
                    className={layer === l ? "btn btn-primary btn-sm" : "btn btn-sm"}
                    onClick={() => setLayer(l)}
                  >
                    {l === "l0" ? "L0 Abstract" : l === "l1" ? "L1 Overview" : "L2 Markdown"}
                  </button>
                ))}
              </div>
            </div>

            {nodeData?.material && (
              <div className="row-between">
                <div className="row">
                  <span className="badge badge-accent">zone: {nodeData.material.zone}</span>
                  <span className="badge">rev #{nodeData.material.revision}</span>
                  {nodeData.material.source_version && (
                    <span className="badge">ver: {nodeData.material.source_version.slice(0, 12)}</span>
                  )}
                  <span className="badge">sha: {nodeData.material.blob_sha256.slice(0, 12)}</span>
                </div>
                {canEdit && tasks.length > 0 && (
                  <div className="row">
                    <select value={targetTaskId} onChange={(e) => setTargetTaskId(e.target.value)}>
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
                        void handlePinToTask(nodeData.material!.id, nodeData.material!.blob_sha256)
                      }
                    >
                      Закрепить к задаче
                    </button>
                  </div>
                )}
              </div>
            )}

            <MarkdownView content={nodeData?.content || "_Содержимое слоя пусто._"} />
          </div>
        </div>
      )}

      {tab === "search" && (
        <div className="panel stack">
          <form className="row" onSubmit={handleSearch}>
            <input
              style={{ flex: 1 }}
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="Точный ID тикета (RISKINT-168) или запрос на русском..."
            />
            <select value={searchZone} onChange={(e) => setSearchZone(e.target.value)}>
              <option value="all">Все зоны</option>
              <option value="confirmed">confirmed</option>
              <option value="team">team</option>
            </select>
            <button type="submit" className="btn btn-primary" disabled={searching}>
              {searching ? "Поиск..." : "Найти"}
            </button>
          </form>

          {searchHits.length === 0 ? (
            <div className="muted">Введите запрос для поиска по подтвержденным и командным материалам.</div>
          ) : (
            <div className="stack">
              {searchHits.map((hit) => (
                <div key={hit.material_id} className="panel stack" style={{ background: "var(--bg)" }}>
                  <div className="row-between">
                    <div>
                      <strong>{hit.title}</strong>
                      <div className="muted">
                        <code>{hit.viking_uri}</code> | версия: <code>{hit.source_version.slice(0, 12)}</code> | score:{" "}
                        {hit.score.toFixed(2)}
                      </div>
                    </div>
                    <div className="row">
                      <span className="badge">{hit.zone}</span>
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={() => {
                          setSelectedURI(hit.viking_uri);
                          setLayer("l2");
                          setTab("tree");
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
                  <div className="muted">{hit.snippet}</div>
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
            {skills.map((sk) => (
              <button
                key={sk.uri}
                type="button"
                className={selectedSkill?.uri === sk.uri ? "list-item selected" : "list-item"}
                onClick={() => setSelectedSkill(sk)}
              >
                <strong>{sk.name}</strong>
                <div className="muted">{sk.description}</div>
              </button>
            ))}
          </div>
          <div className="panel stack">
            {selectedSkill ? (
              <>
                <div className="panel-header">
                  <div>
                    <h2>{selectedSkill.name}</h2>
                    <div className="muted">
                      <code>{selectedSkill.uri}</code>
                    </div>
                  </div>
                </div>
                <MarkdownView content={selectedSkill.content} />
              </>
            ) : (
              <div className="muted">Выберите навык для просмотра.</div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
