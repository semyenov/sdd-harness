import { For, Show, createSignal, onMount, onCleanup } from "solid-js"
import { SearchPicker } from "./search-picker"
import { useKeyboard, useTerminalDimensions } from "@opentui/solid"
import type { Task, Transport } from "./bridge"
import { colors } from "./theme"

type Hit = {
  title: string
  material_id: string
  blob_sha256: string
  source_version: string
  external_key: string
}
type Proposal = {
  reason?: string
  published_material_id?: string
  id: string
  status: string
  task_uuid?: string
  title: string
  body_text: string
  blob_sha256: string
}
type Entry = {
  title: string
  source: string
  sha: string
  id?: string
  body?: string
  proposal?: Proposal
  latest?: string
  pinned?: boolean
}

export function Team(props: {
  suspended: boolean
  onWindow: (title:string,source:string,body:string)=>void
  bridge: Transport
  task?: Task
  tasks: Task[]
  initialText?: string
  initialPins?: boolean
}) {
  const [targetID, setTargetID] = createSignal(props.task?.ID)
  const target = () => props.tasks.find((task) => task.ID === targetID())
  const [selecting, setSelecting] = createSignal(false)
  const [targetIndex, setTargetIndex] = createSignal(0)
  const [compare, setCompare] = createSignal<Entry>()
  const [kind, setKind] = createSignal("decision")
  const [queue, setQueue] = createSignal(false)
  const [query, setQuery] = createSignal("")
  const [rows, setRows] = createSignal<Entry[]>([])
  const [index, setIndex] = createSignal(0)
  const [doc, setDoc] = createSignal<Entry>()
  const [status, setStatus] = createSignal("")
  const [role, setRole] = createSignal("")
  const [draft, setDraft] = createSignal(props.initialText !== undefined)
  const [title, setTitle] = createSignal("")
  const [body, setBody] = createSignal(props.initialText || "")
  const [field, setField] = createSignal(0)
  const [reason, setReason] = createSignal("")
  const [decision, setDecision] = createSignal<"approve" | "reject">()
  const [filter, setFilter] = createSignal("pending")
  const [saving, setSaving] = createSignal(false)
  const filters = [
    { id: "pending", label: "Ожидают" },
    { id: "publishing", label: "Публикация" },
    { id: "approved", label: "Приняты" },
    { id: "rejected", label: "Отклонены" },
  ]
  onMount(() => {
    if (props.initialPins) void pins()
    void props.bridge
      .request<{ role: string }>("team.actor")
      .then((actor) => setRole(actor.role))
      .catch(() => {})
  })
  const dimensions = useTerminalDimensions()
  const [palette, setPalette] = createSignal(false)
  const [commandQuery, setCommandQuery] = createSignal("")
  const [commandIndex, setCommandIndex] = createSignal(0)
  const commands = () =>
    [
      { value: "search", title: "Поиск по базе команды", description: "", run: () => load(false) },
      { value: "review", title: "Очередь согласования", description: "", run: () => load(true) },
      ...(target()
        ? [
            { value: "pins", title: "Материалы задачи", description: "", run: pins },
            { value: "proposals", title: "Предложения задачи", description: "", run: taskProposals },
          ]
        : []),
    ].filter((item) => item.title.toLowerCase().includes(commandQuery().toLowerCase()))
  let generation = 0
  onCleanup(() => {
    generation++
  })

  async function load(review: boolean) {
    const version = ++generation
    setCompare(undefined)
    setQueue(review)
    setDoc(undefined)
    setIndex(0)
    setRows([])
    setStatus("Загрузка...")
    try {
      const entries: Entry[] = review
        ? ((await props.bridge.request<Proposal[]>("team.proposals", { status: filter() })) ?? []).map(
            (item) => ({
              title: item.title,
              proposal: item,
              source:
                (filters.find((f) => f.id === item.status)?.label || item.status) +
                (item.task_uuid ? " / " + item.task_uuid : ""),
              sha: item.blob_sha256,
              body: item.body_text,
            }),
          )
        : ((await props.bridge.request<Hit[]>("team.search", { query: query() })) ?? []).map((item) => ({
            title: item.title,
            source: [item.external_key, item.source_version].filter(Boolean).join(" / "),
            sha: item.blob_sha256,
            id: item.material_id,
          }))
      if (version !== generation) return
      setRows(entries)
      setStatus(entries.length ? "" : review ? "Нет предложений на согласовании." : "Совпадений нет.")
    } catch (error) {
      if (version === generation) setStatus(String(error))
    }
  }

  async function open(entry: Entry) {
    const version = ++generation
    setDoc(entry)
    setStatus("")
    if (!entry.id || entry.pinned) return
    setStatus("Загрузка...")
    try {
      const result = await props.bridge.request<{ text: string }>("team.read", {
        material_id: entry.id,
        sha256: entry.sha,
      })
      if (version === generation) {
        setDoc({ ...entry, body: result.text })
        setStatus("")
      }
    } catch (error) {
      if (version === generation) setStatus(String(error))
    }
  }

  async function taskProposals() {
    const version = ++generation
    setQueue(true)
    setDoc(undefined)
    setRows([])
    setIndex(0)
    setStatus("Предложения задачи")
    try {
      const items = await props.bridge.request<Proposal[]>("task.proposals", { task_id: target()?.ID })
      if (version !== generation) return
      setRows(
        (items ?? []).map((item) => ({
          title: item.title,
          body: item.body_text,
          sha: item.blob_sha256,
          proposal: item,
          source: filters.find((f) => f.id === item.status)?.label || item.status,
        })),
      )
      setStatus(items?.length ? "Предложения задачи" : "У задачи пока нет предложений.")
    } catch (error) {
      if (version === generation) setStatus(String(error))
    }
  }

  async function pins() {
    const version = ++generation
    setCompare(undefined)
    setQueue(false)
    setDoc(undefined)
    setRows([])
    setIndex(0)
    setStatus("Загрузка закреплений...")
    try {
      const { items, offline } = await props.bridge.request<{
        offline?: boolean
        items: {
          latest_sha256?: string
          id: string
          title: string
          source: string
          sha256: string
          body: string
        }[]
      }>("task.pins", { task_id: target()?.ID })
      const automatic = await props.bridge.request<
        { Title: string; Source: string; SHA256: string; Body: string }[]
      >("task.automatic", { task_id: target()?.ID })
      if (version !== generation) return
      setRows([
        ...(items ?? []).map((item) => ({
          pinned: true,
          latest: offline ? undefined : item.latest_sha256,
          id: item.id,
          title: item.title,
          source:
            (item.latest_sha256 && item.sha256 !== item.latest_sha256
              ? "Есть новая версия / "
              : "Закреплено командой / ") + item.source,
          sha: item.sha256,
          body: item.body,
        })),
        ...(automatic ?? []).map((item) => ({
          title: item.Title,
          source: "Подобрано автоматически / " + item.Source,
          sha: item.SHA256,
          body: item.Body,
        })),
      ])
      setStatus(
        offline
          ? "Локальная копия"
          : items?.length
            ? "Закреплено командой"
            : "У задачи пока нет закреплений.",
      )
    } catch (error) {
      if (version === generation) setStatus(String(error))
    }
  }

  async function pin() {
    const entry = doc()
    const task = target()
    if (!entry?.id || !task) return
    const version = ++generation
    try {
      if (entry.pinned) {
        await props.bridge.request("task.pin", {
          task_id: task.ID,
          material_id: entry.id,
          sha256: "",
          expected: entry.sha,
        })
        if (version === generation) await pins()
        return
      }
      if (!compare()) {
        const { items } = await props.bridge.request<{
          items: { id: string; sha256: string; body: string }[]
        }>("task.pins", { task_id: task.ID })
        if (version !== generation) return
        const prior = items?.find((item) => item.id === entry.id)
        if (prior && prior.sha256 !== entry.sha) {
          setCompare({ ...entry, sha: prior.sha256, body: prior.body })
          setStatus("Проверьте обе редакции. Ctrl+S заменит закрепление.")
          return
        }
      }
      const result = await props.bridge.request<{ prepared: boolean }>("task.pin", {
        task_id: task.ID,
        material_id: entry.id,
        sha256: entry.sha,
        expected: compare()?.sha || "",
      })
      if (version === generation) {
        setCompare(undefined)
        await pins()
        setStatus(
          result.prepared
            ? "Доступно агенту. Передайте .task-id коллегам через Git."
            : "Версия закреплена. Локальная копия требует обновления.",
        )
      }
    } catch (error) {
      if (version === generation) setStatus(String(error))
    }
  }

  async function save() {
    if (saving()) return
    const action = decision()
    if (draft() && (!title().trim() || !body().trim())) {
      setStatus("Введите заголовок и текст предложения.")
      return
    }
    if (action === "reject" && !reason().trim()) {
      setStatus("Укажите причину отклонения.")
      return
    }
    setSaving(true)
    try {
      if (draft())
        await props.bridge.request("team.propose", {
          task_id: props.task?.ID,
          title: title(),
          text: body(),
          kind: kind(),
        })
      else if (action && doc()?.proposal)
        await props.bridge.request("team." + action, {
          proposal_id: doc()!.proposal!.id,
          sha256: doc()!.sha,
          text: reason(),
        })
      else return
      setDraft(false)
      setDecision(undefined)
      setReason("")
      setBody("")
      setTitle("")
      setFilter(action === "approve" ? "approved" : action === "reject" ? "rejected" : "pending")
      await load(true)
    } catch (error) {
      if (action && String(error).includes("409")) {
        setDecision(undefined)
        await load(true)
        setStatus("Состояние предложения изменилось. Откройте актуальную редакцию.")
      } else setStatus(String(error))
    } finally {
      setSaving(false)
    }
  }

  function openPublished() {
    const current = doc()
    if (current?.proposal?.published_material_id)
      void open({
        title: current.title,
        source: "Опубликовано",
        sha: current.sha,
        id: current.proposal.published_material_id,
      })
  }

  function compareLatest() {
    const old = doc()
    if (!old?.pinned || !old.latest || old.latest === old.sha) return
    setCompare(old)
    void open({ ...old, pinned: false, sha: old.latest, body: undefined })
  }

  function back() {
    setCompare(undefined)
    generation++
    setDoc(undefined)
    setStatus("")
  }
  function openReadingWindow() {
    const entry=doc()
    if(entry && entry.body!==undefined) props.onWindow(entry.title,entry.source+" / "+entry.sha.slice(0,12),entry.body)
    else if(!entry) props.onWindow(queue()?"Предложения команды":"Материалы команды",query() || "Команда",rows().map(row=>row.title+"  "+row.source).join("\n") || "Список пуст.")
  }
  useKeyboard((event) => {
    if(props.suspended)return
    if(event.name==="f7" && !draft() && !decision() && !palette() && !selecting()) {event.preventDefault();openReadingWindow();return}
    if (event.ctrl && event.name === "p" && !draft() && !decision()) {
      event.preventDefault()
      setCommandQuery("")
      setCommandIndex(0)
      setPalette(!palette())
      return
    }
    if (palette()) {
      if (event.name === "escape") {
        event.preventDefault()
        setPalette(false)
      }
      if (event.name === "up" || event.name === "down") {
        event.preventDefault()
        setCommandIndex((i) =>
          Math.max(0, Math.min(commands().length - 1, i + (event.name === "up" ? -1 : 1))),
        )
      }
      return
    }
    if (selecting()) {
      if (event.name === "escape") setSelecting(false)
      else if (event.name === "up" || event.name === "down")
        setTargetIndex((i) =>
          Math.max(0, Math.min(props.tasks.length - 1, i + (event.name === "down" ? 1 : -1))),
        )
      else if (event.name === "return") {
        generation++
        setTargetID(props.tasks[targetIndex()]?.ID)
        setCompare(undefined)
        setSelecting(false)
      } else return
      event.preventDefault()
      return
    }
    if (!draft() && !decision() && event.ctrl && event.name === "o") {
      event.preventDefault()
      setSelecting(true)
      return
    }
    if (!draft() && !decision() && queue() && !doc() && (event.name === "left" || event.name === "right")) {
      event.preventDefault()
      setFilter(
        filters[
          (filters.findIndex((f) => f.id === filter()) + (event.name === "right" ? 1 : filters.length - 1)) %
            filters.length
        ]!.id,
      )
      void load(true)
      return
    }
    if (draft() || decision()) {
      if (draft() && event.name === "f2") {
        event.preventDefault()
        setKind((k) => (k === "note" ? "decision" : "note"))
        return
      }
      if (event.name === "escape" && !saving()) {
        event.preventDefault()
        setDraft(false)
        setDecision(undefined)
        return
      }
      if (event.ctrl && event.name === "s") {
        event.preventDefault()
        void save()
        return
      }
      if (event.name === "tab") {
        event.preventDefault()
        setField((i) => 1 - i)
        return
      }
      return
    }
    if (event.ctrl && event.name === "n" && props.task && ["member", "admin"].includes(role())) {
      event.preventDefault()
      setDraft(true)
      return
    }
    if (
      role() === "admin" &&
      event.ctrl &&
      ((event.name === "a" && ["pending", "publishing"].includes(doc()?.proposal?.status || "")) ||
        (event.name === "r" && doc()?.proposal?.status === "pending"))
    ) {
      event.preventDefault()
      setDecision(event.name === "a" ? "approve" : "reject")
      return
    }
    if (event.ctrl && event.name === "k") {
      event.preventDefault()
      if (target()) void pins()
      return
    }
    if (event.ctrl && event.name === "s" && doc()?.body !== undefined) {
      event.preventDefault()
      void pin()
      return
    }
    if (event.name === "tab") {
      event.preventDefault()
      void load(!queue())
      return
    }
    if (event.ctrl && event.name === "u" && doc()?.pinned) {
      event.preventDefault()
      compareLatest()
      return
    }
    if (event.name === "return" && doc()?.proposal?.published_material_id) {
      event.preventDefault()
      openPublished()
      return
    }
    if (doc()) {
      if (event.name === "escape") {
        event.preventDefault()
        back()
      }
      return
    }
    if (rows().length && ["up", "down", "return"].includes(event.name)) {
      event.preventDefault()
      if (event.name === "return") void open(rows()[index()]!)
      else setIndex((i) => Math.max(0, Math.min(rows().length - 1, i + (event.name === "up" ? -1 : 1))))
    }
  })
  return (
    <box flexGrow={1} paddingX={2} paddingY={1}>
      <Show
        when={!palette()}
        fallback={
          <SearchPicker
            placeholder="Команды раздела команды"
            commands
            showGroups={false}
            options={commands()}
            cursor={commandIndex()}
            height={dimensions().height}
            onQuery={(v) => {
              setCommandQuery(v)
              setCommandIndex(0)
            }}
            onSelect={(option) => {
              const action = commands().find((item) => item.value === option.value)
              setPalette(false)
              void action?.run()
            }}
          />
        }
      >
        <Show
          when={!selecting()}
          fallback={
            <>
              <text fg={colors.accent}>Выберите задачу для материала</text>
              <scrollbox flexGrow={1}>
                <For each={props.tasks}>
                  {(task, i) => (
                    <text
                      fg={i() === targetIndex() ? colors.accent : colors.text}
                      onMouseDown={() => {
                        generation++
                        setTargetID(task.ID)
                        setCompare(undefined)
                        setSelecting(false)
                      }}
                    >
                      {task.TaskKey} {task.Title}
                    </text>
                  )}
                </For>
              </scrollbox>
            </>
          }
        >
          <Show
            when={!draft() && !decision()}
            fallback={
              <>
                <Show
                  when={draft()}
                  fallback={
                    <>
                      <text fg={colors.accent}>
                        {decision() === "approve" ? "Утвердить редакцию" : "Отклонить редакцию"} {doc()?.sha}
                      </text>
                      <Show when={decision() === "reject"}>
                        <input focused={!props.suspended} placeholder="Причина отклонения" onInput={setReason} />
                      </Show>
                    </>
                  }
                >
                  <text fg={colors.accent}>Предложить решение из задачи {props.task?.Title}</text>
                  <text
                    fg={colors.muted}
                    onMouseDown={() => setKind((k) => (k === "note" ? "decision" : "note"))}
                  >
                    F2 {kind() === "decision" ? "Решение" : "Заметка"}
                  </text>
                  <input focused={!props.suspended && field() === 0} value={title()} placeholder="Заголовок" onInput={setTitle} />
                  <textarea
                    focused={!props.suspended && field() === 1}
                    initialValue={body()}
                    placeholder="Текст решения"
                    flexGrow={1}
                    ref={(node) => {
                      node.onContentChange = () => setBody(node.plainText)
                    }}
                  />
                </Show>
                <text fg={colors.accent} onMouseDown={() => void save()}>
                  {saving() ? "Отправка..." : "Ctrl+S  Подтвердить"}
                </text>
                <text fg={colors.muted}>Esc Назад</text>
              </>
            }
          >
            <box flexDirection="row" gap={2} marginBottom={1}>
              <text fg={!queue() ? colors.accent : colors.muted} onMouseDown={() => void load(false)}>
                База знаний
              </text>
              <text fg={queue() ? colors.accent : colors.muted} onMouseDown={() => void load(true)}>
                На согласовании
              </text>
              <text fg={colors.muted}>Tab</text>
            </box>
            <Show when={queue() && !doc()}>
              <box flexDirection="row" gap={1}>
                <For each={filters}>
                  {(f) => (
                    <text
                      fg={filter() === f.id ? colors.accent : colors.muted}
                      onMouseDown={() => {
                        setFilter(f.id)
                        void load(true)
                      }}
                    >
                      {f.label}
                    </text>
                  )}
                </For>
              </box>
            </Show>
            <Show when={props.task && role() && role() !== "viewer"}>
              <text fg={colors.muted} onMouseDown={() => setDraft(true)}>
                Ctrl+N Предложить решение
              </text>
            </Show>
            <Show when={props.tasks.length}>
              <text fg={colors.muted} onMouseDown={() => setSelecting(true)}>
                Ctrl+O Задача: {target()?.Title || "выбрать"}
              </text>
            </Show>
            <Show when={target()}>
              <text fg={colors.muted} onMouseDown={() => void pins()}>
                Ctrl+K Закрепления задачи
              </text>
            </Show>
            <Show
              when={doc()}
              fallback={
                <>
                  <Show when={!queue()}>
                    <input
                      focused={!props.suspended}
                      value={query()}
                      placeholder="Поиск по базе команды"
                      onInput={(v) => {
                        generation++
                        setQuery(v)
                        setRows([])
                        setStatus("")
                      }}
                      onSubmit={() => {
                        if (!rows().length) void load(false)
                      }}
                    />
                  </Show>
                  <scrollbox flexGrow={1} minHeight={0}>
                    <For each={rows()}>
                      {(entry, i) => (
                        <box
                          paddingX={1}
                          backgroundColor={i() === index() ? colors.selected : colors.background}
                          onMouseDown={() => {
                            setIndex(i())
                            void open(entry)
                          }}
                        >
                          <text fg={colors.text}>{entry.title}</text>
                          <text fg={colors.muted}>{entry.source}</text>
                        </box>
                      )}
                    </For>
                  </scrollbox>
                </>
              }
            >
              {(entry) => (
                <>
                  <text fg={colors.accent}>{entry().title}</text>
                  <text fg={colors.muted}>
                    {entry().source} {entry().sha.slice(0, 12)}
                  </text>
                  <scrollbox focused={!props.suspended} flexGrow={1}>
                    <Show when={compare()}>
                      {(old) => (
                        <>
                          <text fg={colors.warning}>Закреплённая версия {old().sha.slice(0, 12)}</text>
                          <text selectable>{old().body}</text>
                          <text fg={colors.accent}>Новая версия</text>
                        </>
                      )}
                    </Show>
                    <text selectable>{entry().body}</text>
                  </scrollbox>
                  <Show when={entry().latest && entry().latest !== entry().sha && entry().pinned}>
                    <text fg={colors.accent} onMouseDown={compareLatest}>
                      Ctrl+U Сравнить новую версию
                    </text>
                  </Show>
                  <Show when={target() && entry().id && entry().body !== undefined}>
                    <text fg={colors.accent} onMouseDown={() => void pin()}>
                      Ctrl+S{" "}
                      {entry().pinned
                        ? "Снять закрепление"
                        : compare()
                          ? "Обновить версию"
                          : "Закрепить в задаче"}{" "}
                      {target()?.TaskKey || target()?.Title}
                    </text>
                  </Show>
                  <Show when={entry().proposal?.reason}>
                    <text fg={colors.warning}>Причина отклонения: {entry().proposal?.reason}</text>
                  </Show>
                  <Show when={entry().proposal?.published_material_id}>
                    <text
                      fg={colors.accent}
                      onMouseDown={() =>
                        void open({
                          title: entry().title,
                          source: "Опубликовано",
                          sha: entry().sha,
                          id: entry().proposal!.published_material_id,
                        })
                      }
                    >
                      Открыть опубликованный материал
                    </text>
                  </Show>
                  <Show
                    when={
                      role() === "admin" && ["pending", "publishing"].includes(entry().proposal?.status || "")
                    }
                  >
                    <text fg={colors.accent} onMouseDown={() => setDecision("approve")}>
                      Ctrl+A Утвердить
                    </text>
                    <Show when={entry().proposal?.status === "pending"}>
                      <text fg={colors.muted} onMouseDown={() => setDecision("reject")}>
                        Ctrl+R Отклонить
                      </text>
                    </Show>
                  </Show>
                  <Show when={entry().body!==undefined}><text fg={colors.accent} onMouseDown={openReadingWindow}>F7 В окно</text></Show>
                  <text fg={colors.muted} onMouseDown={back}>
                    Esc Назад
                  </text>
                </>
              )}
            </Show>
          </Show>
        </Show>
      </Show>
      <Show when={status()}>
        <text fg={colors.muted}>{status()}</text>
      </Show>
    </box>
  )
}
