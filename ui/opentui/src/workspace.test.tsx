import { expect, test } from "bun:test"
import { KeyCodes } from "@opentui/core/testing"
import { testRender } from "@opentui/solid"
import type { BridgeEvent, Task, TaskDetail, Transport } from "./bridge"
import { Workspace } from "./workspace"

const tasks: Task[] = [
  { ID: "/repo::first", Title: "Wire task context", TaskKey: "SDD-42", RepoName: "architecture", RepoRole: "architecture",
    Branch: "main", WorkDir: "/repo", ChangeName: "first", Phase: "spec", Stage: "SPEC",
    Drifted: false, DoneTasks: 0, TotalTasks: 1, TargetRepoPath: "" },
  { ID: "/repo::second", Title: "Describe turn events", TaskKey: "SDD-61", RepoName: "architecture", RepoRole: "architecture",
    Branch: "main", WorkDir: "/repo", ChangeName: "second", Phase: "spec", Stage: "SPEC",
    Drifted: false, DoneTasks: 0, TotalTasks: 1, TargetRepoPath: "" },
]
const details: TaskDetail = {
  files: [{ Code: " M", Path: "openspec/changes/first/design.md" }],
  branch: "main", head: "bbbbbbbbbbbbbbb", drifted: false, stage: "SPEC", steps: ["go vet", "go test"],
  change: { Name: "first", Files: ["design.md", "proposal.md", "tasks.md", "specs/wire/spec.md", "specs/reader/spec.md"],
    Tasks: [{ Text: "Describe contracts", Checked: false, Section: "Implementation" }], Issues: [] },
}
const addedLine = "+ Updated design with a longer line that needs the full reading pane"

class TestBridge implements Transport {
  constructor(readonly taskList = tasks, readonly taskDetail = details,
    readonly repos = [{ name: "architecture", path: "/repo", role: "architecture" }]) {}
  calls: [string, Record<string, unknown>][] = []
  onEvent: Transport["onEvent"] = () => {}
  onDisconnect: Transport["onDisconnect"] = () => {}
  async connect() { return { version: 1, default_agent: "codex" } }
  close() {}
  async request<T>(method: string, params: Record<string, unknown> = {}) {
    this.calls.push([method, params])
    switch (method) {
      case "tasks.list": return { tasks: this.taskList, preferred_task_id:this.taskList[0]?.ID, repos: this.repos } as T
      case "task.read": return structuredClone(this.taskDetail) as T
      case "task.document": return { body: "Task architecture and boundaries" } as T
      case "git.diff": return { body: "- Previous design\n" + addedLine } as T
      case "operation.cancel": return { requested: true } as T
      default: return { operation_id: "operation-1" } as T
    }
  }
}

async function start(width = 116) {
  const bridge = new TestBridge()
  const view = await testRender(() => <Workspace bridge={bridge} />, { width, height: 28 })
  await view.waitForFrame(frame => frame.includes("Wire task context") && frame.includes("Спросите"))
  return { bridge, view }
}

async function select(view: Awaited<ReturnType<typeof start>>["view"], query: string) {
  view.mockInput.pressKey("o", { ctrl: true })
  await view.renderOnce()
  await view.mockInput.typeText(query)
  view.mockInput.pressEnter()
  await view.renderOnce()
}

test("task picker restores drafts for separate tasks in one repository", async () => {
  const { view } = await start()
  await using cleanup = view
  await view.mockInput.typeText("my draft")
  await select(view, "SDD-61")
  expect(view.captureCharFrame()).toContain("Describe turn events")
  expect(view.captureCharFrame()).not.toContain("my draft")
  await select(view, "SDD-42")
  expect(view.captureCharFrame()).toContain("my draft")
})

test("inspector opens the real diff through the bridge and keeps its section on narrow resize", async () => {
  const { bridge, view } = await start()
  await using cleanup = view
  view.mockInput.pressKey(KeyCodes.F3)
  await view.renderOnce()
  expect(view.captureCharFrame()).toMatch(/M +design\.md/)
  expect(view.captureCharFrame()).toContain("openspec/changes/first")
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes(addedLine) && frame.includes("- Previous design"))
  expect(bridge.calls).toContainEqual(["git.diff", { task_id: tasks[0]!.ID, path: "openspec/changes/first/design.md" }])
  view.resize(72, 22)
  await view.renderOnce()
  expect(view.captureCharFrame()).not.toContain("Продолжить разговор")
  view.mockInput.pressEscape()
  await Bun.sleep(65)
  await view.waitForFrame(frame => frame.includes("Enter открыть"))
  view.mockInput.pressEscape()
  await Bun.sleep(65)
  await view.waitForFrame(frame => frame.includes("Продолжить разговор"))
})

test("streamed events from a different task stay off the active screen", async () => {
  const { bridge, view } = await start()
  await using cleanup = view
  await view.mockInput.typeText("Explain this change")
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("В работе...") && frame.includes("Продолжить разговор"))
  await select(view, "SDD-61")
  const event: BridgeEvent = { operation_id: "operation-1", task_id: tasks[0]!.ID, seq: 1, kind: "assistant", payload: { text: "First task answer" } }
  bridge.onEvent(event)
  await view.renderOnce()
  expect(view.captureCharFrame()).not.toContain("First task answer")
  await select(view, "SDD-42")
  expect(view.captureCharFrame()).toContain("First task answer")

  view.mockInput.pressEscape()
  await Bun.sleep(65)
  expect(bridge.calls).toContainEqual(["operation.cancel", { operation_id: "operation-1" }])
  bridge.onDisconnect()
  await view.waitForFrame(frame => frame.includes("Результат операции неизвестен"))
  view.mockInput.pressKey("l", { ctrl: true })
  await view.waitForFrame(frame => !frame.includes("нет связи") && frame.includes("Продолжить разговор"))
  expect(bridge.calls.filter(call => call[0] === "agent.start")).toHaveLength(1)
})

test("new-task form and check selection send explicit workflow commands", async () => {
  const { bridge, view } = await start()
  await using cleanup = view
  view.mockInput.pressKey(KeyCodes.F4)
  await view.renderOnce()
  view.mockInput.pressArrow("down")
  view.mockInput.pressKey("t", { ctrl: true })
  expect(bridge.calls).toContainEqual(["checks.run", { task_id: tasks[0]!.ID, index: 1 }])
  bridge.onEvent({ operation_id: "operation-1", task_id: tasks[0]!.ID, seq: 1, kind: "finished", payload: { status: "ok" } })

  view.mockInput.pressKey("x", { ctrl: true })
  view.mockInput.pressKey("n")
  await view.waitForFrame(frame => frame.includes("Что нужно сделать?"))
  await view.mockInput.typeText("New design")
  view.mockInput.pressTab()
  await view.mockInput.typeText("SDD-88")
  view.mockInput.pressEnter()
  expect(bridge.calls).toContainEqual(["task.create", { task_id: "", repo_path: "/repo", title: "New design", ticket: "SDD-88", why: "" }])
})

test("the homepage opens a separate command palette and executes slash commands locally", async () => {
  const { bridge, view } = await start()
  await using cleanup = view
  const home = view.captureCharFrame().split("\n")
  const composerRow = home.findIndex(line => line.includes("Спросите о задаче"))
  expect(composerRow).toBeGreaterThan(7)
  expect(home[composerRow]!.indexOf("Спросите о задаче")).toBeGreaterThan(15)

  view.mockInput.pressKey("p", { ctrl: true })
  await view.waitForFrame(frame => frame.includes("Поиск команд") && frame.includes("Рабочая область"))
  await view.mockInput.typeText("/sessions")
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("Describe turn events"))
  view.mockInput.pressEscape()
  await Bun.sleep(65)

  await view.mockInput.typeText("/spec")
  await view.waitForFrame(frame => frame.includes("Открыть документы"))
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("design.md"))
  expect(bridge.calls.filter(call => call[0] === "agent.start")).toHaveLength(0)
})

test("slash commands stay local when text and Enter arrive in a single input batch", async () => {
  const { bridge, view } = await start()
  await using cleanup = view
  view.renderer.stdin.emit("data", Buffer.from("/spec\r"))
  await view.waitForFrame(frame => frame.includes("design.md"))
  expect(bridge.calls.filter(call => call[0] === "agent.start")).toHaveLength(0)
})

test("wide sessions provide an optional context sidebar and Tab cycles agents from home", async () => {
  const { view } = await start(132)
  await using cleanup = view
  view.mockInput.pressTab()
  await view.waitForFrame(frame => frame.includes("Pi Go"))
  await select(view, "SDD-42")
  expect(view.captureCharFrame()).toContain("скрыть")
  view.mockInput.pressKey("x", { ctrl: true })
  view.mockInput.pressKey("b")
  await view.renderOnce()
  expect(view.captureCharFrame()).not.toContain("скрыть")
})

test("task tabs switch, close, and reopen without losing a draft", async () => {
  const { view } = await start()
  await using cleanup = view
  await select(view, "SDD-42")
  await view.mockInput.typeText("alpha draft")
  await select(view, "SDD-61")
  await view.waitForFrame(frame => frame.includes("Describe turn events") && frame.includes("Wire task context"))
  view.renderer.stdin.emit("data", Buffer.from("\u001b[9;5u"))
  await view.waitForFrame(frame => frame.includes("alpha draft"))

  view.mockInput.pressKey("x", { ctrl: true })
  view.mockInput.pressKey("w")
  await view.waitForFrame(frame => frame.includes("Describe turn events") && !frame.includes("Wire task context"))
  view.mockInput.pressKey("p", { ctrl: true })
  await view.renderOnce()
  await view.mockInput.typeText("reopen")
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("alpha draft") && frame.includes("Wire task context"))
})

test("tool completions update the original rows and expandable output stays in the transcript", async () => {
  const { bridge, view } = await start()
  await using cleanup = view
  await view.mockInput.typeText("Review the task")
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("В работе..."))
  const envelope = { operation_id: "operation-1", task_id: tasks[0]!.ID }
  bridge.onEvent({ ...envelope, seq: 1, kind: "tool", payload: { id: "one", name: "command_execution", status: "first check", state: "tool_start" } })
  bridge.onEvent({ ...envelope, seq: 2, kind: "tool", payload: { id: "two", name: "command_execution", status: "second check", state: "tool_start" } })
  bridge.onEvent({ ...envelope, seq: 3, kind: "assistant", payload: { text: "Review in progress." } })
  bridge.onEvent({ ...envelope, seq: 4, kind: "tool", payload: { id: "two", name: "command_execution", status: "completed", state: "tool_end", failed: true, output: "second check output" } })
  bridge.onEvent({ ...envelope, seq: 5, kind: "tool", payload: { id: "one", name: "command_execution", status: "completed", state: "tool_end", output: "first check output" } })
  const before = await view.waitForFrame(frame => frame.includes("ошибка") && frame.includes("готово"))
  expect(before.match(/Терминал/g)).toHaveLength(2)
  expect(before).not.toContain("second check output")

  view.mockInput.pressKey("x", { ctrl: true })
  view.mockInput.pressKey("t")
  const after = await view.waitForFrame(frame => frame.includes("first check output") && frame.includes("second check output"))
  expect(after.indexOf("first check output")).toBeLessThan(after.indexOf("second check output"))
})

test("Documents, Checklist, and workspace tasks have separate lists and actions", async () => {
  const { bridge, view } = await start()
  await using cleanup = view
  view.mockInput.pressKey(KeyCodes.F2)
  const documents = await view.waitForFrame(frame => frame.includes("proposal.md"))
  expect(documents).not.toContain("tasks.md")
  expect(documents).not.toContain("Describe contracts")

  view.mockInput.pressKey(KeyCodes.F5)
  const checklist = await view.waitForFrame(frame => frame.includes("Describe contracts"))
  expect(checklist).toContain("0/1 выполнено")
  expect(checklist).toContain("Implementation")
  expect(checklist).not.toContain("proposal.md")
  view.mockInput.pressEnter()
  expect(bridge.calls).toContainEqual(["task.toggle", { task_id: tasks[0]!.ID, index: 0, text: "Describe contracts", checked: false }])

  view.mockInput.pressKey("o", { ctrl: true })
  await view.waitForFrame(frame => frame.includes("Поиск задач"))
  await view.mockInput.typeText("proposal.md")
  await view.waitForFrame(frame => frame.includes("Ничего не найдено"))
})

for (const width of [72, 132]) {
  test("document filter retains selection after reading at width " + width, async () => {
    const { bridge, view } = await start(width)
    await using cleanup = view
    view.mockInput.pressKey(KeyCodes.F2)
    await view.waitForFrame(frame => frame.includes("фильтр по пути"))
    view.mockInput.pressKey("/")
    await view.waitForFrame(frame => frame.includes("Фильтр по пути"))
    await view.mockInput.typeText("specs/")
    view.mockInput.pressArrow("down")
    view.mockInput.pressEnter()
    await view.waitForFrame(frame => frame.includes("Task architecture and boundaries"))
    expect(bridge.calls).toContainEqual(["task.document", { task_id: tasks[0]!.ID, path: "specs/reader/spec.md" }])
    view.mockInput.pressEscape()
    await Bun.sleep(65)
    await view.waitForFrame(frame => frame.includes("Esc убрать фильтр") && !frame.includes("Esc назад"))
    expect(view.captureCharFrame()).not.toContain("proposal.md")
    view.mockInput.pressEnter()
    await view.waitForFrame(frame => frame.includes("specs/reader/spec.md"))
    view.mockInput.pressEscape()
    await Bun.sleep(65)
    await view.waitForFrame(frame => !frame.includes("Esc назад"))
    view.mockInput.pressEscape()
    await Bun.sleep(65)
    await view.waitForFrame(frame => frame.includes("proposal.md"))
    expect(bridge.calls.some(call => call[0] === "agent.start")).toBe(false)
  })
}

test("first launch leads directly into the task creation flow", async () => {
  const view = await testRender(() => <Workspace bridge={new TestBridge([])} />, { width: 72, height: 22 })
  await using cleanup = view
  await view.waitForFrame(frame => frame.includes("Создать первую задачу"))
  view.mockInput.pressKey("n", { ctrl: true })
  await view.waitForFrame(frame => frame.includes("Что нужно сделать?"))
})

for (const state of ["invalid", "failed", "done"] as const) {
  test("next action opens the relevant evidence for " + state, async () => {
    const task = { ...tasks[0]!, Phase: state === "invalid" ? "spec" as const : "implement" as const }
    const data = structuredClone(details)
    data.stage = state === "done" ? "DONE" : state === "invalid" ? "SPEC" : "VERIFY"
    if (state === "invalid") data.change!.Issues = [{ Path: "design.md", Message: "Missing design" }]
    else data.verification = { status: state === "done" ? "passed" : "failed", results: [
      { name: "go test", passed: state === "done", duration_ms: 10, exit_code: state === "done" ? 0 : 1, output: "failure in TestPlan" },
    ] }
    const bridge = new TestBridge([task], data)
    const view = await testRender(() => <Workspace bridge={bridge} />, { width: 82, height: 24 })
    await using cleanup = view
    const action = { invalid: "Ошибки спецификации", failed: "Разобрать сбой", done: "Посмотреть результаты" }[state]
    await view.waitForFrame(frame => frame.includes(action))
    view.mockInput.pressKey("r", { ctrl: true })
    const expected = { invalid: "Missing design", failed: "failure in TestPlan", done: "План пройден" }[state]
    await view.waitForFrame(frame => frame.includes(expected))
    expect(bridge.calls.some(([method]) => method === "checks.run" || method === "task.advance")).toBe(false)
  })
}

test("creation keeps a draft through validation and repository changes, then clears it on success", async () => {
  const bridge = new TestBridge(tasks, details, [
    { name: "architecture", path: "/repo", role: "architecture" },
    { name: "service", path: "/service", role: "code" },
  ])
  const view = await testRender(() => <Workspace bridge={bridge} />, { width: 82, height: 24 })
  await using cleanup = view
  await view.waitForFrame(frame => frame.includes("Wire task context"))
  view.mockInput.pressKey("n", { ctrl: true })
  await view.waitForFrame(frame => frame.includes("Поиск репозиториев"))
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("Что нужно сделать?"))
  view.mockInput.pressTab()
  await view.mockInput.typeText("SDD-777")
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("Введите название задачи."))
  await view.mockInput.typeText("Review caching")
  await view.waitForFrame(frame => !frame.includes("Введите название задачи."))
  view.mockInput.pressTab()
  view.mockInput.pressTab()
  await view.mockInput.typeText("Reduce latency")
  view.mockInput.pressEscape()
  await Bun.sleep(65)
  await view.waitForFrame(frame => frame.includes("Поиск репозиториев"))
  await view.mockInput.typeText("service")
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("SDD-777") && frame.includes("Reduce latency"))
  view.mockInput.pressEnter()
  expect(bridge.calls).toContainEqual(["task.create", {
    task_id: "", repo_path: "/service", title: "Review caching", ticket: "SDD-777", why: "Reduce latency",
  }])
  await view.waitForFrame(frame => frame.includes("Создание задачи..."))
  bridge.onEvent({ task_id: "", operation_id: "operation-1", seq: 1, kind: "finished",
    payload: { status: "ok", select_task_id: tasks[1]!.ID } })
  await view.waitForFrame(frame => frame.includes("Describe turn events") && frame.includes("Продолжить разговор"))
  view.mockInput.pressKey("n", { ctrl: true })
  await view.waitForFrame(frame => frame.includes("Поиск репозиториев"))
  view.mockInput.pressEnter()
  const fresh = await view.waitForFrame(frame => frame.includes("Что нужно сделать?"))
  expect(fresh).not.toContain("SDD-777")
  expect(fresh).not.toContain("Reduce latency")
})

test("a failed check operation on a closed tab stays discoverable from its task", async () => {
  const { bridge, view } = await start()
  await using cleanup = view
  await select(view, "SDD-61")
  await select(view, "SDD-42")
  view.mockInput.pressKey(KeyCodes.F4)
  await view.renderOnce()
  view.mockInput.pressKey("t", { ctrl: true })
  await view.waitForFrame(frame => frame.includes("В работе..."))
  view.mockInput.pressKey("x", { ctrl: true })
  view.mockInput.pressKey("w")
  await view.waitForFrame(frame => frame.includes("SDD-61") && !frame.includes("SDD-42"))
  bridge.onEvent({ task_id: tasks[0]!.ID, operation_id: "operation-1", seq: 1, kind: "finished",
    payload: { status: "error", message: "Check plan unavailable" } })
  await view.renderOnce()
  expect(view.captureCharFrame()).not.toContain("Check plan unavailable")
  view.mockInput.pressKey("o", { ctrl: true })
  await view.waitForFrame(frame => frame.includes("требует внимания"))
  await view.mockInput.typeText("SDD-42")
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("Check plan unavailable"))
  view.mockInput.pressKey("o", { ctrl: true })
  await view.waitForFrame(frame => frame.includes("Поиск задач") && !frame.includes("требует внимания"))
})

test("selecting a task while discovery is pending keeps the selected draft and document", async () => {
  const { bridge, view } = await start()
  await using cleanup = view
  view.mockInput.pressKey("n", { ctrl: true })
  await view.waitForFrame(frame => frame.includes("Что нужно сделать?"))
  await view.mockInput.typeText("Third task")
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("Создание задачи..."))
  const original = bridge.request.bind(bridge)
  const entered = Promise.withResolvers<void>()
  const pending = Promise.withResolvers<void>()
  bridge.request = async <T,>(method: string, params = {}) => {
    if (method === "tasks.list") { entered.resolve(); await pending.promise }
    return original<T>(method, params)
  }
  bridge.onEvent({ task_id: "", operation_id: "operation-1", seq: 1, kind: "finished",
    payload: { status: "ok", select_task_id: tasks[0]!.ID } })
  await entered.promise
  await select(view, "SDD-61")
  await view.mockInput.typeText("continue this draft")
  view.mockInput.pressKey(KeyCodes.F2)
  await view.waitForFrame(frame => frame.includes("proposal.md"))
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("Task architecture and boundaries"))
  pending.resolve()
  const after = await view.waitForFrame(frame => !frame.includes("Обновление данных...") && frame.includes("Esc назад"))
  expect(after).toContain("Task architecture and boundaries")
  expect(bridge.calls.filter(([method]) => method === "task.read").at(-1)?.[1].task_id).toBe(tasks[1]!.ID)
  view.mockInput.pressEscape()
  await Bun.sleep(65)
  await view.waitForFrame(frame => frame.includes("continue this draft"))
})

for (const width of [64, 124]) {
  test("a check reruns and updates its open output at width " + width, async () => {
    const data = structuredClone(details)
    const previous = { name: "go test", passed: false, exit_code: 3, duration_ms: 1400, output: "previous failure" }
    data.verification = { status: "failed", results: [previous] }
    const bridge = new TestBridge(tasks, data)
    const view = await testRender(() => <Workspace bridge={bridge} />, { width, height: 22 })
    await using cleanup = view
    await view.waitForFrame(frame => frame.includes("Wire task context"))
    view.mockInput.pressKey(KeyCodes.F4)
    const checksBefore = await view.waitForFrame(frame => frame.includes("Enter вывод"))
    expect(checksBefore).toContain("СБОЙ")
    view.mockInput.pressArrow("down")
    view.mockInput.pressEnter()
    const before = await view.waitForFrame(frame => frame.includes("previous failure") && frame.includes("Повторить шаг"))
    expect(before).toContain("Ошибка")
    expect(before).toContain("код 3")
    expect(before).toContain("1.4 с")
    view.mockInput.pressKey("t", { ctrl: true })
    await view.waitForFrame(frame => frame.includes("выполняется"))
    view.mockInput.pressKey("t", { ctrl: true })
    expect(bridge.calls.filter(([method]) => method === "checks.run")).toEqual([
      ["checks.run", { task_id: tasks[0]!.ID, index: 1 }],
    ])
    data.verification = { status: "step_passed", results: [{ ...previous, passed: true, exit_code: 0, duration_ms: 52, output: "new output" }] }
    const op = { operation_id: "operation-1", task_id: tasks[0]!.ID }
    bridge.onEvent({ ...op, seq: 1, kind: "checks", payload: data.verification })
    bridge.onEvent({ ...op, seq: 2, kind: "finished", payload: { status: "ok" } })
    const after = await view.waitForFrame(frame => frame.includes("new output") && frame.includes("Повторить шаг"))
    expect(after).toContain("Пройдена")
    expect(after).toContain("код 0")
    expect(after).toContain("52 мс")
    expect(after).not.toContain("previous failure")
    view.mockInput.pressEscape()
    await Bun.sleep(65)
    const checksAfter = await view.waitForFrame(frame => frame.includes("Enter вывод"))
    expect(checksAfter).toContain("ОК")
    view.mockInput.pressEnter()
    await view.waitForFrame(frame => frame.includes("new output"))
  })
}

test("command palette scopes document filtering and single-check execution to the open view", async () => {
  const { bridge, view } = await start(72)
  await using cleanup = view
  view.mockInput.pressKey(KeyCodes.F2)
  await view.waitForFrame(frame => frame.includes("proposal.md"))
  view.mockInput.pressKey("p", { ctrl: true })
  await view.waitForFrame(frame => frame.includes("Фильтр документов по пути"))
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("Фильтр по пути"))
  await view.mockInput.typeText("proposal")
  await view.waitForFrame(frame => frame.includes("proposal.md") && !frame.includes("design.md"))
  view.mockInput.pressKey(KeyCodes.F4)
  await view.waitForFrame(frame => frame.includes("Enter вывод"))
  view.mockInput.pressArrow("down")
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("Esc назад"))
  view.mockInput.pressKey("p", { ctrl: true })
  const palette = await view.waitForFrame(frame => frame.includes("Запустить эту проверку"))
  expect(palette).not.toContain("Фильтр документов по пути")
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("выполняется"))
  expect(bridge.calls).toContainEqual(["checks.run", { task_id: tasks[0]!.ID, index: 1 }])
})

for (const width of [64,120]) {
  test("team material search pins the displayed edition and preserves the task draft at " + width, async () => {
    const {bridge,view}=await start(width)
    await using cleanup=view
    const sha="a".repeat(64)
    const original=bridge.request.bind(bridge)
    bridge.request=async <T,>(method:string,params={})=>{
      const record=await original<T>(method,params)
      switch(method){
        case "team.actor":return {role:"member"} as T
        case "team.search":return [{title:"SSO protocol",material_id:"sso",blob_sha256:sha,source_version:"v1",external_key:"guides/auth"}] as T
        case "team.read":return {text:"Persist exact version"} as T
        case "task.pins":return {items:[]} as T
        case "task.automatic":return [] as T
        case "task.pin":return {prepared:true} as T
        default:return record
      }
    }
    await view.mockInput.typeText("my current draft")
    view.mockInput.pressKey(KeyCodes.F6)
    await view.waitForFrame(frame=>frame.includes("Поиск по базе команды"))
    await view.mockInput.typeText("SSO")
    view.mockInput.pressEnter()
    await view.waitForFrame(frame=>frame.includes("SSO protocol"))
    view.mockInput.pressEnter()
    await view.waitForFrame(frame=>frame.includes("Persist exact version"))
    view.mockInput.pressKey("s",{ctrl:true})
    await view.waitForFrame(frame=>frame.includes("Доступно агенту"))
    expect(bridge.calls).toContainEqual(["task.pin",{task_id:tasks[0]!.ID,material_id:"sso",sha256:sha,expected:""}])
    view.mockInput.pressKey(KeyCodes.F6)
    await view.waitForFrame(frame=>frame.includes("my current draft"))
  })
}

test("keyboard submission and exact-edition review in the team queue", async () => {
  const {bridge,view}=await start(64)
  await using cleanup=view
  const sha="b".repeat(64)
  const original=bridge.request.bind(bridge)
  bridge.request=async <T,>(method:string,params={})=>{
    const record=await original<T>(method,params)
    if(method==="team.actor")return {role:"admin"} as T
    if(method==="team.proposals")return [{id:"p",status:"pending",title:"New rule",body_text:"Review this text",blob_sha256:sha}] as T
    return record
  }
  view.mockInput.pressKey(KeyCodes.F6)
  await view.waitForFrame(frame=>frame.includes("Предложить решение"))
  view.mockInput.pressKey("n",{ctrl:true})
  await view.waitForFrame(frame=>frame.includes("Заголовок"))
  await view.mockInput.typeText("New rule")
  view.mockInput.pressTab()
  await view.mockInput.typeText("Review this text")
  view.mockInput.pressKey("s",{ctrl:true})
  await view.waitForFrame(frame=>frame.includes("Ожидают") && frame.includes("New rule"))
  expect(bridge.calls).toContainEqual(["team.propose",{task_id:tasks[0]!.ID,kind:"decision",title:"New rule",text:"Review this text"}])
  view.mockInput.pressEnter()
  await view.waitForFrame(frame=>frame.includes("Review this text"))
  view.mockInput.pressKey("a",{ctrl:true})
  await view.waitForFrame(frame=>frame.includes("Утвердить редакцию"))
  view.mockInput.pressKey("s",{ctrl:true})
  await view.waitForFrame(frame=>frame.includes("Приняты"))
  expect(bridge.calls).toContainEqual(["team.approve",{proposal_id:"p",sha256:sha,text:""}])
})

test("reading windows compare two sources and keep the query and task draft", async () => {
  const {view}=await start(120)
  await using cleanup=view
  await view.mockInput.typeText("unsent draft")
  view.mockInput.pressKey(KeyCodes.F2)
  await view.waitForFrame(f=>f.includes("proposal.md"))
  view.mockInput.pressEnter()
  await view.waitForFrame(f=>f.includes("Task architecture and boundaries"))
  view.mockInput.pressKey(KeyCodes.F7)
  await view.waitForFrame(f=>f.includes("Окна 1/1"))
  view.mockInput.pressKey("/")
  await view.waitForFrame(f=>f.includes("Найти в окне"))
  await view.mockInput.typeText("boundaries")
  view.mockInput.pressEnter()
  await view.waitForFrame(f=>f.includes("1/1 n/N"))
  view.mockInput.pressKey(KeyCodes.F8)
  await view.waitForFrame(f=>f.includes("Esc назад"))
  view.mockInput.pressKey(KeyCodes.F3)
  await view.waitForFrame(f=>f.includes("Enter открыть"))
  view.mockInput.pressEnter()
  await view.waitForFrame(f=>f.includes(addedLine))
  view.mockInput.pressKey(KeyCodes.F7)
  await view.waitForFrame(f=>f.includes("Окна 2/2"))
  view.mockInput.pressKey(KeyCodes.F2)
  await view.waitForFrame(f=>f.includes("Task architecture") && f.includes("Updated design"))
  view.resize(64,24)
  await view.waitForFrame(f=>!f.includes("Task architecture") && f.includes("Updated design"))
  view.mockInput.pressTab()
  await view.waitForFrame(f=>f.includes("Task architecture") && f.includes("1/1 n/N"))
  view.mockInput.pressKey("w",{ctrl:true})
  await view.waitForFrame(f=>f.includes("Окна 1/1") && f.includes("Updated design"))
  view.mockInput.pressKey("w",{ctrl:true})
  await view.waitForFrame(f=>f.includes("Esc назад"))
  view.mockInput.pressEscape()
  await Bun.sleep(65)
  view.mockInput.pressEscape()
  await Bun.sleep(65)
  await view.waitForFrame(f=>f.includes("unsent draft"))
})

test("workspace renders Russian labels across inspector, pickers, checks, and reading windows", async () => {
  const data = structuredClone(details)
  data.stage = ""
  data.pinned_spec_sha = "abcdef1234567890"
  data.admission = { passed: true, created_at: "2026-01-01T00:00:00Z" }
  data.steps = []
  const taskList = [{ ...tasks[0]!, Stage: "", Phase: "review" as const }, tasks[1]!]
  const bridge = new TestBridge(taskList, data, [
    { name: "architecture", path: "/repo", role: "architecture" },
    { name: "service", path: "/service", role: "code" },
  ])
  const view = await testRender(() => <Workspace bridge={bridge} />, { width: 120, height: 28 })
  await using cleanup = view
  await view.waitForFrame(frame => frame.includes("Ревью") && frame.includes("Спросите о задаче"))

  view.mockInput.pressKey(KeyCodes.F2)
  await view.waitForFrame(frame => frame.includes("Закреплено abcdef123456"))

  view.mockInput.pressKey(KeyCodes.F4)
  const checks = await view.waitForFrame(frame => frame.includes("Файл .harness/checks.json") && frame.includes("найден."))
  expect(checks).toContain("Локальный допуск пройден")

  view.mockInput.pressKey("n", { ctrl: true })
  const repoPicker = await view.waitForFrame(frame => frame.includes("Поиск репозиториев"))
  expect(repoPicker).toContain("архитектура / /repo")
  expect(repoPicker).toContain("код / /service")
  view.mockInput.pressEscape()
  await Bun.sleep(65)

  view.mockInput.pressEscape()
  await Bun.sleep(65)
  await view.mockInput.typeText("Run checks")
  view.mockInput.pressEnter()
  await view.waitForFrame(frame => frame.includes("В работе..."))

  view.mockInput.pressKey("o", { ctrl: true })
  await view.waitForFrame(frame => frame.includes("Поиск задач") && frame.includes("в работе"))
  view.mockInput.pressEscape()
  await Bun.sleep(65)

  const op = { operation_id: "operation-1", task_id: taskList[0]!.ID }
  bridge.onEvent({ ...op, seq: 1, kind: "tool", payload: { id: "t1", name: "", status: "custom step", state: "tool_start" } })
  bridge.onEvent({ ...op, seq: 2, kind: "checks", payload: { status: "failed", results: [
    { name: "go vet", passed: false, exit_code: 1, duration_ms: 15, output: "vet error" },
  ] } })
  bridge.onEvent({ ...op, seq: 3, kind: "assistant", payload: { text: "Done reviewing" } })
  const sessionFrame = await view.waitForFrame(frame => frame.includes("Не пройдены проверки: go vet"))
  expect(sessionFrame).toContain("Инструмент")

  view.mockInput.pressKey(KeyCodes.F7)
  const readerFrame = await view.waitForFrame(frame => frame.includes("Окна 1/1") && frame.includes("Done reviewing"))
  expect(readerFrame).toContain("Вы")
  expect(readerFrame).toContain("Агент")
  expect(readerFrame).toContain("Система")
})
