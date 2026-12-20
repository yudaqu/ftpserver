//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
)

const fwRuleName = "Go FTP Server"

// ensureFirewallRule 尽力为本程序添加防火墙入站放行规则。
// 需要管理员权限；非管理员时命令会失败，调用方只需给出温和提示，
// 不应阻断服务启动（本机 127.0.0.1 访问不依赖此规则）。
func ensureFirewallRule(controlPort, pasvMin, pasvMax int) error {
	ports := fmt.Sprintf("%d,%d-%d", controlPort, pasvMin, pasvMax)

	// 先删除同名旧规则，保证端口变化时能更新。
	_, _ = runNetshHidden("advfirewall", "firewall", "delete", "rule", "name="+fwRuleName)

	out, err := runNetshHidden(
		"advfirewall", "firewall", "add", "rule",
		"name="+fwRuleName,
		"dir=in",
		"action=allow",
		"protocol=TCP",
		"localport="+ports,
		"profile=private,domain",
	)
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(out), "error") || strings.Contains(out, "错误") {
		return fmt.Errorf("%s", strings.TrimSpace(out))
	}
	return nil
}

func runNetshHidden(args ...string) (string, error) {
	cmd := exec.Command("netsh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	return string(out), err
}
