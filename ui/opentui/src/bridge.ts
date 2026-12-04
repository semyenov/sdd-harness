import { createConnection, type Socket } from "node:net"

export type Task = {
  ID: string
  Title: string
  TaskKey: string
  RepoName: string
  RepoRole: string
  WorkDir: string
  Branch: string
  ChangeName: string
  Phase: "spec" | "implement" | "review"
  Stage: string
  Drifted: boolean
  DoneTasks: number
  TotalTasks: number
  TargetRepoPath: string
}
export type Repo = { name: string; path: string; role: string }
export type CheckResult = { name: string; passed: boolean; exit_code: number; duration_ms: number; output?: string }
export type Verification = { status: string; results: CheckResult[] }
export type TaskDetail = {
  summary?: string
  change?: {
    Name: string
    Files: string[]
    Issues: { Path: string; Message: string }[] | null
    Tasks: { Text: string; Checked: boolean; Section?: string }[] | null
  }
  files: { Code: string; Path: string }[]
  branch: string
  head: string
  stage: string
  drifted: boolean
  pinned_spec_sha?: string
  pinned_spec_slug?: string
  steps: string[]
  check_error?: string
  verification?: Verification
  admission?: { passed: boolean; created_at: string }
}

export type Outcome = {
  status: "ok" | "error" | "unknown" | "cancelled"
  message?: string
  select_task_id?: string
}
export type BridgeEvent = {
  operation_id: string
  task_id: string
  seq: number
} & (
  | { kind: "assistant" | "notice"; payload: { text: string } }
  | { kind: "tool"; payload: { id?: string; name: string; status: string; state: string; output?: string; failed?: boolean } }
  | { kind: "checks"; payload: Verification }
  | { kind: "finished"; payload: Outcome }
)

type Hello = { version: number; default_agent: string }
type Reply = { id: number; result?: unknown; error?: { code: string; message: string } }
type Pending = { resolve: (value: unknown) => void; reject: (reason: Error) => void }

export interface Transport {
  connect(): Promise<Hello>
  request<T>(method: string, params?: Record<string, unknown>): Promise<T>
  close(): void
  onEvent: (event: BridgeEvent) => void
  onDisconnect: () => void
}

export class Bridge implements Transport {
  private socket?: Socket
  private opening?: Promise<Hello>
  private pending = new Map<number, Pending>()
  private nextID = 0
  onEvent: Transport["onEvent"] = () => {}
  onDisconnect: Transport["onDisconnect"] = () => {}

  constructor(private readonly path: string) {}

  connect(): Promise<Hello> {
    if (this.opening) return this.opening

    const socket = createConnection(this.path)
    this.socket = socket
    socket.setEncoding("utf8")
    let buffer = ""
    this.opening = new Promise((resolve, reject) => {
      socket.once("connect", () => {
        this.request<Hello>("hello", { version: 1 }).then(resolve, error => {
          reject(error)
          socket.destroy()
        })
      })
      socket.once("error", () => {
        reject(new Error("Не удалось подключиться к рабочей области."))
        socket.destroy()
      })
      socket.once("close", () => {
        const error = new Error("Связь прервана. Обновите рабочую область.")
        reject(error)
        if (this.socket !== socket) return
        this.socket = undefined
        this.opening = undefined
        for (const waiter of this.pending.values()) waiter.reject(error)
        this.pending.clear()
        this.onDisconnect()
      })
      socket.on("data", (chunk: string) => {
        buffer += chunk
        if (buffer.length > 12 * 1024 * 1024) {
          socket.destroy()
          return
        }
        let end: number
        while ((end = buffer.indexOf("\n")) !== -1) {
          const line = buffer.slice(0, end)
          buffer = buffer.slice(end + 1)
          let message: Reply | BridgeEvent
          try { message = JSON.parse(line) } catch { socket.destroy(); return }
          if ("id" in message) {
            const waiter = this.pending.get(message.id)
            if (!waiter) continue
            this.pending.delete(message.id)
            if (message.error) waiter.reject(new Error(message.error.message))
            else waiter.resolve(message.result)
          } else {
            // Let the acknowledgement register its operation before dispatching events from this chunk.
            queueMicrotask(() => { if (this.socket === socket) this.onEvent(message as BridgeEvent) })
          }
        }
      })
    })
    return this.opening
  }

  request<T>(method: string, params: Record<string, unknown> = {}): Promise<T> {
    const socket = this.socket
    if (!socket || socket.destroyed || socket.connecting) {
      return Promise.reject(new Error("Нет связи. Ctrl+L для подключения."))
    }
    const id = ++this.nextID
    return new Promise<T>((resolve, reject) => {
      this.pending.set(id, { resolve: value => resolve(value as T), reject })
      socket.write(JSON.stringify({ id, method, params }) + "\n")
    })
  }

  close() {
    this.onEvent = () => {}
    this.onDisconnect = () => {}
    this.socket?.destroy()
  }
}
