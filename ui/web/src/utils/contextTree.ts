import type { ContextTreeNode } from "../api/types";

export interface BreadcrumbItem {
  label: string;
  uri: string;
}

/**
 * Разбивает viking://resources/... на кликабельные хлебные крошки.
 */
export function buildBreadcrumbs(uri: string): BreadcrumbItem[] {
  const clean = uri.trim().replace(/\/+$/, "");
  if (clean !== "viking://resources" && !clean.startsWith("viking://resources/")) {
    return [{ label: clean || "viking://resources", uri: clean || "viking://resources" }];
  }
  const rest = clean.slice("viking://resources".length).replace(/^\/+/, "");
  const items: BreadcrumbItem[] = [{ label: "viking://resources", uri: "viking://resources" }];
  if (!rest) return items;

  let acc = "viking://resources";
  for (const seg of rest.split("/")) {
    if (!seg) continue;
    acc += `/${seg}`;
    items.push({ label: seg, uri: acc });
  }
  return items;
}

/**
 * Рекурсивно фильтрует дерево контекста, сохраняя родительские каталоги для совпавших узлов.
 */
export function filterContextTree(nodes: ContextTreeNode[], rawQuery: string): ContextTreeNode[] {
  const q = rawQuery.trim().toLowerCase();
  if (!q) return nodes;

  const out: ContextTreeNode[] = [];
  for (const node of nodes) {
    const selfMatch =
      node.name.toLowerCase().includes(q) ||
      node.uri.toLowerCase().includes(q) ||
      (node.abstract ?? "").toLowerCase().includes(q);

    const filteredChildren = node.children ? filterContextTree(node.children, q) : undefined;
    if (selfMatch) {
      out.push({
        ...node,
        children: filteredChildren && filteredChildren.length > 0 ? filteredChildren : node.children,
      });
    } else if (filteredChildren && filteredChildren.length > 0) {
      out.push({
        ...node,
        children: filteredChildren,
      });
    }
  }
  return out;
}

/**
 * Собирает URI всех директорий дерева (для кнопок "Свернуть все / Развернуть все").
 */
export function collectDirUris(nodes: ContextTreeNode[]): string[] {
  const result: string[] = [];
  const walk = (list: ContextTreeNode[]) => {
    for (const n of list) {
      if (n.is_dir) {
        result.push(n.uri);
        if (n.children) walk(n.children);
      }
    }
  };
  walk(nodes);
  return result;
}

/**
 * Форматирует размер в байтах в человекочитаемый вид.
 */
export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} Б`;
  const kb = bytes / 1024;
  if (kb < 1024) return `${kb.toFixed(1)} КБ`;
  return `${(kb / 1024).toFixed(2)} МБ`;
}
