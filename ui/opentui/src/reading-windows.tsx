import { For, Show, createMemo, createSignal } from "solid-js"
import { useKeyboard, useTerminalDimensions } from "@opentui/solid"
import type { ScrollBoxRenderable } from "@opentui/core"
import { colors } from "./theme"

export type ReadingWindow = { id: number; title: string; source: string; body: string }

export function ReadingWindows(props: {
  visible: boolean; items: ReadingWindow[]; active: number; select: (id: number) => void
  close: () => void; back: () => void
}) {
  const size = useTerminalDimensions()
  const [companion, setCompanion] = createSignal<number>()
  const at = () => props.items.findIndex(item => item.id === props.active)
  const beside = () => size().width >= 100 && props.items.some(item=>item.id===companion()) ? companion() : undefined
  function toggleSplit() {
    if (companion()!==undefined) setCompanion(undefined)
    else setCompanion(props.items[at()>0 ? at()-1 : 1]?.id)
  }
  function focus(id:number) {
    if (id===companion()) setCompanion(props.active)
    props.select(id)
  }
  function cycle(reverse: boolean) {
    const count = props.items.length
    if (count) focus(props.items[(at() + count + (reverse ? -1 : 1)) % count]!.id)
  }
  useKeyboard(event => {
    if (!props.visible) return
    if (event.name === "tab") { event.preventDefault(); cycle(event.shift) }
    if (event.name === "f2") { event.preventDefault(); toggleSplit() }
    if (event.ctrl && event.name === "w") { event.preventDefault(); props.close() }
  })
  return <box visible={props.visible} position="absolute" top={0} bottom={0} left={0} right={0}
    backgroundColor={colors.background} zIndex={20} paddingX={1}>
    <box flexDirection="row" gap={2} height={1}>
      <text fg={colors.accent}>Окна {at()+1}/{props.items.length}</text>
      <text fg={colors.muted} onMouseDown={()=>cycle(false)}>Tab следующее</text>
      <Show when={size().width >= 100 && props.items.length > 1}><text onMouseDown={()=>toggleSplit()}>F2 {beside()?"одно окно":"рядом"}</text></Show>
      <text fg={colors.muted} onMouseDown={props.close}>Ctrl+W закрыть</text>
    </box>
    <Show when={props.items.length>1}>
      <scrollbox scrollX scrollY={false} height={1} flexShrink={0}
        horizontalScrollbarOptions={{visible:false}} contentOptions={{flexDirection:"row",gap:2}}>
        <For each={props.items}>{item=><text maxWidth={36} truncate fg={item.id===props.active?colors.accent:colors.muted}
          onMouseDown={()=>focus(item.id)}>{item.id}. {item.title}</text>}</For>
      </scrollbox>
    </Show>
    <box flexDirection="row" flexGrow={1} minHeight={0}>
      <For each={props.items}>{item=><Reader item={item} active={props.visible && props.active===item.id}
        visible={props.active===item.id || beside()===item.id} select={()=>focus(item.id)} back={props.back}/>}</For>
    </box>
  </box>
}

function Reader(props: {item: ReadingWindow; active: boolean; visible: boolean; select:()=>void; back:()=>void}) {
  let list: ScrollBoxRenderable | undefined
  const lines=props.item.body.split("\n")
  const [query,setQuery]=createSignal("")
  const [editing,setEditing]=createSignal(false)
  const [index,setIndex]=createSignal(0)
  const hits=createMemo(()=>query() ? lines.flatMap((line,i)=>line.toLowerCase().includes(query().toLowerCase())?[i]:[]) : [])
  const rowID=(i:number)=>"reader-"+props.item.id+"-"+i
  function jump(index:number) {
    setIndex(index)
    const line=hits()[index]
    if(line!==undefined) list?.scrollChildIntoView(rowID(line),{align:"nearest"})
  }
  useKeyboard(event=>{
    if(!props.active)return
    if(event.name==="escape"){
      event.preventDefault()
      if(editing())setEditing(false)
      else props.back()
    }else if(!editing() && (event.sequence==="/" || event.name==="/")){
      event.preventDefault();setEditing(true)
    }else if(!editing() && event.name==="n" && hits().length){
      event.preventDefault();jump((index()+hits().length+(event.shift?-1:1))%hits().length)
    }
  })
  return <box visible={props.visible} flexGrow={1} flexBasis={0} minWidth={0} minHeight={0}
    border={["left"]} borderColor={props.active?colors.accent:colors.border} paddingX={1} onMouseDown={props.select}>
    <text fg={colors.text} truncate>{props.item.title}</text>
    <text fg={colors.muted} truncate>{props.item.source}</text>
    <Show when={editing()}><input focused={props.active} value={query()} placeholder="Найти в окне"
      onInput={v=>{setQuery(v);jump(0)}} onSubmit={()=>{setEditing(false);jump(index())}}/></Show>
    <scrollbox ref={node=>{list=node}} focused={props.active && !editing()} flexGrow={1} minHeight={0}>
      <For each={lines}>{(line,i)=><text id={rowID(i())} flexShrink={0} selectable
        fg={hits()[index()]===i()?colors.accent:colors.text}>{line || " "}</text>}</For>
    </scrollbox>
    <Show when={query()}><text fg={colors.accent} truncate>{query()}  {hits().length?index()+1:0}/{hits().length}  n/N</text></Show>
    <text fg={colors.muted} onMouseDown={props.back}>/ поиск   Esc к работе</text>
  </box>
}
