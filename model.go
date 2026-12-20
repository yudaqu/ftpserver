package main

import (
	"fmt"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"golang.org/x/sys/windows"
)

type statusKind int

const (
	statusInfo statusKind = iota
	statusOK
	statusError
)

type model struct {
	inv *app.Invalidator
	cfg Config

	portText string
	ftpd     *ftpService

	status         string
	kind           statusKind
	logs           []string
	appliedWelcome string
	appliedQuit    string
	appliedPerm    Permissions

	picking  bool
	lastPick time.Time
}

func newModel(inv *app.Invalidator) *model {
	cfg := loadConfig()
	m := &model{
		inv:      inv,
		cfg:      cfg,
		portText: strconv.Itoa(cfg.Port),
		status:   "服务未启动。设置好共享目录和账户后，点击底部“启动服务”。",
	}
	m.appliedWelcome, m.appliedQuit = m.cfg.Welcome, m.cfg.Quit
	m.appliedPerm = m.cfg.Perm
	m.ftpd = newFTPService(m.cfg, func(msg string) {
		inv.Post(func() { m.addLog(msg) })
	})
	return m
}

func (m *model) note(msg string, kind statusKind) {
	m.status = msg
	m.kind = kind
}

func (m *model) addLog(msg string) {
	stamp := time.Now().Format("15:04:05")
	// 追加到末尾，配合右侧滚动区实现“从上往下”实时刷新。
	m.logs = append(m.logs, stamp+"  "+msg)
	if len(m.logs) > 200 {
		m.logs = m.logs[len(m.logs)-200:]
	}
	m.status = msg
	m.kind = statusInfo
}

// syncTexts 让欢迎语、退出语和权限复选框在修改后立即生效，无需重启服务。
func (m *model) syncTexts() {
	if m.cfg.Welcome == m.appliedWelcome && m.cfg.Quit == m.appliedQuit && m.cfg.Perm == m.appliedPerm {
		return
	}
	permChanged := m.cfg.Perm != m.appliedPerm
	m.appliedWelcome, m.appliedQuit, m.appliedPerm = m.cfg.Welcome, m.cfg.Quit, m.cfg.Perm
	m.ftpd.UpdateRuntime(m.cfg.Welcome, m.cfg.Quit, m.cfg.Perm)
	if permChanged {
		if err := m.cfg.save(); err != nil {
			m.note("账户权限已更新，但保存配置失败："+err.Error(), statusError)
		} else {
			m.note("账户权限已更新："+m.cfg.Perm.summary()+"（立即生效）", statusOK)
		}
	}
}

func (m *model) start() {
	if m.ftpd.IsRunning() {
		return
	}
	port, err := strconv.Atoi(strings.TrimSpace(m.portText))
	if err != nil || port < 1 || port > 65535 {
		m.note("端口号必须是 1–65535 之间的数字。", statusError)
		return
	}
	if !m.cfg.Anonymous && strings.TrimSpace(m.cfg.Username) == "" {
		m.note("关闭匿名登录后必须设置用户名。", statusError)
		return
	}
	root := strings.TrimSpace(m.cfg.Root)
	if root == "" {
		m.note("请先选择 FTP 共享目录。", statusError)
		return
	}
	if st, statErr := os.Stat(root); statErr != nil || !st.IsDir() {
		m.note("共享目录不存在，请重新选择。", statusError)
		return
	}
	m.cfg.Port = port
	m.cfg.Root = root
	m.appliedWelcome, m.appliedQuit = m.cfg.Welcome, m.cfg.Quit
	m.appliedPerm = m.cfg.Perm
	if err := m.ftpd.Start(m.cfg); err != nil {
		m.note("启动失败："+err.Error(), statusError)
		return
	}
	_ = m.cfg.save()

	// 尽力放行防火墙（需要管理员权限，失败不阻断，仅作提示）。
	if err := ensureFirewallRule(port, m.cfg.PasvMin, m.cfg.PasvMax); err != nil {
		m.note(fmt.Sprintf("服务已启动：ftp://%s:%d。若局域网无法访问，请在防火墙放行 TCP %d 与 %d-%d。",
			lanIP(), port, port, m.cfg.PasvMin, m.cfg.PasvMax), statusInfo)
		return
	}
	m.note(fmt.Sprintf("服务已启动：ftp://%s:%d  （数据端口 %d-%d，共享目录 %s）",
		lanIP(), port, m.cfg.PasvMin, m.cfg.PasvMax, root), statusOK)
}

// lanIP 返回第一个“已启用且非回环”网卡的 IPv4 地址，供界面显示局域网访问地址。
// 必须按 net.Interfaces() 检查 FlagUp：某些已经断开的虚拟网卡（VPN/虚拟交换机）
// 仍会残留静态 IP，仅用 InterfaceAddrs() 可能选中它，导致界面地址和 PASV 广播不可达。
func lanIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}
	var fallback string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil || ip.IsLoopback() {
				continue
			}
			// 优先返回私有网段地址（192.168 / 10 / 172.16-31），
			// 避免 PPPoE 等公网网卡地址误导局域网客户端。
			if ip.IsPrivate() {
				return ip.String()
			}
			if fallback == "" {
				fallback = ip.String()
			}
		}
	}
	if fallback != "" {
		return fallback
	}
	return "127.0.0.1"
}

func (m *model) stop() {
	if !m.ftpd.IsRunning() {
		return
	}
	if err := m.ftpd.Stop(); err != nil {
		m.note("停止失败："+err.Error(), statusError)
		return
	}
	m.note("正在停止服务并断开在线连接……", statusInfo)
}

func (m *model) quit() {
	_ = m.ftpd.Stop()
	_ = m.cfg.save()
	os.Exit(0)
}

// chooseFolder 在独立 STA 线程上弹出目录选择框，结果经 Invalidator
// 回到窗口线程，避免模态对话框与 Viva 的即时绘制互相重入。
func (m *model) chooseFolder() {
	if m.picking || time.Since(m.lastPick) < 400*time.Millisecond {
		return
	}
	m.picking = true
	m.lastPick = time.Now()
	inv := m.inv
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		_ = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
		defer windows.CoUninitialize()

		chosen, err := pickFolder()
		inv.Post(func() {
			m.picking = false
			m.lastPick = time.Now()
			if err != nil {
				m.note("打开目录选择框失败："+err.Error(), statusError)
				return
			}
			if chosen == "" {
				return
			}
			m.cfg.Root = chosen
			_ = m.cfg.save()
			m.note("共享目录已设为："+chosen, statusOK)
		})
	}()
}
