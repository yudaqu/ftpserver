//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 目录选择使用经典的 SHBrowseForFolderW：它只在调用线程上模态运行，
// 配合 model 中的独立 STA 线程与 Invalidator 回传，不会卡住 Viva 的绘制。
const (
	bifReturnOnlyFSDirs    = 0x00000001
	bifEditBox             = 0x00000010
	bifNewDialogStyle      = 0x00000040
	bifNoneNewFolderButton = 0x00000200
)

type browseInfo struct {
	Owner       uintptr
	PidlRoot    uintptr
	DisplayName *uint16
	Title       *uint16
	Flags       uint32
	Callback    uintptr
	LParam      uintptr
	Image       int32
}

var (
	shell32            = syscall.NewLazyDLL("shell32.dll")
	ole32              = syscall.NewLazyDLL("ole32.dll")
	procBrowseFolder   = shell32.NewProc("SHBrowseForFolderW")
	procPathFromIDList = shell32.NewProc("SHGetPathFromIDListW")
	procCoTaskMemFree  = ole32.NewProc("CoTaskMemFree")
)

// pickFolder 弹出目录选择框，返回所选路径；取消时返回空路径和 nil 错误。
func pickFolder() (string, error) {
	title, err := windows.UTF16PtrFromString("选择 FTP 共享目录")
	if err != nil {
		return "", err
	}
	display := make([]uint16, 260)
	info := browseInfo{
		DisplayName: &display[0],
		Title:       title,
		Flags: bifReturnOnlyFSDirs | bifEditBox | bifNewDialogStyle |
			bifNoneNewFolderButton,
	}
	pidl, _, _ := procBrowseFolder.Call(uintptr(unsafe.Pointer(&info)))
	if pidl == 0 {
		return "", nil // 用户取消
	}
	defer procCoTaskMemFree.Call(pidl)

	buf := make([]uint16, 32768)
	if ret, _, _ := procPathFromIDList.Call(pidl, uintptr(unsafe.Pointer(&buf[0]))); ret != 0 {
		return windows.UTF16ToString(buf[:]), nil
	}
	return "", fmt.Errorf("无法读取所选目录的路径")
}
