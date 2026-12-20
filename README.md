# Go FTP Server

基于 Go 与 [Viva](https://github.com/vivaui/viva) 的 Windows 桌面 FTP 服务器：图形界面、无控制台窗口、单文件绿色 exe。内置匿名/账号登录、五项细粒度权限、实时连接与命令日志，并通过 GitHub Actions 自动检查、自动构建和发布。

## 功能特性

- **图形界面**：Viva 原生窗口，固定 740×580 布局，无最大化按钮、不可拖拽缩放，双栏设计
- **登录方式**：支持匿名访问与账号密码登录；默认账号 `admin / 123456`
- **欢迎语 / 退出语**：可自定义并实时生效，自带默认文案
- **共享目录**：弹窗选择目录，客户端只能访问该目录及其子目录
- **五项权限**：下载（RETR）、上传（STOR / APPE）、更名（RNFR / RNTO）、删除（DELE / RMD）、创建目录（MKD）；界面直接勾选，保存后立即对所有连接生效
- **被动模式（PASV）**：固定数据端口范围 `50000-50100`，降低防火墙配置成本
- **实时状态栏**：右侧约 1/3 区域实时滚动显示客户端接入/断开、登录结果，以及每条 FTP 操作命令（`PASS` 自动脱敏）
- **可靠停止**：点击“停止服务”会关闭监听并主动中止所有活跃连接和正在进行的传输
- **自动防火墙**：启动服务时自动通过 `netsh` 添加入站放行规则（控制端口 + PASV 范围）
- **软件图标**：窗口标题栏、任务栏、Alt+Tab、资源管理器和任务管理器均显示自定义 FTP 图标
- **配置持久化**：设置自动保存到 exe 同目录的 `ftpserver.json`

## 快速开始

1. 从 [Releases](../../releases) 下载最新的 `FTPServer.exe`
2. 双击运行（程序请求管理员权限用于添加防火墙规则，请在 UAC 弹窗选择“是”）
3. 在界面中设置监听端口（默认 `2121`）、用户名/密码、共享目录和五项权限
4. 点击底部 **启动服务**，客户端连接界面显示的地址：`ftp://<本机局域网IP>:2121`
5. 默认账号 `admin` / `123456`；也可以开启匿名模式

> 仅支持 **Windows 10/11 x64**。防火墙规则自动添加需要管理员权限；非管理员运行仍可连接本机回环地址。

## 界面说明

| 区域 | 内容 |
|------|------|
| 左侧 · ① 服务设置 | 监听端口、用户名、密码、登录欢迎信息、退出信息 |
| 左侧 · ② 共享目录 | 弹窗选择根目录，并校验目录是否有效 |
| 左侧 · ③ 账户权限 | 下载 / 上传 / 更名 / 删除 / 创建目录，勾选即时生效 |
| 右侧 · 运行状态 | 在线状态、访问地址、数据端口、在线连接数、实时操作日志 |
| 底部 | 启动服务 / 停止服务 / 退出程序 |

> 提示：启动后端口和账户不可修改（需先停止服务）；欢迎语、退出语和权限可随时修改并立即生效。

## 配置文件

程序首次运行时会在 exe 同目录生成 `ftpserver.json`，字段说明：

```json
{
  "port": 2121,
  "pasvMin": 50000,
  "pasvMax": 50100,
  "anonymous": true,
  "username": "admin",
  "password": "123456",
  "welcome": "欢迎使用 Go FTP 服务器！登录成功，祝您使用愉快。",
  "quit": "感谢使用，再见！期待下次光临。",
  "root": "C:\\Users\\<你的用户名>",
  "permissions": {
    "download": true,
    "upload": true,
    "rename": true,
    "delete": true,
    "mkdir": true
  }
}
```

- 默认共享目录为当前用户主目录
- 默认端口 `2121`（避免与系统 FTP 服务的 21 端口冲突）
- 默认被动数据端口范围 `50000-50100`

## 从源码构建

### 环境要求

- Go **1.27.4+**（以 `go.mod` 为准）
- [rsrc](https://github.com/akavel/rsrc)：把管理员清单与多尺寸图标嵌入 exe
  ```sh
  go install github.com/akavel/rsrc@latest
  ```
- [UPX](https://github.com/upx/upx) 5.x（可选，用于压缩体积；未安装时 `build.cmd` 会自动回退为未压缩版本）

### 一键构建（Windows）

```bat
build.cmd
```

脚本依次执行：

1. `rsrc -manifest admin.manifest -ico icon.ico -o rsrc_windows_amd64.syso`
2. `go build -trimpath -ldflags="-s -w -H=windowsgui" -o FTPServer-raw.exe .`
3. `upx -9 --lzma -o FTPServer.exe FTPServer-raw.exe`（失败则回退为未压缩版本）
4. 清理临时资源文件，输出 `FTPServer.exe`

手动执行等价命令：

```sh
rsrc -manifest admin.manifest -ico icon.ico -o rsrc_windows_amd64.syso
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -H=windowsgui" -o FTPServer.exe .
rm -f rsrc_windows_amd64.syso
```

> `-H=windowsgui` 去掉控制台窗口；`admin.manifest` 请求管理员权限并声明 Windows 10/11 兼容；`icon.ico` 提供 exe 文件图标，`icon_256.png` 由 `icon.go` 用 `go:embed` 打包为窗口运行时图标。

### 运行测试

```sh
go test ./... -count=1 -timeout=300s
```

测试覆盖：匿名/账号登录与欢迎退出语、文件上传下载、PASV 端口范围与局域网 IP 直连、账户权限拦截、停止服务中止活跃传输、实时客户端命令事件（`PASS` 脱敏）。

## GitHub Actions 工作流

工作流文件：`.github/workflows/ci.yml`

- **`push` 任意分支 / `pull_request` / 手动触发** → 运行 **check** 任务（`windows-latest`）
  - `gofmt -l .` 格式检查（有未格式化文件直接失败）
  - `go vet ./...`
  - `go test ./... -count=1 -v -timeout=300s`
- **推送以 `v` 开头的 tag（如 `v1.0.0`）** → 先运行 check，通过后运行 **release** 任务
  - 安装 `rsrc` 与 UPX 5.3.1
  - 按 `build.cmd` 相同参数构建 Windows x64 可执行文件
  - 生成 `SHA256SUMS.txt`
  - 上传构建产物 Artifact
  - 自动创建 GitHub Release，附带 `FTPServer.exe` 和 `SHA256SUMS.txt`，并自动生成 Release Notes
  - tag 中带 `-`（如 `v1.0.0-beta.1`）时自动标记为 prerelease

发布新版本：

```sh
git tag v1.0.0
git push origin v1.0.0
```

> 如果 Release 步骤返回 403，请在仓库 **Settings → Actions → General → Workflow permissions** 中选择 **Read and write permissions**。

## 项目结构

```
.
├── .github/workflows/ci.yml   # CI 检查 + tag 自动发布工作流
├── .gitattributes             # 统一行尾为 LF（避免 Windows runner 上 gofmt 误报）
├── .gitignore                 # 忽略本机构建产物与运行时配置
├── admin.manifest             # 管理员权限与 Windows 兼容性清单
├── build.cmd                  # Windows 一键构建脚本
├── config.go                  # 配置结构与 ftpserver.json 读写
├── firewall_windows.go        # 自动添加/更新 Windows 防火墙规则
├── folderdialog_windows.go    # Win32 文件夹选择弹窗
├── ftpd.go                    # FTP 服务核心（认证、权限、热更新、连接管理）
├── ftpd_test.go               # 集成测试
├── icon.go                    # 窗口运行时图标（go:embed）
├── icon.ico                   # exe 文件图标（多尺寸）
├── icon_256.png               # 窗口图标源图（256px 调色板 PNG）
├── ftp.png                    # 图标原图
├── main.go                    # 程序入口与主题配置
├── model.go                   # 界面状态与业务逻辑
├── view.go                    # Viva 界面布局与控件
├── version.go                 # 版本号、作者、构建日期与 Viva/Go 版本标题
└── windowstyle_windows.go     # 固定窗口大小（去最大化、禁止缩放）
```

## 协议与客户端提示

- 数据连接使用被动模式（PASV）+ 二进制传输（`TYPE I`）
- 标准时序要求：客户端发送 `STOR` / `RETR` 后应**立即连接数据端口，再读取 `150` 应答**。服务端只有在 `accept()` 到数据连接后才会回 `150`；先阻塞等待 `150` 再连接数据端口会互相等待，最终触发 `425 ... i/o timeout`
- 若使用自研客户端，请按上述时序实现

## 已知限制

- 仅支持 Windows（依赖 Win32 API 与 `netsh`）
- 无 TLS/FTPS；只有一个共享目录和一套账号/权限，匿名与账号登录共用同一目录和权限
- 界面固定大小，不支持缩放

## 许可证

本项目暂未指定开源许可证。发表到公开仓库前，建议添加 `LICENSE` 文件（例如 MIT）明确使用条款。
