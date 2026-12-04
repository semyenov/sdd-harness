import { TextAttributes, type ScrollBoxRenderable } from "@opentui/core"
import { For, Show, createEffect } from "solid-js"
import { colors } from "./theme"

export type SessionTab = { id: string; label: string; running: boolean; attention: boolean }

export function SessionTabs(props: {
  tabs: SessionTab[]
  active: string
  onSelect: (id: string) => void
  onClose: () => void
}) {
  let strip: ScrollBoxRenderable | undefined
  createEffect(() => {
    const index = props.tabs.findIndex(tab => tab.id === props.active)
    if (index >= 0) strip?.scrollChildIntoView("session-tab-" + index, { align: "nearest" })
  })

  return (
    <scrollbox ref={node => { strip = node }} scrollX scrollY={false} height={2} flexShrink={0}
      horizontalScrollbarOptions={{ visible: false }} verticalScrollbarOptions={{ visible: false }}
      contentOptions={{ flexDirection: "row" }}>
      <For each={props.tabs}>{(tab, index) => (
        <box id={"session-tab-" + index()} flexDirection="row" gap={1} paddingX={1} flexShrink={0}
          border={["bottom"]} borderColor={tab.id === props.active ? colors.accent : colors.background}
          backgroundColor={tab.id === props.active ? colors.panel : colors.background}>
          <text fg={tab.attention ? colors.warning : tab.running ? colors.accent : tab.id === props.active ? colors.text : colors.muted}
            attributes={tab.id === props.active ? TextAttributes.BOLD : undefined}
            maxWidth={28} truncate onMouseDown={() => props.onSelect(tab.id)}>
            {(tab.attention ? "! " : tab.running ? "* " : "") + tab.label}
          </text>
          <Show when={tab.id === props.active}>
            <text fg={colors.muted} onMouseDown={props.onClose}>x</text>
          </Show>
        </box>
      )}</For>
    </scrollbox>
  )
}
