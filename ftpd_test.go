package main

import (
	"fmt"
	"io"
	"net"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type ftpResponse struct {
	code    int
	message string
}

type testClient struct {
	conn net.Conn
	tp   *textproto.Conn
}

func dialFTP(t *testing.T, port int) *testClient {
	t.Helper()
	return dialFTPAt(t, "127.0.0.1", port)
}

// dialFTPAt 从指定的本地地址连接，用于复现局域网 IP 场景。
func dialFTPAt(t *testing.T, host string, port int) *testClient {
	t.Helper()
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", host, port), 3*time.Second)
	if err != nil {
		t.Fatalf("连接 FTP 端口失败: %v", err)
	}
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	return &testClient{conn: conn, tp: textproto.NewConn(conn)}
}

func (c *testClient) close() { _ = c.conn.Close() }

func (c *testClient) read(t *testing.T, want int) *ftpResponse {
	t.Helper()
	code, msg, err := c.tp.ReadResponse(want)
	if err != nil {
		t.Fatalf("期望 %d 响应，实际收到 %d %q: %v", want, code, msg, err)
	}
	return &ftpResponse{code: code, message: msg}
}

// cmdLine 是测试使用的命令封装。
func (c *testClient) cmdLine(t *testing.T, want int, format string, args ...any) *ftpResponse {
	t.Helper()
	id, err := c.tp.Cmd(format, args...)
	if err != nil {
		t.Fatalf("发送命令失败: %v", err)
	}
	_ = id
	code, msg, err := c.tp.ReadResponse(want)
	if err != nil {
		t.Fatalf("命令 %q 期望 %d，实际 %d %q: %v", fmt.Sprintf(format, args...), want, code, msg, err)
	}
	return &ftpResponse{code: code, message: msg}
}

func (c *testClient) login(t *testing.T, user, pass string) {
	t.Helper()
	c.read(t, 220)
	c.cmdLine(t, 331, "USER %s", user)
	c.cmdLine(t, 230, "PASS %s", pass)
}

func (c *testClient) pasv(t *testing.T) net.Conn {
	t.Helper()
	resp := c.cmdLine(t, 227, "PASV")
	inner := resp.message
	start, end := strings.Index(inner, "("), strings.Index(inner, ")")
	if start < 0 || end < 0 {
		t.Fatalf("PASV 返回格式错误: %q", inner)
	}
	parts := strings.Split(inner[start+1:end], ",")
	if len(parts) != 6 {
		t.Fatalf("PASV 参数错误: %q", inner)
	}
	p1, _ := strconv.Atoi(parts[4])
	p2, _ := strconv.Atoi(parts[5])
	addr := net.JoinHostPort(strings.Join(parts[:4], "."), strconv.Itoa(p1*256+p2))
	data, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatalf("连接数据通道 %s 失败: %v", addr, err)
	}
	_ = data.SetDeadline(time.Now().Add(8 * time.Second))
	return data
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func startTestServer(t *testing.T, cfg Config) *ftpService {
	t.Helper()
	cfg.Port = freePort(t)
	srv := newFTPService(cfg, nil)
	if err := srv.Start(cfg); err != nil {
		t.Fatalf("启动测试服务失败: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return srv
}

func TestAnonymousLoginWelcomeQuitAndFiles(t *testing.T) {
	root := t.TempDir()
	cfg := defaultConfig()
	cfg.Root = root
	cfg.Anonymous = true
	cfg.Perm = fullPermissions()
	srv := startTestServer(t, cfg)

	c := dialFTP(t, srv.snapshot().Port)
	defer c.close()
	greeting := c.read(t, 220)
	if !strings.Contains(greeting.message, defaultWelcome) {
		t.Fatalf("连接欢迎语不正确: %q", greeting.message)
	}
	c.cmdLine(t, 331, "USER anonymous")
	welcome := c.cmdLine(t, 230, "PASS tester@example.com")
	if !strings.Contains(welcome.message, defaultWelcome) {
		t.Fatalf("登录欢迎语不正确: %q", welcome.message)
	}

	// 上传
	data := c.pasv(t)
	c.cmdLine(t, 150, "STOR upload.txt")
	if _, err := data.Write([]byte("hello ftp")); err != nil {
		t.Fatal(err)
	}
	_ = data.Close()
	c.read(t, 226)
	content, err := os.ReadFile(filepath.Join(root, "upload.txt"))
	if err != nil || string(content) != "hello ftp" {
		t.Fatalf("上传文件内容错误: %q, %v", content, err)
	}

	// 下载
	data = c.pasv(t)
	c.cmdLine(t, 150, "RETR upload.txt")
	got, err := io.ReadAll(data)
	_ = data.Close()
	if err != nil {
		t.Fatal(err)
	}
	c.read(t, 226)
	if string(got) != "hello ftp" {
		t.Fatalf("下载内容错误: %q", got)
	}

	// 创建目录、更名、删除
	c.cmdLine(t, 257, "MKD newdir")
	c.cmdLine(t, 350, "RNFR newdir")
	c.cmdLine(t, 250, "RNTO renamed")
	if st, err := os.Stat(filepath.Join(root, "renamed")); err != nil || !st.IsDir() {
		t.Fatalf("更名失败: %v", err)
	}
	c.cmdLine(t, 250, "DELE upload.txt")
	if _, err := os.Stat(filepath.Join(root, "upload.txt")); !os.IsNotExist(err) {
		t.Fatalf("删除失败: %v", err)
	}
	c.cmdLine(t, 250, "RMD renamed")

	quit := c.cmdLine(t, 221, "QUIT")
	if !strings.Contains(quit.message, defaultQuit) {
		t.Fatalf("退出信息不正确: %q", quit.message)
	}
}

// TestPassivePortRange 验证被动端口落在配置范围内且数据通道可用。
// 这是跨机上传/下载失败（425 accept timeout）的核心回归测试：
// 若库回退到 [::]:随机端口，这里检查的端口范围将不成立。
func TestPassivePortRange(t *testing.T) {
	root := t.TempDir()
	cfg := defaultConfig()
	cfg.Root = root
	cfg.Anonymous = true
	cfg.Perm = fullPermissions()
	// 用一个独立的窄范围，确认广播端口确实来自配置而非随机高位端口。
	cfg.PasvMin, cfg.PasvMax = 51000, 51100
	srv := startTestServer(t, cfg)

	c := dialFTP(t, srv.snapshot().Port)
	defer c.close()
	c.read(t, 220)
	c.cmdLine(t, 331, "USER anonymous")
	c.cmdLine(t, 230, "PASS x")

	resp := c.cmdLine(t, 227, "PASV")
	start, end := strings.Index(resp.message, "("), strings.Index(resp.message, ")")
	parts := strings.Split(resp.message[start+1:end], ",")
	p1, _ := strconv.Atoi(parts[4])
	p2, _ := strconv.Atoi(parts[5])
	port := p1*256 + p2
	if port < cfg.PasvMin || port > cfg.PasvMax {
		t.Fatalf("被动端口 %d 不在配置范围 [%d,%d] 内", port, cfg.PasvMin, cfg.PasvMax)
	}

	// 真正走一次 STOR，确认数据连接能被 accept（不会 425 超时）。
	data := c.pasv(t)
	c.cmdLine(t, 150, "STOR range.txt")
	if _, err := data.Write([]byte("range-ok")); err != nil {
		t.Fatal(err)
	}
	_ = data.Close()
	c.read(t, 226)
	got, err := os.ReadFile(filepath.Join(root, "range.txt"))
	if err != nil || string(got) != "range-ok" {
		t.Fatalf("被动模式下上传失败: %q, %v", got, err)
	}
}

// TestPassiveOverLANIP 复现用户实测场景：从局域网 IP（而非 127.0.0.1）连接，
// 服务器应广播同一局域网 IP，且 PASV 数据通道可用（不会 425 accept timeout）。
func TestPassiveOverLANIP(t *testing.T) {
	host := lanIP()
	if host == "127.0.0.1" {
		t.Skip("本机无可用局域网 IP，跳过")
	}
	root := t.TempDir()
	cfg := defaultConfig()
	cfg.Root = root
	cfg.Anonymous = true
	cfg.Perm = fullPermissions()
	srv := startTestServer(t, cfg)

	c := dialFTPAt(t, host, srv.snapshot().Port)
	defer c.close()
	c.read(t, 220)
	c.cmdLine(t, 331, "USER anonymous")
	c.cmdLine(t, 230, "PASS lan")

	resp := c.cmdLine(t, 227, "PASV")
	start, end := strings.Index(resp.message, "("), strings.Index(resp.message, ")")
	parts := strings.Split(resp.message[start+1:end], ",")
	broadcastIP := strings.Join(parts[:4], ".")
	if broadcastIP != host {
		t.Fatalf("PASV 广播地址 %s 与控制连接地址 %s 不一致", broadcastIP, host)
	}

	// 走一次完整 STOR，确认跨局域网地址的数据连接能被 accept。
	data := c.pasv(t)
	c.cmdLine(t, 150, "STOR lan.txt")
	if _, err := data.Write([]byte("lan-ok")); err != nil {
		t.Fatal(err)
	}
	_ = data.Close()
	c.read(t, 226)
	got, err := os.ReadFile(filepath.Join(root, "lan.txt"))
	if err != nil || string(got) != "lan-ok" {
		t.Fatalf("局域网被动上传失败: %q, %v", got, err)
	}
}

// TestStopServiceAbortsActiveTransfer 复现用户实测场景：客户端正在下载时点击
// “停止服务”，连接与传输应立即中止，而不是继续到进程退出才被系统回收。
func TestStopServiceAbortsActiveTransfer(t *testing.T) {
	root := t.TempDir()
	big := filepath.Join(root, "big.bin")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(32 << 20); err != nil { // 稀疏大文件，客户端故意不读，让服务器阻塞在写入
		t.Fatal(err)
	}
	_ = f.Close()

	cfg := defaultConfig()
	cfg.Root = root
	cfg.Anonymous = true
	cfg.Perm = fullPermissions()
	cfg.PasvMin, cfg.PasvMax = 51200, 51250
	srv := newFTPService(cfg, nil)
	if err := srv.Start(cfg); err != nil {
		t.Fatalf("启动测试服务失败: %v", err)
	}

	c := dialFTP(t, srv.snapshot().Port)
	defer c.close()
	c.read(t, 220)
	c.cmdLine(t, 331, "USER anonymous")
	c.cmdLine(t, 230, "PASS x")

	// 严格 PASV 时序：先连数据端口，再发 RETR，读到 150 表示数据连接已建立。
	data := c.pasv(t)
	defer data.Close()
	c.cmdLine(t, 150, "RETR big.bin")

	time.Sleep(150 * time.Millisecond) // 让服务器进入实际写数据阶段
	if n := srv.ActiveClients(); n != 1 {
		t.Fatalf("期望 1 个在线连接，实际 %d", n)
	}

	stopped := make(chan error, 1)
	go func() { stopped <- srv.Stop() }()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatalf("停止服务失败: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("停止服务被阻塞（可能死锁在关闭传输连接）")
	}

	// 控制连接与数据连接都必须立即关闭。
	_ = c.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 1)
	if _, err := c.conn.Read(buf); err == nil {
		t.Fatal("停止服务后控制连接仍存活，客户端未被断开")
	}
	// 数据连接会先吐出已缓冲的残留字节，随后必须收到 EOF；
	// 若连接未被中止，则会一直读到超时或把整个大文件读完。
	_ = data.SetReadDeadline(time.Now().Add(3 * time.Second))
	got, err := io.ReadAll(data)
	if err != nil {
		t.Fatalf("停止服务后数据连接未正常关闭（未收到 EOF）: %v", err)
	}
	if len(got) >= 32<<20 {
		t.Fatal("停止服务后下载仍完整继续，传输未被中止")
	}

	// 等 Serve() 退出后应可重新启动，确认 stopping 标志被正确重置。
	deadline := time.Now().Add(2 * time.Second)
	for srv.IsRunning() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if err := srv.Start(cfg); err != nil {
		t.Fatalf("停止后无法重新启动: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
}

// TestClientCommandEvents 验证对端每条控制命令都会实时进入界面日志，
// 且 PASS 参数被库脱敏为 ****，不会泄露密码。
func TestClientCommandEvents(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := defaultConfig()
	cfg.Root = root
	cfg.Anonymous = true
	cfg.Perm = fullPermissions()

	var (
		mu   sync.Mutex
		msgs []string
	)
	srv := newFTPService(cfg, func(msg string) {
		mu.Lock()
		msgs = append(msgs, msg)
		mu.Unlock()
	})
	cfg.Port = freePort(t)
	if err := srv.Start(cfg); err != nil {
		t.Fatalf("启动测试服务失败: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })

	c := dialFTP(t, srv.snapshot().Port)
	defer c.close()
	c.read(t, 220)
	c.cmdLine(t, 331, "USER anonymous")
	c.cmdLine(t, 230, "PASS secret-pw")

	data := c.pasv(t)
	c.cmdLine(t, 150, "RETR a.txt")
	got, err := io.ReadAll(data)
	_ = data.Close()
	if err != nil {
		t.Fatal(err)
	}
	c.read(t, 226)
	c.cmdLine(t, 221, "QUIT")
	if string(got) != "hello" {
		t.Fatalf("下载内容错误: %q", got)
	}

	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(msgs, "\n")
	for _, want := range []string{"RETR a.txt（下载）", "PASS ****（密码）"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("日志缺少 %q，实际日志:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "secret-pw") {
		t.Fatalf("日志泄露了明文密码:\n%s", joined)
	}
}

func TestPermissionsAndAccountAuth(t *testing.T) {
	root := t.TempDir()
	cfg := defaultConfig()
	cfg.Root = root
	cfg.Anonymous = false
	cfg.Username = "tester"
	cfg.Password = "s3cret"
	cfg.Perm = Permissions{Download: true, Upload: false, Rename: false, Delete: false, Mkdir: false}
	srv := startTestServer(t, cfg)

	// 账号认证
	c := dialFTP(t, srv.snapshot().Port)
	defer c.close()
	c.read(t, 220)
	c.cmdLine(t, 331, "USER anonymous")
	c.cmdLine(t, 530, "PASS anything")
	c.close()

	// 密码错误会断开连接，重连后再用正确凭据登录
	c = dialFTP(t, srv.snapshot().Port)
	c.read(t, 220)
	c.cmdLine(t, 331, "USER tester")
	c.cmdLine(t, 530, "PASS wrong")
	c.close()

	c = dialFTP(t, srv.snapshot().Port)
	c.read(t, 220)
	c.cmdLine(t, 331, "USER tester")
	c.cmdLine(t, 230, "PASS s3cret")

	// 允许下载：预置一个文件
	if err := os.WriteFile(filepath.Join(root, "readme.txt"), []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}
	data := c.pasv(t)
	c.cmdLine(t, 150, "RETR readme.txt")
	got, _ := io.ReadAll(data)
	_ = data.Close()
	c.read(t, 226)
	if string(got) != "ok" {
		t.Fatalf("允许下载时读取失败: %q", got)
	}

	// 禁止上传
	data = c.pasv(t)
	c.cmdLine(t, 550, "STOR denied.txt")
	_ = data.Close()
	if _, err := os.Stat(filepath.Join(root, "denied.txt")); !os.IsNotExist(err) {
		t.Fatalf("禁止上传却创建了文件")
	}

	// 禁止创建目录、更名、删除
	c.cmdLine(t, 550, "MKD denied-dir")
	c.cmdLine(t, 350, "RNFR readme.txt")
	c.cmdLine(t, 550, "RNTO moved.txt")
	c.cmdLine(t, 550, "DELE readme.txt")
	if _, err := os.Stat(filepath.Join(root, "readme.txt")); err != nil {
		t.Fatalf("禁止删除却删掉了文件: %v", err)
	}

	// 运行中热更新权限后立即生效
	srv.UpdateRuntime("新欢迎语", "新退出语", fullPermissions())
	c.cmdLine(t, 257, "MKD allowed-dir")
	quit := c.cmdLine(t, 221, "QUIT")
	if !strings.Contains(quit.message, "新退出语") {
		t.Fatalf("热更新退出语未生效: %q", quit.message)
	}
}
