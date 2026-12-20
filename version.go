package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
)

const (
	appTitle   = "Go FTP 服务器"
	appVersion = "v1.0.0"
	appAuthor  = "畅饮(86067518@qq.com)"
)

// buildDate 由编译时的 -ldflags "-X main.buildDate=YYYY-MM-DD" 注入；
// 未注入时退回到可执行文件的修改日期（即构建当天）。
var buildDate = ""

// vivaVersion 通过编译时嵌入的模块信息读取实际使用的 Viva 版本。
func vivaVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path != "github.com/vivaui/viva" {
				continue
			}
			if dep.Replace != nil && dep.Replace.Version != "" {
				return dep.Replace.Version
			}
			if dep.Version != "" {
				return dep.Version
			}
		}
	}
	return "unknown"
}

// buildDateLabel 返回构建日期；优先使用编译期注入值。
func buildDateLabel() string {
	if buildDate != "" {
		return buildDate
	}
	if exe, err := os.Executable(); err == nil {
		if st, err := os.Stat(exe); err == nil {
			return st.ModTime().Format("2006-01-02")
		}
	}
	return time.Now().Format("2006-01-02")
}

// appWindowTitle 是窗口标题栏显示的完整标题：名称 + 作者 + 版本 + 构建日期 + Viva/Go 版本。
// 标题需在 740px 宽窗口的系统标题栏内完整显示，因此版本号与构建日期只显示值，不带说明文字；
// Go 工具链版本去掉重复的 "go" 前缀（runtime.Version() 形如 go1.27.4）。
func appWindowTitle() string {
	goVer := strings.TrimPrefix(runtime.Version(), "go")
	return fmt.Sprintf("%s - 作者：%s - %s - %s - Viva %s - Go %s",
		appTitle, appAuthor, appVersion, buildDateLabel(), vivaVersion(), goVer)
}
