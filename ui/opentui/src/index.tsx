import { render } from "@opentui/solid"
import { Bridge } from "./bridge"
import { Workspace } from "./workspace"

const socket = process.env.SDD_WORKSPACE_SOCKET
if (!socket || !process.stdin.isTTY || !process.stdout.isTTY) {
  console.error("Запустите рабочую область из терминала командой ctx tui --opentui.")
  process.exitCode = 1
} else {
  const bridge = new Bridge(socket)
  await render(() => <Workspace bridge={bridge} />, { screenMode: "alternate-screen", useMouse: true })
}
