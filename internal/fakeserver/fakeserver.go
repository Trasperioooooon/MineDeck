// Package fakeserver 仅用于测试：让测试程序自身扮演 Minecraft 服务端子进程（与 internal/inst 和 internal/web 测试共用）。
package fakeserver

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// Env 设了它为 "1" 时，测试程序在 TestMain 入口扮演服务器进程。
const Env = "MINEDECK_FAKE_SERVER"

// SaveEnv 控制收到 save-all flush（或 save-all）时的回显：world 回 "Saved the world"，silent 不回，默认回 "Saved the game"。
const SaveEnv = "MINEDECK_FAKE_SAVE"

// EarlyExitEnv 设了它为 "1" 时，扮演启动完成以前就退出的服务端（没同意 EULA 那种）：打一行原版的提示就以退出码 1 退出，不打 Done。
const EarlyExitEnv = "MINEDECK_FAKE_EARLY_EXIT"

// Run 打印启动完成行并读取标准输入响应 stop / opstop / crash / save-all flush / save-all / save-on，返回进程退出码。
// 收到不带 flush 的 save-all 时先回一行 "Saving..."，测试据此分得清 MineDeck 发的是哪一个（只为区分，真服务端两种都可能先说这一句）。
func Run() int {
	if os.Getenv(EarlyExitEnv) == "1" {
		fmt.Println("[12:00:00] [ServerMain/INFO]: You need to agree to the EULA in order to run the server. Go to eula.txt for more info.")
		return 1
	}
	fmt.Println(`[12:00:00] [Server thread/INFO]: Done (1.0s)! For help, type "help"`)
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		switch strings.TrimSpace(sc.Text()) {
		case "stop":
			fmt.Println("[12:00:01] [Server thread/INFO]: Stopping the server")
			return 0
		case "opstop":
			fmt.Println("[12:00:01] [Server thread/INFO]: [Steve: Stopping the server]")
			return 0
		case "crash":
			return 0
		case "save-all flush", "save-all":
			if strings.TrimSpace(sc.Text()) == "save-all" {
				fmt.Println("[12:00:01] [Server thread/INFO]: Saving...")
			}
			switch os.Getenv(SaveEnv) {
			case "world": // 1.12.2 及更早的说法
				fmt.Println("[12:00:01] [Server thread/INFO]: Saved the world")
			case "silent": // 保存得慢，迟迟不回确认
			default:
				fmt.Println("[12:00:01] [Server thread/INFO]: Saved the game")
			}
		case "save-on":
			fmt.Println("[12:00:01] [Server thread/INFO]: Automatic saving enabled")
		}
	}
	return 0
}
