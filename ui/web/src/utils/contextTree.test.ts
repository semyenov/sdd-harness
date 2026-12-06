import { describe, expect, test } from "bun:test";
import type { ContextPackResponse, ContextTreeNode, StreamEventEnvelope, Task } from "../api/types";
import { filterPaletteCommands, type PaletteCommand } from "../components/CommandPalette";
import { buildBreadcrumbs, buildResourceTree, collectDirUris, filterContextTree, formatBytes } from "./contextTree";
import {
  computePackBreakdown,
  filterStreamEvents,
  groupTasksByKanban,
  loadInitialTheme,
  THEME_STORAGE_KEY,
} from "./uiHelpers";

describe("contextTree utilities", () => {
  test("normalizes mixed flat and nested records without losing metadata or merging sibling files", () => {
    const file = (path: string) => ({ uri: "viking://resources/" + path, name: path.split("/").pop()!, is_dir: false });
    const leaf = { ...file("git/a/README"), zone: "confirmed" as const };
    const roots = buildResourceTree([leaf, { ...file("git"), children: [leaf, file("git/b/README")] }, file("git/a/")]);
    expect(roots).toHaveLength(1);
    expect(filterContextTree([{ ...roots[0]!, abstract: "описание папки" }], "описание")[0]?.children).toEqual([]);
    expect(roots[0]!.is_dir).toBe(true);
    expect(roots[0]!.children?.map(n => n.uri)).toEqual(["viking://resources/git/a", "viking://resources/git/b"]);
    expect(roots[0]!.children?.[0]?.children).toEqual([leaf]);
    expect(roots[0]!.children?.[1]?.children).toEqual([file("git/b/README")]);
  });
  test("buildBreadcrumbs splits viking://resources paths and protects sibling prefixes", () => {
    expect(buildBreadcrumbs("viking://resources")).toEqual([
      { label: "viking://resources", uri: "viking://resources" },
    ]);

    expect(buildBreadcrumbs("viking://resources/")).toEqual([
      { label: "viking://resources", uri: "viking://resources" },
    ]);

    expect(buildBreadcrumbs("viking://resources/git/analytics/RISKINT-169/changelog.md")).toEqual([
      { label: "viking://resources", uri: "viking://resources" },
      { label: "git", uri: "viking://resources/git" },
      { label: "analytics", uri: "viking://resources/git/analytics" },
      { label: "RISKINT-169", uri: "viking://resources/git/analytics/RISKINT-169" },
      { label: "changelog.md", uri: "viking://resources/git/analytics/RISKINT-169/changelog.md" },
    ]);

    expect(buildBreadcrumbs("viking://resources-extra/doc.md")).toEqual([
      { label: "viking://resources-extra/doc.md", uri: "viking://resources-extra/doc.md" },
    ]);
  });

  test("filterContextTree preserves parent folders for Latin and Cyrillic queries and handles empty matches", () => {
    const tree: ContextTreeNode[] = [
      {
        uri: "viking://resources/git",
        name: "git",
        is_dir: true,
        children: [
          {
            uri: "viking://resources/git/analytics",
            name: "analytics",
            is_dir: true,
            children: [
              {
                uri: "viking://resources/git/analytics/RISKINT-169.md",
                name: "RISKINT-169.md",
                is_dir: false,
                zone: "confirmed",
                abstract: "Отчет по скорингу БКИ",
              },
              {
                uri: "viking://resources/git/analytics/other.md",
                name: "other.md",
                is_dir: false,
                zone: "confirmed",
              },
            ],
          },
        ],
      },
      {
        uri: "viking://resources/specs",
        name: "specs",
        is_dir: true,
        children: [
          {
            uri: "viking://resources/specs/auth/spec.md",
            name: "spec.md",
            is_dir: false,
          },
        ],
      },
    ];

    const filtered = filterContextTree(tree, "riskint-169");
    expect(filtered).toHaveLength(1);
    expect(filtered[0].name).toBe("git");
    expect(filtered[0].children?.[0].name).toBe("analytics");
    expect(filtered[0].children?.[0].children?.map((n) => n.name)).toEqual(["RISKINT-169.md"]);

    const cyrillic = filterContextTree(tree, "скорингу");
    expect(cyrillic).toHaveLength(1);
    expect(cyrillic[0].children?.[0].children?.map((n) => n.name)).toEqual(["RISKINT-169.md"]);

    expect(filterContextTree(tree, "несуществующий-файл")).toEqual([]);

    expect(collectDirUris(tree)).toEqual([
      "viking://resources/git",
      "viking://resources/git/analytics",
      "viking://resources/specs",
    ]);
  });

  test("formatBytes formats bytes, KB, and MB in Russian", () => {
    expect(formatBytes(512)).toBe("512 Б");
    expect(formatBytes(2048)).toBe("2.0 КБ");
    expect(formatBytes(2 * 1024 * 1024)).toBe("2.00 МБ");
  });
});

describe("uiHelpers (theme, CommandPalette, budget bar, Kanban, SSE filter)", () => {
  test("loadInitialTheme reads only dark/light from sdd_web_theme and survives storage errors", () => {
    const prevWindow = (globalThis as { window?: unknown }).window;
    try {
      (globalThis as { window?: unknown }).window = {
        localStorage: {
          getItem: (k: string) => (k === THEME_STORAGE_KEY ? "light" : null),
        },
      };
      expect(loadInitialTheme()).toBe("light");

      (globalThis as { window?: unknown }).window = {
        localStorage: {
          getItem: () => "invalid-token-value",
        },
      };
      expect(loadInitialTheme()).toBe("dark");

      (globalThis as { window?: unknown }).window = {
        localStorage: {
          getItem: () => {
            throw new Error("SecurityError");
          },
        },
      };
      expect(loadInitialTheme()).toBe("dark");
    } finally {
      (globalThis as { window?: unknown }).window = prevWindow;
    }
  });

  test("filterPaletteCommands matches Cyrillic and Latin queries and respects limit", () => {
    const noop = () => {};
    const commands: PaletteCommand[] = [
      { id: "1", group: "Раздел", title: "Задачи команды", keywords: "tasks kanban", action: noop },
      { id: "2", group: "Задача", title: "RISKINT-169: Интеграция БКИ", subtitle: "В работе", action: noop },
      { id: "3", group: "Спецификация", title: "team-web-ui", subtitle: "approved", action: noop },
    ];
    expect(filterPaletteCommands(commands, "", 2)).toHaveLength(2);
    expect(filterPaletteCommands(commands, "бКи").map((c) => c.id)).toEqual(["2"]);
    expect(filterPaletteCommands(commands, "kanban").map((c) => c.id)).toEqual(["1"]);
    expect(filterPaletteCommands(commands, "нет-совпадений")).toEqual([]);
  });

  test("computePackBreakdown calculates breakdown across reasons and handles over-budget packs", () => {
    const pack: ContextPackResponse = {
      total_bytes: 1200,
      semantic_used: true,
      materials: [
        { material_id: "m1", viking_uri: "viking://resources/a", title: "A", zone: "confirmed", blob_sha256: "sha1", source_version: "v1", reason: "pinned", body_text: "a".repeat(400) },
        { material_id: "m2", viking_uri: "viking://resources/b", title: "B", zone: "team", blob_sha256: "sha2", source_version: "v1", reason: "team_decision", body_text: "b".repeat(300) },
        { material_id: "m3", viking_uri: "viking://resources/c", title: "C", zone: "confirmed", blob_sha256: "sha3", source_version: "v1", reason: "fts", body_text: "c".repeat(200) },
        { material_id: "m4", viking_uri: "viking://resources/d", title: "D", zone: "confirmed", blob_sha256: "sha4", source_version: "v1", reason: "semantic", body_text: "d".repeat(300) },
      ],
    };

    const ok = computePackBreakdown(pack, 2000);
    expect(ok).not.toBeNull();
    expect(ok?.usedPct).toBe(60);
    expect(ok?.overBudget).toBe(false);
    expect(ok?.totals).toEqual({ pinned: 400, team_decision: 300, fts: 200, semantic: 300 });
    expect(ok?.widths.pinned).toBe("20.0%");

    const over = computePackBreakdown(pack, 1000);
    expect(over?.usedPct).toBe(120);
    expect(over?.overBudget).toBe(true);
    const totalWidthPct =
      parseFloat(over!.widths.pinned) +
      parseFloat(over!.widths.team) +
      parseFloat(over!.widths.fts) +
      parseFloat(over!.widths.semantic);
    expect(totalWidthPct).toBeLessThanOrEqual(100.2);

    expect(computePackBreakdown(pack, -500)?.overBudget).toBe(false);
    expect(computePackBreakdown(null, 80000)).toBeNull();
  });

  test("filterStreamEvents filters by category prefix", () => {
    const events: StreamEventEnvelope[] = [
      { seq: 1, kind: "task.updated", entity_id: "t1", revision: 1, summary: "s", created_at: "2026-12-05T00:00:00Z" },
      { seq: 2, kind: "spec.updated", entity_id: "s1", revision: 1, summary: "s", created_at: "2026-12-05T00:00:01Z" },
      { seq: 3, kind: "proposal.created", entity_id: "p1", revision: 1, summary: "s", created_at: "2026-12-05T00:00:02Z" },
      { seq: 4, kind: "context.updated", entity_id: "c1", revision: 1, summary: "s", created_at: "2026-12-05T00:00:03Z" },
      { seq: 5, kind: "admission.recorded", entity_id: "a1", revision: 1, summary: "s", created_at: "2026-12-05T00:00:04Z" },
    ];
    expect(filterStreamEvents(events, "all")).toHaveLength(5);
    expect(filterStreamEvents(events, "task").map((e) => e.seq)).toEqual([1]);
    expect(filterStreamEvents(events, "spec").map((e) => e.seq)).toEqual([2]);
    expect(filterStreamEvents(events, "proposal").map((e) => e.seq)).toEqual([3]);
    expect(filterStreamEvents(events, "context").map((e) => e.seq)).toEqual([4]);
    expect(filterStreamEvents(events, "admission").map((e) => e.seq)).toEqual([5]);
  });

  test("groupTasksByKanban groups active statuses and isolates archived tasks", () => {
    const mk = (id: string, status: Task["status"]): Task => ({
      id,
      title: id,
      description: "",
      status,
      phase: "spec",
      created_by: "u1",
      pinned_uris: [],
      revision: 1,
      created_at: "",
      updated_at: "",
      pins_count: 0,
      proposals_count: 0,
    });
    const grouped = groupTasksByKanban([
      mk("t1", "todo"),
      mk("t2", "in_progress"),
      mk("t3", "in_review"),
      mk("t4", "done"),
      mk("t5", "archived"),
    ]);
    expect(grouped.columns.todo.map((t) => t.id)).toEqual(["t1"]);
    expect(grouped.columns.in_progress.map((t) => t.id)).toEqual(["t2"]);
    expect(grouped.columns.in_review.map((t) => t.id)).toEqual(["t3"]);
    expect(grouped.columns.done.map((t) => t.id)).toEqual(["t4"]);
    expect(grouped.archived.map((t) => t.id)).toEqual(["t5"]);
  });
});
