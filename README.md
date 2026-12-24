# 全球网测 · 桌面版（Linux / 跨平台本地版）

把中国信通院「**全球网测**」Android 客户端（`com.cnspeedtest.globalspeed` v4.4.8）的
**596 个测速节点**与完整测速协议提取出来，做成的桌面测速工具。

Python 后端 + 本地网页界面（Chrome `--app` 独立窗口），无需编译、无 Electron、无广告、无账号。
非官方兼容实现，仅供学习与个人测速使用；测速结果只在本机显示，**不上报**。

![界面截图](screenshot.png)

---

## 一、命令行版（CLI，无头设备 / 服务器）

没有桌面环境、没有浏览器、只想跑在路由器 / 小主机 / 服务器 / 定时任务里时，用 CLI：

- `gnt.py`（Python 版，本分支自带）—— 与桌面版**共用同一套协议与测速引擎**（直接 `import app`），只有 Python 3 标准库依赖
- `gnt-go`（**Go 版单文件二进制**，`cli-go` 分支）—— 功能 / 参数 / 输出与 `gnt.py` 一致，不需要 Python，内嵌 596 节点表；GitHub **Releases** 提供 `gnt-go-linux-amd64`（x86-64）、`gnt-go-linux-arm64`（aarch64）、`gnt-go-linux-armv7`（arm32）三个架构下载，详见 [cli-go/README.md](cli-go/README.md)

下文以 `gnt.py` 为例；用 Go 版把命令里的 `gnt.py` 换成 `gnt-go` 即可。

### 1. 安装与部署

CLI 最小运行文件只有 3 个：`gnt.py`、`app.py`、`nodes.json`。

```bash
git clone git@github.com:hakureiyuyuko/globalspeed-pc.git
cd globalspeed-pc
chmod +x gnt.py          # 网页上传的仓库可能没带可执行位；git 克隆的已有
./gnt.py --help
```

只往远端无头设备拷 3 个文件也可以：

```bash
scp gnt.py app.py nodes.json user@host:/opt/gnt/
ssh user@host 'cd /opt/gnt && chmod +x gnt.py && ./gnt.py ip'
```

依赖：
- `python3`（3.7+ 即可，无第三方包）
- 可选：`cryptography` —— 只有 `gnt.py refresh` 需要（解密官方 DES 节点表）；没有它其余功能照常用

### 2. 子命令总览

| 子命令 | 作用 | 典型用法 |
|---|---|---|
| `list` | 列出 / 筛选测速节点 | `./gnt.py list -p 上海` |
| `ping` | 节点 TCP 握手延迟批量探测，按延迟排序 | `./gnt.py ping --all --top 10` |
| `speed` | 对节点测速（下行 / 上行 / 双向） | `./gnt.py speed --auto` |
| `ip` | 查本机出口 IP / 归属地 / 运营商（ip138） | `./gnt.py ip` |
| `refresh` | 从官方重新拉取并解密节点表 | `./gnt.py refresh` |

所有子命令都支持 `-h/--help` 查看完整参数，例如 `./gnt.py speed --help`。

### 3. `list` —— 列出节点

公共筛选参数（`list` / `ping` / `speed` 都支持）：

| 参数 | 说明 |
|---|---|
| `-p, --province 上海` | 按省份筛选（子串匹配） |
| `-o, --oper 电信` | 按运营商：电信 / 移动 / 联通 / 教育网 / 广电网 |
| `-s, --search 关键词` | 搜索节点名 / IP / 城市 / 省份 |
| `--json` | 输出 JSON 数组 |

```bash
./gnt.py list --province 上海
./gnt.py list --oper 移动 --search 重庆
./gnt.py list --json | python3 -m json.tool | head
```

输出示例：

```
    ID  省份       运营     节点名              IP               端口
 ------------------------------------------------------------------------
     0  上海       电信     上海电信             124.74.52.254    65499
     1  上海       联通     上海联通             210.51.57.10     65499
     2  上海       移动     上海移动             117.135.123.34   65499
     3  上海       教育网    上海教育网            42.247.29.6      65499

共 4 个节点（筛选结果）
```

`ID` 就是后面 `--id` / `--ids` 用的编号。

### 4. `ping` —— 批量延迟探测

做的是 **TCP 握手 RTT**（对应官方 `MyPingHelper.do_tcpping`），不是 ICMP ping；并发 64 路。

| 参数 | 默认 | 说明 |
|---|---|---|
| 不指定节点参数 | — | 探测所有筛选结果（如 `-p 上海` 只测上海 4 个） |
| `--id N` | — | 只探测一个节点 |
| `--ids 0,1,2` / `10-20` | — | 探测多个节点（支持区间） |
| `--top N` | 20 | 只显示延迟最低的前 N 个 |
| `--all` | — | 显示全部结果（含超时） |
| `--count N` | 2 | 每个节点握手几次取平均 |
| `--timeout 秒` | 1.5 | 单次连接超时 |
| `--json` | — | JSON 输出（含 `rtt`/`min`/`loss`，超时 `rtt` 为 `null`） |

```bash
./gnt.py ping --province 上海
./gnt.py ping --all --top 10            # 596 个全测，约 10~20 秒
./gnt.py ping --ids 0-5 --count 3 --timeout 2
./gnt.py ping --oper 移动 --json > ping_mobile.json
```

输出示例：

```
    排名  省份       运营     节点名              延迟(ms)     IP               丢包
 ------------------------------------------------------------------------------
     1  上海       电信     上海电信             33.3       124.74.52.254    0%
     2  上海       移动     上海移动             34.8       117.135.123.34   0%
     3  上海       联通     上海联通             35.1       210.51.57.10     0%
     4  上海       教育网    上海教育网            66.2       42.247.29.6      0%

在线 4 / 4，已显示 4 个（--all 显示全部）
```

### 5. `speed` —— 测速

**节点选择**（四选一，另支持 `-p/-o` 筛选直选）：

| 参数 | 说明 |
|---|---|
| `--id N` | 指定节点 id（`list` 查看） |
| `--ids 0,1,2` | 多个 id，取第一个 |
| `--search 上海电信` | 关键词匹配节点；优先精确匹配节点名，否则取第一个命中的 |
| `--auto` | 自动：ip138 识别本机出口 IP/归属地/运营商 → 调官方 `mobilematch_many.php` 拿候选 → 并发探测候选延迟 → 选延迟最低的那个 |
| `-p 省 -o 运营商` | 只给筛选条件：在筛选结果里并发测延迟，自动选最低的（命中 1 个则直接用它） |

**测速参数**：

| 参数 | 默认 | 说明 |
|---|---|---|
| `--mode both` | both | `down` 仅下行 / `up` 仅上行 / `both` 双向（先下后上） |
| `--duration 8` | 8 秒 | 每阶段正式测速时长（不含预热） |
| `--warmup 2` | 2 秒 | 每阶段预热时长（不计入平均值） |
| `--threads-down 8` | 8 | 下行并发连接数 |
| `--threads-up 4` | 4 | 上行并发连接数 |
| `--bandwidth 200` | 200 | 会话声明的签约带宽 Mbps（仅声明用，不限制吞吐） |
| `--json` | — | stdout 只输出 JSON；进度/提示写 stderr |
| `--csv 文件` | — | 结束后把一行结果追加到 CSV（UTF-8-BOM，Excel 可直接打开） |

```bash
./gnt.py speed --id 0                          # 下行+上行
./gnt.py speed --search 上海电信 --mode down --duration 5
./gnt.py speed --auto                          # 自动选最优节点
./gnt.py speed --auto --mode both --duration 10 --threads-down 16 --threads-up 6
./gnt.py speed --province 上海 --oper 电信 --mode up --duration 5
./gnt.py speed --auto --json > result.json
./gnt.py speed --auto --csv ~/gnt-history.csv
```

终端运行时（TTY）会显示实时进度条，非 TTY（重定向 / 管道 / cron）自动关闭，避免日志刷屏：

```
节点：上海电信  124.74.52.254:65499  （指定 id=0）
模式：仅下行   时长：3.0 s（预热 1.0 s）   线程：下行 8 / 上行 4
开始下行测速…
下行 [████████████████████] 1209.1 Mbps   4.8/ 5.0s  测速
...
========== 测速结果 ==========
节点  上海电信（上海 电信） 124.74.52.254:65499
下行  平均 1209.10 Mbps  峰值 1288.02 Mbps
上行  平均 79.83 Mbps  峰值 87.35 Mbps
耗时  15.8 s
```

`--json` 输出结构（stdout）：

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

- `ok=false` 时 `error` 为错误信息（例如节点拒绝会话 `-1-`）
- 未测的方向（如 `--mode down` 时的 `up`）为 `null`
- `samples` 为去过预热的每秒采样速率（Mbps）

`--csv` 追加的列：`时间, 节点, 省份, 运营商, IP, 端口, 模式, 下行平均Mbps, 下行峰值Mbps, 上行平均Mbps, 上行峰值Mbps, 耗时s`

**中断与退出码**：Ctrl+C 会关闭连接并结束节点会话（标记 `error: "interrupted"`，退出码 130）；其他退出码：`0` 成功、`1` 测速/网络失败或无在线节点、`2` 节点参数错误。

### 6. `ip` 与 `refresh`

```bash
./gnt.py ip
```
```
IP       183.229.99.205
归属地   中国 重庆 重庆 江津
运营商   移动
来源     ip138
```

```bash
./gnt.py refresh
# → 已更新节点表：596 个节点（旧表备份为 nodes.json.bak）
```
`refresh` 需要 `cryptography`（DES 解密）；没有装时命令会报错，其余功能不受影响。

### 7. 脚本 / 定时任务示例

```bash
# cron：每 30 分钟自动选节点测一次下行，保存 JSON 文件
*/30 * * * * cd /opt/gnt && ./gnt.py speed --auto --mode down --duration 5 --json > /var/log/gnt-$(date +\%s).json 2>>/var/log/gnt.err

# 只取下行平均速率（stdout 是纯 JSON，可直接给 python 解析）
./gnt.py speed --auto --mode down --json 2>/dev/null \
  | python3 -c "import sys,json; print(json.load(sys.stdin)['down']['avg'])"

# 每日追加到历史 CSV
0 3 * * * cd /opt/gnt && ./gnt.py speed --auto --csv /var/log/gnt-history.csv
```

注意：`--json` 会把所有人类可读提示都放到 stderr，所以 `2>/dev/null` 后 stdout 是干净 JSON；`--auto` 会先打印 `本机出口：...` 到 stderr，不影响解析。

### 8. CLI 与桌面版对照

| 能力 | CLI `gnt.py` | 桌面版（`app.py` + 浏览器） |
|---|---|---|
| 运行环境 | 只需 Python 3，可无头 / SSH | 还要 Chrome/Chromium 图形界面 |
| 节点列表 / 筛选 | ✓ | ✓ |
| 批量延迟 + 排序 | ✓ | ✓ |
| 自动匹配最优节点 | ✓（`--auto`） | ✓（推荐节点） |
| 上下行测速 | ✓ | ✓（仪表盘 + 实时曲线） |
| 机读输出 | ✓ `--json` / `--csv` | 仅界面显示 |
| 输出 IP / 归属地 | ✓ | ✓（右上角） |
| 刷新节点表 | ✓（需 cryptography） | ✓ |
| 历史记录 | 靠 `--csv` 追加 | 不保存 |

---

## 二、桌面版（图形界面）

```bash
./start.sh
```

会启动本地后端（`127.0.0.1:18765`，仅监听本机），并用 Chrome/Chromium 的 `--app` 模式弹出独立窗口。
无 Chromium 系浏览器时回退默认浏览器打开 `http://127.0.0.1:18765/`。

- 停止后端：`./start.sh --stop`
- 只启后端：`./start.sh --server-only`
- 装进应用菜单：把 `globalspeed-pc.desktop` 复制到 `~/.local/share/applications/`
  （其中的 `Exec`/`Icon` 按实际路径修改，或保留 `%k` 写法自动定位）。

使用流程：
1. 左侧选节点，或点 **推荐节点**：按本机公网出口 IP + 归属地/运营商调官方 `mobilematch_many.php` 匹配。
   出口识别优先用 ip138（`https://2026.ip138.com/` 拿本机 IP + 归属地，
   `https://www.ip138.com/iplookup.php?ip=<ip>&action=2` 拿结构化的归属地/运营商），
   失败时回退 `ip-api.com` → `ipify`。
2. 可点 **批量测延迟**（TCP 握手 RTT，并发 64 路），再按延迟排序挑最优节点。
3. 右下选择「下行 + 上行 / 仅下行 / 仅上行」、时长、线程数，点 **开始测速**（或回车）。

窗口内的指标：
- 仪表盘：实时速率（平方根非线性刻度，0–1000 Mbps 自适应到 2/4/8 Gbps）
- 卡片：下行平均/峰值、上行平均/峰值、节点 TCP 延迟
- 曲线：预热段灰色虚线，正式段彩色；上下行拼在同一条时间轴

依赖：`python3`（后端只用标准库）、`google-chrome` 或 `chromium`；
「刷新官方节点表」需要 `cryptography`（用于 DES 解密节点表）。

---

## 三、文件说明

| 文件 | 说明 |
|---|---|
| `app.py` | 后端：协议实现、测速引擎、HTTP API（只用 Python 标准库） |
| `gnt.py` | **CLI 版**：无头设备终端测速（list / ping / speed / ip / refresh） |
| `cli-go/` | **Go 版 CLI**（`cli-go` 分支）：Go 源码 + 构建脚本，CI 编译多架构二进制发布到 Releases，详见 `cli-go/README.md` |
| `index.html` / `app.js` / `style.css` / `icon.svg` | 前端界面（由后端在 `/ui/*` 路径提供） |
| `nodes.json` | 内置 596 个测速节点（来自官方 v4.4.8 节点表，已实网验证可用） |
| `全球网测节点.csv` | 同样的节点，Excel 可直接打开（序号/省份/城市/运营商/节点名/IP/端口） |
| `start.sh` | 启动器（起后端 + Chrome app 窗口） |
| `globalspeed-pc.desktop` | 桌面菜单项示例 |
| `screenshot.png` | 界面截图 |

节点分布：31 个省级行政区；移动 235、电信 184、联通 171、教育网 3、广电网 1、未知 2；
端口 `65499` 558 个、`9443` 38 个。

---

## 四、协议（逆向还原要点）

| 项 | 值 |
|---|---|
| 主控 | `https://dlcv2.cnspeedtest.cn:8443` |
| 配置/CDN | `https://down.cnspeedtest.cn:8043` |
| 节点表 | `TaierAndroid/Config/serverlist_encrypt.json`，整段 hex；**DES/ECB/PKCS5，密钥 `dw!@#$%^`**；明文为 596 条 JSON 数组 |
| 节点字段 | `cityid, geoid, hostid, hostip, hostname, location, oper, pname, port` |
| 节点匹配 | `GET /dataServer/mobilematch_many.php?ip=&network=5&province=&city=&wifioper=&mobileoperid=0&ipv6=0&model=Android&pkg=com.cnspeedtest.globalspeed` |
| 会话 | `GET http://<hostip>:<port>/speed/dovalid?key=&flag=true&bandwidth=200&model=Android&imei=<TS..>&time=<秒>&app=globalspeed&token=<md5>&pkg=...` → `1-<uuid>` |
| token | `md5( md5("model=..&imei=..") + md5("stime=<time>&band=<bw>&rand=12345555") )` |
| 下行 | `GET /speed/File(1G).dl?r=<秒>&key=<uuid>`，多线程裸 TCP 读流计字节 |
| 上行 | `POST /speed/doAnalsLoad.do`，multipart（`boundary=00content0boundary00`，`filename="SPEED_<秒>"`，`Content-Length: 900000000`），多线程写随机流 |
| 结束 | `POST /speed/dovalid?key=<uuid>` |
| 采样 | 250 ms 采样，1 s 真实时间滑动窗口：`Mbps = Δbytes×8 / span / 1e6`；前 2 s 预热不计入；剔除最后一个不完整窗口；平均为全量均值 |

设备标识 `imei`：与官方一致用 `TS` + 16 位大写 hex（本地随机生成并存于 `.device_id`），保持稳定。

线程默认：下行 8、上行 4；声明带宽 `bandwidth=200`（只影响会话声明，不限制吞吐）。

---

## 五、兼容性

- Linux（已在 LMDE 7 / Cinnamon / X11 实测）；只要 Python 3 + Chrome/Chromium 的桌面系统均可。
- 仅支持 IPv4（与内置节点表一致）；IPv6 未实现。
- 节点返回 `-1-` 表示 token/节点不可用或节点忙，换节点重试即可。
- 上行只测本地可发送速率；运营商限速或短时长结果会有波动，建议 8 s 以上。
- 结果不保存历史、不向官方 `upload_data_std.php` 上报。
- 若官方节点表变更，左侧「刷新官方节点表」会重新拉取并解密；旧表备份为 `nodes.json.bak`。

---

## 六、Go 版 CLI（`cli-go` 分支 · CI 编译 · Releases 多架构二进制）

本仓库的 `cli-go` 分支提供 Go 实现的 CLI，编译为单个静态二进制（`CGO_ENABLED=0`、已 strip），
由 GitHub Actions 自动构建并发布到 **Releases**：

| 资产 | 架构 | 适用设备 |
|---|---|---|
| `gnt-go-linux-amd64` | x86-64 | 常见 PC / 服务器 / 小主机 |
| `gnt-go-linux-arm64` | aarch64 | ARM64 服务器、树莓派 3+/4/5（64 位系统）、ARM 路由器 |
| `gnt-go-linux-armv7` | arm32（ARMv7 hard-float） | 树莓派 2 / Zero 2、32 位 ARM 设备 |
| `SHA256SUMS` / `*.sha256` | — | 校验用 |

Release 页面：<https://github.com/hakureiyuyuko/globalspeed-pc/releases>（标签 `cli-go-v<版本>`）。

特点：

- 无需 Python / 任何运行时，拷到无头设备、路由器、服务器即可运行（内嵌 596 节点表，单文件即可 `list / ping / speed`）
- 子命令、筛选/测速参数、JSON/CSV 字段、退出码与 `gnt.py` 完全一致
- `gnt-go refresh` 用 Go 标准库 `crypto/des` 直接解密节点表，写当前目录 `./nodes.json`（优先级：`GNT_NODES` → 可执行文件同目录 → 当前目录 → 内置）
- 可本地交叉编译：`CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ...`（`cli-go/build.sh`）

```bash
# 从 Releases 下载对应架构后
sha256sum -c SHA256SUMS
chmod +x gnt-go-linux-amd64
./gnt-go-linux-amd64 list -p 上海
./gnt-go-linux-amd64 ping --all --top 10
./gnt-go-linux-amd64 speed --auto
./gnt-go-linux-amd64 speed --auto --json > result.json
./gnt-go-linux-amd64 speed --id 0 --mode down --duration 5
./gnt-go-linux-amd64 ip
```

CI 工作流 `.github/workflows/cli-go-release.yml`：推送 `cli-go` 分支 / `cli-go-v*` 标签 / 手动触发时，
在 `ubuntu-latest` 上用 Go stable 矩阵编译三个架构（`go vet` → build → `.sha256` → amd64 冒烟测试），
再用内置 `GITHUB_TOKEN` 创建/更新 Release 并上传资产（已存在则覆盖）。
发新版本只需改 `cli-go/main.go` 的 `const version` 后推送。

完整说明见 [cli-go/README.md](cli-go/README.md)。

## 七、致谢

协议与脱壳分析参考了开源项目 [yssite/qqwc-pc](https://github.com/yssite/qqwc-pc)（MIT）的逆向结论；
本工程为 Python + 网页实现，节点表独立从官方接口拉取解密核对。
