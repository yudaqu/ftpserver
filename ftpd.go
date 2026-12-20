package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"
)

// ftpService 实现 ftpserver.MainDriver，同时记录状态供界面显示。
// 所有配置读取都经 RWMutex，权限与欢迎/退出语可以在服务运行中修改。
type ftpService struct {
	mu      sync.RWMutex
	cfg     Config
	server  *ftpserver.FtpServer
	running bool
	total   atomic.Int64
	emit    func(string)

	// ftpserverlib 不跟踪活跃客户端（每个连接是一个独立的 HandleCommands
	// goroutine），其 Stop() 只关闭 listener。应用层必须自己登记连接，
	// 才能在“停止服务”时把已有连接（含正在进行的传输）一并断开。
	clientsMu sync.Mutex
	clients   map[uint32]ftpserver.ClientContext
	stopping  bool
}

func newFTPService(cfg Config, emit func(string)) *ftpService {
	return &ftpService{
		cfg:     cfg,
		emit:    emit,
		clients: make(map[uint32]ftpserver.ClientContext),
	}
}

func (s *ftpService) notify(msg string) {
	if s.emit != nil {
		s.emit(msg)
	}
}

func (s *ftpService) snapshot() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *ftpService) IsRunning() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.running
}

// Start 绑定端口并在后台提供服务。端口被占用等错误会立即返回。
func (s *ftpService) Start(cfg Config) error {
	s.clientsMu.Lock()
	s.stopping = false
	s.clients = make(map[uint32]ftpserver.ClientContext)
	s.clientsMu.Unlock()

	s.mu.Lock()
	if s.server != nil {
		s.mu.Unlock()
		return errors.New("服务已经在运行")
	}
	s.cfg = cfg
	srv := ftpserver.NewFtpServer(s)
	// 打开命令级调试日志，仅把“收到客户端命令”这一条转成界面的对端操作事件。
	srv.Logger = slog.New(&ftpLogHandler{service: s})
	s.server = srv
	s.mu.Unlock()

	if err := srv.Listen(); err != nil {
		s.mu.Lock()
		s.server = nil
		s.mu.Unlock()
		return err
	}
	s.mu.Lock()
	s.running = true
	s.mu.Unlock()
	s.notify(fmt.Sprintf("服务已启动，监听端口 %d", cfg.Port))

	go func() {
		err := srv.Serve()
		s.mu.Lock()
		active := s.server == srv
		if active {
			s.server = nil
			s.running = false
		}
		s.mu.Unlock()
		if active && err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, os.ErrClosed) {
			s.notify("服务异常停止：" + err.Error())
		} else if active {
			s.notify("服务已停止")
		}
	}()
	return nil
}

// Stop 关闭监听端口，并主动断开所有已建立的客户端连接（含正在进行的传输）。
//
// ftpserverlib 的 Stop() 只关闭 listener 和被动端口池，并不跟踪活跃连接：
// 每个客户端是独立的 HandleCommands goroutine。若不在此处显式调用
// ClientContext.Close()，已有连接会一直传数据，直到进程退出被系统回收 socket。
// Close() 会先中止当前传输（closeTransfer）再关闭控制连接，且库明确支持
// 从其他 goroutine 调用，适合在 UI 线程里同步执行。
func (s *ftpService) Stop() error {
	// 先立 stopping 标志，封住 listener 已关闭但 clientArrival 尚未回调的窗口，
	// 避免极少数在途连接漏登记而继续存活。
	s.clientsMu.Lock()
	s.stopping = true
	clients := make([]ftpserver.ClientContext, 0, len(s.clients))
	for _, cc := range s.clients {
		clients = append(clients, cc)
	}
	s.clientsMu.Unlock()

	s.mu.RLock()
	srv := s.server
	s.mu.RUnlock()
	if srv == nil {
		return nil
	}

	err := srv.Stop()
	// 无论 listener 关闭结果如何都必须断开活跃连接，否则传输仍会继续。
	for _, cc := range clients {
		_ = cc.Close()
	}
	if len(clients) > 0 {
		s.notify(fmt.Sprintf("已强制断开 %d 个在线连接", len(clients)))
	}
	if errors.Is(err, ftpserver.ErrNotListening) {
		return nil
	}
	return err
}

// ActiveClients 返回当前在线连接数，供界面显示。
func (s *ftpService) ActiveClients() int {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	return len(s.clients)
}

// UpdateRuntime 修改可以热更新的设置：欢迎语、退出语与账户权限。
func (s *ftpService) UpdateRuntime(welcome, quit string, perm Permissions) {
	s.mu.Lock()
	s.cfg.Welcome = welcome
	s.cfg.Quit = quit
	s.cfg.Perm = perm
	s.mu.Unlock()
}

// ---------------- MainDriver ----------------

func (s *ftpService) GetSettings() (*ftpserver.Settings, error) {
	cfg := s.snapshot()
	return &ftpserver.Settings{
		ListenAddr: fmt.Sprintf("0.0.0.0:%d", cfg.Port),
		// 关键：指定被动端口范围后，库内部监听 0.0.0.0:port（纯 IPv4），
		// 而不是默认为 [::]:随机端口。这样局域网客户端的 IPv4 数据连接
		// 才能到达，端口也可被防火墙规则精确放行。
		PassiveTransferPortRange: ftpserver.PortRange{Start: cfg.PasvMin, End: cfg.PasvMax},
		// 多网卡环境下控制连接与数据连接可能从不同源 IP 到达，关闭源 IP 校验以避免误拒。
		PasvConnectionsCheck: ftpserver.IPMatchDisabled,
		IdleTimeout:          600,
		ConnectionTimeout:    30,
		DisableSite:          true, // 关掉 SITE，避免绕过界面设定的权限
	}, nil
}

func (s *ftpService) ClientConnected(cc ftpserver.ClientContext) (string, error) {
	s.clientsMu.Lock()
	if s.stopping {
		s.clientsMu.Unlock()
		return "", errors.New("服务正在停止")
	}
	if s.clients == nil {
		s.clients = make(map[uint32]ftpserver.ClientContext)
	}
	s.clients[cc.ID()] = cc
	s.clientsMu.Unlock()

	// 打开该连接的命令调试日志，库会把每条收到的控制命令（PASS 已脱敏）
	// 交给上面的 ftpLogHandler，转换成界面上的对端操作事件。
	cc.SetDebug(true)

	s.total.Add(1)
	s.notify(fmt.Sprintf("客户端接入 %s（累计 #%d，在线 %d）",
		cc.RemoteAddr(), s.total.Load(), s.ActiveClients()))
	return s.snapshot().Welcome, nil
}

func (s *ftpService) ClientDisconnected(cc ftpserver.ClientContext) {
	s.clientsMu.Lock()
	delete(s.clients, cc.ID())
	s.clientsMu.Unlock()
	s.notify(fmt.Sprintf("客户端断开 %s（在线 %d）", cc.RemoteAddr(), s.ActiveClients()))
}

// ---------------- 对端操作实时日志 ----------------

// ftpLogHandler 实现 slog.Handler，只把 ftpserverlib 的“收到客户端命令”
// 调试日志转成界面上的对端操作事件。库没有命令钩子接口，用
// ClientContext.SetDebug(true) 加自定义 Logger 是拿到每条控制命令的官方途径；
// 库已对 PASS 参数做脱敏（****），不会把密码写进界面日志。
type ftpLogHandler struct {
	service *ftpService
	attrs   []slog.Attr
}

func (h *ftpLogHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelDebug
}

func (h *ftpLogHandler) Handle(_ context.Context, r slog.Record) error {
	if h.service == nil || r.Message != "Received line" {
		return nil
	}
	var (
		line     string
		clientID uint32
	)
	for _, a := range h.attrs {
		if a.Key == "clientId" {
			clientID = uint32(a.Value.Uint64())
		}
	}
	r.Attrs(func(a slog.Attr) bool {
		switch a.Key {
		case "line":
			line = a.Value.String()
		case "clientId":
			clientID = uint32(a.Value.Uint64())
		}
		return true
	})
	if line == "" {
		return nil
	}
	if len(line) > 100 {
		line = line[:100] + "…"
	}
	if addr := h.service.clientAddr(clientID); addr != "" {
		h.service.notify(hostOnly(addr) + "  " + describeFTPCommand(line))
	} else {
		h.service.notify(describeFTPCommand(line))
	}
	return nil
}

// hostOnly 去掉 "ip:port" 中的端口，命令日志只需标明对端 IP，
// 右侧栏较窄，省略端口能让命令行更紧凑。
func hostOnly(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}

func (h *ftpLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := *h
	next.attrs = append(append([]slog.Attr{}, h.attrs...), attrs...)
	return &next
}

func (h *ftpLogHandler) WithGroup(string) slog.Handler { return h }

func (s *ftpService) clientAddr(id uint32) string {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	if cc, ok := s.clients[id]; ok {
		return cc.RemoteAddr().String()
	}
	return ""
}

var ftpCommandLabels = map[string]string{
	"USER": "身份", "PASS": "密码", "QUIT": "退出", "PWD": "查询当前目录",
	"CWD": "切换目录", "CDUP": "返回上级", "TYPE": "设置传输类型",
	"PASV": "被动模式", "EPSV": "被动模式", "PORT": "主动模式", "EPRT": "主动模式",
	"LIST": "列目录", "NLST": "列文件名", "MLSD": "列目录详情",
	"RETR": "下载", "STOR": "上传", "APPE": "追加写入", "STOU": "唯一上传",
	"DELE": "删除文件", "MKD": "创建目录", "XMKD": "创建目录",
	"RMD": "删除目录", "XRMD": "删除目录", "RNFR": "准备重命名", "RNTO": "完成重命名",
	"SIZE": "查询大小", "MDTM": "查询修改时间", "REST": "续传位置",
	"ABOR": "中止传输", "NOOP": "心跳", "SYST": "查询系统", "FEAT": "查询特性",
	"OPTS": "设置选项", "STAT": "查询状态",
}

// describeFTPCommand 把原始命令变成“RETR file.bin（下载）”这种紧凑说明。
func describeFTPCommand(line string) string {
	cmd, arg, _ := strings.Cut(strings.TrimSpace(line), " ")
	label, ok := ftpCommandLabels[strings.ToUpper(cmd)]
	if !ok {
		return line
	}
	if arg == "" {
		return cmd + "（" + label + "）"
	}
	return line + "（" + label + "）"
}

func (s *ftpService) AuthUser(_ ftpserver.ClientContext, user, pass string) (ftpserver.ClientDriver, error) {
	cfg := s.snapshot()
	anonymous := strings.EqualFold(user, "anonymous") || strings.EqualFold(user, "ftp")
	if cfg.Anonymous && anonymous {
		s.notify("匿名登录成功")
		return newFTPFileSystem(cfg.Root, cfg.Perm, s), nil
	}
	if cfg.Username != "" && user == cfg.Username && pass == cfg.Password {
		s.notify(fmt.Sprintf("账户 %s 登录成功", user))
		return newFTPFileSystem(cfg.Root, cfg.Perm, s), nil
	}
	s.notify(fmt.Sprintf("登录失败：%s", user))
	return nil, errors.New("用户名或密码错误")
}

func (s *ftpService) GetTLSConfig() (*tls.Config, error) {
	return nil, nil // 本程序只提供明文 FTP，追求简单与高吞吐
}

// PostAuthMessage 是认证成功后的 230 响应；失败时返回空串交给库生成错误说明。
func (s *ftpService) PostAuthMessage(_ ftpserver.ClientContext, _ string, authErr error) string {
	if authErr != nil {
		return ""
	}
	return s.snapshot().Welcome
}

// QuitMessage 是 QUIT 命令的 221 响应。
func (s *ftpService) QuitMessage() string {
	msg := s.snapshot().Quit
	if msg == "" {
		return defaultQuit
	}
	return msg
}

// ---------------- 带权限限制的文件系统 ----------------

type ftpFileSystem struct {
	root    string
	perm    Permissions
	service *ftpService // 非空时实时读取权限，让热更新立即生效
}

// currentPerm 返回当前生效的权限。
func (d *ftpFileSystem) currentPerm() Permissions {
	if d.service != nil {
		return d.service.snapshot().Perm
	}
	return d.perm
}

func newFTPFileSystem(root string, perm Permissions, service *ftpService) *ftpFileSystem {
	if root == "" {
		root = "."
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	return &ftpFileSystem{root: root, perm: perm, service: service}
}

var errDenied = &os.PathError{Op: "ftp", Path: "", Err: os.ErrPermission}

func deny(allowed bool) error {
	if !allowed {
		return errDenied
	}
	return nil
}

// resolve 把 FTP 的虚拟路径映射到共享目录内的真实路径，并阻止 ../ 逃逸。
func (d *ftpFileSystem) resolve(name string) (string, error) {
	cleaned := path.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
	rel := strings.TrimPrefix(cleaned, "/")
	full := filepath.Join(d.root, filepath.FromSlash(rel))
	check, err := filepath.Rel(d.root, full)
	if err != nil || check == ".." || strings.HasPrefix(check, ".."+string(os.PathSeparator)) {
		return "", errDenied
	}
	return full, nil
}

func (d *ftpFileSystem) Name() string { return "ftpserver" }

func (d *ftpFileSystem) Create(name string) (afero.File, error) {
	if err := deny(d.currentPerm().Upload); err != nil {
		return nil, err
	}
	full, err := d.resolve(name)
	if err != nil {
		return nil, err
	}
	return os.Create(full)
}

func (d *ftpFileSystem) Mkdir(name string, mode os.FileMode) error {
	if err := deny(d.currentPerm().Mkdir); err != nil {
		return err
	}
	full, err := d.resolve(name)
	if err != nil {
		return err
	}
	return os.Mkdir(full, mode)
}

func (d *ftpFileSystem) MkdirAll(name string, mode os.FileMode) error {
	if err := deny(d.currentPerm().Mkdir); err != nil {
		return err
	}
	full, err := d.resolve(name)
	if err != nil {
		return err
	}
	return os.MkdirAll(full, mode)
}

func (d *ftpFileSystem) Open(name string) (afero.File, error) {
	full, err := d.resolve(name)
	if err != nil {
		return nil, err
	}
	// 列目录必须允许：只有真实文件才受“下载”权限约束。
	if st, statErr := os.Stat(full); statErr == nil && !st.IsDir() {
		if err := deny(d.currentPerm().Download); err != nil {
			return nil, err
		}
	}
	return os.Open(full)
}

func (d *ftpFileSystem) OpenFile(name string, flag int, mode os.FileMode) (afero.File, error) {
	writing := flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0
	if err := deny((writing && d.currentPerm().Upload) || (!writing && d.currentPerm().Download)); err != nil {
		return nil, err
	}
	full, err := d.resolve(name)
	if err != nil {
		return nil, err
	}
	return os.OpenFile(full, flag, mode)
}

func (d *ftpFileSystem) Remove(name string) error {
	if err := deny(d.currentPerm().Delete); err != nil {
		return err
	}
	full, err := d.resolve(name)
	if err != nil {
		return err
	}
	return os.Remove(full)
}

func (d *ftpFileSystem) RemoveAll(name string) error {
	if err := deny(d.currentPerm().Delete); err != nil {
		return err
	}
	full, err := d.resolve(name)
	if err != nil {
		return err
	}
	return os.RemoveAll(full)
}

// RemoveDir 让 RMD 与 DELE 都受“删除”权限控制。
func (d *ftpFileSystem) RemoveDir(name string) error { return d.Remove(name) }

func (d *ftpFileSystem) Rename(oldName, newName string) error {
	if err := deny(d.currentPerm().Rename); err != nil {
		return err
	}
	src, err := d.resolve(oldName)
	if err != nil {
		return err
	}
	dst, err := d.resolve(newName)
	if err != nil {
		return err
	}
	return os.Rename(src, dst)
}

func (d *ftpFileSystem) Stat(name string) (os.FileInfo, error) {
	full, err := d.resolve(name)
	if err != nil {
		return nil, err
	}
	return os.Stat(full)
}

func (d *ftpFileSystem) Chmod(name string, mode os.FileMode) error {
	full, err := d.resolve(name)
	if err != nil {
		return err
	}
	return os.Chmod(full, mode)
}

func (d *ftpFileSystem) Chown(string, int, int) error { return nil } // Windows 无 Unix 属主

func (d *ftpFileSystem) Chtimes(name string, atime, mtime time.Time) error {
	full, err := d.resolve(name)
	if err != nil {
		return err
	}
	return os.Chtimes(full, atime, mtime)
}

// ReadDir 实现列表扩展：直接读取目录项，避免逐层包装 afero.File。
func (d *ftpFileSystem) ReadDir(name string) ([]os.FileInfo, error) {
	full, err := d.resolve(name)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	files, err := f.Readdir(-1)
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name() < files[j].Name() })
	return files, nil
}

// GetHandle 直接返回 *os.File：Go 的 io.Copy 会走 sendfile 零拷贝，
// 大文件下载不会在用户态反复搬运数据。
func (d *ftpFileSystem) GetHandle(name string, flags int, offset int64) (ftpserver.FileTransfer, error) {
	writing := flags&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0
	if err := deny((writing && d.currentPerm().Upload) || (!writing && d.currentPerm().Download)); err != nil {
		return nil, err
	}
	full, err := d.resolve(name)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(full, flags, 0666)
	if err != nil {
		return nil, err
	}
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	return f, nil
}

var _ ftpserver.MainDriver = (*ftpService)(nil)
var _ ftpserver.MainDriverExtensionPostAuthMessage = (*ftpService)(nil)
var _ ftpserver.MainDriverExtensionQuitMessage = (*ftpService)(nil)
var _ afero.Fs = (*ftpFileSystem)(nil)
var _ ftpserver.ClientDriverExtensionFileList = (*ftpFileSystem)(nil)
var _ ftpserver.ClientDriverExtentionFileTransfer = (*ftpFileSystem)(nil)
var _ ftpserver.ClientDriverExtensionRemoveDir = (*ftpFileSystem)(nil)
