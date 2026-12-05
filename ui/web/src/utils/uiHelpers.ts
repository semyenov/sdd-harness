import type { ContextPackResponse, StreamEventEnvelope, Task, TaskStatus } from "../api/types";

export type ThemeMode = "dark" | "light";
export const THEME_STORAGE_KEY = "sdd_web_theme";

export function loadInitialTheme(): ThemeMode {
  try {
    if (typeof window !== "undefined") {
      const saved = window.localStorage?.getItem(THEME_STORAGE_KEY);
      if (saved === "light" || saved === "dark") return saved;
      if (window.matchMedia?.("(prefers-color-scheme: light)").matches) return "light";
    }
  } catch {
    // fallback на темную тему при ограниченном доступе к storage
  }
  return "dark";
}

export type EventCategory = "all" | "task" | "spec" | "proposal" | "context" | "admission";

export function filterStreamEvents(
  events: StreamEventEnvelope[],
  category: EventCategory,
): StreamEventEnvelope[] {
  if (category === "all") return events;
  return events.filter((ev) => ev.kind.startsWith(`${category}.`));
}

export interface PackBreakdown {
  totals: {
    pinned: number;
    team_decision: number;
    fts: number;
    semantic: number;
  };
  usedPct: number;
  overBudget: boolean;
  widths: {
    pinned: string;
    team: string;
    fts: string;
    semantic: string;
  };
}

export function computePackBreakdown(
  pack: ContextPackResponse | null,
  maxBytes: number,
): PackBreakdown | null {
  if (!pack) return null;
  const safeMax = Number.isFinite(maxBytes) && maxBytes > 0 ? maxBytes : 80000;
  const enc = new TextEncoder();
  const totals = { pinned: 0, team_decision: 0, fts: 0, semantic: 0 };
  for (const m of pack.materials) {
    const sz = enc.encode(m.body_text ?? "").length;
    if (m.reason === "pinned") totals.pinned += sz;
    else if (m.reason === "team_decision") totals.team_decision += sz;
    else if (m.reason === "semantic") totals.semantic += sz;
    else totals.fts += sz;
  }
  const sumMaterials = totals.pinned + totals.team_decision + totals.fts + totals.semantic;
  const denom = Math.max(safeMax, sumMaterials, 1);
  const pct = (v: number) => `${((v / denom) * 100).toFixed(1)}%`;
  const usedPct = Math.round((pack.total_bytes / safeMax) * 100);
  return {
    totals,
    usedPct,
    overBudget: pack.total_bytes > safeMax,
    widths: {
      pinned: pct(totals.pinned),
      team: pct(totals.team_decision),
      fts: pct(totals.fts),
      semantic: pct(totals.semantic),
    },
  };
}

export const KANBAN_COLUMNS: TaskStatus[] = ["todo", "in_progress", "in_review", "done"];

export interface KanbanGrouping {
  columns: Record<TaskStatus, Task[]>;
  archived: Task[];
}

export function groupTasksByKanban(tasks: Task[]): KanbanGrouping {
  const columns: Record<TaskStatus, Task[]> = {
    todo: [],
    in_progress: [],
    in_review: [],
    done: [],
    archived: [],
  };
  for (const t of tasks) {
    if (columns[t.status]) {
      columns[t.status].push(t);
    } else {
      columns.todo.push(t);
    }
  }
  return { columns, archived: columns.archived };
}
