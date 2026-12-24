# 全球网测 · 命令行版（Go 单文件二进制）

`cli-go` 分支提供 Go 语言实现的 CLI —— 与 `gnt.py` 功能/参数/输出一致，
编译为**单个静态二进制**（`CGO_ENABLED=0`），**不需要 Python**，直接拷到无头设备、路由器、
小主机、服务器上就能跑。节点表（596 条）已用 `go:embed` 编进二进制，单独一个文件即可工作。

协议与算法完全复用主分支的 Python 版实现（DES 节点表解密用 Go 标准库 `crypto/des`，
刷新节点表也不再需要 cryptography）。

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
# 直接拷贝单文件（x86_64 Linux）
scp gnt-go user@host:/usr/local/bin/   # 或任意目录
ssh user@host 'gnt-go ping --all --top 10 && gnt-go speed --auto --mode down --duration 5'
```

## 从源码构建

需要 Go 1.21+（本机用 Go 1.27.5 构建）。

```bash
cd cli-go
go build -trimpath -ldflags "-s -w" -o gnt-go .
# 或
./build.sh
```

交叉编译（Go 原生支持，零依赖）：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o gnt-go-linux-arm64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm   GOARM=7 go build -trimpath -ldflags "-s -w" -o gnt-go-linux-armv7 .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o gnt-go.exe .
```

## 源码结构

| 文件 | 说明 |
|---|---|
| `main.go` | 子命令与参数解析、输出（list / ping / speed / ip / refresh / version） |
| `proto.go` | 协议：token、ip138 出口识别、节点匹配、会话 dovalid、节点表 DES 解密 |
| `speed.go` | 测速引擎：多线程下行 / 上行、250ms 采样、1s 滑动窗口、TCP RTT |
| `nodes.go` | 节点表加载（外部 / 内置 embed）与筛选 |
| `nodes.json` | 编入二进制的 596 节点表副本（与根目录 `nodes.json` 一致） |
| `build.sh` | 构建 / 交叉编译脚本 |
| `gnt-go` | 已构建好的 Linux amd64 静态二进制 |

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
