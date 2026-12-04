import { TextAttributes, type ScrollBoxRenderable } from "@opentui/core"
import { For, Show, createEffect } from "solid-js"
import type { CheckResult, Task, TaskDetail } from "./bridge"
import { colors } from "./theme"

export const sections = ["Documents", "Checklist", "Changes", "Checks"] as const
export const sectionLabels = { Documents:"Документы", Checklist:"Чеклист", Changes:"Изменения", Checks:"Проверки" }
export type Section = typeof sections[number]
export type InspectorRow =
  | { type: "document"; label: string; path: string }
  | { type: "task"; label: string; checked: boolean; index: number; group?: string }
  | { type: "diff"; label: string; code: string }
  | { type: "check"; label: string; index: number; result?: CheckResult }

const verificationLabels: Record<string, string> = {
  failed: "Проверка завершилась ошибкой",
  passed: "План пройден для этого коммита и спецификации",
  stale: "Результат устарел. Повторите проверки.",
  worktree_passed: "Проверки в рабочей копии пройдены",
  step_passed: "Шаг пройден",
  step_failed: "Шаг завершился ошибкой",
}

function rowLabel(row: InspectorRow) {
  switch (row.type) {
    case "document": return row.label.split("/").at(-1)
    case "task": return (row.checked ? "[x] " : "[ ] ") + row.label
    case "diff": return row.code.trim() + "  " + row.label.split("/").at(-1)
    case "check": return row.label
  }
}

function directoryOf(row: InspectorRow) {
  return row.type === "diff" || row.type === "document"
    ? row.label.slice(0, Math.max(0, row.label.lastIndexOf("/")))
    : ""
}

export function Inspector(props: {
  width: number | "100%"
  task?: Task
  detail?: TaskDetail
  section: Section
  rows: InspectorRow[]
  cursor: number
  focused: boolean
  disabled?: boolean
  onSection: (section: Section) => void
  onSelect: (index: number, row: InspectorRow) => void
  documentFilter?: string
  onFilter: (value: string) => void
  onRunChecks: () => void
}) {
  let list: ScrollBoxRenderable | undefined
  createEffect(() => {
    const id = "inspector-row-" + props.cursor
    if (props.focused && !props.disabled && props.rows.length > 0) list?.scrollChildIntoView(id, { align: "nearest" })
  })

  return (
    <box width={props.width} flexShrink={0} flexDirection="column" paddingX={2} paddingY={1} backgroundColor={colors.panel}>
      <box flexDirection="row" flexWrap="wrap" gap={1} marginBottom={1} flexShrink={0}>
        <For each={sections}>{section => (
          <text fg={section === props.section ? colors.accent : colors.muted}
            attributes={section === props.section ? TextAttributes.BOLD : undefined}
            onMouseDown={() => props.onSection(section)}>
            {sectionLabels[section]}
          </text>
        )}</For>
      </box>
      <Show when={props.section === "Documents" && props.documentFilter !== undefined}>
        <box flexDirection="row" gap={1} flexShrink={0} marginBottom={1}>
          <text fg={colors.accent}>/</text>
          <input value={props.documentFilter} focused={props.focused && !props.disabled} flexGrow={1}
            placeholder="Фильтр по пути" placeholderColor={colors.muted}
            backgroundColor={colors.panel} focusedBackgroundColor={colors.panel}
            textColor={colors.text} focusedTextColor={colors.text} onInput={props.onFilter} />
        </box>
      </Show>
      <scrollbox ref={node => { list = node }} flexGrow={1} minHeight={0} verticalScrollbarOptions={{ visible: false }}>
        <Show when={props.detail} fallback={<text fg={colors.muted}>Загрузка задачи...</text>}>{detail => (
          <>
            <Show when={props.section === "Documents"}>
              <text fg={colors.text}>{detail().change?.Name ?? detail().pinned_spec_slug ?? "Нет активного изменения OpenSpec."}</text>
              <Show when={detail().pinned_spec_sha}>
                <text fg={colors.muted}>Закреплено {detail().pinned_spec_sha?.slice(0, 12)}</text>
              </Show>
              <Show when={detail().drifted}><text fg={colors.warning}>Закреплённая редакция отличается от текущей.</text></Show>
              <For each={detail().change?.Issues ?? []}>{issue => (
                <text fg={colors.warning}>{issue.Path} {issue.Message}</text>
              )}</For>
            </Show>
            <Show when={props.section === "Checklist"}>
              <text fg={colors.muted}>{props.rows.length
                ? props.rows.filter(row => row.type === "task" && row.checked).length + "/" + props.rows.length + " выполнено"
                : "В tasks.md пока нет пунктов."}</text>
            </Show>
            <Show when={props.section === "Changes"}>
              <text fg={colors.text}>{detail().branch} @ {detail().head.slice(0, 12)}</text>
              <text fg={colors.muted}>{props.task?.WorkDir}</text>
            </Show>
            <Show when={props.section === "Checks"}>
              <text fg={detail().check_error ? colors.error : colors.text}>
                {detail().check_error || verificationLabels[detail().verification?.status ?? ""] ||
                  (detail().steps.length ? "Проверки ожидают запуска" : "Файл .harness/checks.json не найден.")}
              </text>
              <Show when={detail().admission}><text fg={colors.muted}>
                Локальный допуск {detail().admission?.passed ? "пройден" : "не пройден"}
              </text></Show>
            </Show>
            <box height={1} flexShrink={0} />
            <Show when={props.section === "Documents" && !props.rows.length}>
              <text fg={colors.muted}>{props.documentFilter ? "Совпадений нет" : "Документов нет"}</text>
            </Show>
            <For each={props.rows} fallback={<Show when={props.section === "Changes"}><text fg={colors.muted}>Изменений нет.</text></Show>}>
              {(row, index) => {
                const group = () => {
                  const previous = props.rows[index() - 1]
                  return row.type === "task" && row.group && (previous?.type !== "task" || previous.group !== row.group)
                    ? row.group
                    : undefined
                }
                const selected = () => props.focused && index() === props.cursor
                return (
                  <>
                    <Show when={group()}>
                      <text fg={colors.muted} height={1} marginTop={index() > 0 ? 1 : 0} truncate>{group()}</text>
                    </Show>
                    <box id={"inspector-row-" + index()} flexShrink={0}
                      backgroundColor={selected() ? colors.selected : colors.panel}
                      onMouseDown={() => props.onSelect(index(), row)}>
                      <box flexDirection="row" gap={1}>
                        <Show when={row.type === "check" && row} >{check => (
                          <text width={4} flexShrink={0}
                            fg={props.detail?.verification?.status === "stale" ? colors.muted :
                              check().result ? check().result!.passed ? colors.added : colors.error : colors.muted}>
                            {check().result ? check().result!.passed ? "ОК" : "СБОЙ" : "-"}
                          </text>
                        )}</Show>
                        <text fg={selected() ? colors.accent : row.type === "task" && row.checked ? colors.added : colors.text}
                          truncate={row.type !== "task"} flexShrink={1}>
                          {rowLabel(row)}
                        </text>
                      </box>
                      <Show when={directoryOf(row)}>
                        <text fg={colors.muted} paddingLeft={3} truncate>{directoryOf(row)}</text>
                      </Show>
                    </box>
                  </>
                )
              }}
            </For>
          </>
        )}</Show>
      </scrollbox>
      <Show when={props.section === "Documents" && props.documentFilter === undefined}>
        <text fg={colors.muted} onMouseDown={() => props.onFilter("")}>/ фильтр по пути</text>
      </Show>
      <text fg={colors.muted} flexShrink={0} wrapMode="none">
        {props.section === "Documents" && props.documentFilter !== undefined ? "Enter открыть  Esc убрать фильтр" :
          props.section === "Checks" ? "Enter вывод  Ctrl+T запуск" :
          props.section === "Checklist" ? "Enter отметить  Tab фокус" : "Enter открыть  Tab фокус  Esc закрыть"}
      </text>
      <Show when={props.section === "Checks" && props.detail?.steps.length}>
        <text fg={colors.accent} flexShrink={0} onMouseDown={props.onRunChecks}>Запустить все проверки</text>
      </Show>
    </box>
  )
}
