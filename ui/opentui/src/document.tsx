import { SyntaxStyle, TextAttributes } from "@opentui/core"
import { useRenderer } from "@opentui/solid"
import { For, Match, Show, Switch, onCleanup } from "solid-js"
import { colors } from "./theme"

import type { CheckResult } from "./bridge"

export type Document = { kind: "check"; title: string; body?: undefined } | { kind: "markdown" | "diff" | "text"; title: string; body: string }

export function useMarkdownStyle() {
  const renderer = useRenderer()
  const syntax = SyntaxStyle.fromStyles({
    default: { fg: colors.text },
    "markup.heading": { fg: colors.accent, bold: true },
    "markup.raw": { fg: colors.accent },
    "markup.link": { fg: colors.accent, underline: true },
  }, renderer.nativeScene)
  onCleanup(() => syntax.destroy())
  return syntax
}

function diffColor(line: string) {
  if (line.startsWith("@@")) return colors.accent
  if (/^(diff --git|index |--- |\+\+\+ )/.test(line)) return colors.muted
  if (line.startsWith("+")) return colors.added
  if (line.startsWith("-")) return colors.error
  return colors.text
}

export function DocumentView(props: { doc: Document; focused: boolean; onClose: () => void
  result?: CheckResult; stale: boolean; busy: boolean; canRun: boolean; onRun: () => void }) {
  const syntax = useMarkdownStyle()
  return (
    <box flexGrow={1} minWidth={0} minHeight={0} paddingX={2} paddingY={1}>
      <box flexDirection="row" justifyContent="space-between" gap={2} marginBottom={1} flexShrink={0}>
        <text fg={colors.text} attributes={TextAttributes.BOLD} truncate>{props.doc.title}</text>
        <text fg={colors.muted} flexShrink={0} onMouseDown={props.onClose}>Esc назад</text>
      </box>
      <Show when={props.doc.kind === "check"}>
        <box flexDirection="row" flexWrap="wrap" gap={2} flexShrink={0} marginBottom={1}>
          <Show when={props.result} fallback={<text fg={colors.muted}>Шаг ещё не выполнялся</text>}>{result => (
            <>
              <text fg={props.stale ? colors.warning : result().passed ? colors.added : colors.error}
                attributes={TextAttributes.BOLD}>{props.stale ? "Предыдущий результат: " : ""}{result().passed ? "Пройдена" : "Ошибка"}</text>
              <text fg={colors.muted}>код {result().exit_code}</text>
              <text fg={colors.muted}>{result().duration_ms < 1000 ? result().duration_ms + " мс" : (result().duration_ms / 1000).toFixed(1) + " с"}</text>
            </>
          )}</Show>
        </box>
      </Show>
      <scrollbox flexGrow={1} minHeight={0} focused={props.focused} verticalScrollbarOptions={{ visible: false }}>
        <Switch>
          <Match when={props.doc.kind === "diff"}>
            <text selectable>
              <For each={(props.doc.body ?? "").split("\n")}>{line => (
                <span style={{ fg: diffColor(line) }}>{line + "\n"}</span>
              )}</For>
            </text>
          </Match>
          <Match when={props.doc.kind === "markdown"}>
            <markdown content={props.doc.body ?? ""} fg={colors.text} syntaxStyle={syntax} />
          </Match>
          <Match when={props.doc.kind === "check"}>
            <text selectable fg={colors.text}>{props.result?.output || (props.result ? "Вывод пуст." : "")}</text>
          </Match>
          <Match when={props.doc.kind === "text"}>
            <text fg={colors.text} selectable>{props.doc.body}</text>
          </Match>
        </Switch>
      </scrollbox>
      <Show when={props.doc.kind === "check"}>
        <Show when={!props.busy && props.canRun} fallback={
          <text fg={colors.muted}>{props.busy ? "Операция выполняется..." : "Шаг недоступен"}</text>
        }>
          <text fg={colors.accent} onMouseDown={props.onRun}>Ctrl+T  {props.result ? "Повторить шаг" : "Запустить шаг"}</text>
        </Show>
      </Show>
    </box>
  )
}
