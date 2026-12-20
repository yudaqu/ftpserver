package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const (
	defaultWelcome = "欢迎使用 Go FTP 服务器！登录成功，祝您使用愉快。"
	defaultQuit    = "感谢使用，再见！期待下次光临。"
	defaultUser    = "admin"
	defaultPass    = "123456"
	defaultPort    = 2121
	defaultPasvMin = 50000
	defaultPasvMax = 50100
)

// Permissions 是账户的五项操作权限。
type Permissions struct {
	Download bool `json:"download"`
	Upload   bool `json:"upload"`
	Rename   bool `json:"rename"`
	Delete   bool `json:"delete"`
	Mkdir    bool `json:"mkdir"`
}

func fullPermissions() Permissions {
	return Permissions{Download: true, Upload: true, Rename: true, Delete: true, Mkdir: true}
}

func (p Permissions) summary() string {
	names := []string{}
	if p.Download {
		names = append(names, "下载")
	}
	if p.Upload {
		names = append(names, "上传")
	}
	if p.Rename {
		names = append(names, "更名")
	}
	if p.Delete {
		names = append(names, "删除")
	}
	if p.Mkdir {
		names = append(names, "创建目录")
	}
	if len(names) == 0 {
		return "无权限（只读目录也无法列出）"
	}
	return stringsJoin(names, " · ")
}

func stringsJoin(parts []string, sep string) string {
	if len(parts) == 0 {
		return ""
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += sep + p
	}
	return out
}

// Config 是界面设置，保存到程序目录下的 config.json。
type Config struct {
	Port      int         `json:"port"`
	PasvMin   int         `json:"pasvMin"` // 被动模式数据端口范围下限
	PasvMax   int         `json:"pasvMax"` // 被动模式数据端口范围上限
	Anonymous bool        `json:"anonymous"`
	Username  string      `json:"username"`
	Password  string      `json:"password"`
	Welcome   string      `json:"welcome"`
	Quit      string      `json:"quit"`
	Root      string      `json:"root"`
	Perm      Permissions `json:"permissions"`
}

func defaultConfig() Config {
	root := ""
	if dir, err := os.UserHomeDir(); err == nil {
		root = dir
	}
	if root == "" {
		root = "."
	}
	return Config{
		Port:      defaultPort,
		PasvMin:   defaultPasvMin,
		PasvMax:   defaultPasvMax,
		Anonymous: true,
		Username:  defaultUser,
		Password:  defaultPass,
		Welcome:   defaultWelcome,
		Quit:      defaultQuit,
		Root:      root,
		Perm:      fullPermissions(),
	}
}

func configPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "ftpserver.json"
	}
	return filepath.Join(filepath.Dir(exe), "ftpserver.json")
}

func loadConfig() Config {
	cfg := defaultConfig()
	data, err := os.ReadFile(configPath())
	if err != nil {
		return cfg
	}
	var saved Config
	if err := json.Unmarshal(data, &saved); err != nil {
		return cfg
	}
	if saved.Port > 0 && saved.Port < 65536 {
		cfg.Port = saved.Port
	}
	if saved.PasvMin > 0 && saved.PasvMax >= saved.PasvMin && saved.PasvMax < 65536 {
		cfg.PasvMin, cfg.PasvMax = saved.PasvMin, saved.PasvMax
	}
	cfg.Anonymous = saved.Anonymous
	if saved.Username != "" {
		cfg.Username = saved.Username
	}
	if saved.Password != "" {
		cfg.Password = saved.Password
	}
	if saved.Welcome != "" {
		cfg.Welcome = saved.Welcome
	}
	if saved.Quit != "" {
		cfg.Quit = saved.Quit
	}
	if saved.Root != "" {
		cfg.Root = saved.Root
	}
	cfg.Perm = saved.Perm
	return cfg
}

func (cfg Config) save() error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath(), data, 0600)
}
