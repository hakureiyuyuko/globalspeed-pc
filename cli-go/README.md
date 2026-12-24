# 全球网测 · 命令行版（Go 单文件二进制）

`cli-go` 分支提供 Go 语言实现的 CLI —— 与 `gnt.py` 功能 / 参数 / 输出一致，
编译为**单个静态二进制**（`CGO_ENABLED=0`），**不需要 Python**，直接拷到无头设备、路由器、
小主机、服务器上就能跑。节点表（596 条）已用 `go:embed` 编进二进制，单独一个文件即可工作。

协议与算法完全复用主分支的 Python 版实现（DES 节点表解密用 Go 标准库 `crypto/des`，
刷新节点表也不再需要 cryptography）。二进制由 GitHub Actions 自动编译发布到 **Releases**。

## 下载（推荐）

到仓库 **Releases** 页面下载 `cli-go-v1.0.0` 的资产：

| 资产 | 架构 | 适用设备 |
|---|---|---|
| `gnt-go-linux-amd64` | x86-64 | 常见 PC / 服务器 / 小主机 |
| `gnt-go-linux-arm64` | aarch64 | ARM64 服务器、树莓派 3+/4/5（64 位系统）、ARM 路由器 |
| `gnt-go-linux-armv7` | arm32（ARMv7 hard-float） | 树莓派 2 / Zero 2、32 位 ARM 设备 |
| `gnt-go-linux-*.sha256`、`SHA256SUMS` | — | 校验用 |

```bash
sha256sum -c SHA256SUMS
chmod +x gnt-go-linux-amd64
./gnt-go-linux-amd64 --help
```

> 仓库不再提交二进制文件（`cli-go/gnt-go*` 已在 `.gitignore`）；如需本地构建见下文。

## 直接使用

```bash
./gnt-go --help
./gnt-go list -p 上海
./gnt-go ping --all --top 10
./gnt-go speed --id 0 --mode both
./gnt-go speed --search 上海电信 --mode down --duration 5
./gnt-go speed --auto
./gnt-go speed --auto --json
./gnt-go speed --auto --csv ~/gnt-history.csv
./gnt-go ip
./gnt-go refresh
```

子命令、筛选参数、测速参数、JSON / CSV 格式、退出码与 Python 版 `gnt.py` 完全一致，
详见仓库根目录 [README.md](../README.md) 的「命令行版（CLI）」章节；把其中 `gnt.py`
换成 `gnt-go` 即可。

> 与 Python 版的小差异：
> - 节点表优先级：`GNT_NODES` 环境变量 → 可执行文件同目录 `nodes.json` → 当前目录 `nodes.json` → 内置（596 节点）
> - `gnt-go refresh` 把新节点表写到当前目录 `./nodes.json`（旧表备份 `nodes.json.bak`），之后自动优先读取它
> - 设备标识保存于 `~/.config/globalspeed-pc/device_id`（不污染项目目录）
> - 其余行为、输出字段、退出码与 `gnt.py` 保持一致

## 部署到无头设备

```bash
# 从 Release 下载后直接拷单文件（以 x86_64 Linux 为例）
scp gnt-go-linux-amd64 user@host:/usr/local/bin/gnt-go
ssh user@host 'chmod +x /usr/local/bin/gnt-go && gnt-go ping --all --top 10 && gnt-go speed --auto --mode down --duration 5'
```

ARM 设备（路由器 / 树莓派）选 `gnt-go-linux-arm64` 或 `gnt-go-linux-armv7`。

## CI 构建与发布

工作流：`.github/workflows/cli-go-release.yml`

- 触发：推送 `cli-go` 分支、推送 `cli-go-v*` 标签、或手动 `workflow_dispatch`
- 矩阵编译（`ubuntu-latest` + `actions/setup-go@v5`，Go stable）：
  - `linux/amd64`（x86-64）→ `gnt-go-linux-amd64`
  - `linux/arm64`（aarch64）→ `gnt-go-linux-arm64`
  - `linux/arm` + `GOARM=7`（arm32）→ `gnt-go-linux-armv7`
- 每个架构：`go vet` → `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w"` → 生成 `.sha256` → 上传 artifact
- amd64 额外冒烟测试：`version`、`list -p 上海`、`list --json`（校验节点数 ≥ 500）
- 发布 job：读取 `cli-go/main.go` 里的 `const version`，标签 `cli-go-v<version>`；
  用内置 `GITHUB_TOKEN`（`contents: write`）创建/更新 Release，上传三个二进制 + `SHA256SUMS`，
  已存在则 `--clobber` 覆盖，重复触发安全

发新版本：改 `cli-go/main.go` 的 `const version = "x.y.z"`，提交推送到 `cli-go` 分支即可
（或打标签 `cli-go-vx.y.z` 触发）。

## 从源码本地构建

需要 Go 1.21+（CI 用 stable）。

```bash
cd cli-go
go build -trimpath -ldflags "-s -w" -o gnt-go .
# 或
./build.sh
```

交叉编译（Go 原生支持，零依赖）：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o gnt-go-linux-arm64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags "-s -w" -o gnt-go-linux-armv7 .
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o gnt-go-linux-amd64 .
```

## 源码结构

| 文件 | 说明 |
|---|---|
| `main.go` | 子命令与参数解析、输出（list / ping / speed / ip / refresh / version） |
| `proto.go` | 协议：token、ip138 出口识别、节点匹配、会话 dovalid、节点表 DES 解密 |
| `speed.go` | 测速引擎：多线程下行 / 上行、250ms 采样、1s 滑动窗口、TCP RTT |
| `nodes.go` | 节点表加载（外部 / 内置 embed）与筛选 |
| `nodes.json` | 编入二进制的 596 节点表副本（与根目录 `nodes.json` 一致） |
| `build.sh` | 本地构建 / 交叉编译脚本 |
| `.github/workflows/cli-go-release.yml` | CI：三架构编译 + Release 发布（仓库根目录） |

## 已验证

在本机（Linux x86_64）实测：

- `list -p 上海` / `list --json`（596 条）正常
- `ping -p 上海` → 上海电信 33.7ms、联通 35.5ms、移动 37.2ms、教育网 62.1ms
- `speed --id 0 --mode down --duration 3` → 平均 1064 Mbps，峰值 1252 Mbps
- `speed --search 上海电信 --mode up --json` → 上行 74.6 Mbps，JSON 字段与 Python 版一致
- `speed --auto` → 出口 `183.229.99.205 中国 重庆 移动`，自动选中重庆移动（3.9ms），下行 921 Mbps
- 单独把二进制拷到空目录（无 `nodes.json`）可正常运行（走内嵌节点表）
- `refresh` → 拉取 ConfigMD5.php + serverlist_encrypt.json，DES 解密写入 596 条 `nodes.json`
- TTY 下实时进度条正常；`--csv` 追加（UTF-8-BOM）正常
- 交叉编译三目标 `file` 确认：x86-64 静态 / ARM aarch64 静态 / ARM 32-bit EABI5 静态
