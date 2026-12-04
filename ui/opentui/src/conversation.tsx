import { TextAttributes, type TextareaRenderable } from "@opentui/core"
import { For, Show } from "solid-js"
import { useMarkdownStyle } from "./document"
import { colors } from "./theme"

export type ToolActivity = {
  id: string
  operation: string
  name: string
  state: "running" | "finished" | "failed" | "stopped"
  output: string
  expanded: boolean
}
export type Message = { from: string; text: string; tool?: ToolActivity }
export type Command = { value: string; title: string; description: string; shortcut?: string; group?: string }

export function Composer(props: {
  agent: string
  context: string
  draft: string
  focused: boolean
  running: boolean
  home: boolean
  suggestions: Command[]
  suggestionIndex: number
  bind: (editor: TextareaRenderable) => void
  onChange: () => void
  onSubmit: () => void
  onStop: () => void
  onFocus: () => void
  onAgents: () => void
  onCommands: () => void
  onSuggestion: (command: Command) => void
}) {
  return (
    <box flexShrink={0} width="100%">
      <Show when={props.focused && props.suggestions.length > 0}>
        <box flexDirection="column" marginBottom={1} backgroundColor={colors.panel}>
          <For each={props.suggestions}>{(command, index) => (
            <box paddingX={2} flexDirection="row" gap={1}
              backgroundColor={index() === props.suggestionIndex ? colors.selected : colors.panel}
              onMouseDown={() => props.onSuggestion(command)}>
              <text fg={colors.accent} width={13} wrapMode="none">/{command.value}</text>
              <text fg={colors.muted} wrapMode="none">{command.title}</text>
            </box>
          )}</For>
        </box>
      </Show>
      <box width="100%" border={["left"]} borderColor={props.focused ? colors.accent : colors.border}
        paddingX={2} paddingTop={1} paddingBottom={1} backgroundColor={colors.panel}>
        <textarea ref={props.bind} width="100%" height={3} focused={props.focused}
          backgroundColor={colors.panel} focusedBackgroundColor={colors.panel}
          textColor={colors.text} focusedTextColor={colors.text} placeholderColor={colors.muted}
          placeholder={props.home ? "Спросите о задаче..." : "Продолжить разговор..."}
          initialValue={props.draft}
          keyBindings={[
            { name: "return", action: "submit" },
            { name: "return", meta: true, action: "newline" },
            { name: "return", shift: true, action: "newline" },
            { name: "return", ctrl: true, action: "newline" },
          ]}
          onContentChange={props.onChange} onMouseDown={props.onFocus} onSubmit={props.onSubmit} />
        <box flexDirection="row" gap={2}>
          <text fg={colors.accent} attributes={TextAttributes.BOLD} onMouseDown={props.onAgents}>{props.agent}</text>
          <text fg={colors.muted} wrapMode="none">{props.context}</text>
        </box>
      </box>
      <box flexDirection="row" justifyContent="space-between" paddingTop={1} gap={1}>
        <box flexDirection="row" gap={2}>
          <Show when={props.running} fallback={
            <>
              <text fg={colors.muted} wrapMode="none" onMouseDown={props.onSubmit}>Enter отправить</text>
              <text fg={colors.muted} wrapMode="none" onMouseDown={props.onAgents}>Tab агент</text>
            </>
          }>
            <text fg={colors.accent} wrapMode="none">В работе...</text>
            <text fg={colors.muted} wrapMode="none" onMouseDown={props.onStop}>Esc остановить</text>
          </Show>
        </box>
        <text fg={colors.muted} wrapMode="none" onMouseDown={props.onCommands}>Ctrl+P команды</text>
      </box>
    </box>
  )
}

const toolLabels: Record<string, string> = {
  command_execution: "Терминал", run_command: "Терминал", bash: "Терминал", shell: "Терминал",
  read_file: "Чтение", read: "Чтение", write_file: "Запись", apply_patch: "Правка", file_change: "Правка",
}

export function Transcript(props: { messages: Message[]; running: boolean; onPropose: (text: string) => void; onToggleTool: (index: number) => void }) {
  const syntax = useMarkdownStyle()

  return (
    <For each={props.messages}>{(message, index) => (
      <box marginBottom={message.tool ? 0 : 1} flexShrink={0}>
        <Show when={message.tool} fallback={
          <Show when={message.from === "Agent"} fallback={
            <Show when={message.from === "You"} fallback={
              <box flexShrink={0} paddingLeft={1} flexDirection="row" gap={1}>
                <text fg={colors.muted}>{message.from==="Workspace"?"Система":message.from}</text>
                <text fg={colors.muted} flexShrink={1}>{message.text}</text>
              </box>
            }>
              <box border={["left"]} borderColor={colors.border}
                paddingX={2} paddingY={1} backgroundColor={colors.panel}>
                <text fg={colors.text} selectable>{message.text}</text>
              </box>
            </Show>
          }>
            <markdown content={message.text} fg={colors.text} syntaxStyle={syntax}
              streaming={props.running && index() === props.messages.length - 1} />
            <text fg={colors.muted} onMouseDown={()=>props.onPropose(message.text)}>Предложить решение команде</text>
          </Show>
        }>{tool => (
          <box paddingX={1} backgroundColor={tool().expanded ? colors.panel : colors.background}>
            <box flexDirection="row" gap={1} onMouseDown={() => props.onToggleTool(index())}>
              <text fg={tool().state === "failed" ? colors.error : tool().state === "running" ? colors.accent : colors.muted} flexShrink={0}>
                {tool().expanded ? "-" : "+"} {toolLabels[tool().name] ?? (tool().name.replaceAll("_", " ") || "Инструмент")}
              </text>
              <text fg={colors.muted} flexGrow={1} truncate>{message.text.split("\n", 1)[0]}</text>
              <text fg={tool().state === "failed" ? colors.error : colors.muted} flexShrink={0}>{{running:"в работе",finished:"готово",failed:"ошибка",stopped:"остановлено"}[tool().state]}</text>
            </box>
            <Show when={tool().expanded}>
              <text fg={colors.text} paddingLeft={2} paddingBottom={1} selectable>
                {[message.text, tool().output].filter(Boolean).join("\n") || "Подробностей нет."}
              </text>
            </Show>
          </box>
        )}</Show>
      </box>
    )}</For>
  )
}
