package main

import (
	"fmt"
	"os"
	"strconv"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (m *model) page(c ui.C) {
	m.syncTexts()
	theme := c.Theme()
	running := m.ftpd.IsRunning()

	ui.Column(c).Fill().Background(theme.Background).Children(func() {
		m.header(c, theme, running)
		ui.Divider(c)

		// 主体：左侧设置（约 2/3）+ 右侧运行状态（固定约 1/3 宽）。
		// 右侧栏必须固定宽度：Grow 按内容固有宽度分配，状态文字变长时
		// 会把右栏撑宽、挤压左栏，导致点权限复选框时列宽跳动。
		ui.Row(c).Fill().Gap(10).PadSides(12, 12, 8, 4).Children(func() {
			ui.Column(c).FillHeight().Grow(1).Gap(7).Children(func() {
				ui.Scroll(c).Fill().Scrollbars().Children(func() {
					ui.Column(c).FillWidth().Gap(7).Children(func() {
						m.settingsCard(c, theme, running)
						m.folderCard(c, theme, running)
						m.permissionCard(c, theme)
					})
				})
			})
			ui.Column(c).Width(232).FillHeight().Children(func() {
				m.statusPanel(c, theme, running)
			})
		})

		ui.Divider(c)
		m.footer(c, theme, running)
	})
}

func (m *model) header(c ui.C, theme *gfx.Theme, running bool) {
	ui.Row(c).FillWidth().PadSides(12, 12, 9, 9).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, "⇄").FontSize(22).Bold().Color(theme.Primary)
		ui.Column(c).Gap(1).Children(func() {
			ui.Text(c, appTitle).FontSize(15).Bold()
			ui.Text(c, "高性能 FTP 服务 · 匿名访问 · 五项权限控制").FontSize(10).Muted()
		})
		ui.Spacer(c)
		if running {
			ui.Text(c, "●  服务运行中").FontSize(11).Bold().Color(theme.Success)
		} else {
			ui.Text(c, "●  服务未启动").FontSize(11).Bold().Color(theme.MutedForeground)
		}
	})
}

func (m *model) settingsCard(c ui.C, theme *gfx.Theme, running bool) {
	ui.Column(c).FillWidth().Pad(9).Gap(6).Radius(10).
		Background(theme.Card).Border(1, theme.Border).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c, "①  服务设置").FontSize(12).Bold()
			ui.Spacer(c)
			ui.Text(c, "启动后端口与账户不可修改，欢迎语和权限可随时修改").FontSize(10).Muted()
		})
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Column(c).Width(92).Gap(3).Children(func() {
				ui.Text(c, "监听端口").FontSize(10).Color(theme.MutedForeground)
				ui.TextField(c, &m.portText, "监听端口", "例如 2121").Disabled(running)
			})
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Text(c, "用户名").FontSize(10).Color(theme.MutedForeground)
				ui.TextField(c, &m.cfg.Username, "用户名", "默认 admin").Disabled(running)
			})
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Text(c, "密码").FontSize(10).Color(theme.MutedForeground)
				ui.TextField(c, &m.cfg.Password, "密码", "默认 123456").Secure().Disabled(running)
			})
		})
		ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Switch(c, &m.cfg.Anonymous, "允许匿名登录（anonymous / ftp，密码任意）").Disabled(running)
			ui.Spacer(c)
			ui.Text(c, "默认账户：admin / 123456").FontSize(10).Muted()
		})
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Text(c, "登录欢迎信息").FontSize(10).Color(theme.MutedForeground)
				ui.TextArea(c, &m.cfg.Welcome, "登录欢迎信息", "登录成功后发送给客户端").Height(44)
			})
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Text(c, "退出信息").FontSize(10).Color(theme.MutedForeground)
				ui.TextArea(c, &m.cfg.Quit, "退出信息", "客户端输入 QUIT 时发送给客户端").Height(44)
			})
		})
	})
}

func (m *model) folderCard(c ui.C, theme *gfx.Theme, running bool) {
	ui.Column(c).FillWidth().Pad(9).Gap(5).Radius(10).
		Background(theme.Card).Border(1, theme.Border).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c, "②  共享目录").FontSize(12).Bold()
			ui.Spacer(c)
			ui.Text(c, "客户端只能访问该目录及其子目录").FontSize(10).Muted()
		})
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.TextField(c, &m.cfg.Root, "本地路径", "点击右侧按钮选择文件夹").
				Mono().FontSize(12).Height(30).Grow(1).Disabled(running || m.picking)
			if ui.Button(c, "浏览…").Height(30).Width(72).
				Disabled(running || m.picking).Clicked() {
				m.chooseFolder()
			}
		})
		if st, err := os.Stat(m.cfg.Root); err == nil && st.IsDir() {
			ui.Text(c, "✓ 目录有效："+m.cfg.Root).FontSize(10).Color(theme.Success)
		} else {
			ui.Text(c, "✕ 目录不存在或不可访问，请重新选择。").FontSize(10).Color(theme.Danger)
		}
	})
}

func (m *model) permissionCard(c ui.C, theme *gfx.Theme) {
	ui.Column(c).FillWidth().Pad(9).Gap(6).Radius(10).
		Background(theme.Card).Border(1, theme.Border).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c, "③  账户权限").FontSize(12).Bold()
			ui.Spacer(c)
			ui.Text(c, "勾选后立即生效，无需重启服务").FontSize(10).Muted()
		})
		// 五项权限直接横排在下一行，顺序固定：下载、上传、更名、删除、创建目录。
		ui.Row(c).FillWidth().Items(ui.Center).Gap(16).Children(func() {
			box := ui.Checkbox(c, &m.cfg.Perm.Download, "下载")
			changed := box.Changed()
			if ui.Checkbox(c, &m.cfg.Perm.Upload, "上传").Changed() {
				changed = true
			}
			if ui.Checkbox(c, &m.cfg.Perm.Rename, "更名").Changed() {
				changed = true
			}
			if ui.Checkbox(c, &m.cfg.Perm.Delete, "删除").Changed() {
				changed = true
			}
			if ui.Checkbox(c, &m.cfg.Perm.Mkdir, "创建目录").Changed() {
				changed = true
			}
			if changed {
				m.syncTexts()
			}
		})
		ui.Text(c, "提示：关闭“下载”后客户端仍可浏览目录，但不能读取文件内容。").FontSize(10).Muted()
	})
}

// statusPanel 是右侧竖栏：上方连接信息，下方实时滚动的事件日志。
func (m *model) statusPanel(c ui.C, theme *gfx.Theme, running bool) {
	ui.Column(c).FillWidth().FillHeight().Pad(9).Gap(6).Radius(10).
		Background(theme.Card).Border(1, theme.Border).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c, "运行状态").FontSize(12).Bold()
			ui.Spacer(c)
			if running {
				ui.Text(c, "● 在线").FontSize(11).Bold().Color(theme.Success)
			} else {
				ui.Text(c, "● 离线").FontSize(11).Bold().Color(theme.MutedForeground)
			}
		})
		if running {
			ui.Text(c, "ftp://"+lanIP()+":"+strconv.Itoa(m.cfg.Port)).
				FontSize(11).Bold().Mono().Color(theme.Primary)
			ui.Text(c, "数据端口 "+strconv.Itoa(m.cfg.PasvMin)+"-"+strconv.Itoa(m.cfg.PasvMax)).
				FontSize(10).Muted()
			ui.Text(c, fmt.Sprintf("在线连接 %d", m.ftpd.ActiveClients())).FontSize(10).Muted()
		} else {
			ui.Text(c, "未监听端口").FontSize(11).Muted()
		}

		ink := theme.MutedForeground
		switch m.kind {
		case statusOK:
			ink = theme.Success
		case statusError:
			ink = theme.Danger
		}
		// 状态文字可能较长（如权限摘要），用可换行的 Paragraph，
		// 避免单行文本把固定宽度的右栏撑开或裁掉。
		ui.Paragraph(c, m.status, 4).FontSize(11).Bold().Color(ink)
		ui.Divider(c)

		// 事件日志：新增追加到末尾，容器向下滚动显示最新。
		ui.Scroll(c).Fill().Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				if len(m.logs) == 0 {
					ui.Text(c, "暂无连接事件").FontSize(10).Muted()
				}
				for _, line := range m.logs {
					// 右侧栏较窄，用可换行的 Paragraph（最多 2 行，超出省略），
					// 避免长路径的命令行被单行裁剪。
					ui.Paragraph(c, line, 2).FontSize(10).Color(theme.MutedForeground)
				}
			})
		})
	})
}

func (m *model) footer(c ui.C, theme *gfx.Theme, running bool) {
	ui.Row(c).FillWidth().PadSides(12, 12, 8, 10).Gap(8).Items(ui.Center).Children(func() {
		start := ui.Button(c, "▶  启动服务").Height(38).Width(120)
		if running {
			start = start.Disabled(true).Background(gfx.RGB(0xE2, 0xE8, 0xF0)).
				Color(gfx.RGB(0x9A, 0xA5, 0xB5))
		} else {
			start = start.Background(gfx.RGB(0x16, 0x8A, 0x4C)).Color(gfx.RGB(0xFF, 0xFF, 0xFF))
		}
		if start.Clicked() {
			m.start()
		}

		stop := ui.Button(c, "■  停止服务").Height(38).Width(120)
		if running {
			stop = stop.Background(gfx.RGB(0xB3, 0x18, 0x18)).Color(gfx.RGB(0xFF, 0xFF, 0xFF))
		} else {
			stop = stop.Disabled(true).Background(gfx.RGB(0xE2, 0xE8, 0xF0)).
				Color(gfx.RGB(0x9A, 0xA5, 0xB5))
		}
		if stop.Clicked() {
			m.stop()
		}

		if ui.Button(c, "✕  退出程序").Height(38).Width(105).Clicked() {
			m.quit()
		}

		ui.Spacer(c)
		ui.Text(c, "Go FTP Server  ·  Viva UI").FontSize(10).Muted()
	})
}
