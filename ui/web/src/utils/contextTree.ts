import type { ContextTreeNode } from "../api/types";

export const resourceRoot = "viking://resources";

export function buildResourceTree(records: ContextTreeNode[]): ContextTreeNode[] {
  const root: ContextTreeNode = { uri: resourceRoot, name: "", is_dir: true, children: [] };
  const byURI = new Map([[resourceRoot, root]]);

  function visit(record: ContextTreeNode) {
    const uri = record.uri.replace(/\/+$/, "");
    if (uri.startsWith(resourceRoot + "/")) {
      let parent = root;
      for (const name of uri.slice(resourceRoot.length + 1).split("/")) {
        const path = parent.uri + "/" + name;
        let node = byURI.get(path);
        if (!node) {
          node = { uri: path, name, is_dir: false };
          byURI.set(path, node);
          (parent.children ??= []).push(node);
        }
        parent.is_dir = true;
        parent = node;
      }
      const { children, ...fields } = record;
      Object.assign(parent, fields, {
        uri,
        name: record.name || parent.name,
        is_dir: parent.is_dir || record.is_dir || Boolean(children?.length),
      });
    }
    record.children?.forEach(visit);
  }

  records.forEach(visit);
  return root.children!;
}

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
        children: filteredChildren,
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
