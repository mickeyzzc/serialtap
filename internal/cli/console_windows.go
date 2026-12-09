//go:build windows

package cli

import (
	"os"

	"golang.org/x/sys/windows"
)

// setupConsole: Windows 控制台默认代码页（中文系统 936/GBK）渲染不了
// UTF-8 输出，中文帮助文本/告警符号会花屏（issue #62）。CLI 入口一次性
// 把输出代码页切到 UTF-8（65001）；失败无害——输出重定向/无控制台时
// 本就不经代码页。
func setupConsole() {
	attachParentConsole()
	_ = windows.SetConsoleOutputCP(65001)
}

var (
	kernel32          = windows.NewLazySystemDLL("kernel32.dll")
	procAttachConsole = kernel32.NewProc("AttachConsole")
)

// attachParentConsole: 接入父进程（终端）的控制台。
//
// 发行版 Windows 二进制用 -H=windowsgui（GUI 子系统）链接：双击/开机自启
// 时系统不会分配控制台，托盘启动因此绝无黑窗（console 子系统 + FreeConsole
// 仍会先闪一下窗口，且窗口未必立即消失）。代价是 GUI 子系统进程默认没有
// 标准流；从 cmd/PowerShell 里使用 CLI 时，这里主动挂到父控制台并重绑
// stdout/stderr/stdin，帮助、错误与 run 日志照常打印。
//
// AttachConsole 失败 = 父进程没有控制台（资源管理器双击、计划任务、自启），
// 静默保持无窗口；ERROR_ACCESS_DENIED = 已挂着一个控制台（console 子系统
// 构建），标准流本就有效，不动。
func attachParentConsole() {
	const attachParentProcess = ^uint32(0) // ATTACH_PARENT_PROCESS (-1)
	if r, _, _ := procAttachConsole.Call(uintptr(attachParentProcess)); r == 0 {
		return
	}
	// 只在标准流无效时重绑（GUI 子系统无控制台且未重定向）：重定向到文件/
	// 管道的句柄是有效的，覆盖成 CONOUT$ 会把输出吞进控制台（实测丢输出）。
	if _, err := os.Stdout.Stat(); err != nil {
		if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
			os.Stdout, os.Stderr = f, f
		}
	}
	if _, err := os.Stdin.Stat(); err != nil {
		if f, err := os.OpenFile("CONIN$", os.O_RDONLY, 0); err == nil {
			os.Stdin = f
		}
	}
}
