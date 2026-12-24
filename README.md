# 全球网测 · 桌面版（Linux / 跨平台本地版）

把中国信通院「**全球网测**」Android 客户端（`com.cnspeedtest.globalspeed` v4.4.8）的
**596 个测速节点**与完整测速协议提取出来，做成的桌面测速工具。

Python 后端 + 本地网页界面（Chrome `--app` 独立窗口），无需编译、无 Electron、无广告、无账号。
非官方兼容实现，仅供学习与个人测速使用；测速结果只在本机显示，**不上报**。

![界面截图](screenshot.png)

---

## 一、命令行版（CLI，无头设备 / 服务器）

没有桌面环境或浏览器时，用 `gnt.py` 直接终端测速（与桌面版共用同一套协议与引擎，仅需 Python 3 标准库）：

```bash
chmod +x gnt.py

./gnt.py list --province 上海          # 列出节点（可按 --province/-p、--oper/-o、--search/-s 筛选）
./gnt.py ping --all --top 10           # 批量 TCP 延迟探测，按延迟排序（--json 可机读）
./gnt.py speed --search 上海电信       # 指定节点测速（下行+上行）
./gnt.py speed --id 0 --mode down --duration 5
./gnt.py speed --auto                  # 按本机出口 IP/归属地自动匹配 + 选延迟最低节点
./gnt.py speed --auto --json           # JSON 输出，适合脚本
./gnt.py ip                            # 出口 IP / 归属地 / 运营商（ip138）
./gnt.py refresh                       # 刷新官方节点表
```

常用参数：

| 参数 | 说明 |
|---|---|
| `--mode down\|up\|both` | 仅下行 / 仅上行 / 双向（默认 both） |
| `--duration 8` / `--warmup 2` | 每阶段正式时长 / 预热秒数 |
| `--threads-down 8` / `--threads-up 4` | 并发线程数 |
| `--id N` / `--ids 0,1,2` / `--search 关键词` / `--auto` | 选择节点（`list` 可查 id） |
| `--json` | 结果 JSON 输出到 stdout，进度写 stderr |
| `--csv file.csv` | 把结果追加重定向到 CSV |

终端里会有实时速率进度条（非 TTY 自动关闭），Ctrl+C 安全结束会话。

示例输出：

```
节点：上海电信  124.74.52.254:65499  （指定 id=0）
模式：仅下行   时长：3.0 s（预热 1.0 s）   线程：下行 8 / 上行 4
下行：平均 1209.10 Mbps   峰值 1288.02 Mbps   传输 576.9 MB
```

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

## 六、致谢

协议与脱壳分析参考了开源项目 [yssite/qqwc-pc](https://github.com/yssite/qqwc-pc)（MIT）的逆向结论；
本工程为 Python + 网页实现，节点表独立从官方接口拉取解密核对。
