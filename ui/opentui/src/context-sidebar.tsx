import { TextAttributes } from "@opentui/core"
import { For, Show } from "solid-js"
import type { Task, TaskDetail } from "./bridge"
import type { Section } from "./inspector"
import { colors } from "./theme"

export function ContextSidebar(props: {
  task: Task
  detail?: TaskDetail
  onSection: (section: Section) => void
  onFile: (index: number) => void
  onCheck: (index: number) => void
  onMaterials: () => void
  onClose: () => void
}) {
  const files = () => props.detail?.files ?? []
  const checks = () => props.detail?.steps ?? []
  const checklist = () => props.detail?.change?.Tasks ?? []
  const done = () => checklist().filter(item => item.Checked).length

  return (
    <box width={33} flexShrink={0} paddingX={2} paddingY={1} backgroundColor={colors.panel}>
      <box flexDirection="row" justifyContent="space-between" gap={1} flexShrink={0} marginBottom={1}>
        <text fg={colors.text} attributes={TextAttributes.BOLD}>Текущая задача</text>
        <text fg={colors.muted} onMouseDown={props.onClose}>скрыть</text>
      </box>
      <scrollbox flexGrow={1} minHeight={0} verticalScrollbarOptions={{ visible: false }}>
        <text fg={colors.text} truncate>{props.task.RepoName}</text>
        <text fg={colors.muted} truncate>{props.detail?.branch || props.task.Branch}</text>
        <text fg={colors.accent} marginTop={1} onMouseDown={props.onMaterials}>Материалы команды</text>
        <box marginTop={2} marginBottom={1}>
          <text fg={colors.accent} onMouseDown={() => props.onSection("Documents")}>Документы</text>
          <text fg={props.detail?.drifted ? colors.warning : colors.muted} truncate
            onMouseDown={() => props.onSection("Documents")}>
            {props.detail?.drifted ? "Спецификация изменилась" : props.task.ChangeName || props.detail?.pinned_spec_slug || "Нет спецификации"}
          </text>
          <Show when={checklist().length}>
            <text fg={colors.accent} marginTop={1} onMouseDown={() => props.onSection("Checklist")}>Чеклист</text>
            <text fg={colors.muted} onMouseDown={() => props.onSection("Checklist")}>{done()}/{checklist().length} выполнено</text>
          </Show>
        </box>
        <box marginTop={1} marginBottom={1}>
          <text fg={colors.accent} onMouseDown={() => props.onSection("Changes")}>Изменения  {files().length}</text>
          <For each={files().slice(0, 4)}>{(file, index) => (
            <text fg={colors.muted} truncate onMouseDown={() => props.onFile(index())}>{file.Code.trim()}  {file.Path.split("/").at(-1)}</text>
          )}</For>
          <Show when={files().length > 4}>
            <text fg={colors.muted} onMouseDown={() => props.onSection("Changes")}>Все изменения</text>
          </Show>
        </box>
        <box marginTop={1}>
          <text fg={colors.accent} onMouseDown={() => props.onSection("Checks")}>Проверки</text>
          <For each={checks().slice(0, 4)} fallback={<text fg={colors.muted}>Нет плана проверок</text>}>{(name, index) => {
            const result = () => props.detail?.verification?.results?.find(item => item.name === name)
            return (
              <text fg={result()?.passed ? colors.added : result() ? colors.error : colors.muted} truncate
                onMouseDown={() => props.onCheck(index())}>
                {result() ? result()!.passed ? "+ " : "! " : ""}{name}
              </text>
            )
          }}</For>
        </box>
      </scrollbox>
    </box>
  )
}
