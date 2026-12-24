# 全球网测 · CLI（Go 版）

中国信通院「全球网测」Android v4.4.8 的 **测速节点（596 个）与测速协议**，用 Go 重写的命令行测速工具。

- **`cli-go` 分支 = 独立 Go 版本**：只有 Go 源码（无 Python / 无前端 / 无运行时依赖），
  编译为单个静态二进制；节点表用 `go:embed` 编进二进制，单文件拷到无头设备即可用。
- Python 桌面版与 `gnt.py` 在 `main` 分支；两条线各自独立，不合并。
- 非官方兼容实现，仅供学习与个人测速使用；结果只在本机显示/输出，不上报。

## 下载（Releases）

到 **Releases** 页面下载 `cli-go-v1.0.1` 的资产：

| 资产 | 架构 | 适用设备 |
|---|---|---|
| `gnt-go-linux-amd64` | x86-64 | 常见 PC / 服务器 / 小主机 |
| `gnt-go-linux-arm64` | aarch64 | ARM64 服务器、树莓派 3+/4/5（64 位系统）、ARM 路由器 |
| `gnt-go-linux-armv7` | arm32（ARMv7 hard-float） | 树莓派 2 / Zero 2、32 位 ARM 设备 |
| `SHA256SUMS` | — | 三个二进制的 SHA-256 校验 |

```bash
sha256sum -c SHA256SUMS
chmod +x gnt-go-linux-amd64
./gnt-go-linux-amd64 --help
```

## 快速使用

```bash
./gnt-go list -p 上海              # 列出节点（-p 省 / -o 运营商 / -s 关键词）
./gnt-go list --json | head
./gnt-go ping --all --top 10       # 批量 TCP 握手延迟，按延迟排序（--json 可机读）
./gnt-go ping --province 上海 --top 4
./gnt-go speed --id 0              # 指定节点测速（下行+上行）
./gnt-go speed --id 0 --mode down --duration 5
./gnt-go speed --search 上海电信 --mode down --duration 5
./gnt-go speed --auto              # 按出口 IP/归属地自动匹配 + 选延迟最低节点
./gnt-go speed --auto --json       # 纯 JSON 输出到 stdout，进度写 stderr
./gnt-go speed --auto --csv ~/gnt-history.csv
./gnt-go ip                        # 出口 IP / 归属地 / 运营商（ip138）
./gnt-go refresh                   # 从官方拉取并 DES 解密最新节点表 → ./nodes.json
./gnt-go version
```

### 通用筛选（`list` / `ping` / `speed`）

| 参数 | 说明 |
|---|---|
| `-p, --province 上海` | 按省份筛选（子串匹配） |
| `-o, --oper 电信` | 运营商：电信 / 移动 / 联通 / 教育网 / 广电网 |
| `-s, --search 关键词` | 搜索节点名 / IP / 省份 / 城市 |

### `ping` 参数

`--id N`、`--ids 0,1,2`（支持 `10-20` 区间）、`--all`、`--top N`（默认 20）、
`--count N`（默认 2）、`--timeout 秒`（默认 1.5）、`--json`。
做的是 **TCP 握手 RTT**（对应官方 `MyPingHelper.do_tcpping`），并发 64 路。

### `speed` 参数

节点选择（四选一，另支持 `-p/-o` 筛选直选）：

| 参数 | 说明 |
|---|---|
| `--id N` | 指定节点 id（`list` 查看） |
| `--ids 0,1,2` | 多个 id，取第一个 |
| `--search 上海电信` | 关键词匹配（优先精确节点名） |
| `--auto` | ip138 识别出口 → 官方 `mobilematch_many.php` 拿候选 → 并发探测延迟 → 取最低 |
| `-p 省 -o 运营商` | 在筛选结果里并发测延迟，自动选最低的 |

| 参数 | 默认 | 说明 |
|---|---|---|
| `--mode both` | both | `down` 仅下行 / `up` 仅上行 / `both` 双向 |
| `--duration 8` | 8 秒 | 每阶段正式时长（不含预热） |
| `--warmup 2` | 2 秒 | 每阶段预热（不计入平均） |
| `--threads-down 8` | 8 | 下行并发连接数 |
| `--threads-up 4` | 4 | 上行并发连接数 |
| `--bandwidth 200` | 200 | 会话声明带宽 Mbps（仅声明用） |
| `--json` | — | stdout 纯 JSON，人类提示走 stderr |
| `--csv 文件` | — | 追加一行结果到 CSV（UTF-8-BOM） |

终端（TTY）下显示实时速率进度条；重定向 / 管道 / cron 自动关闭。
`--json` 结构（stdout）：

```json
{
 "node": {"id": 0, "hostname": "上海电信", "pname": "上海", "oper": "电信",
          "hostip": "124.74.52.254", "port": "65499"},
 "mode": "both", "duration_s": 8.0, "warmup_s": 2.0,
 "threads_down": 8, "threads_up": 4,
 "ok": true, "error": null,
 "down": {"avg": 1188.0, "max": 1246.7, "min": 1090.2,
          "samples": [1102.1, 1150.3, "..."], "total_bytes": 1234567890},
 "up":   {"avg": 79.8, "max": 87.4, "min": 70.1,
          "samples": [75.2, 80.1, "..."], "total_bytes": 98765432},
 "elapsed_s": 20.4
}
```

未测方向为 `null`；`ok=false` 时 `error` 为错误信息；Ctrl+C 安全结束会话并返回 130。
退出码：`0` 成功、`1` 网络/测速失败、`2` 参数或节点错误、`130` 中断。

`--csv` 追加列：`时间, 节点, 省份, 运营商, IP, 端口, 模式, 下行平均Mbps, 下行峰值Mbps, 上行平均Mbps, 上行峰值Mbps, 耗时s`

### 定时任务 / 脚本示例

```bash
# 每 30 分钟自动选节点测下行，保存 JSON
*/30 * * * * cd /opt/gnt && ./gnt-go speed --auto --mode down --duration 5 --json > /var/log/gnt-$(date +\%s).json 2>>/var/log/gnt.err

# 只取下行平均速率（stdout 是纯 JSON）
./gnt-go speed --auto --mode down --json 2>/dev/null \
  | python3 -c "import sys,json; print(json.load(sys.stdin)['down']['avg'])"

# 每日追加历史 CSV
0 3 * * * cd /opt/gnt && ./gnt-go speed --auto --csv /var/log/gnt-history.csv
```

## 节点表与设备标识

- 内置 596 个节点（来自官方 v4.4.8 节点表，31 省；移动 235 / 电信 184 / 联通 171 / 教育网 3 / 广电网 1）
- 读取优先级：`GNT_NODES` 环境变量 → 可执行文件同目录 `nodes.json` → 当前目录 `nodes.json` → 内置
- `gnt-go refresh`：拉 `ConfigMD5.php` → `serverlist_encrypt.json`（DES/ECB/PKCS5，密钥 `dw!@#$%^`，Go 标准库 `crypto/des` 解密）→ 写入当前目录 `./nodes.json`（旧表备份 `nodes.json.bak`）
- 设备标识：`TS` + 16 位大写 hex，保存于 `~/.config/globalspeed-pc/device_id`

## 部署到无头设备

```bash
scp gnt-go-linux-amd64 user@host:/usr/local/bin/gnt-go
ssh user@host 'chmod +x /usr/local/bin/gnt-go && gnt-go ping --all --top 10 && gnt-go speed --auto --mode down --duration 5'
```

ARM 设备选 `gnt-go-linux-arm64`（aarch64）或 `gnt-go-linux-armv7`（arm32）。

## CI 构建与发布

工作流：`.github/workflows/cli-go-release.yml`

- 触发：推送 `cli-go` 分支、推送 `cli-go-v*` 标签、手动 `workflow_dispatch`
- 矩阵（`ubuntu-latest` + `actions/setup-go@v5`，Go stable，`CGO_ENABLED=0`）：
  `linux/amd64` → `gnt-go-linux-amd64`；`linux/arm64` → `gnt-go-linux-arm64`；`linux/arm` + `GOARM=7` → `gnt-go-linux-armv7`
- 流程：`go vet` → `go build -trimpath -ldflags "-s -w"` → `.sha256` → 上传 artifact；amd64 额外冒烟测试
- 发布：读 `main.go` 的 `const version` → 标签 `cli-go-v<版本>` → `gh release create/edit` + `gh release upload --clobber`，自动清理旧资产，生成仅含三个二进制的 `SHA256SUMS`
- 发新版本：改 `main.go` 的 `const version = "x.y.z"` 推送 `cli-go` 分支（或打 `cli-go-vx.y.z` 标签）

## 本地构建

需要 Go 1.21+（CI 用 stable）。

```bash
go build -trimpath -ldflags "-s -w" -o gnt-go .
./gnt-go version

# 或
./build.sh

# 交叉编译
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o gnt-go-linux-amd64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o gnt-go-linux-arm64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags "-s -w" -o gnt-go-linux-armv7 .
```

## 源码结构

| 文件 | 说明 |
|---|---|
| `main.go` | 子命令与参数解析、输出（list / ping / speed / ip / refresh / version） |
| `proto.go` | 协议：token、ip138 出口识别、节点匹配、会话 dovalid、节点表 DES 解密 |
| `speed.go` | 测速引擎：多线程下行 / 上行、250ms 采样、1s 滑动窗口、TCP RTT |
| `nodes.go` | 节点表加载（外部 / 内置 embed）与筛选 |
| `nodes.json` | 编入二进制的 596 节点表 |
| `build.sh` | 本地构建 / 交叉编译脚本 |
| `LICENSE` | MIT |
| `.github/workflows/cli-go-release.yml` | CI：三架构编译 + Release 发布 |

## 协议要点

| 项 | 值 |
|---|---|
| 主控 | `https://dlcv2.cnspeedtest.cn:8443` |
| 配置/CDN | `https://down.cnspeedtest.cn:8043` |
| 节点匹配 | `GET /dataServer/mobilematch_many.php?ip=&network=5&province=&city=&wifioper=&mobileoperid=0&ipv6=0&model=Android&pkg=com.cnspeedtest.globalspeed` |
| 会话 | `GET http://<hostip>:<port>/speed/dovalid?key=&flag=true&bandwidth=200&model=Android&imei=<TS..>&time=<秒>&app=globalspeed&token=<md5>&pkg=...` → `1-<uuid>` |
| token | `md5( md5("model=..&imei=..") + md5("stime=<time>&band=<bw>&rand=12345555") )` |
| 下行 | `GET /speed/File(1G).dl?r=<秒>&key=<uuid>`，多线程裸 TCP 读流计字节 |
| 上行 | `POST /speed/doAnalsLoad.do`，multipart（`boundary=00content0boundary00`，`Content-Length: 900000000`），多线程写随机流 |
| 结束 | `POST /speed/dovalid?key=<uuid>` |
| 采样 | 250 ms 采样，1 s 真实时间滑动窗口，`Mbps = Δbytes×8 / span / 1e6`；前 2 s 预热不计；剔除尾部半窗 |

## 已验证

- `list -p 上海` / `list --json`（596 条）
- `ping -p 上海` → 上海电信 33.7ms、联通 35.5ms、移动 37.2ms、教育网 62.1ms
- `speed --id 0 --mode down --duration 3` → 平均 1064 Mbps，峰值 1252 Mbps
- `speed --search 上海电信 --mode up --json` → 上行 74.6 Mbps
- `speed --auto` → 出口 `183.229.99.205 中国 重庆 移动`，选重庆移动（3.9ms），下行 921 Mbps
- 单文件拷到空目录（无 `nodes.json`）可运行（内嵌节点表）
- `refresh` DES 解密写入 596 节点；`--csv`、TTY 进度条正常
- 交叉编译三目标：x86-64 静态 / ARM aarch64 静态 / ARM 32-bit EABI5 静态

## 致谢

协议与脱壳分析参考开源项目 [yssite/qqwc-pc](https://github.com/yssite/qqwc-pc)（MIT）的逆向结论；
本工程为独立 Go 实现，节点表独立从官方接口拉取解密核对。
