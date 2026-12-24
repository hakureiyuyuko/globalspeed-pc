#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
全球网测 · 桌面版（Linux / 跨平台 本地版）
=========================================
非官方兼容实现：复用中国信通院「全球网测」Android 4.4.8 的公开测速协议与测速节点，
在本机起一个仅监听 127.0.0.1 的 HTTP 服务，用浏览器（Chrome --app 独立窗口）作为界面。

协议要点（逆向自官方 APK）：
  * 节点表：serverlist_encrypt.json，DES/ECB/PKCS5，密钥 dw!@#$%^，明文为 JSON 数组
  * 节点匹配：GET /dataServer/mobilematch_many.php
  * 会话：GET  http://<节点>:<端口>/speed/dovalid?...
          token = md5( md5("model=..&imei=..") + md5("stime=..&band=..&rand=12345555") )
  * 下行：GET  /speed/File(1G).dl?r=<秒>&key=<uuid>
  * 上行：POST /speed/doAnalsLoad.do（multipart，Content-Length 900000000，随机流）
  * 结束：POST /speed/dovalid?key=<uuid>
仅使用 Python 标准库（节点表刷新需要 cryptography，可选）。
"""
import hashlib
import http.server
import json
import os
import random
import re
import socket
import socketserver
import struct
import sys
import threading
import time
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor

APP_DIR = os.path.dirname(os.path.abspath(__file__))
_UI_SUB = os.path.join(APP_DIR, "ui")
# 兼容两种目录结构：ui/ 子目录（本地工程）或 与 app.py 平铺（GitHub 仓库）
UI_DIR = _UI_SUB if os.path.isfile(os.path.join(_UI_SUB, "index.html")) else APP_DIR
NODES_FILE = os.path.join(APP_DIR, "nodes.json")
HOST_BIND = "127.0.0.1"
PORT = int(os.environ.get("GNT_PORT", "18765"))

BASE = "https://dlcv2.cnspeedtest.cn:8443"
CDN = "https://down.cnspeedtest.cn:8043"
DES_KEY = b"dw!@#$%^"
PKG = "com.cnspeedtest.globalspeed"
APP_NAME = "globalspeed"
VERSION_CODE = 40408

UA_DL = ("Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 "
         "(KHTML, like Gecko) Chrome/100.0.4896.60 Safari/537.36")
UA_UL = "Dalvik/1.6.0 (Linux; U; Android 4.2.2; GT-I9505 Build/JDQ39)"
SALT = "12345555"

NODE_LOCK = threading.Lock()
NODES = []
PING_LOCK = threading.Lock()
PING = {"running": False, "done": 0, "total": 0, "results": {}, "started": 0.0}
TEST_LOCK = threading.Lock()
TEST = {
    "running": False, "phase": "idle", "error": None,
    "node": None, "mode": "both",
    "samples": [], "down": None, "up": None,
    "started": 0.0, "elapsed": 0.0, "warmup_ms": 2000, "duration_ms": 8000,
    "step": "", "threads_down": 8, "threads_up": 4,
}
TEST_STOP = threading.Event()


# ----------------------------------------------------------------------------
# 基础工具
# ----------------------------------------------------------------------------
def md5_hex(s: str) -> str:
    return hashlib.md5(s.encode("utf-8")).hexdigest()


def token(model: str, imei: str, t: int, bw: int) -> str:
    b1 = "model=%s&imei=%s" % (model, imei)
    b2 = "stime=%d&band=%d&rand=%s" % (t, bw, SALT)
    return md5_hex(md5_hex(b1) + md5_hex(b2))


def new_uuid4() -> str:
    b = os.urandom(16)
    return "%s-%s-4%s-%s-%s" % (
        b[0:4].hex(), b[4:6].hex(), b[6:8].hex()[1:],
        hex(0x8000 | (struct.unpack(">H", b[8:10])[0] & 0x3FFF))[2:],
        b[10:16].hex(),
    )


def load_imei() -> str:
    """与官方一致的 18 位设备标识：TS + 16 位大写 hex，本地稳定生成。"""
    p = os.path.join(APP_DIR, ".device_id")
    try:
        v = open(p).read().strip()
        if re.fullmatch(r"TS[0-9A-F]{16}", v):
            return v
    except OSError:
        pass
    seed = new_uuid4()
    v = "TS" + md5_hex(seed)[:16].upper()
    try:
        open(p, "w").write(v)
    except OSError:
        pass
    return v


IMEI = load_imei()


def load_nodes():
    global NODES
    with open(NODES_FILE, "r", encoding="utf-8") as f:
        data = json.load(f)
    out = []
    for i, n in enumerate(data):
        x = {
            "id": i,
            "cityid": str(n.get("cityid", "")),
            "geoid": str(n.get("geoid", "")),
            "hostid": str(n.get("hostid", "")),
            "hostip": str(n.get("hostip", "")),
            "hostname": str(n.get("hostname", "")),
            "location": str(n.get("location", "") or n.get("city", "")),
            "oper": str(n.get("oper", "")),
            "pname": str(n.get("pname", "")),
            "port": str(n.get("port", "65499")),
        }
        if x["hostip"]:
            out.append(x)
    with NODE_LOCK:
        NODES = out
    return out


def get_nodes():
    with NODE_LOCK:
        return list(NODES)


def http_text(url: str, timeout: float = 8.0, limit: int = 4 * 1024 * 1024) -> str:
    req = urllib.request.Request(url, headers={"User-Agent": "GlobalSpeedTest-PC/1.0"})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return r.read(limit).decode("utf-8", "replace")


# ----------------------------------------------------------------------------
# 节点表刷新（官方 serverlist_encrypt.json，DES/ECB/PKCS5 解密）
# ----------------------------------------------------------------------------
def decrypt_serverlist(hex_text: str):
    try:
        from cryptography.hazmat.primitives.ciphers import Cipher, modes
        try:
            from cryptography.hazmat.decrepit.ciphers.algorithms import TripleDES
            algo = TripleDES(DES_KEY * 3)  # 同密钥 3DES == 单 DES
        except Exception:
            from cryptography.hazmat.primitives.ciphers.algorithms import TripleDES
            algo = TripleDES(DES_KEY * 3)
        c = Cipher(algo, modes.ECB()).decryptor()
    except Exception as e:
        raise RuntimeError("缺少 cryptography 库，无法解密节点表: %s" % e)
    ct = bytes.fromhex(hex_text.strip())
    if len(ct) % 8:
        raise RuntimeError("节点表密文长度非法")
    pt = c.update(ct) + c.finalize()
    pad = pt[-1] if pt else 0
    if 0 < pad <= 8:
        pt = pt[:-pad]
    data = json.loads(pt.decode("utf-8"))
    if not isinstance(data, list) or len(data) < 50:
        raise RuntimeError("节点表格式异常")
    return data


def refresh_nodes():
    q = urllib.parse.urlencode({
        "province": "北京", "city": "北京", "imei": "TS0000000000000000",
        "appname": "全球网测", "vercode": VERSION_CODE, "type": "globalspeed", "ipv6": 0,
    })
    manifest = json.loads(http_text("%s/TaierAndroid/Config/ConfigMD5.php?%s" % (BASE, q), 12))
    item = None
    for it in manifest:
        if it.get("name") == "serverlist_encrypt_url":
            item = it
            break
    if not item:
        raise RuntimeError("配置清单里没有节点表")
    url = item["filename"]
    if not url.startswith("http"):
        url = "%s/TaierAndroid/Config/%s" % (CDN, url)
    enc = http_text(url, 25)
    data = decrypt_serverlist(enc)
    # 备份旧表后写入
    try:
        old = open(NODES_FILE, "rb").read()
        open(NODES_FILE + ".bak", "wb").write(old)
    except OSError:
        pass
    with open(NODES_FILE, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=1)
    return load_nodes()


# ----------------------------------------------------------------------------
# 公网 IP / 归属地 / 节点匹配
# ----------------------------------------------------------------------------
def oper_of(isp: str) -> str:
    s = (isp or "").replace(" ", "")
    if "电信" in s:
        return "电信"
    if "联通" in s or "网通" in s:
        return "联通"
    if "移动" in s:
        return "移动"
    if "教育" in s or "CERNET" in s.upper():
        return "教育网"
    if "广电" in s:
        return "广电网"
    return ""


def _norm_province(s: str) -> str:
    s = (s or "").strip()
    for suf in ("维吾尔自治区", "回族自治区", "壮族自治区", "特别行政区", "自治区", "省"):
        if s.endswith(suf) and len(s) > len(suf):
            return s[:-len(suf)]
    if s.endswith("市") and s[:-1] in ("北京", "上海", "天津", "重庆"):
        return s[:-1]
    return s


def _parse_ip138_myip(html: str):
    """解析 https://2026.ip138.com/ 的“您的iP地址是：[x.x.x.x] 来自：中国 重庆 重庆 江津 移动”。"""
    m = re.search(r"您的iP地址是：\s*\[\s*(?:<a[^>]*>)?\s*(\d{1,3}(?:\.\d{1,3}){3})", html, re.S)
    if not m:
        m = re.search(r"ip=(\d{1,3}(?:\.\d{1,3}){3})&amp;action=2", html)
    if not m:
        return None
    ip = m.group(1)
    mm = re.search(r"来自：\s*([^<\r\n]+)", html)
    region = (mm.group(1).strip() if mm else "")
    toks = region.split()
    country = ""
    oper = ""
    if toks and ("中国" in toks[0] or toks[0] in ("香港", "台湾", "澳门")):
        country = toks.pop(0)
    if toks and any(k in toks[-1] for k in ("移动", "联通", "电信", "广电", "教育", "铁通", "鹏博士")):
        oper = toks.pop()
    province = _norm_province(toks[0]) if toks else ""
    city = _norm_province(toks[1]) if len(toks) > 1 else province
    district = toks[2] if len(toks) > 2 else ""
    return {"ip": ip, "country": country, "province": province, "city": city,
            "district": district, "isp": oper, "oper": oper_of(oper), "source": "ip138"}


def _parse_ip138_lookup(html: str):
    """解析 https://www.ip138.com/iplookup.php?ip=<ip>&action=2 的 ASN归属地 / 运营商。"""
    out = {}
    m = re.search(r"ASN归属地\s*</td>\s*<td>\s*(?:<span>)?\s*([^<\r\n]+)", html, re.S)
    if m:
        out["location"] = m.group(1).strip()
    m = re.search(r"运营商\s*</td>\s*<td>\s*(?:<span>)?\s*([^<\r\n]+)", html, re.S)
    if m:
        out["oper"] = m.group(1).strip()
    return out


def detect_ip_info():
    info = {"ip": "", "country": "", "province": "", "city": "", "district": "",
            "isp": "", "oper": "", "source": ""}

    # 1) ip138：2026.ip138.com 拿本机 IP + 归属地，iplookup.php 拿结构化归属地/运营商
    try:
        html = http_text("https://2026.ip138.com/", 6)
        info = _parse_ip138_myip(html) or info
        if info.get("ip"):
            try:
                lk = _parse_ip138_lookup(
                    http_text("https://www.ip138.com/iplookup.php?ip=%s&action=2" % info["ip"], 6))
                if lk.get("oper"):
                    info["isp"] = lk["oper"]
                    info["oper"] = oper_of(lk["oper"])
                if lk.get("location") and not info.get("province"):
                    toks = lk["location"].split()
                    if len(toks) >= 2:
                        info["province"] = _norm_province(toks[1])
                    if not info.get("city"):
                        info["city"] = info["province"]
                if lk.get("location") and not info.get("country"):
                    info["country"] = lk["location"].split()[0]
            except Exception:
                pass
            return info
    except Exception:
        pass

    # 2) 回退 ip-api.com
    try:
        t = http_text("http://ip-api.com/json/?lang=zh-CN", 5)
        v = json.loads(t)
        if v.get("query"):
            info = {
                "ip": v.get("query", ""), "country": v.get("country", ""),
                "province": _norm_province(v.get("regionName", "")), "city": v.get("city", ""),
                "district": "", "isp": v.get("isp", "") or v.get("org", ""),
                "oper": oper_of(v.get("isp", "") or v.get("org", "")), "source": "ip-api",
            }
            return info
    except Exception:
        pass
    # 3) 只拿 IP
    try:
        ip = http_text("https://api.ipify.org", 4).strip()
        if re.fullmatch(r"\d+\.\d+\.\d+\.\d+", ip):
            info["ip"] = ip
            info["source"] = "ipify"
    except Exception:
        pass
    return info


def match_servers(ip, province, city, oper):
    q = urllib.parse.urlencode({
        "ip": ip or "", "network": 5, "province": province or "", "city": city or "",
        "wifioper": oper or "", "mobileoperid": 0, "ipv6": 0,
        "model": "Android", "pkg": PKG,
    })
    txt = http_text("%s/dataServer/mobilematch_many.php?%s" % (BASE, q), 12)
    arr = json.loads(txt)
    if not isinstance(arr, list):
        return []
    return arr


# ----------------------------------------------------------------------------
# HTTP 原始连接辅助（节点服务是明文 HTTP/1.1，部分返回 chunked）
# ----------------------------------------------------------------------------
def host_header(host: str) -> str:
    return "[%s]" % host if ":" in host else host


def read_http_body(sock, max_wait=5.0):
    """读取一个短响应，返回 body 文本（支持 chunked）。"""
    sock.settimeout(max_wait)
    buf = b""
    deadline = time.monotonic() + max_wait
    while b"\r\n\r\n" not in buf and time.monotonic() < deadline:
        try:
            d = sock.recv(4096)
        except socket.timeout:
            break
        if not d:
            break
        buf += d
    if b"\r\n\r\n" not in buf:
        return buf.decode("utf-8", "replace")
    head, body = buf.split(b"\r\n\r\n", 1)
    chunked = b"transfer-encoding: chunked" in head.lower()
    if not chunked:
        return body.decode("utf-8", "replace")
    out = b""
    data = body
    while True:
        while b"\r\n" not in data:
            try:
                d = sock.recv(4096)
            except (socket.timeout, OSError):
                d = b""
            if not d:
                break
            data += d
        if b"\r\n" not in data:
            break
        line, rest = data.split(b"\r\n", 1)
        try:
            size = int(line.split(b";")[0].strip(), 16)
        except ValueError:
            break
        if size == 0:
            break
        while len(rest) < size + 2:
            try:
                d = sock.recv(4096)
            except (socket.timeout, OSError):
                d = b""
            if not d:
                break
            rest += d
        out += rest[:size]
        data = rest[size + 2:]
    return out.decode("utf-8", "replace")


def session_open(host, port, bandwidth=200, model="Android", timeout=4.0):
    t = int(time.time())
    tok = token(model, IMEI, t, bandwidth)
    path = ("/speed/dovalid?key=&flag=true&bandwidth=%d&model=%s&imei=%s&time=%d"
            "&app=%s&token=%s&pkg=%s") % (bandwidth, model, IMEI, t, APP_NAME, tok, PKG)
    s = socket.create_connection((host, int(port)), timeout=timeout)
    try:
        req = ("GET %s HTTP/1.1\r\nAccept: */*\r\nConnection: close\r\n"
               "User-Agent: %s\r\nHost: %s:%s\r\n\r\n") % (
                   path, UA_DL, host_header(host), port)
        s.sendall(req.encode())
        body = read_http_body(s).strip()
    finally:
        try:
            s.close()
        except OSError:
            pass
    if len(body) > 2 and body.startswith("1"):
        return body[2:].strip()
    raise RuntimeError("节点拒绝会话: %r" % body[:60])


def session_close(host, port, uuid):
    try:
        s = socket.create_connection((host, int(port)), timeout=3)
        req = ("POST /speed/dovalid?key=%s HTTP/1.1\r\nHost: %s:%s\r\n"
               "Connection: close\r\nContent-Length: 0\r\n\r\n") % (
                   uuid, host_header(host), port)
        s.sendall(req.encode())
        s.close()
    except Exception:
        pass


def dl_path(uuid):
    return "/speed/File(1G).dl?r=%d&key=%s" % (int(time.time()), uuid)


# ----------------------------------------------------------------------------
# 上下行传输引擎
# ----------------------------------------------------------------------------
RAND_BLOCK = os.urandom(64 * 1024)


class Transfer(object):
    def __init__(self, nthreads):
        self.counts = [0] * nthreads
        self.socks = []
        self.stop = False
        self.lock = threading.Lock()
        self.errors = 0
        self.threads = []

    def total(self):
        return sum(self.counts)

    def register(self, s):
        with self.lock:
            if self.stop:
                try:
                    s.close()
                except OSError:
                    pass
                return False
            self.socks.append(s)
            return True

    def shutdown(self):
        self.stop = True
        with self.lock:
            socks, self.socks = self.socks, []
        for s in socks:
            try:
                s.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass
            try:
                s.close()
            except OSError:
                pass

    def join(self, timeout=2.0):
        for t in self.threads:
            t.join(timeout)


def _dl_worker(tr, idx, host, port, path, ua):
    try:
        s = socket.create_connection((host, port), timeout=4)
        s.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
        s.settimeout(1.5)
        if not tr.register(s):
            return
        req = ("GET %s HTTP/1.1\r\nAccept: */*\r\nConnection: close\r\n"
               "User-Agent: %s\r\nHost: %s:%s\r\n\r\n") % (
                   path, ua, host_header(host), port)
        s.sendall(req.encode())
        n = 0
        buf = bytearray(256 * 1024)
        view = memoryview(buf)
        while not tr.stop:
            try:
                d = s.recv_into(buf)
            except socket.timeout:
                continue
            except OSError:
                break
            if d <= 0:
                break
            n += d
            tr.counts[idx] = n
    except Exception:
        tr.errors += 1


def _ul_worker(tr, idx, host, port, uuid, ua):
    try:
        s = socket.create_connection((host, port), timeout=4)
        s.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
        s.settimeout(2.0)
        if not tr.register(s):
            return
        head = ("POST /speed/doAnalsLoad.do HTTP/1.1\r\nConnection: close\r\n"
                "Cache-Control: no-cache\r\nCharset: UTF-8\r\nKey: %s\r\n"
                "Content-Type: multipart/form-data;boundary=00content0boundary00\r\n"
                "User-Agent: %s\r\nHost: %s:%s\r\nAccept-Encoding: gzip\r\n"
                "Content-Length: 900000000\r\n\r\n--00content0boundary00\r\n"
                "Content-Disposition: form-data; name=\"upload\";filename=\"SPEED_%d\"\r\n\r\n") % (
                    uuid, ua, host_header(host), port, int(time.time()))
        s.sendall(head.encode())
        n = 0
        while not tr.stop:
            try:
                s.sendall(RAND_BLOCK)
            except socket.timeout:
                continue
            except OSError:
                break
            n += len(RAND_BLOCK)
            tr.counts[idx] = n
    except Exception:
        tr.errors += 1


def publish():
    """把 TEST 的当前进度整理成前端快照（锁内拷贝）。"""
    with TEST_LOCK:
        return {
            "running": TEST["running"], "phase": TEST["phase"], "error": TEST["error"],
            "node": TEST["node"], "mode": TEST["mode"],
            "samples": TEST["samples"][-400:],
            "down": TEST["down"], "up": TEST["up"],
            "elapsed": TEST["elapsed"], "step": TEST["step"],
            "warmup_ms": TEST["warmup_ms"], "duration_ms": TEST["duration_ms"],
        }


def run_phase(tr, direction, on_sample, warmup_ms, duration_ms):
    """采样循环：250ms 采样，1s 真实时间滑动窗计算速率。"""
    start = time.monotonic()
    hist = []  # (t_sec, total_bytes)
    samples = []
    while True:
        time.sleep(0.25)
        if TEST_STOP.is_set():
            break
        t = time.monotonic() - start
        total = tr.total()
        hist.append((t, total))
        cutoff = t - 1.0
        base = hist[0]
        for (ht, hb) in reversed(hist):
            if ht <= cutoff:
                base = (ht, hb)
                break
        span = max(t - base[0], 0.2)
        mbps = (total - base[1]) * 8.0 / span / 1e6
        elapsed_ms = t * 1000.0
        preheat = elapsed_ms <= warmup_ms
        smp = {"i": len(samples) + 1, "t": int(elapsed_ms), "mbps": round(mbps, 2),
               "preheat": preheat, "dir": direction}
        samples.append(smp)
        on_sample(smp, int(elapsed_ms))
        if elapsed_ms >= warmup_ms + duration_ms:
            break
    tr.shutdown()
    tr.join()
    core = [s["mbps"] for s in samples if not s["preheat"]]
    if len(core) > 4:
        core = core[:-1]  # 去掉尾部半个窗口
    if not core:
        core = [s["mbps"] for s in samples] or [0.0]
    return {
        "avg": round(sum(core) / len(core), 2),
        "max": round(max(core), 2),
        "min": round(min(core), 2),
        "samples": [s["mbps"] for s in samples if not s["preheat"]],
        "total_bytes": tr.total(),
    }


def _set_step(text, phase=None):
    with TEST_LOCK:
        TEST["step"] = text
        if phase:
            TEST["phase"] = phase


def _run_speed_test(node, mode, threads_down, threads_up, warmup_ms, duration_ms,
                    bandwidth, model, on_sample):
    host, port = node["hostip"], int(node["port"])
    uuid = None
    started = time.monotonic()
    try:
        _set_step("正在向节点申请测速会话…", "connecting")
        uuid = session_open(host, port, bandwidth, model)
        with TEST_LOCK:
            TEST["session"] = uuid

        if mode in ("down", "both"):
            _set_step("下行测速中…", "down")
            tr = Transfer(threads_down)
            path = dl_path(uuid)
            for i in range(threads_down):
                t = threading.Thread(target=_dl_worker, args=(tr, i, host, port, path, UA_DL),
                                     daemon=True)
                tr.threads.append(t)
                t.start()
            down = run_phase(tr, "down", on_sample, warmup_ms, duration_ms)
            with TEST_LOCK:
                TEST["down"] = down
            time.sleep(0.3)

        if mode in ("up", "both") and not TEST_STOP.is_set():
            _set_step("上行测速中…", "up")
            tr = Transfer(threads_up)
            for i in range(threads_up):
                t = threading.Thread(target=_ul_worker, args=(tr, i, host, port, uuid, UA_UL),
                                     daemon=True)
                tr.threads.append(t)
                t.start()
            up = run_phase(tr, "up", on_sample, warmup_ms, duration_ms)
            with TEST_LOCK:
                TEST["up"] = up
            time.sleep(0.2)

        _set_step("正在结束会话…", "finishing")
        if uuid:
            session_close(host, port, uuid)
        with TEST_LOCK:
            TEST["running"] = False
            TEST["phase"] = "done"
            TEST["step"] = "测速完成"
            TEST["elapsed"] = round(time.monotonic() - started, 2)
    except Exception as e:
        with TEST_LOCK:
            TEST["running"] = False
            TEST["phase"] = "error"
            TEST["error"] = str(e)
            TEST["step"] = "测速失败"
            TEST["elapsed"] = round(time.monotonic() - started, 2)
        if uuid:
            session_close(host, port, uuid)


def start_speed_test(params):
    node = params["node"]
    mode = params.get("mode", "both")
    if mode not in ("down", "up", "both"):
        mode = "both"
    with TEST_LOCK:
        if TEST["running"]:
            return False, "已有测速正在进行"
        TEST.update({
            "running": True, "phase": "starting", "error": None, "node": node,
            "mode": mode, "samples": [], "down": None, "up": None,
            "started": time.monotonic(), "elapsed": 0.0,
            "warmup_ms": int(params.get("warmup_ms", 2000)),
            "duration_ms": int(params.get("duration_ms", 8000)),
            "step": "准备测速…", "threads_down": int(params.get("threads_down", 8)),
            "threads_up": int(params.get("threads_up", 4)),
            "session": None,
        })
    TEST_STOP.clear()

    def on_sample(smp, elapsed_ms):
        with TEST_LOCK:
            TEST["samples"].append(smp)
            TEST["elapsed"] = round(elapsed_ms / 1000.0, 2)

    def runner():
        _run_speed_test(
            node, mode, int(params.get("threads_down", 8)), int(params.get("threads_up", 4)),
            int(params.get("warmup_ms", 2000)), int(params.get("duration_ms", 8000)),
            int(params.get("bandwidth", 200)), params.get("model", "Android"), on_sample)

    th = threading.Thread(target=runner, daemon=True)
    th.start()
    return True, "ok"


def stop_speed_test():
    TEST_STOP.set()
    with TEST_LOCK:
        TEST["step"] = "正在停止…"
    return True


# ----------------------------------------------------------------------------
# 延迟批量探测（TCP 握手 RTT，与官方 MyPingHelper.do_tcpping 一致）
# ----------------------------------------------------------------------------
def tcp_rtt(host, port, count=2, timeout=1.5, gap=0.1):
    samples = []
    ok = 0
    try:
        addr = socket.getaddrinfo(host, int(port), socket.AF_UNSPEC, socket.SOCK_STREAM)[0]
    except Exception:
        return {"rtt": None, "min": None, "loss": 100.0}
    for i in range(max(1, count)):
        t0 = time.monotonic()
        try:
            s = socket.socket(addr[0], socket.SOCK_STREAM)
            s.settimeout(timeout)
            s.connect(addr[4])
            ms = (time.monotonic() - t0) * 1000.0
            s.close()
            samples.append(round(ms, 1))
            ok += 1
        except OSError:
            pass
        if i + 1 < count:
            time.sleep(gap)
    loss = 100.0 * (count - ok) / float(count) if count else 100.0
    if not samples:
        return {"rtt": None, "min": None, "loss": round(loss, 1)}
    return {"rtt": round(sum(samples) / len(samples), 1), "min": min(samples),
            "loss": round(loss, 1)}


def _ping_one(node_id, count, timeout):
    nodes = get_nodes()
    if node_id < 0 or node_id >= len(nodes):
        return node_id, None
    n = nodes[node_id]
    r = tcp_rtt(n["hostip"], n["port"], count, timeout)
    return node_id, r


def start_ping(ids, count=2, timeout=1.5):
    with PING_LOCK:
        if PING["running"]:
            return False, "延迟探测正在进行"
        PING.update({"running": True, "done": 0, "total": len(ids),
                     "results": {}, "started": time.time()})
    TEST_STOP.clear()

    def worker():
        try:
            with ThreadPoolExecutor(max_workers=64) as ex:
                futs = [ex.submit(_ping_one, i, count, timeout) for i in ids]
                for fu in futs:
                    try:
                        nid, r = fu.result()
                    except Exception:
                        continue
                    with PING_LOCK:
                        if r is not None:
                            PING["results"][str(nid)] = r
                        PING["done"] += 1
        finally:
            with PING_LOCK:
                PING["running"] = False

    threading.Thread(target=worker, daemon=True).start()
    return True, "ok"


# ----------------------------------------------------------------------------
# HTTP 服务
# ----------------------------------------------------------------------------
class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    server_version = "GlobalSpeedTestPC/1.0"

    def log_message(self, fmt, *args):
        pass

    def _send(self, code, body, ctype="application/json; charset=utf-8"):
        if not isinstance(body, (bytes, bytearray)):
            body = json.dumps(body, ensure_ascii=False).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        try:
            self.wfile.write(body)
        except (BrokenPipeError, ConnectionResetError):
            pass

    def _json_body(self):
        try:
            n = int(self.headers.get("Content-Length", "0") or 0)
            if n <= 0:
                return {}
            return json.loads(self.rfile.read(min(n, 1024 * 1024)).decode("utf-8"))
        except Exception:
            return {}

    def do_GET(self):
        parsed = urllib.parse.urlparse(self.path)
        path = parsed.path
        qs = urllib.parse.parse_qs(parsed.query)

        if path == "/api/nodes":
            nodes = get_nodes()
            return self._send(200, {"count": len(nodes), "nodes": nodes})
        if path == "/api/ipinfo":
            return self._send(200, detect_ip_info())
        if path == "/api/match":
            ip = (qs.get("ip") or [""])[0]
            prov = (qs.get("province") or [""])[0]
            city = (qs.get("city") or [""])[0]
            oper = (qs.get("oper") or [""])[0]
            try:
                cand = match_servers(ip, prov, city, oper)
            except Exception as e:
                return self._send(200, {"error": str(e), "candidates": []})
            nodes = get_nodes()
            index = {(n["hostip"], n["port"]): n["id"] for n in nodes}
            out = []
            for c in cand:
                key = (str(c.get("hostip", "")), str(c.get("port", "")))
                out.append({
                    "id": index.get(key), "hostip": key[0], "port": key[1],
                    "hostname": c.get("hostname", ""), "pname": c.get("pname", ""),
                    "city": c.get("city", ""), "hostid": c.get("hostid", ""),
                })
            return self._send(200, {"candidates": out})
        if path == "/api/ping/status":
            with PING_LOCK:
                return self._send(200, {
                    "running": PING["running"], "done": PING["done"],
                    "total": PING["total"], "results": PING["results"],
                })
        if path == "/api/test/status":
            return self._send(200, publish())
        if path == "/api/state":
            nodes = get_nodes()
            return self._send(200, {
                "nodes": len(nodes), "imei": IMEI, "version": "1.0.0",
                "port": PORT, "running": publish(),
            })
        if path in ("/", "/index.html"):
            return self._serve_file("index.html", "text/html; charset=utf-8")
        if path.startswith("/ui/"):
            return self._serve_file(path[4:])
        if path == "/favicon.ico":
            return self._send(204, b"", "image/x-icon")
        return self._send(404, {"error": "not found"})

    def do_POST(self):
        parsed = urllib.parse.urlparse(self.path)
        path = parsed.path
        body = self._json_body()

        if path == "/api/nodes/refresh":
            try:
                nodes = refresh_nodes()
                return self._send(200, {"ok": True, "count": len(nodes)})
            except Exception as e:
                return self._send(200, {"ok": False, "error": str(e)})
        if path == "/api/ping/start":
            ids = body.get("ids")
            if ids is None:
                ids = [n["id"] for n in get_nodes()]
            try:
                ids = [int(i) for i in ids]
            except Exception:
                return self._send(400, {"ok": False, "error": "ids 参数非法"})
            ok, msg = start_ping(ids, int(body.get("count", 2)), float(body.get("timeout", 1.5)))
            return self._send(200, {"ok": ok, "error": None if ok else msg})
        if path == "/api/test/start":
            nid = body.get("id")
            nodes = get_nodes()
            if nid is None:
                return self._send(400, {"ok": False, "error": "缺少节点 id"})
            nid = int(nid)
            if nid < 0 or nid >= len(nodes):
                return self._send(400, {"ok": False, "error": "节点不存在"})
            params = dict(body)
            params["node"] = nodes[nid]
            ok, msg = start_speed_test(params)
            return self._send(200, {"ok": ok, "error": None if ok else msg})
        if path == "/api/test/stop":
            stop_speed_test()
            return self._send(200, {"ok": True})
        return self._send(404, {"error": "not found"})

    def _serve_file(self, name, ctype=None):
        name = os.path.normpath(name).lstrip("/")
        if name.startswith("..") or "/../" in name:
            return self._send(403, {"error": "forbidden"})
        fp = os.path.join(UI_DIR, name)
        if not os.path.isfile(fp):
            return self._send(404, {"error": "not found"})
        if ctype is None:
            ext = os.path.splitext(fp)[1].lower()
            ctype = {".html": "text/html; charset=utf-8", ".js": "application/javascript; charset=utf-8",
                     ".css": "text/css; charset=utf-8", ".json": "application/json; charset=utf-8",
                     ".svg": "image/svg+xml", ".png": "image/png", ".ico": "image/x-icon"}.get(
                         ext, "application/octet-stream")
        try:
            data = open(fp, "rb").read()
        except OSError:
            return self._send(500, {"error": "read error"})
        return self._send(200, data, ctype)


class Server(socketserver.ThreadingMixIn, http.server.HTTPServer):
    daemon_threads = True
    allow_reuse_address = True


def main():
    load_nodes()
    port = PORT
    if len(sys.argv) > 1:
        try:
            port = int(sys.argv[1])
        except ValueError:
            pass
    srv = None
    for p in range(port, port + 20):
        try:
            srv = Server((HOST_BIND, p), Handler)
            port = p
            break
        except OSError:
            continue
    if srv is None:
        print("无法监听端口", port, file=sys.stderr)
        sys.exit(1)
    print("GNT_READY http://%s:%d/" % (HOST_BIND, port), flush=True)
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        pass


if __name__ == "__main__":
    main()
