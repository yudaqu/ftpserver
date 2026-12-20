package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/draw"
	_ "image/png"

	"github.com/vivaui/viva/app"
)

// icon_256.png 由目录下的 ftp.png 缩放并压缩为调色板 PNG 生成，
// 体积只有约 17KB，嵌入 exe 后作为窗口运行时图标。
//
//go:embed icon_256.png
var iconPNGBytes []byte

// appWindowIcon 返回运行中窗口的标题栏、任务栏与 Alt+Tab 图标。
// 资源管理器里的 exe 文件图标由 rsrc 嵌入的 icon.ico 提供（见 build.cmd），
// 两者配合才能在窗口、任务栏、任务管理器和文件列表中显示同一个图标。
func appWindowIcon() app.WindowIcon {
	img, _, err := image.Decode(bytes.NewReader(iconPNGBytes))
	if err != nil {
		return app.WindowIcon{}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 || w != h {
		return app.WindowIcon{}
	}
	// Viva 要求直通（非预乘）RGBA，image.NRGBA 正好匹配。
	nrgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(nrgba, nrgba.Bounds(), img, b.Min, draw.Src)
	return app.WindowIcon{Size: w, RGBA: nrgba.Pix}
}
