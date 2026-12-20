package main

import (
	"fmt"
	"os"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const appTitle = "Go FTP 服务器"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	theme := gfx.LightTheme()
	theme.Background = gfx.RGB(0xF3, 0xF6, 0xFB)
	theme.Card = gfx.RGB(0xFF, 0xFF, 0xFF)
	theme.Border = gfx.RGB(0xDF, 0xE6, 0xF0)
	theme.Muted = gfx.RGB(0xF0, 0xF4, 0xFA)
	theme.MutedForeground = gfx.RGB(0x5B, 0x68, 0x7C)
	theme.Primary = gfx.RGB(0x1D, 0x4E, 0xD8)
	theme.PrimaryForeground = gfx.RGB(0xFF, 0xFF, 0xFF)
	theme.Ring = gfx.RGB(0x60, 0x8C, 0xFA)
	theme.Danger = gfx.RGB(0xC0, 0x39, 0x2B)
	theme.Success = gfx.RGB(0x16, 0x8A, 0x4C)
	theme.Warning = gfx.RGB(0xB4, 0x53, 0x09)

	inv := &app.Invalidator{}
	m := newModel(inv)

	config := app.Config{
		Title:       appTitle,
		Icon:        appWindowIcon(),
		Width:       740,
		Height:      580,
		Invalidator: inv,
	}
	// 窗口保持初始大小：去掉最大化按钮并禁止拖拽边框缩放。
	go lockWindowSize()
	return ui.Run(config, ui.PageConfig{View: m.page, Theme: &theme})
}
