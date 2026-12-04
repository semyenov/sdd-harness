import type { ScrollBoxRenderable } from "@opentui/core"
import { For, Show, createEffect } from "solid-js"
import type { Command } from "./conversation"
import { colors } from "./theme"

export function SearchPicker(props: {
  placeholder: string
  emptyMessage?: string
  commands: boolean
  showGroups: boolean
  options: Command[]
  cursor: number
  height: number
  onQuery: (value: string) => void
  onSelect: (option: Command) => void
}) {
  let list: ScrollBoxRenderable | undefined
  createEffect(() => {
    const index = props.cursor
    if (props.options.length > 0) list?.scrollChildIntoView("picker-row-" + index, { align: "nearest" })
  })

  return (
    <>
      <box border={["left"]} borderColor={colors.accent} paddingLeft={1} flexShrink={0}>
        <input focused placeholder={props.placeholder} placeholderColor={colors.muted}
          backgroundColor={colors.panel} focusedBackgroundColor={colors.panel}
          textColor={colors.text} focusedTextColor={colors.text}
          onInput={props.onQuery}
          onSubmit={() => { const selected = props.options[props.cursor]; if (selected) props.onSelect(selected) }} />
      </box>
      <scrollbox ref={node => { list = node }} marginTop={1} flexShrink={1} minHeight={1}
        maxHeight={Math.max(3, Math.min(16, props.height - 8))} verticalScrollbarOptions={{ visible: false }}>
        <For each={props.options} fallback={<text fg={colors.muted}>{props.emptyMessage ?? "Ничего не найдено"}</text>}>{(item, index) => {
          const selected = () => index() === props.cursor
          const group = () => props.showGroups && item.group !== props.options[index() - 1]?.group ? item.group : undefined
          return (
            <>
              <Show when={group()}>
                <text fg={colors.muted} height={1} paddingLeft={2} marginTop={index() > 0 ? 1 : 0}>{group()}</text>
              </Show>
              <box id={"picker-row-" + index()} flexDirection="column" paddingX={1} flexShrink={0}
                border={["left"]} borderColor={selected() ? colors.accent : colors.panel}
                backgroundColor={selected() ? colors.selected : colors.panel}
                onMouseDown={() => props.onSelect(item)}>
                <box flexDirection="row" justifyContent="space-between" gap={1}>
                  <text fg={selected() ? colors.text : colors.muted} truncate>{item.title}</text>
                  <Show when={props.commands}>
                    <text fg={colors.muted} wrapMode="none" flexShrink={0}>{item.shortcut || item.description}</text>
                  </Show>
                </box>
                <Show when={!props.commands}><text fg={colors.muted} truncate>{item.description}</text></Show>
              </box>
            </>
          )
        }}</For>
      </scrollbox>
    </>
  )
}
