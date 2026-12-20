package main

import (
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Viva 没有提供“禁止调整窗口大小 / 隐藏最大化按钮”的开关，
// 因此在主窗口出现后直接改写 Win32 窗口样式：
//   - 去掉 WS_THICKFRAME  → 不能再拖拽边框改变大小；
//   - 去掉 WS_MAXIMIZEBOX → 最大化按钮变灰不可用；
// 保留 WS_MINIMIZEBOX / WS_SYSMENU / WS_CAPTION，仍可最小化、关闭和拖动标题栏。

const (
	wsMaximizeBox = 0x00010000
	wsThickFrame  = 0x00040000

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020
)

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetWindowLongPtrW        = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW        = user32.NewProc("SetWindowLongPtrW")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
)

// lockWindowSize 等待主窗口创建并可见后，将其锁定为固定大小。
// 在 ui.Run 之前以 goroutine 启动。
func lockWindowSize() {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if hwnd := findOwnWindow(); hwnd != 0 {
			style, _, _ := procGetWindowLongPtrW.Call(uintptr(hwnd), ^uintptr(15)) // GWL_STYLE = -16
			newStyle := style &^ uintptr(wsMaximizeBox|wsThickFrame)
			if newStyle != style {
				procSetWindowLongPtrW.Call(uintptr(hwnd), ^uintptr(15), newStyle)
				// 让系统按新样式重算窗口边框（不移动、不改大小、不抢焦点）。
				procSetWindowPos.Call(uintptr(hwnd), 0, 0, 0, 0, 0,
					uintptr(swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged))
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// findOwnWindow 返回当前进程下标题以 appTitle 开头的可见顶层窗口。
// 窗口标题栏包含作者/版本/日期等后缀，因此用前缀匹配，并留足标题缓冲区。
func findOwnWindow() windows.HWND {
	pid := windows.GetCurrentProcessId()
	var found windows.HWND
	cb := windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var wpid uint32
		_, _, _ = procGetWindowThreadProcessID.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&wpid)))
		if wpid != pid {
			return 1
		}
		if visible, _, _ := procIsWindowVisible.Call(uintptr(hwnd)); visible == 0 {
			return 1
		}
		var buf [512]uint16
		n, _, _ := procGetWindowTextW.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n > 0 && strings.HasPrefix(windows.UTF16ToString(buf[:n]), appTitle) {
			found = hwnd
			return 0
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return found
}
