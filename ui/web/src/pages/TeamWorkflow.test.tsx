import { afterEach, beforeEach, expect, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import { act } from "react";
import type { Root } from "react-dom/client";
import { App } from "../App";

const task = { id: "task-1", title: "Тестовая задача", revision: 1, phase: "spec", status: "todo", spec_slug: "workflow" };
const uri = "viking://resources/docs/example";
const pin = { title: "Инструкция", viking_uri: uri, material_id: "doc", pinned_sha256: "123", outdated: true };
let browser: Window;
let root: Root;
let role = "viewer";
let list: (url: URL) => Promise<Response>;
let patchTask: () => Promise<Response>;
let treeNodes: { uri: string; name: string; is_dir: boolean }[];
let treeFailure: boolean;
let taskOptionsFailure: boolean;
let assemblePack: () => Promise<Response>;
let nodes: URL[];
let calls: URL[];
const restore: (() => void)[] = [];

beforeEach(async () => {
  browser = new Window({ url: "http://localhost/tasks" });
  for (const [key, value] of Object.entries({ window: browser, document: browser.document, IS_REACT_ACT_ENVIRONMENT: true })) {
    const original = Object.getOwnPropertyDescriptor(globalThis, key);
    Object.defineProperty(globalThis, key, { configurable: true, value });
    restore.push(() => original ? Object.defineProperty(globalThis, key, original) : Reflect.deleteProperty(globalThis, key));
  }
  role = "viewer";
  calls = [];
  nodes = [];
  treeFailure = false;
  taskOptionsFailure = false;
  treeNodes = [{ uri, name: "example", is_dir: false }];
  list = async () => Response.json({ tasks: [task] });
  patchTask = async () => Response.json(task);
  assemblePack = async () => Response.json({ materials: [], total_bytes: 0 });
  const transport: { fetch: (input: RequestInfo | URL, init?: RequestInit) => Promise<Response> } = globalThis;
  const fetchMock = spyOn(transport, "fetch").mockImplementation(async (input, init) => {
    const url = new URL(String(input), browser.location.href);
    switch (url.pathname) {
      case "/api/v1/me": return Response.json({ id: "actor", name: "Участник", role });
      case "/api/v1/tasks":
        if (url.searchParams.has("limit")) return taskOptionsFailure ? new Response("", {status:503}) : Response.json({ tasks: [] });
        calls.push(url);
        return list(url);
      case "/api/v1/actors": return Response.json({ actors: [{ id: "actor", name: "Участник" }] });
      case "/api/v1/tasks/task-1":
        if (init?.method === "PATCH") return patchTask();
        return Response.json({ task, pins: [pin, { ...pin, title: "Без ссылки", viking_uri: "", material_id: "other" }], proposals: [], admissions: [] });
      case "/api/v1/context/tree": return treeFailure ? new Response("tree offline", { status: 503 }) : Response.json({ nodes: treeNodes });
      case "/api/v1/search": return Response.json({ hits: [{ material_id: "doc", title: "Документ", viking_uri: uri + "/", source_version: "123", score: 1 }] });
      case "/api/v1/tasks/task-2":
        return Response.json({ task: { ...task, id: "task-2", title: "Вторая" }, pins: [], proposals: [], admissions: [] });
      case "/api/v1/context/pack": return assemblePack();
      case "/api/v1/context/node":
        nodes.push(url);
        return Response.json({ uri: url.searchParams.get("uri") });
      default: return Response.json({});
    }
  });
  restore.push(() => fetchMock.mockRestore());
  const { createRoot } = await import("react-dom/client");
  root = createRoot(document.body.appendChild(document.createElement("div")));
});

afterEach(async () => {
  await act(() => root.unmount());
  await browser.happyDOM.close();
  while (restore.length) restore.pop()!();
});

async function settle(ms = 20) {
  await act(async () => { await Bun.sleep(ms); });
}

async function start() {
  await act(() => root.render(<App />));
  await settle();
}

function button(text: string, selector = "button") {
  const match = Array.from(document.querySelectorAll<HTMLButtonElement>(selector)).find(el => el.textContent?.includes(text));
  if (!match) throw new Error("Missing control: " + text);
  return match;
}

async function click(el: HTMLElement) {
  await act(() => el.click());
  await settle();
}

test("menu and command palette open both named sections", async () => {
  await start();
  for (const [label, path] of [["Материалы команды", "/context"], ["Предложения и согласования", "/governance"]]) {
    await click(button(label, ".nav-item"));
    expect(window.location.pathname).toBe(path!);
    await click(button("Задачи", ".nav-item"));
    await act(() => { browser.dispatchEvent(new browser.KeyboardEvent("keydown", { key: "k", ctrlKey: true })); });
    await click(button(label, ".palette-item"));
    expect(window.location.pathname).toBe(path!);
  }
});

test("task summary precedes edit fields, technical panels use native disclosure, and pin opens its document", async () => {
  await start();
  expect(document.querySelector("#task-edit")).toBeNull();
  await click(button(task.title, ".task-row"));
  const form = document.querySelector("#task-edit")!;
  const link = button("Инструкция (открыть текущую версию)");
  expect(link.compareDocumentPosition(form) & 4).toBe(4);
  expect(document.querySelector("h2")?.textContent).toBeTruthy();
  expect(form.querySelector("input")?.disabled).toBe(true);
  for (const label of ["Пакет контекста", "Допуски по спецификации"]) {
    const summary = button(label, "summary");
    const details = summary.parentElement as HTMLDetailsElement;
    expect(details.open).toBe(false);
    await click(summary);
    expect(details.open).toBe(true);
  }
  expect(() => button("Без ссылки")).toThrow();
  await click(link);
  expect(nodes.at(-1)?.searchParams.get("uri")).toBe(uri);
  expect(nodes.at(-1)?.searchParams.get("layer")).toBe("l2");
  expect(button("example", ".tree-scroll button").getAttribute("aria-current")).toBe("true");
});

async function enterText(input: HTMLInputElement, value: string) {
  await act(() => {
    const setter = Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, "value")!.set!;
    setter.call(input, value);
    input.dispatchEvent(new window.Event("input", { bubbles: true }));
  });
}

test("returning from a pinned document preserves the edit draft", async () => {
  role = "member";
  await start();
  await click(button("На ревью", ".task-shortcuts button"));
  const row = button(task.title, ".task-row");
  await click(row);
  const field = () => document.querySelector<HTMLInputElement>("#task-edit input")!;
  await enterText(field(), "Черновик");
  await click(button("Инструкция (открыть текущую версию)"));
  await click(button("Задачи", ".nav-item"));
  expect(field().value).toBe("Черновик");
  await click(button("Спека: workflow"));
  expect(window.location.pathname).toBe("/governance");
  await click(button("Задачи", ".nav-item"));
  expect(field().value).toBe("Черновик");
  await click(button("Закрыть карточку"));
  expect(document.activeElement).toBe(row);
  expect(calls.at(-1)?.searchParams.get("phase")).toBe("review");
});

test("closing the reader focuses the queue when its task is filtered out", async () => {
  list = async url => Response.json({ tasks: url.search ? [] : [task] });
  await start();
  await click(button(task.title, ".task-row"));
  await click(button("Мои задачи", ".task-shortcuts button"));
  await click(button("Закрыть карточку"));
  expect(document.activeElement).toBe(document.querySelector(".task-queue"));
  expect(calls.at(-1)?.searchParams.get("assignee")).toBe("actor");
});

test("browse folders, temporarily filter the tree, follow breadcrumbs and open a search hit", async () => {
  await start();
  await click(button("Материалы команды", ".nav-item"));
  expect(document.querySelector(".tree-scroll button")?.getAttribute("aria-expanded")).toBe("false");
  const filter = document.querySelector<HTMLInputElement>('[aria-label="Фильтр дерева контекста"]')!;
  await enterText(filter, "example");
  expect(button("example", ".tree-scroll button")).toBeTruthy();
  await enterText(filter, "");
  expect(document.querySelectorAll(".tree-scroll button")).toHaveLength(1);
  await click(button("docs", ".root-entries button"));
  await click(button("example", ".tree-scroll button"));
  expect(nodes.at(-1)?.searchParams.get("layer")).toBe("l2");
  await click(button("docs", ".crumb-btn"));
  expect(nodes.at(-1)?.searchParams.get("uri")).toBe("viking://resources/docs");
  await click(button("Свернуть"));
  await click(button("Гибридный поиск"));
  await enterText(document.querySelector<HTMLInputElement>('input[placeholder^="Точный ID"]')!, "документ");
  await click(button("Найти"));
  await click(button("Открыть в дереве"));
  expect(button("example", ".tree-scroll button").getAttribute("aria-current")).toBe("true");
  expect(nodes.at(-1)?.searchParams.get("layer")).toBe("l2");
});

test("keyboard resizing stops at bounds and a truncated focused name is visible", async () => {
  await start();
  await click(button("Материалы команды", ".nav-item"));
  const divider = document.querySelector<HTMLElement>('[role="separator"]')!;
  const press = async (key: string) => {
    await act(() => { divider.dispatchEvent(new window.KeyboardEvent("keydown", { key, bubbles: true })); });
  };
  for (let i = 0; i < 12; i++) await press("ArrowRight");
  expect(divider.getAttribute("aria-valuenow")).toBe("56");
  for (let i = 0; i < 20; i++) await press("ArrowLeft");
  expect(divider.getAttribute("aria-valuenow")).toBe("24");
  const row = button("docs", ".tree-scroll button");
  const label = row.querySelector(".tree-name")!;
  Object.defineProperties(label, { scrollWidth: { value: 100 }, clientWidth: { value: 32 } });
  await act(() => row.focus());
  expect(document.querySelector(".tree-full-name")?.textContent).toBe("docs");
  await act(() => divider.focus());
  expect(document.querySelector(".tree-full-name")).toBeNull();
});

test("retry restores the tree independently of task list failures", async () => {
  treeFailure = true;
  taskOptionsFailure = true;
  await start();
  await click(button("Материалы команды", ".nav-item"));
  expect(document.querySelector('[role="alert"]')?.textContent).toBe("tree offline");
  expect(document.body.textContent).not.toContain("Загрузка дерева...");
  treeFailure = false;
  await click(document.querySelector<HTMLButtonElement>('[title="Обновить дерево"]')!);
  expect(document.querySelector('[role="alert"]')).toBeNull();
  expect(button("docs", ".root-entries button")).toBeTruthy();
});

test("an absent pinned entry remains readable with an empty resource tree", async () => {
  treeNodes = [];
  await start();
  await click(button(task.title, ".task-row"));
  await click(button("Инструкция (открыть текущую версию)"));
  expect(nodes.at(-1)?.searchParams.get("uri")).toBe(uri);
  await click(button("Корень ресурсов"));
  expect(document.body.textContent).toContain("В корне пока нет материалов.");
});

test("a previous search error disappears while entering a new query", async () => {
  list = async () => new Response("offline", { status: 503 });
  await start();
  expect(document.querySelector('[role="alert"]')).toBeTruthy();
  await enterText(document.querySelector<HTMLInputElement>('input[placeholder^="Поиск по тикету"]')!, "документ");
  expect(document.querySelector('[role="alert"]')).toBeNull();
  expect(document.body.textContent).toContain("Загрузка списка задач");
});

test("a delayed task update refreshes the current filters", async () => {
  role = "member";
  let finish!: (response: Response) => void;
  patchTask = () => new Promise(resolve => { finish = resolve; });
  list = async url => Response.json({ tasks: url.search ? [] : [task] });
  await start();
  await click(button(task.title, ".task-row"));
  await click(button("Implement", ".phase-step"));
  const select = document.querySelector<HTMLSelectElement>('input[placeholder^="Поиск по тикету"] + select')!;
  await act(() => {
    select.selectedIndex = 1;
    select.dispatchEvent(new window.Event("change", { bubbles: true }));
  });
  await settle();
  expect(document.body.textContent).toContain("Сбросить фильтры");
  await act(() => finish(Response.json({ ...task, revision: 2, phase: "implement" })));
  await settle();
  expect(calls.at(-1)?.searchParams.get("status")).toBe(select.value);
  expect(document.body.textContent).toContain("Сбросить фильтры");
});

test("finishing a save keeps the newly opened task and its draft", async () => {
  role = "member";
  list = async () => Response.json({ tasks: [task, { ...task, id: "task-2", title: "Вторая" }] });
  let finish!: (response: Response) => void;
  patchTask = () => new Promise(resolve => { finish = resolve; });
  await start();
  await click(button(task.title, ".task-row"));
  const field = () => document.querySelector<HTMLInputElement>("#task-edit input")!;
  await enterText(field(), "Первая");
  await click(button("Сохранить", "button[form='task-edit']"));
  await click(button("Вторая", ".task-row"));
  await enterText(field(), "Черновик второй");
  await act(() => finish(Response.json({ ...task, revision: 2 })));
  await settle();
  expect(field().value).toBe("Черновик второй");
});

test("a late context pack stays out of the next task", async () => {
  role = "member";
  list = async () => Response.json({ tasks: [task, { ...task, id: "task-2", title: "Вторая" }] });
  let finish!: (response: Response) => void;
  assemblePack = () => new Promise(resolve => { finish = resolve; });
  await start();
  await click(button(task.title, ".task-row"));
  await click(button("Собрать пакет контекста"));
  await click(button("Вторая", ".task-row"));
  await act(() => finish(Response.json({ materials: [], total_bytes: 10, spec: { slug: "first-only" } })));
  await settle();
  expect(document.querySelector(".task-reader")?.textContent).not.toContain("first-only");
});

test("a delayed unfiltered response cannot replace newer search results", async () => {
  let finish!: (response: Response) => void;
  list = url => url.searchParams.has("q")
    ? Promise.resolve(Response.json({ tasks: [] }))
    : new Promise(resolve => { finish = resolve; });
  await start();
  const input = document.querySelector<HTMLInputElement>('input[placeholder^="Поиск по тикету"]')!;
  await act(() => {
    const setter = Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, "value")!.set!;
    setter.call(input, "missing");
    input.dispatchEvent(new window.Event("input", { bubbles: true }));
  });
  await settle(250);
  expect(calls.at(-1)?.searchParams.get("q")).toBe("missing");
  await act(() => finish(Response.json({ tasks: [task] })));
  expect(document.body.textContent).toContain("Сбросить фильтры");
  list = async () => Response.json({ tasks: [task] });
  await click(button("Сбросить фильтры"));
  expect(input.value).toBe("");
  expect(calls.at(-1)?.search).toBe("");
});

for (const mode of ["Список", "Канбан"]) {
  test(mode + ": review phase, working status and personal scope use independent filters", async () => {
    list = async url => Response.json({ tasks: url.searchParams.has("assignee") ? [] : [task] });
    await start();
    await click(button(mode, '[role="tab"]'));
    const shortcut = (label: string) => button(label, ".task-shortcuts button");
    await click(shortcut("В работе"));
    expect(calls.at(-1)?.searchParams.get("status")).toBe("in_progress");
    await click(shortcut("На ревью"));
    expect(calls.at(-1)?.search).toBe("?phase=review");
    await click(shortcut("Мои задачи"));
    expect(calls.at(-1)?.searchParams.get("assignee")).toBe("actor");
    await click(button("Показать задачи команды"));
    expect(calls.at(-1)?.search).toBe("?phase=review");
    await click(shortcut("На ревью"));
    expect(calls.at(-1)?.search).toBe("");
  });
  test(mode + ": empty search resets active filters and restores archive results", async () => {
    list = async url => Response.json({ tasks: url.search ? [] : [{ ...task, status: "archived" }] });
    await start();
    await click(button(mode, '[role="tab"]'));
    const filters = document.querySelector<HTMLInputElement>('input[placeholder^="Поиск по тикету"]')!.parentElement!;
    for (const select of filters.querySelectorAll("select")) {
      await act(() => {
        select.selectedIndex = 1;
        select.dispatchEvent(new window.Event("change", { bubbles: true }));
      });
    }
    await settle();
    expect(calls.at(-1)?.searchParams.size).toBe(3);
    await click(button("Сбросить фильтры"));
    expect(calls.at(-1)?.search).toBe("");
    expect(document.body.textContent).toContain(task.title);
    expect(document.body.textContent).not.toContain("Сбросить фильтры");
  });

  for (const profile of ["viewer", "member"]) {
    test(mode + ": empty project for " + profile, async () => {
      role = profile;
      list = async () => Response.json({ tasks: [] });
      await start();
      await click(button(mode, '[role="tab"]'));
      expect(document.body.textContent).toContain("В команде пока нет задач.");
      expect(document.body.textContent?.includes("Создать первую задачу")).toBe(profile === "member");
    });
  }

  test(mode + ": pending and failed requests never display an empty result", async () => {
    let finish!: (response: Response) => void;
    list = () => new Promise(resolve => { finish = resolve; });
    await start();
    await click(button(mode, '[role="tab"]'));
    expect(document.body.textContent).toContain("Загрузка списка задач");
    expect(document.body.textContent).not.toContain("пока нет задач");
    await act(() => finish(new Response("offline", { status: 503 })));
    expect(document.querySelector('[role="alert"]')).toBeTruthy();
    expect(document.body.textContent).not.toContain("Сбросить фильтры");
  });
}
