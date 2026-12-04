import { ReadingWindows, type ReadingWindow } from "./reading-windows"
import { Team } from "./team"
import { useKeyboard, useRenderer, useTerminalDimensions } from "@opentui/solid"
import { RGBA, TextAttributes, type ScrollBoxRenderable, type TextareaRenderable } from "@opentui/core"
import { For, Show, createMemo, createSignal, onCleanup, onMount, untrack } from "solid-js"
import { createStore } from "solid-js/store"
import type { BridgeEvent, Repo, Task, TaskDetail, Transport } from "./bridge"
import { Inspector, sectionLabels, type InspectorRow, type Section } from "./inspector"
import { Composer, Transcript, type Command, type Message } from "./conversation"
import { DocumentView, type Document } from "./document"
import { SessionTabs, type SessionTab } from "./session-tabs"
import { ContextSidebar } from "./context-sidebar"
import { SearchPicker } from "./search-picker"

import { colors } from "./theme"

type Session = { draft: string; messages: Message[]; agent: string; running?: string; attention?: boolean; detail?: TaskDetail }
type Operation = { taskID: string; method: string; seq: number; navigation: number }
type Overlay = "commands" | "tasks" | "agents" | "new-repo" | "target" | "new"
type Notice = { text: string; error?: boolean }
const agents = [
  { value: "agy", title: "Antigravity", description: "agy" },
  { value: "codex", title: "Codex", description: "codex" },
  { value: "pigo", title: "Pi Go", description: "pi-go" },
]
const emptySession: Session = { draft: "", messages: [], agent: "" }
const phaseLabels = { spec: "Спецификация", implement: "Реализация", review: "Ревью" }
const stageLabels: Record<string, string> = { TASK: "Постановка", SPEC: "Спецификация", IMPL: "Реализация", VERIFY: "Проверка", DONE: "Готово" }
const repoRoleLabels: Record<string, string> = { code: "код", architecture: "архитектура" }
const senderLabels: Record<string, string> = { You: "Вы", Agent: "Агент", Workspace: "Система", Tool: "Инструмент" }
const backdrop = RGBA.fromInts(0, 0, 0, 150)

function errorText(error: unknown) {
  return error instanceof Error ? error.message : "Не удалось выполнить операцию."
}

function taskLabel(task: Task) {
  const title = task.Title.replace(/^OpenSpec change:\s*/i, "")
  return task.TaskKey && task.TaskKey !== task.ChangeName && task.TaskKey !== title
    ? task.TaskKey + "  " + title
    : title
}

export function Workspace(props: { bridge: Transport }) {
  const [openPins,setOpenPins] = createSignal(false)
  const [proposalText,setProposalText] = createSignal<string>()
  const [team, setTeam] = createSignal(false)
  const renderer = useRenderer()
  const dimensions = useTerminalDimensions()
  const [tasks, setTasks] = createSignal<Task[]>([])
  const [repos, setRepos] = createSignal<Repo[]>([])
  const [taskID, setTaskID] = createSignal("")
  const [defaultAgent, setDefaultAgent] = createSignal("agy")
  const [connected, setConnected] = createSignal(false)
  const [refreshing, setRefreshing] = createSignal(false)
  const [notice, setNotice] = createSignal<Notice>({ text: "Подключение..." })
  const [overlay, setOverlay] = createSignal<Overlay>()
  const [query, setQuery] = createSignal("")
  const [cursor, setCursor] = createSignal(0)
  const [showInspector, setShowInspector] = createSignal(false)
  const [sidebar, setSidebar] = createSignal<boolean>()
  const [screen, setScreen] = createSignal<"home" | "session">("home")
  const [tabIDs, setTabIDs] = createSignal<string[]>([])
  const [closedTabs, setClosedTabs] = createSignal<string[]>([])
  const [leader, setLeader] = createSignal(false)
  const [slashCursor, setSlashCursor] = createSignal(0)
  const [inspectorFocus, setInspectorFocus] = createSignal(false)
  const [section, setSection] = createSignal<Section>("Documents")
  const [inspectorCursor, setInspectorCursor] = createSignal(0)
  const [documentFilter, setDocumentFilter] = createSignal<string>()
  const [document, setDocument] = createSignal<Document>()
  const [newRepo, setNewRepo] = createSignal<Repo>()
  const [title, setTitle] = createSignal("")
  const [ticket, setTicket] = createSignal("")
  const [why, setWhy] = createSignal("")
  const [titleRequired, setTitleRequired] = createSignal(false)
  const [formField, setFormField] = createSignal(0)
  const [sessions, setSessions] = createStore<Record<string, Session>>({})
  const operations = new Map<string, Operation>()
  const starting = new Set<string>()
  const readVersions = new Map<string, number>()
  const chatPositions = new Map<string, number>()
  let navigationVersion = 0
  let refreshVersion = 0
  let documentVersion = 0
  let composer: TextareaRenderable | undefined
  let chatView: ScrollBoxRenderable | undefined
  let leaderTimer: ReturnType<typeof setTimeout> | undefined

  const active = createMemo(() => tasks().find(task => task.ID === taskID()))
  const sessionTabs = createMemo<SessionTab[]>(() => {
    const available = new Map(tasks().map(task => [task.ID, task]))
    return tabIDs().flatMap(id => {
      const task = available.get(id)
      return task ? [{ id, label: taskLabel(task), running: !!sessions[id]?.running, attention: !!sessions[id]?.attention }] : []
    })
  })
  const session = () => sessions[taskID()] ?? emptySession
  const agent = () => session().agent || defaultAgent()
  const detail = () => session().detail
  const narrow = () => dimensions().width < 100
  const stage = () => {
    const task = active()
    return task ? stageLabels[detail()?.stage || task.Stage] || phaseLabels[task.Phase] : ""
  }
  const home = () => screen() === "home"
  const sidebarVisible = () => !home() && !showInspector() && !narrow() && (sidebar() ?? dimensions().width >= 118)
  const agentName = () => agents.find(item => item.value === agent())?.title ?? agent()
  const commands = createMemo<Command[]>(() => {
    const workspace: Command[] = [
      { value: "sessions", title: "Выбрать задачу", description: "/sessions", shortcut: "ctrl+o" },
      { value: "new", title: "Новая задача", description: "/new", shortcut: "ctrl+x n" },
      { value: "agents", title: "Сменить агента", description: "/agents", shortcut: "tab" },
      { value: "refresh", title: "Обновить данные", description: "/refresh", shortcut: "ctrl+l" },
    ]
    const task: Command[] = active() ? [
      {value:"materials", title:"Материалы команды", description:"/materials"},
      { value: "spec", title: "Открыть документы", description: "/spec", shortcut: "f2" },
      { value: "checklist", title: "Открыть чеклист", description: "/checklist", shortcut: "f5" },
      { value: "diff", title: "Посмотреть изменения", description: "/diff", shortcut: "f3" },
      { value: "checks", title: "Открыть проверки", description: "/checks", shortcut: "f4" },
      { value: "verify", title: "Запустить все проверки", description: "/verify" },
      { value: "next", title: nextAction().label, description: "/next", shortcut: "ctrl+r" },
      { value: "sidebar", title: "Панель задачи", description: "/sidebar", shortcut: "ctrl+x b" },
    ] : []
    const inSession: Command[] = []
    if (!home()) inSession.push({ value: "home", title: "На главную", description: "/home", shortcut: "ctrl+x h" })
    if (!home() && tabIDs().length) inSession.push({ value: "close", title: "Закрыть вкладку", description: "/close", shortcut: "ctrl+x w" })
    if (closedTabs().length) inSession.push({ value: "reopen", title: "Вернуть вкладку", description: "/reopen", shortcut: "ctrl+shift+t" })
    if (session().messages.some(message => message.tool)) {
      inSession.push({ value: "tools", title: "Подробности вызовов", description: "/tools", shortcut: "ctrl+x t" })
    }
    if (session().running) inSession.push({ value: "stop", title: "Отменить операцию", description: "/stop", shortcut: "esc" })
    return [
      ...workspace.map(item => ({ ...item, group: "Рабочая область" })),
      ...task.map(item => ({ ...item, group: "Задача" })),
      ...inSession.map(item => ({ ...item, group: "Сеанс" })),
    ]
  })
  function matchingCommands(input: string) {
    if (!/^\/[a-z-]*$/i.test(input)) return []
    const term = input.slice(1).toLowerCase()
    return commands().filter(item => item.value.startsWith(term)).slice(0, 6)
  }
  const suggestions = createMemo(() => matchingCommands(session().draft))
  const inspectorRows = createMemo<InspectorRow[]>(() => {
    const data = detail()
    if (!data) return []
    switch (section()) {
      case "Documents": {
        const paths = !data.change && data.pinned_spec_slug ? [".context/spec.md"] :
          (data.change?.Files ?? []).filter(path => path !== "tasks.md")
        const terms = (documentFilter() ?? "").toLowerCase().trim().split(/\s+/)
        return paths.filter(path => terms.every(term => path.toLowerCase().includes(term)))
          .map(path => ({ type: "document", label: path === ".context/spec.md" ? "Закреплённая спецификация" : path, path }))
      }
      case "Checklist":
        return (data.change?.Tasks ?? []).map((item, index) => ({
          type: "task", label: item.Text, checked: item.Checked, index, group: item.Section,
        }))
      case "Changes":
        return data.files.map(file => ({ type: "diff" as const, label: file.Path, code: file.Code }))
      case "Checks":
        return data.steps.map((name, index) => ({
          type: "check" as const, label: name, index, result: data.verification?.results?.find(item => item.name === name),
        }))
    }
  })
  const options = createMemo<Command[]>(() => {
    let list: Command[]
    switch (overlay()) {
      case "commands":
        list = [...commands()]
        if (showInspector() && !document() && section() === "Documents") {
          list.unshift({ value: "filter-path", title: "Фильтр документов по пути", description: "", shortcut: "/", group: "Документы" })
        }
        if (openedCheckIndex() >= 0 && !session().running && connected()) {
          list.unshift({ value: "run-step", title: "Запустить эту проверку", description: "", shortcut: "ctrl+t", group: "Проверки" })
        }
        break
      case "agents":
        list = agents
        break
      case "new-repo":
      case "target":
        list = repos().filter(repo => overlay() !== "target" || repo.role === "code")
          .map(repo => ({ value: repo.path, title: repo.name, description: (repoRoleLabels[repo.role] ?? repo.role) + " / " + repo.path }))
        break
      default:
        list = tasks().map(task => ({
          value: task.ID,
          title: taskLabel(task),
          description: [sessions[task.ID]?.attention ? "требует внимания" : "",task.RepoName, task.Branch, stageLabels[sessions[task.ID]?.detail?.stage ?? task.Stage],
            sessions[task.ID]?.running ? "в работе" : ""].filter(Boolean).join("  /  "),
        }))
    }
    const terms = query().toLowerCase().trim().split(/\s+/)
    return list.filter(item => terms.every(term => (item.title + " " + item.description).toLowerCase().includes(term)))
  })

  function ensureSession(id: string) {
    if (!sessions[id]) setSessions(id, { draft: "", messages: [], agent: "" })
  }

  function appendMessage(id: string, from: string, text: string) {
    if (!id) return
    ensureSession(id)
    setSessions(id, "messages", messages => [...messages, { from, text }])
  }

  async function loadTask(id: string) {
    ensureSession(id)
    const version = (readVersions.get(id) ?? 0) + 1
    readVersions.set(id, version)
    try {
      const result = await props.bridge.request<TaskDetail>("task.read", { task_id: id })
      if (readVersions.get(id) !== version) return
      setSessions(id, "detail", result)
      if (id === taskID()) setInspectorCursor(index => Math.min(index, Math.max(0, inspectorRows().length - 1)))
    } catch (error) {
      if (id === taskID() && readVersions.get(id) === version) showError(error)
    }
  }

  async function refresh(selection?: string) {
    const navigation = navigationVersion
    const version = ++refreshVersion
    setRefreshing(true)
    try {
      const hello = await props.bridge.connect()
      const result = await props.bridge.request<{ tasks: Task[] | null; repos: Repo[] | null; preferred_task_id?: string }>("tasks.list")
      if (version !== refreshVersion) return
      rememberChatPosition()
      setDefaultAgent(hello.default_agent)
      setConnected(true)
      setTasks(result.tasks ?? [])
      setRepos(result.repos ?? [])
      if (navigation !== navigationVersion) selection = undefined
      const id = tasks().some(task => task.ID === selection) ? selection! :
        tasks().some(task => task.ID === taskID()) ? taskID() : result.preferred_task_id || (tasks().length === 1 ? tasks()[0]!.ID : "")
      if (!id && tasks().length) showOverlay("tasks")
      if (id !== taskID()) {
        closeInspector()
        if (sessions[id]) setSessions(id, "attention", false)
      }
      setTaskID(id)
      if (id && selection===id) void props.bridge.request("task.remember",{task_id:id}).catch(()=>{})
      if (id && (!home() || selection === id)) openSessionTab(id)
      if (id) {
        setNotice({ text: "" })
        await loadTask(id)
      } else {
        setNotice({ text: "" })
      }
    } catch (error) {
      if (version === refreshVersion) showError(error)
    } finally {
      if (version === refreshVersion) setRefreshing(false)
    }
  }

  function showError(error: unknown) {
    setNotice({ text: errorText(error), error: true })
  }

  function clearDocument() {
    documentVersion++
    setDocument(undefined)
  }

  function openSessionTab(id: string) {
    setTabIDs(ids => ids.includes(id) ? ids : [...ids, id])
    setClosedTabs(ids => ids.filter(closed => closed !== id))
    setScreen("session")
  }

  function selectTask(id: string) {
    navigationVersion++
    setDocumentFilter(undefined)
    rememberChatPosition()
    setTaskID(id)
    void props.bridge.request("task.remember", {task_id:id}).catch(() => {})
    ensureSession(id)
    setSessions(id, "attention", false)
    setOverlay(undefined)
    setInspectorCursor(0)
    setInspectorFocus(showInspector() && narrow())
    clearDocument()
    setNotice({ text: "" })
    openSessionTab(id)
    void loadTask(id)
  }

  function cycleTab(reverse: boolean) {
    const tabs = sessionTabs()
    if (!tabs.length) return
    const current = tabs.findIndex(tab => tab.id === taskID())
    const index = current === -1 ? 0 : (current + tabs.length + (reverse ? -1 : 1)) % tabs.length
    selectTask(tabs[index]!.id)
  }

  function closeTab() {
    const tabs = sessionTabs()
    const id = taskID()
    const index = tabs.findIndex(tab => tab.id === id)
    if (home() || index < 0) return
    rememberChatPosition()
    setTabIDs(ids => ids.filter(tab => tab !== id))
    setClosedTabs(ids => [...ids.filter(tab => tab !== id), id])
    const next = tabs[index + 1] ?? tabs[index - 1]
    if (next) selectTask(next.id)
    else executeCommand("home")
  }

  function reopenTab() {
    const id = closedTabs().filter(closed => tasks().some(task => task.ID === closed)).at(-1)
    if (id) selectTask(id)
  }

  function startCreation() {
    setTitleRequired(false)
    setFormField(0)
    if (repos().length === 1) {
      setNewRepo(repos()[0])
      showOverlay("new")
    } else showOverlay("new-repo")
  }

  function backFromOverlay() {
    if (overlay() === "new" && repos().length > 1) showOverlay("new-repo")
    else setOverlay(undefined)
  }

  function showOverlay(kind: Overlay) {
    rememberChatPosition()
    setQuery("")
    setCursor(0)
    setOverlay(kind)
  }

  function rememberChatPosition() {
    if (home() || overlay() || document() || !chatView || !taskID() || (showInspector() && narrow())) return
    if (chatView.scrollHeight - chatView.viewport.height - chatView.scrollTop > 1) {
      chatPositions.set(taskID(), chatView.scrollTop)
    } else {
      chatPositions.delete(taskID())
    }
  }

  function showSection(value: Section) {
    setDocumentFilter(undefined)
    if (!active()) return
    rememberChatPosition()
    openSessionTab(taskID())
    setShowInspector(true)
    setInspectorFocus(true)
    setSection(value)
    setInspectorCursor(0)
    clearDocument()
  }

  function reportOperation(id: string, message: string, error: boolean) {
    if (id) {
      appendMessage(id, "Workspace", message)
      if (error && id !== taskID()) setSessions(id, "attention", true)
    }
    if (!id || id === taskID()) setNotice({ text: message, error })
  }

  async function begin(method: string, id: string, params: Record<string, unknown>, after?: () => void) {
    if (starting.has(id) || [...operations.values()].some(op => op.taskID === id)) return
    const navigation = navigationVersion
    starting.add(id)
    try {
      const reply = await props.bridge.request<{ operation_id: string }>(method, { ...params, task_id: id })
      operations.set(reply.operation_id, { taskID: id, method, seq: 0, navigation })
      if (id) {
        ensureSession(id)
        setSessions(id, "running", reply.operation_id)
      }
      if (!id || id === taskID()) setNotice({ text: method === "task.create" ? "Создание задачи..." : "" })
      after?.()
    } catch (error) {
      reportOperation(id, errorText(error), true)
    } finally {
      starting.delete(id)
    }
  }

  function submit() {
    const id = taskID()
    const editor = composer
    const prompt = editor?.plainText.trim()
    const slash = prompt ? matchingCommands(prompt)[session().draft === prompt ? slashCursor() : 0] : undefined
    if (slash) {
      applySlash(slash)
      return
    }
    if (!id || !prompt || session().running) return
    void begin("agent.start", id, { agent: agent(), prompt }, () => {
      appendMessage(id, "You", prompt)
      if (id === taskID() && editor === composer && editor?.plainText.trim() === prompt) editor.clear()
      else if (sessions[id]?.draft.trim() === prompt) setSessions(id, "draft", "")
      if (id === taskID()) openSessionTab(id)
    })
  }

  function handleEvent(event: BridgeEvent) {
    const op = operations.get(event.operation_id)
    if (!op || op.taskID !== event.task_id || event.seq <= op.seq) return
    op.seq = event.seq
    const id = op.taskID
    switch (event.kind) {
      case "assistant": {
        const messages = sessions[id]?.messages ?? []
        const last = messages.at(-1)
        if (last?.from === "Agent") setSessions(id, "messages", messages.length - 1, "text", last.text + event.payload.text)
        else appendMessage(id, "Agent", event.payload.text)
        break
      }
      case "tool": {
        const messages = sessions[id]?.messages ?? []
        const { id: toolID, name, status, output, failed } = event.payload
        const ending = event.payload.state === "tool_end"
        const index = messages.findIndex(message => {
          const tool = message.tool
          if (!tool || tool.operation !== event.operation_id) return false
          if (toolID) return tool.id === toolID
          return tool.name === name && tool.state === "running" && (ending || message.text === status)
        })
        const last = messages[index]
        const text = ending ? last?.text || (/^(completed|done|failed|error)$/i.test(status) ? "" : status) : status
        const message: Message = { from: "Tool", text, tool: {
          id: toolID ?? "", operation: event.operation_id, name: name || last?.tool?.name || "",
          state: failed ? "failed" : ending ? "finished" : "running", expanded: last?.tool?.expanded ?? false,
          output: output === text ? "" : output ?? last?.tool?.output ?? "",
        } }
        if (index >= 0) setSessions(id, "messages", index, message)
        else setSessions(id, "messages", current => [...current, message])
        break
      }
      case "notice":
        appendMessage(id, "Workspace", event.payload.text)
        break
      case "checks":
        if (["failed", "step_failed"].includes(event.payload.status)) {
          const failed = event.payload.results.filter(step => !step.passed).map(step => step.name)
          reportOperation(id, failed.length ? "Не пройдены проверки: " + failed.join(", ") : "Проверка завершилась ошибкой.", true)
        }
        if (sessions[id]?.detail) setSessions(id, "detail", "verification", event.payload)
        break
      case "finished": {
        operations.delete(event.operation_id)
        if (id) setSessions(id, "running", undefined)
        const result = event.payload
        settleTools(event.operation_id, id, result.status === "ok")
        if (result.status !== "ok") {
          const message = result.message || (result.status === "cancelled" ? "Операция отменена." : "Результат операции неизвестен.")
          reportOperation(id, message, result.status !== "cancelled")
          return
        }
        const followResult = navigationVersion === op.navigation && (op.method !== "task.create" || overlay() === "new")
        if (op.method === "task.create") {
          setTitle("")
          setTicket("")
          setWhy("")
          setTitleRequired(false)
          if (followResult) {
            closeInspector()
            setOverlay(undefined)
            setScreen("session")
          }
        }
        if (result.select_task_id) void refresh(followResult ? result.select_task_id : undefined)
        else if (id) void loadTask(id)
      }
    }
  }

  function settleTools(operation: string, id: string, finished: boolean) {
    if (!sessions[id]?.messages.some(message => message.tool?.operation === operation && message.tool.state === "running")) return
    setSessions(id, "messages", messages => messages.map(message => {
      const tool = message.tool
      return tool?.operation === operation && tool.state === "running"
        ? { ...message, tool: { ...tool, state: finished ? "finished" : "stopped" } }
        : message
    }))
  }

  function disconnect() {
    setConnected(false)
    for (const [operation, op] of operations) {
      if (op.taskID) {
        setSessions(op.taskID, "running", undefined)
        settleTools(operation, op.taskID, false)
        reportOperation(op.taskID, "Связь прервана. Результат операции неизвестен.", true)
      }
    }
    operations.clear()
    setNotice({ text: "Связь прервана. Ctrl+L для подключения.", error: true })
  }

  onMount(() => {
    props.bridge.onEvent = handleEvent
    props.bridge.onDisconnect = disconnect
    void refresh()
  })
  onCleanup(() => {
    clearTimeout(leaderTimer)
    props.bridge.close()
  })

  function chooseOption(option: Command) {
    switch (overlay()) {
      case "commands":
        setOverlay(undefined)
        executeCommand(option.value)
        return
      case "agents":
        if (taskID()) setSessions(taskID(), "agent", option.value)
        setOverlay(undefined)
        return
      case "new-repo": {
        setNewRepo(repos().find(repo => repo.path === option.value))
        setTitleRequired(false)
        setFormField(0)
        showOverlay("new")
        return
      }
      case "target":
        setOverlay(undefined)
        void begin("task.advance", taskID(), { repo_path: option.value })
        return
      default:
        selectTask(option.value)
    }
  }

  function createTask() {
    const repo = newRepo()
    if (!repo || !title().trim()) {
      setFormField(0)
      setTitleRequired(true)
      return
    }
    void begin("task.create", "", { repo_path: repo.path, title: title(), ticket: ticket(), why: why() })
  }

  async function openItem(row: InspectorRow) {
    const id = taskID()
    if (row.type === "task") {
      void begin("task.toggle", id, { index: row.index, text: row.label, checked: row.checked })
      return
    }
    rememberChatPosition()
    if (row.type === "check") {
      documentVersion++
      setDocument({ kind: "check", title: row.label })
      return
    }
    const version = ++documentVersion
    setDocument({ kind: "text", title: row.label, body: "Загрузка..." })
    try {
      const result = await props.bridge.request<{ body: string }>(row.type === "document" ? "task.document" : "git.diff", { task_id: id, path: row.type === "document" ? row.path : row.label })
      if (documentVersion === version) setDocument({ kind: row.type === "document" ? "markdown" : "diff", title: row.label, body: result.body || "Нет содержимого." })
    } catch (error) {
      if (documentVersion === version) setDocument({ kind: "text", title: row.label, body: errorText(error) })
    }
  }

  function openSidebarItem(section: Section, index: number) {
    showSection(section)
    const row = inspectorRows()[index]
    if (!row) return
    setInspectorCursor(index)
    void openItem(row)
  }

  function runChecks(index?: number) {
    if (!taskID()) return
    if (index === undefined) showSection("Checks")
    void begin("checks.run", taskID(), { index })
  }

  function openedCheckIndex() {
    const doc = document()
    return doc?.kind === "check" ? detail()?.steps.indexOf(doc.title) ?? -1 : -1
  }

  function runOpenedCheck() {
    const index = openedCheckIndex()
    if (index >= 0 && !session().running && connected()) runChecks(index)
  }

  function nextAction() {
    const task = active()
    const data = detail()
    if (!task) return { label: "Создать первую задачу", run: startCreation }
    if (data?.drifted) return { label: "Сверить редакции", run: () => showSection("Documents") }
    if (task.Phase === "spec") {
      if (!task.ChangeName) return { label: "Создать задачу", run: startCreation }
      if (data?.change?.Issues?.length) return { label: "Ошибки спецификации", run: () => showSection("Documents") }
      if (data?.stage === "TASK") return { label: "Подготовить спецификацию", run: () => showSection("Documents") }
      return { label: "Начать реализацию", run: () => {
        if (task.RepoRole === "code") void begin("task.advance", task.ID, {})
        else showOverlay("target")
      } }
    }
    const result = data?.verification
    if (result?.status === "failed" || result?.status === "step_failed") {
      const failure = result.results.find(step => !step.passed)
      const index = failure ? data?.steps.indexOf(failure.name) ?? -1 : -1
      if (index >= 0) return { label: "Разобрать сбой", run: () => openSidebarItem("Checks", index) }
    }
    if (result?.status === "worktree_passed" && data?.files.length)
      return { label: "Посмотреть изменения", run: () => showSection("Changes") }
    if (data?.stage === "DONE") return { label: "Посмотреть результаты", run: () => showSection("Checks") }
    if (result?.status === "passed" && data?.change?.Tasks?.some(item => !item.Checked))
      return { label: "Открыть чеклист", run: () => showSection("Checklist") }
    if (data?.check_error || !data?.steps.length)
      return { label: "Посмотреть план проверок", run: () => showSection("Checks") }
    return { label: "Запустить все проверки", run: () => runChecks() }
  }

  function primaryAction() {
    if (connected() && !session().running && (!active() || detail())) nextAction().run()
  }

  function closeInspector() {
    setDocumentFilter(undefined)
    setShowInspector(false)
    setInspectorFocus(false)
    clearDocument()
  }

  function openTaskMaterials() {
    setProposalText(undefined)
    setOpenPins(true)
    setTeam(true)
  }

  function toggleSidebar() {
    if (!active()) return
    if (showInspector()) {
      closeInspector()
      return
    }
    const wasVisible = sidebarVisible()
    openSessionTab(taskID())
    if (narrow()) showSection("Documents")
    else setSidebar(!wasVisible)
  }

  function cancelOperation() {
    const operation = session().running
    if (operation) void props.bridge.request("operation.cancel", { operation_id: operation }).catch(showError)
  }

  function toggleTool(index: number) {
    const tool = session().messages[index]?.tool
    if (tool) setSessions(taskID(), "messages", index, "tool", "expanded", !tool.expanded)
  }

  function toggleAllTools() {
    if (!taskID()) return
    const expanded = session().messages.some(message => message.tool && !message.tool.expanded)
    setSessions(taskID(), "messages", messages => messages.map(message => message.tool
      ? { ...message, tool: { ...message.tool, expanded } }
      : message))
  }

  function executeCommand(command: string) {
    switch (command) {
      case "filter-path":
        setDocumentFilter(documentFilter() ?? "")
        setInspectorFocus(true)
        return
      case "run-step": runOpenedCheck(); return
      case "materials": openTaskMaterials(); return
      case "sessions": showOverlay("tasks"); return
      case "new": startCreation(); return
      case "agents": showOverlay("agents"); return
      case "spec": showSection("Documents"); return
      case "checklist": showSection("Checklist"); return
      case "diff": showSection("Changes"); return
      case "checks": showSection("Checks"); return
      case "verify": runChecks(); return
      case "next": primaryAction(); return
      case "sidebar": toggleSidebar(); return
      case "close": closeTab(); return
      case "reopen": reopenTab(); return
      case "tools": toggleAllTools(); return
      case "stop": cancelOperation(); return
      case "refresh": void refresh(); return
      case "home":
        navigationVersion++
        rememberChatPosition()
        closeInspector()
        setScreen("home")
        break
    }
  }

  function applySlash(command: Command) {
    composer?.clear()
    executeCommand(command.value)
  }

  function cycleAgent(reverse: boolean) {
    if (!taskID()) return
    const index = agents.findIndex(item => item.value === agent())
    setSessions(taskID(), "agent", agents[(index + agents.length + (reverse ? -1 : 1)) % agents.length]!.value)
  }

  const [windows,setWindows]=createSignal<ReadingWindow[]>([])
  const [reading,setReading]=createSignal(false)
  const [windowID,setWindowID]=createSignal(0)
  let nextWindow=0
  function openWindow(title:string,source:string,body:string) {
    const item={id:++nextWindow,title,source,body}
    setWindows(items=>[...items,item]);setWindowID(item.id);setReading(true)
  }
  function closeWindow() {
    const index=windows().findIndex(item=>item.id===windowID())
    const rest=windows().filter(item=>item.id!==windowID())
    setWindows(rest)
    if(rest.length)setWindowID(rest[Math.min(index,rest.length-1)]!.id)
    else setReading(false)
  }
  function openTaskWindow() {
    const task=active()
    if(!task)return
    const source=[task.RepoName,taskLabel(task)].join(" / ")
    const doc=document()
    if(doc?.kind==="check"){
      const result=detail()?.verification?.results.find(item=>item.name===doc.title)
      openWindow(doc.title,source,result ? [detail()?.verification?.status==="stale"?"Предыдущий результат":"",result.passed?"Пройдена":"Ошибка","Код "+result.exit_code+" / "+result.duration_ms+" мс",result.output || "Вывод пуст."].filter(Boolean).join("\n") : "Шаг ещё не выполнялся")
    }else if(doc) openWindow(doc.title,source,doc.body)
    else if(showInspector())openWindow(sectionLabels[section()],source,inspectorRows().map(row=>row.type==="task"?(row.checked?"[x] ":"[ ] ")+row.label:row.label).join("\n") || "Список пуст.")
    else openWindow(taskLabel(task),source,[detail()?.summary,...session().messages.map(m=>[senderLabels[m.from] ?? m.from,m.text,m.tool?.output].filter(Boolean).join("\n"))].filter(Boolean).join("\n\n") || task.Title)
  }

  useKeyboard(event => {
    const { name, ctrl } = event
    const handle = (action: () => void) => { event.preventDefault(); action() }
    if (ctrl && name === "c") return handle(() => renderer.destroy())
    if (name==="f8" && windows().length && !overlay()) return handle(()=>setReading(!reading()))
    if (reading()) return
    if (name==="f7" && !team() && !overlay()) return handle(openTaskWindow)
    if (name === "f6") return handle(() => { setOpenPins(false); setProposalText(undefined); setOverlay(undefined); setTeam(!team()) })
    if (team()) return
    if (ctrl && name === "l") return handle(() => { void refresh() })
    if (ctrl && name === "p") return handle(() => showOverlay("commands"))
    if (ctrl && name === "o") return handle(() => showOverlay("tasks"))
    if (!overlay() && ctrl && name === "tab") return handle(() => cycleTab(event.shift))
    if (!overlay() && event.meta && (name === "up" || name === "down")) return handle(() => cycleTab(name === "up"))
    if (!overlay() && ctrl && event.shift && name === "t") return handle(reopenTab)
    if (ctrl && name === "n") return handle(startCreation)
    if (ctrl && name === "x") return handle(() => {
      clearTimeout(leaderTimer)
      setLeader(true)
      leaderTimer = setTimeout(() => setLeader(false), 2000)
    })
    if (leader()) {
      clearTimeout(leaderTimer)
      setLeader(false)
      if (name === "[" || name === "]") return handle(() => cycleTab(name === "["))
      const shortcut: Record<string, string> = { n: "new", l: "sessions", a: "agents", b: "sidebar", h: "home", w: "close", t: "tools" }
      const command = shortcut[name]
      if (command) return handle(() => executeCommand(command))
      if (name === "escape") return handle(() => {})
    }
    if (overlay() === "new") {
      if (name === "escape") return handle(backFromOverlay)
      if (name === "tab") return handle(() => setFormField(field => (field + (event.shift ? 2 : 1)) % 3))
      if (ctrl && name === "s") return handle(createTask)
      return
    }
    if (overlay()) {
      if (name === "escape") return handle(() => setOverlay(undefined))
      if (name === "up" || name === "down") return handle(() => setCursor(index =>
        Math.max(0, Math.min(options().length - 1, index + (name === "up" ? -1 : 1)))))
      return
    }
    if (ctrl && name === "g") return handle(() => showOverlay("agents"))
    if (ctrl && name === "r") return handle(primaryAction)
    const sectionShortcut: Partial<Record<string, Section>> = { f2: "Documents", f3: "Changes", f4: "Checks", f5: "Checklist" }
    const requestedSection = sectionShortcut[name]
    if (requestedSection) return handle(() => showSection(requestedSection))
    if (ctrl && name === "t" && document()?.kind === "check") return handle(runOpenedCheck)
    if (name === "escape" && document()) return handle(clearDocument)
    if (showInspector() && !document() && (inspectorFocus() || narrow()) && section() === "Documents") {
      if (documentFilter() === undefined && (name === "/" || event.sequence === "/")) {
        return handle(() => { setDocumentFilter(""); setInspectorCursor(0) })
      }
      if (documentFilter() !== undefined && name === "escape") {
        return handle(() => { setDocumentFilter(undefined); setInspectorCursor(0) })
      }
    }
    if (name === "escape" && showInspector() && (inspectorFocus() || !session().running)) return handle(closeInspector)
    if (name === "escape" && session().running) return handle(cancelOperation)
    if (name === "escape" && suggestions().length) return handle(() => composer?.clear())
    if (name === "tab" && showInspector() && !narrow()) return handle(() => setInspectorFocus(focus => !focus))
    if (name === "tab" && !showInspector()) return handle(() => cycleAgent(event.shift))
    if (!inspectorFocus() && suggestions().length && (name === "up" || name === "down")) return handle(() => {
      setSlashCursor(index => (index + suggestions().length + (name === "up" ? -1 : 1)) % suggestions().length)
    })
    if (showInspector() && (inspectorFocus() || narrow()) && !document()) {
      if (name === "up" || name === "down") return handle(() => setInspectorCursor(index =>
        Math.max(0, Math.min(inspectorRows().length - 1, index + (name === "up" ? -1 : 1)))))
      const row = inspectorRows()[inspectorCursor()]
      if (row && name === "return") return handle(() => { void openItem(row) })
      if (row?.type === "check" && ctrl && name === "t") return handle(() => runChecks(row.index))
    }
  })

  const overlayTitle = () => ({
    commands: "Команды", tasks: "Выбрать задачу", agents: "Выбор агента", "new-repo": "Выбор репозитория",
    target: "Выбор репозитория кода", new: "Новая задача",
  })[overlay() ?? "tasks"]

  const contextLine = () => {
    const task = active()
    if (!task) return ""
    return [stage(), detail()?.drifted ? "Спецификация изменилась" : "", home() ? taskLabel(task) : ""].filter(Boolean).join("  /  ")
  }
  const compact = () => dimensions().width < 55 || dimensions().height < 19

  return (
    <box width="100%" height="100%" backgroundColor={colors.background} flexDirection="column">
      <box flexDirection="row" gap={2} paddingX={2} height={1}>
        <text fg={team() ? colors.muted : colors.accent} onMouseDown={() => setTeam(false)}>Задача</text>
        <text fg={team() ? colors.accent : colors.muted} onMouseDown={() => { setOpenPins(false); setProposalText(undefined);setOverlay(undefined); setTeam(true) }}>Команда</text>
        <text fg={colors.muted}>F6</text>
        <Show when={windows().length}><text fg={colors.accent} onMouseDown={()=>setReading(true)}>F8 Окна ({windows().length})</text></Show>
        <Show when={!team() && active() && !overlay()}><text fg={colors.muted} onMouseDown={openTaskWindow}>F7 В окно</text></Show>
      </box>
      <Show when={!team()} fallback={<Team suspended={reading()} onWindow={openWindow} bridge={props.bridge} task={active()} tasks={tasks()} initialText={proposalText()} initialPins={openPins()} />}>
      <Show when={!home() && sessionTabs().length > 0}>
        <SessionTabs tabs={sessionTabs()} active={taskID()} onSelect={selectTask} onClose={closeTab} />
      </Show>
      <box flexGrow={1} minHeight={0} flexDirection="row">
        <Show when={document()} keyed fallback={
          <box flexGrow={1} minWidth={0} paddingX={compact() ? 1 : 2}
          paddingTop={home() ? 0 : 1} alignItems={home() ? "center" : "stretch"}
          visible={!showInspector() || !narrow()}>
          <Show when={home()}>
            <box flexGrow={1} minHeight={0} />
            <text fg={colors.text} attributes={TextAttributes.BOLD}>{active() ? taskLabel(active()!) : "Рабочая область"}</text>
            <Show when={detail()?.summary}><text maxWidth={72} fg={colors.muted}>{detail()?.summary}</text></Show>
          </Show>
          <Show when={active()?.ID} keyed fallback={
            <box width="100%" maxWidth={72} marginTop={1} paddingX={2} paddingY={1}
              border={["left"]} borderColor={colors.border} backgroundColor={colors.panel}>
              <Show when={connected()} fallback={<text fg={colors.muted}>{refreshing() ? "Подключение..." : "Нет подключения"}</text>}>
                <Show when={!tasks().length} fallback={<text fg={colors.accent} onMouseDown={()=>showOverlay("tasks")}>Ctrl+O  Выбрать задачу</text>}>
                <text fg={colors.text} attributes={TextAttributes.BOLD}>Задач пока нет</text>
                <text fg={colors.accent} onMouseDown={primaryAction}>ctrl+n  Создать первую задачу</text>
                </Show>
              </Show>
            </box>
          }>{id => (
            <>
              <Show when={!home()}>
                <scrollbox ref={node => {
                  chatView = node
                  const position = chatPositions.get(id)
                  if (position !== undefined) node.scrollTo(position)
                }} flexGrow={1} minHeight={0} stickyScroll stickyStart="bottom"
                  verticalScrollbarOptions={{ visible: false }}>
                  <Transcript messages={session().messages} running={!!session().running} onToggleTool={toggleTool} onPropose={value=>{setOpenPins(false);setProposalText(value);setTeam(true)}} />
                </scrollbox>
              </Show>
              <box marginTop={home() && !compact() ? 2 : 1} width="100%" maxWidth={home() ? 72 : undefined} flexShrink={0}>
                <Composer agent={agentName()} context={contextLine()} running={!!session().running}
                  home={home()} draft={untrack(() => sessions[id]?.draft ?? "")}
                  focused={!reading() && !overlay() && (!showInspector() || !narrow()) && !inspectorFocus()}
                  suggestions={suggestions()} suggestionIndex={slashCursor()} bind={node => { composer = node }}
                  onChange={() => { ensureSession(id); setSessions(id, "draft", composer?.plainText ?? ""); setSlashCursor(0) }}
                  onFocus={() => setInspectorFocus(false)} onSubmit={submit} onStop={cancelOperation}
                  onAgents={() => showOverlay("agents")} onCommands={() => showOverlay("commands")} onSuggestion={applySlash} />
              </box>
            </>
          )}</Show>
          <Show when={home()}><box flexGrow={1} minHeight={0} /></Show>
          </box>
        }>{doc => <DocumentView doc={doc} focused={!reading() && !overlay()} onClose={clearDocument}
          result={doc.kind === "check" ? detail()?.verification?.results.find(result => result.name === doc.title) : undefined}
          stale={detail()?.verification?.status === "stale"} busy={!!session().running}
          canRun={openedCheckIndex() >= 0 && connected()} onRun={runOpenedCheck} />}</Show>
        <Show when={sidebarVisible() && active()}>{task => (
          <ContextSidebar task={task()} detail={detail()} onSection={showSection}
            onFile={index => openSidebarItem("Changes", index)} onCheck={index => openSidebarItem("Checks", index)}
            onMaterials={openTaskMaterials} onClose={toggleSidebar} />
        )}</Show>
        <Show when={showInspector() && (!narrow() || !document())}>
          <Inspector
            width={narrow() ? "100%" : 38}
            task={active()} detail={detail()} section={section()} rows={inspectorRows()}
            cursor={inspectorCursor()} focused={!document() && (inspectorFocus() || narrow())} disabled={reading() || !!overlay()}
            documentFilter={documentFilter()} onFilter={value => { setDocumentFilter(value); setInspectorCursor(0); setInspectorFocus(true) }}
            onSection={showSection}
            onSelect={(index, row) => { setInspectorFocus(true); setInspectorCursor(index); void openItem(row) }}
            onRunChecks={() => runChecks()}
          />
        </Show>
      </box>

      <Show when={!overlay() && (notice().text || refreshing())}>
        <text fg={notice().error ? colors.error : colors.muted} flexShrink={0} marginX={2} height={1} wrapMode="none">
          {refreshing() ? "Обновление данных..." : notice().text}
        </text>
      </Show>
      <box height={1} flexShrink={0} paddingX={compact() ? 1 : 2} marginTop={1} flexDirection="row" justifyContent="space-between" gap={2}>
        <Show when={active() && detail() && connected() && !session().running}>
          <text fg={colors.accent} flexShrink={0} wrapMode="none" onMouseDown={primaryAction}>ctrl+r  {nextAction().label}</text>
        </Show>
        <text fg={colors.muted} truncate>{[active()?.RepoName, detail()?.branch || active()?.Branch].filter(Boolean).join(" / ")}</text>
        <text fg={leader() ? colors.accent : colors.muted} flexShrink={0} wrapMode="none" onMouseDown={() => showOverlay("tasks")}>
          {leader() ? "Ctrl+X  N создать  L задачи  B панель" : connected() ? "Ctrl+O задачи" : "нет связи / Ctrl+L повторить"}
        </text>
      </box>

      <Show when={overlay()} keyed>{kind => (
        <box position="absolute" top={0} bottom={0} left={0} right={0} zIndex={10}
          justifyContent="center" alignItems="center" paddingX={compact() ? 1 : 2} backgroundColor={backdrop}>
          <box width="100%" maxWidth={62} maxHeight="95%" minHeight={0}
            paddingX={2} paddingY={1} backgroundColor={colors.panel} flexDirection="column">
            <box flexDirection="row" justifyContent="space-between" marginBottom={1} flexShrink={0}>
              <text fg={colors.text} attributes={TextAttributes.BOLD}>{overlayTitle()}</text>
              <text fg={colors.muted} onMouseDown={backFromOverlay}>esc</text>
            </box>
            <Show when={kind === "new"} fallback={
              <SearchPicker placeholder={kind === "commands" ? "Поиск команд" : kind === "tasks" ? "Поиск задач" :
                kind === "agents" ? "Поиск агентов" : "Поиск репозиториев"}
                emptyMessage={kind === "target" && !repos().some(repo => repo.role === "code")
                  ? "Для реализации добавьте репозиторий кода." : undefined}
                commands={kind === "commands"} showGroups={kind === "commands" && !query().trim()}
                options={options()} cursor={cursor()} height={dimensions().height}
                onQuery={value => { setQuery(value); setCursor(0) }} onSelect={chooseOption} />
            }>
              <text fg={colors.muted} marginBottom={1}>{newRepo()?.name}</text>
              <For each={[
                { label: "Название", placeholder: "Что нужно сделать?", value: title, update: setTitle },
                { label: "Тикет", placeholder: "Номер тикета, если есть", value: ticket, update: setTicket },
                { label: "Цель", placeholder: "Зачем нужна задача", value: why, update: setWhy },
              ]}>{(field, index) => (
                <box marginBottom={1}>
                  <text fg={index() === formField() ? colors.accent : colors.muted}>{field.label}</text>
                  <input focused={index() === formField()} placeholder={field.placeholder} value={field.value()} onInput={value => {
                      field.update(value)
                      if (index() === 0 && value.trim()) setTitleRequired(false)
                    }} onSubmit={createTask}
                    backgroundColor={colors.panel} focusedBackgroundColor={colors.editor} focusedTextColor={colors.text}
                    onMouseDown={() => setFormField(index())} />
                  <Show when={index() === 0 && titleRequired()}><text fg={colors.error}>Введите название задачи.</text></Show>
                </box>
              )}</For>
              <text fg={colors.accent} onMouseDown={createTask}>Enter создать   Tab следующее поле</text>
            </Show>
            <Show when={notice().text && (notice().error || kind === "new")}>
              <text marginTop={1} fg={notice().error ? colors.error : colors.muted}>{notice().text}</text>
            </Show>
          </box>
        </box>
      )}</Show>
      </Show>
      <ReadingWindows visible={reading()} items={windows()} active={windowID()} select={setWindowID} close={closeWindow} back={()=>setReading(false)}/>
    </box>
  )
}
