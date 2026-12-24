#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
全球网测 · 命令行版（CLI）
==========================
给无头设备 / 服务器 / 脚本用的终端前端，复用 app.py 的同一套协议与测速引擎。

用法示例：
  gnt.py list                       # 列出全部 596 个节点
  gnt.py list --province 上海 --oper 电信
  gnt.py ping --province 上海 --top 5
  gnt.py ping --all --top 15        # 探测全部节点，按延迟排序取前 15
  gnt.py speed --id 0               # 指定节点测速（下行+上行）
  gnt.py speed --search 上海电信 --mode down --duration 5
  gnt.py speed --auto               # 按本机 IP/归属地自动匹配并选延迟最低的节点
  gnt.py speed --auto --json        # 机器可读输出
  gnt.py ip                         # 出口 IP / 归属地 / 运营商
  gnt.py refresh                    # 刷新官方节点表

说明：
  * 仅使用 Python 标准库（刷新节点表需要 cryptography）。
  * 进度信息写 stderr，结果写 stdout，方便管道 / 脚本调用。
  * Ctrl+C 会安全结束当前会话。
"""
import argparse
import json
import os
import sys
import threading
import time
from concurrent.futures import ThreadPoolExecutor

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import app as core  # noqa: E402

BAR = "████████████████████"
BAR_EMPTY = "░░░░░░░░░░░░░░░░░░░░"


# ----------------------------------------------------------------------------
# 工具
# ----------------------------------------------------------------------------
def is_tty():
    return sys.stderr.isatty()


def eprint(*a, **kw):
    print(*a, file=sys.stderr, **kw)


def progress(msg):
    if is_tty():
        sys.stderr.write("\r\033[K" + msg)
        sys.stderr.flush()


def progress_done():
    if is_tty():
        sys.stderr.write("\r\033[K")
        sys.stderr.flush()


def load_nodes():
    try:
        return core.load_nodes()
    except FileNotFoundError:
        eprint("找不到 nodes.json，请先运行：gnt.py refresh")
        sys.exit(1)
    except Exception as e:
        eprint("加载节点表失败：%s" % e)
        sys.exit(1)


def filter_nodes(nodes, args):
    kw = (getattr(args, "search", "") or "").strip().lower()
    prov = getattr(args, "province", "") or ""
    oper = getattr(args, "oper", "") or ""
    out = []
    for n in nodes:
        if prov and prov not in n["pname"]:
            continue
        if oper and oper != n["oper"]:
            continue
        if kw and kw not in (n["hostname"] + " " + n["hostip"] + " " + n["pname"] + " " + n["location"]).lower():
            continue
        out.append(n)
    return out


def parse_ids(nodes, text):
    out = []
    for part in text.replace("，", ",").split(","):
        part = part.strip()
        if not part:
            continue
        if "-" in part:
            a, b = part.split("-", 1)
            try:
                for i in range(int(a), int(b) + 1):
                    if 0 <= i < len(nodes):
                        out.append(i)
            except ValueError:
                pass
        else:
            try:
                i = int(part)
                if 0 <= i < len(nodes):
                    out.append(i)
            except ValueError:
                pass
    return out


def pick_node(nodes, args):
    """按 --id / --ids / --search / --auto 选出一个节点。返回 (node, desc)。"""
    if getattr(args, "id", None) is not None:
        i = int(args.id)
        if i < 0 or i >= len(nodes):
            eprint("节点 id 超出范围（0..%d）" % (len(nodes) - 1))
            sys.exit(2)
        return nodes[i], "指定 id=%d" % i

    if getattr(args, "ids", None):
        ids = parse_ids(nodes, args.ids)
        if ids:
            return nodes[ids[0]], "指定 id=%d" % ids[0]

    if getattr(args, "auto", False):
        return auto_node(nodes)

    if getattr(args, "search", None):
        kw = args.search.strip().lower()
        cand = [n for n in nodes if n["hostname"].lower() == kw]
        if not cand:
            cand = [n for n in nodes if kw in (n["hostname"] + " " + n["hostip"] + " " + n["pname"] + " " + n["location"]).lower()]
        if not cand:
            eprint("没有匹配 “%s” 的节点" % args.search)
            sys.exit(2)
        return cand[0], "搜索 “%s”" % args.search

    # 只给了筛选条件（--province / --oper）：在筛选结果里挑 TCP 延迟最低的
    if getattr(args, "province", "") or getattr(args, "oper", ""):
        cands = filter_nodes(nodes, args)
        if not cands:
            eprint("没有匹配筛选条件的节点")
            sys.exit(2)
        if len(cands) == 1:
            return cands[0], "筛选命中 %d 个节点" % len(cands)
        if is_tty():
            progress("筛选命中 %d 个节点，正在探测延迟选最低…" % len(cands))
        best = None
        with ThreadPoolExecutor(max_workers=min(32, len(cands))) as ex:
            futs = [(n, ex.submit(core.tcp_rtt, n["hostip"], n["port"], 1, 1.2)) for n in cands]
            for n, f in futs:
                try:
                    r = f.result()
                except Exception:
                    continue
                if r.get("rtt") is not None and (best is None or r["rtt"] < best[1]):
                    best = (n, r["rtt"])
        progress_done()
        if best:
            return best[0], "筛选 + 最低延迟 %.1f ms" % best[1]
        return cands[0], "筛选命中（均超时，取第一个）"

    eprint("请指定节点：--id N / --ids 0,1,2 / --search 关键词 / --auto / -p 省 -o 运营商")
    sys.exit(2)


def auto_node(nodes):
    """用 ip138 识别本机出口，调官方匹配接口，再挑 TCP 延迟最低的候选节点。"""
    if is_tty():
        progress("识别本机出口 IP 与归属地…")
    info = core.detect_ip_info()
    progress_done()
    if not info.get("ip"):
        eprint("无法识别本机公网 IP，请改用 --id 或 --search")
        sys.exit(1)
    eprint("本机出口：%s  %s" % (
        info["ip"],
        " ".join(x for x in [info.get("country"), info.get("province"), info.get("city"),
                             info.get("district"), info.get("isp")] if x) or "-"))
    try:
        cands = core.match_servers(info["ip"], info.get("province", ""),
                                  info.get("city", ""), info.get("oper", ""))
    except Exception as e:
        eprint("官方节点匹配接口失败：%s" % e)
        sys.exit(1)
    if not cands:
        eprint("官方未返回候选节点，请改用 --id 或 --search")
        sys.exit(1)

    index = {(n["hostip"], n["port"]): n for n in nodes}
    cnodes = []
    for c in cands:
        key = (str(c.get("hostip", "")), str(c.get("port", "")))
        if key in index:
            cnodes.append(index[key])
        elif key[0]:
            cnodes.append({
                "id": -1, "cityid": "", "geoid": "", "hostid": str(c.get("hostid", "")),
                "hostip": key[0], "hostname": str(c.get("hostname", "")),
                "location": str(c.get("city", "")), "oper": info.get("oper", ""),
                "pname": str(c.get("pname", "")), "port": key[1],
            })
    if not cnodes:
        eprint("候选节点无有效地址")
        sys.exit(1)
    if is_tty():
        progress("探测 %d 个候选节点延迟…" % len(cnodes))
    with ThreadPoolExecutor(max_workers=min(32, len(cnodes))) as ex:
        futs = [ex.submit(core.tcp_rtt, n["hostip"], n["port"], 1, 1.2) for n in cnodes]
        rtts = [f.result() for f in futs]
    progress_done()
    best_i, best_r = None, None
    for i, r in enumerate(rtts):
        if r.get("rtt") is not None and (best_r is None or r["rtt"] < best_r):
            best_i, best_r = i, r["rtt"]
    if best_i is None:
        eprint("候选节点全部不可达，改用列表中手动指定节点")
        sys.exit(1)
    return cnodes[best_i], "自动匹配（出口 %s，延迟 %.1f ms）" % (info["ip"], best_r)


def fmt_node(n):
    return "%s (%s:%s)" % (n["hostname"], n["hostip"], n["port"])


# ----------------------------------------------------------------------------
# list
# ----------------------------------------------------------------------------
def cmd_list(args):
    nodes = filter_nodes(load_nodes(), args)
    if args.json:
        print(json.dumps(nodes, ensure_ascii=False, indent=1))
        return 0
    if not nodes:
        eprint("没有匹配的节点")
        return 2
    print(" %5s  %-8s %-6s %-16s %-16s %s" % ("ID", "省份", "运营", "节点名", "IP", "端口"))
    print(" " + "-" * 72)
    for n in nodes:
        print(" %5d  %-8s %-6s %-16s %-16s %s" % (
            n["id"], n["pname"], n["oper"] or "-", n["hostname"], n["hostip"], n["port"]))
    print("\n共 %d 个节点（%s）" % (len(nodes), "全部" if not (args.province or args.oper or args.search) else "筛选结果"))
    return 0


# ----------------------------------------------------------------------------
# ping
# ----------------------------------------------------------------------------
def cmd_ping(args):
    all_nodes = load_nodes()
    if args.ids:
        ids = parse_ids(all_nodes, args.ids)
        nodes = [all_nodes[i] for i in ids]
    elif args.id is not None:
        nodes = [all_nodes[int(args.id)]]
    else:
        nodes = filter_nodes(all_nodes, args)
    if not nodes:
        eprint("没有匹配的节点")
        return 2

    total = len(nodes)
    done = 0
    lock = threading.Lock()
    results = {}

    def one(n):
        nonlocal done
        r = core.tcp_rtt(n["hostip"], n["port"], args.count, args.timeout)
        with lock:
            results[n["id"]] = r
            done += 1
            if is_tty():
                progress("探测延迟 %d/%d …" % (done, total))

    if is_tty():
        progress("正在探测 %d 个节点（并发 64，超时 %.1f s）…" % (total, args.timeout))
    with ThreadPoolExecutor(max_workers=min(64, total)) as ex:
        list(ex.map(one, nodes))
    progress_done()

    rows = []
    for n in nodes:
        r = results.get(n["id"], {})
        rows.append({"id": n["id"], "pname": n["pname"], "oper": n["oper"], "hostname": n["hostname"],
                     "hostip": n["hostip"], "port": n["port"],
                     "rtt": r.get("rtt"), "min": r.get("min"), "loss": r.get("loss")})
    online = [r for r in rows if r["rtt"] is not None]
    offline = [r for r in rows if r["rtt"] is None]
    online.sort(key=lambda r: r["rtt"])
    rows_sorted = online + offline

    if args.json:
        print(json.dumps(rows_sorted, ensure_ascii=False, indent=1))
        return 0 if online else 1

    show = rows_sorted if args.all else rows_sorted[:max(1, args.top)]
    print(" %5s  %-8s %-6s %-16s %-10s %-16s %s" % ("排名", "省份", "运营", "节点名", "延迟(ms)", "IP", "丢包"))
    print(" " + "-" * 78)
    for i, r in enumerate(show, 1):
        rtt = "%.1f" % r["rtt"] if r["rtt"] is not None else "超时"
        loss = ("%.0f%%" % r["loss"]) if r["loss"] is not None else "-"
        print(" %5d  %-8s %-6s %-16s %-10s %-16s %s" % (
            i if r["rtt"] is not None else "-", r["pname"], r["oper"] or "-", r["hostname"], rtt, r["hostip"], loss))
    print("\n在线 %d / %d，已显示 %d 个%s" % (
        len(online), total, len(show),
        "" if args.all else "（--all 显示全部）"))
    return 0 if online else 1


# ----------------------------------------------------------------------------
# speed
# ----------------------------------------------------------------------------
def cmd_speed(args):
    nodes = load_nodes()
    node, why = pick_node(nodes, args)
    mode = args.mode
    duration_ms = int(args.duration * 1000)
    warmup_ms = int(args.warmup * 1000)
    td = max(1, args.threads_down)
    tu = max(1, args.threads_up)
    host, port = node["hostip"], int(node["port"])

    live = (not args.json) and is_tty()
    if not args.json:
        print("节点：%s  %s:%s  （%s）" % (node["hostname"], host, port, why))
        print("模式：%s   时长：%.1f s（预热 %.1f s）   线程：下行 %d / 上行 %d" % (
            {"down": "仅下行", "up": "仅上行", "both": "下行+上行"}[mode],
            args.duration, args.warmup, td, tu))

    t_start = time.monotonic()
    uuid = None
    result = {"node": {"id": node.get("id"), "hostname": node["hostname"], "pname": node["pname"],
                       "oper": node["oper"], "hostip": host, "port": str(port)},
              "mode": mode, "duration_s": args.duration, "warmup_s": args.warmup,
              "threads_down": td, "threads_up": tu, "ok": False, "error": None,
              "down": None, "up": None, "elapsed_s": 0.0}
    core.TEST_STOP.clear()

    def make_printer(label):
        def on_sample(smp, elapsed_ms):
            if not live:
                return
            total_ms = warmup_ms + duration_ms
            frac = min(1.0, elapsed_ms / total_ms)
            nbar = int(frac * len(BAR))
            bar = BAR[:nbar] + BAR_EMPTY[:len(BAR) - nbar]
            tag = "预热" if smp["preheat"] else "测速"
            progress("%s [%s] %6.1f Mbps  %4.1f/%4.1fs  %s" % (
                label, bar, smp["mbps"], elapsed_ms / 1000.0, total_ms / 1000.0, tag))
        return on_sample

    def do_phase(label, direction, nthreads):
        tr = core.Transfer(nthreads)
        if direction == "down":
            path = core.dl_path(uuid)
            for i in range(nthreads):
                t = threading.Thread(target=core._dl_worker,
                                     args=(tr, i, host, port, path, core.UA_DL), daemon=True)
                tr.threads.append(t)
                t.start()
        else:
            for i in range(nthreads):
                t = threading.Thread(target=core._ul_worker,
                                     args=(tr, i, host, port, uuid, core.UA_UL), daemon=True)
                tr.threads.append(t)
                t.start()
        res = core.run_phase(tr, direction, make_printer(label), warmup_ms, duration_ms)
        progress_done()
        return res

    try:
        if live:
            progress("正在向节点申请测速会话…")
        uuid = core.session_open(host, port, args.bandwidth, args.model)
        progress_done()
        if args.json:
            eprint("会话已建立（%s），开始测速…" % uuid)

        if mode in ("down", "both"):
            if not args.json:
                print("开始下行测速…")
            d = do_phase("下行", "down", td)
            result["down"] = {"avg": d["avg"], "max": d["max"], "min": d["min"],
                              "samples": d["samples"], "total_bytes": d["total_bytes"]}
            if not args.json:
                print("下行：平均 %.2f Mbps   峰值 %.2f Mbps   传输 %.1f MB" % (
                    d["avg"], d["max"], d["total_bytes"] / 1e6))
            time.sleep(0.3)

        if mode in ("up", "both") and not core.TEST_STOP.is_set():
            if not args.json:
                print("开始上行测速…")
            u = do_phase("上行", "up", tu)
            result["up"] = {"avg": u["avg"], "max": u["max"], "min": u["min"],
                            "samples": u["samples"], "total_bytes": u["total_bytes"]}
            if not args.json:
                print("上行：平均 %.2f Mbps   峰值 %.2f Mbps   传输 %.1f MB" % (
                    u["avg"], u["max"], u["total_bytes"] / 1e6))
            time.sleep(0.2)

        if live:
            progress("正在结束会话…")
        core.session_close(host, port, uuid)
        progress_done()
        result["ok"] = True

    except KeyboardInterrupt:
        progress_done()
        eprint("\n已中断")
        try:
            core.TEST_STOP.set()
        except Exception:
            pass
        if uuid:
            core.session_close(host, port, uuid)
        result["error"] = "interrupted"
        result["elapsed_s"] = round(time.monotonic() - t_start, 2)
        if args.json:
            print(json.dumps(result, ensure_ascii=False, indent=1))
        return 130
    except Exception as e:
        progress_done()
        if uuid:
            core.session_close(host, port, uuid)
        result["error"] = str(e)
        result["elapsed_s"] = round(time.monotonic() - t_start, 2)
        if args.json:
            print(json.dumps(result, ensure_ascii=False, indent=1))
        else:
            eprint("测速失败：%s" % e)
        return 1

    result["elapsed_s"] = round(time.monotonic() - t_start, 2)
    if args.json:
        print(json.dumps(result, ensure_ascii=False, indent=1))
        return 0

    print("\n========== 测速结果 ==========")
    print("节点  %s（%s %s） %s:%s" % (node["hostname"], node["pname"], node["oper"], host, port))
    if result["down"]:
        print("下行  平均 %.2f Mbps  峰值 %.2f Mbps" % (result["down"]["avg"], result["down"]["max"]))
    if result["up"]:
        print("上行  平均 %.2f Mbps  峰值 %.2f Mbps" % (result["up"]["avg"], result["up"]["max"]))
    print("耗时  %.1f s" % result["elapsed_s"])
    if args.csv:
        with open(args.csv, "a", encoding="utf-8-sig", newline="") as f:
            import csv as _csv
            w = _csv.writer(f)
            if f.tell() == 0:
                w.writerow(["时间", "节点", "省份", "运营商", "IP", "端口", "模式", "下行平均Mbps",
                            "下行峰值Mbps", "上行平均Mbps", "上行峰值Mbps", "耗时s"])
            w.writerow([time.strftime("%Y-%m-%d %H:%M:%S"), node["hostname"], node["pname"], node["oper"],
                        host, port, mode,
                        result["down"]["avg"] if result["down"] else "",
                        result["down"]["max"] if result["down"] else "",
                        result["up"]["avg"] if result["up"] else "",
                        result["up"]["max"] if result["up"] else "",
                        result["elapsed_s"]])
        print("结果已追加到 %s" % args.csv)
    return 0


# ----------------------------------------------------------------------------
# ip / refresh
# ----------------------------------------------------------------------------
def cmd_ip(args):
    info = core.detect_ip_info()
    if not info.get("ip"):
        eprint("无法识别公网 IP")
        return 1
    if args.json:
        print(json.dumps(info, ensure_ascii=False, indent=1))
        return 0
    print("IP       %s" % info.get("ip", ""))
    print("归属地   %s" % " ".join(x for x in [
        info.get("country"), info.get("province"), info.get("city"), info.get("district")] if x))
    print("运营商   %s" % (info.get("isp") or "-"))
    print("来源     %s" % (info.get("source") or "-"))
    return 0


def cmd_refresh(args):
    if is_tty():
        progress("正在拉取官方节点表并解密…")
    try:
        nodes = core.refresh_nodes()
    except Exception as e:
        progress_done()
        eprint("刷新失败：%s" % e)
        return 1
    progress_done()
    print("已更新节点表：%d 个节点（旧表备份为 nodes.json.bak）" % len(nodes))
    return 0


# ----------------------------------------------------------------------------
# argparse
# ----------------------------------------------------------------------------
def add_filter_args(p):
    p.add_argument("--province", "-p", default="", help="按省份筛选（如 上海 / 广东）")
    p.add_argument("--oper", "-o", default="", help="按运营商筛选：电信 / 移动 / 联通 / 教育网 / 广电网")
    p.add_argument("--search", "-s", default="", help="关键词搜索节点名 / IP / 城市")


def build_parser():
    ap = argparse.ArgumentParser(
        prog="gnt.py", description="全球网测 · 命令行版（中国信通院测速节点，非官方兼容实现）",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog="示例：\n"
               "  gnt.py list --province 上海\n"
               "  gnt.py ping --all --top 10\n"
               "  gnt.py speed --search 上海电信 --mode down --duration 5\n"
               "  gnt.py speed --auto --json\n"
               "  gnt.py ip\n"
               "  gnt.py refresh\n")
    sub = ap.add_subparsers(dest="cmd")

    p = sub.add_parser("list", help="列出测速节点")
    add_filter_args(p)
    p.add_argument("--json", action="store_true", help="输出 JSON")
    p.set_defaults(func=cmd_list)

    p = sub.add_parser("ping", help="探测节点 TCP 延迟（默认探测筛选结果）")
    add_filter_args(p)
    p.add_argument("--id", type=int, default=None, help="只探测指定 id 的节点")
    p.add_argument("--ids", default="", help="探测多个 id，如 0,1,2 或 10-20")
    p.add_argument("--all", action="store_true", help="显示全部结果（默认只显示前 --top 个）")
    p.add_argument("--top", type=int, default=20, help="显示前 N 个（默认 20）")
    p.add_argument("--count", type=int, default=2, help="每个节点探测次数（默认 2）")
    p.add_argument("--timeout", type=float, default=1.5, help="单次超时秒数（默认 1.5）")
    p.add_argument("--json", action="store_true", help="输出 JSON")
    p.set_defaults(func=cmd_ping)

    p = sub.add_parser("speed", help="对节点测速（下行 / 上行 / 双向）")
    add_filter_args(p)
    p.add_argument("--id", type=int, default=None, help="节点 id（gnt.py list 查看）")
    p.add_argument("--ids", default="", help="节点 id 列表，取第一个")
    p.add_argument("--auto", action="store_true", help="按本机出口 IP/归属地自动匹配并选延迟最低的节点")
    p.add_argument("--mode", choices=["down", "up", "both"], default="both", help="测速模式（默认 both）")
    p.add_argument("--duration", type=float, default=8.0, help="每阶段正式时长秒（默认 8）")
    p.add_argument("--warmup", type=float, default=2.0, help="预热秒数（默认 2）")
    p.add_argument("--threads-down", type=int, default=8, help="下行线程数（默认 8）")
    p.add_argument("--threads-up", type=int, default=4, help="上行线程数（默认 4）")
    p.add_argument("--bandwidth", type=int, default=200, help="会话声明带宽 Mbps（默认 200，仅声明用）")
    p.add_argument("--model", default="Android", help=argparse.SUPPRESS)
    p.add_argument("--json", action="store_true", help="输出 JSON（进度写 stderr）")
    p.add_argument("--csv", default="", help="把结果追加到指定 CSV 文件")
    p.set_defaults(func=cmd_speed)

    p = sub.add_parser("ip", help="显示本机出口 IP / 归属地 / 运营商（ip138）")
    p.add_argument("--json", action="store_true", help="输出 JSON")
    p.set_defaults(func=cmd_ip)

    p = sub.add_parser("refresh", help="从官方拉取并解密最新节点表")
    p.set_defaults(func=cmd_refresh)

    return ap


def main(argv=None):
    ap = build_parser()
    args = ap.parse_args(argv)
    if not getattr(args, "cmd", None):
        ap.print_help()
        return 0
    return args.func(args)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except BrokenPipeError:
        try:
            sys.stdout.close()
        except Exception:
            pass
        sys.exit(0)
