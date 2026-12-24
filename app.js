/* 全球网测 · 桌面版 前端逻辑 */
(() => {
  "use strict";

  const $ = (id) => document.getElementById(id);
  const api = async (path, body) => {
    const opt = body === undefined ? {} : {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    };
    const r = await fetch(path, opt);
    return r.json();
  };
  const fmt = (v, d = 2) => (v === null || v === undefined || Number.isNaN(v)) ? "--" : Number(v).toFixed(d);

  let NODES = [];
  let selectedId = null;
  let pingResults = {};
  let pingRunning = false;
  let testRunning = false;
  let testMode = "both";
  let samples = [];       // 当前测试的采样（含预热）
  let lastStatus = null;
  let ipInfo = null;

  // ------------------------------------------------------------------ 节点列表
  function filteredNodes() {
    const prov = $("fProvince").value;
    const oper = $("fOper").value;
    const kw = $("fSearch").value.trim().toLowerCase();
    let arr = NODES.filter((n) => {
      if (prov && n.pname !== prov) return false;
      if (oper && n.oper !== oper) return false;
      if (kw && !(n.hostname + " " + n.hostip + " " + n.location + " " + n.pname).toLowerCase().includes(kw)) return false;
      if ($("onlyAlive").checked) {
        const r = pingResults[n.id];
        if (!r || r.rtt === null) return false;
      }
      return true;
    });
    const sb = $("sortBy").value;
    if (sb === "ping" || sb === "ping-desc") {
      const mul = sb === "ping" ? 1 : -1;
      arr.sort((a, b) => {
        const ra = pingResults[a.id], rb = pingResults[b.id];
        const va = ra && ra.rtt !== null ? ra.rtt : 1e9;
        const vb = rb && rb.rtt !== null ? rb.rtt : 1e9;
        return (va - vb) * mul;
      });
    } else if (sb === "name") {
      arr.sort((a, b) => a.hostname.localeCompare(b.hostname, "zh-CN"));
    }
    return arr;
  }

  function pingClass(r) {
    if (!r || r.rtt === undefined) return pingRunning ? "busy" : "";
    if (r.rtt === null) return "bad";
    if (r.rtt < 30) return "good";
    if (r.rtt < 100) return "mid";
    return "bad";
  }
  function pingText(n) {
    const r = pingResults[n.id];
    if (!r || r.rtt === undefined) return pingRunning ? "…" : "--";
    if (r.rtt === null) return "超时";
    return r.rtt.toFixed(0) + " ms";
  }

  function renderList() {
    const arr = filteredNodes();
    $("nodeCount").textContent = arr.length + " / " + NODES.length;
    const frag = document.createDocumentFragment();
    for (const n of arr) {
      const row = document.createElement("div");
      row.className = "node-row" + (n.id === selectedId ? " selected" : "");
      row.dataset.id = n.id;
      const r = pingResults[n.id];
      row.innerHTML =
        '<div class="node-name">' + esc(n.hostname) + '<small>' + esc(n.hostip) + "</small></div>" +
        '<div class="node-oper">' + esc(n.oper || "-") + "</div>" +
        '<div class="node-ping ' + pingClass(r) + '">' + pingText(n) + "</div>";
      frag.appendChild(row);
    }
    const list = $("nodeList");
    list.innerHTML = "";
    list.appendChild(frag);
  }
  const esc = (s) => String(s == null ? "" : s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));

  function updateRowPing(nodeId) {
    const row = $("nodeList").querySelector('.node-row[data-id="' + nodeId + '"]');
    if (!row) return;
    const n = NODES[nodeId];
    const el = row.querySelector(".node-ping");
    el.className = "node-ping " + pingClass(pingResults[nodeId]);
    el.textContent = pingText(n);
  }

  function selectNode(id, scroll) {
    selectedId = id;
    const n = NODES[id];
    $("nodeBadge").textContent = n ? (n.hostname + " · " + n.hostip + ":" + n.port) : "未选择节点";
    $("nodeList").querySelectorAll(".node-row").forEach((r) => {
      r.classList.toggle("selected", Number(r.dataset.id) === id);
    });
    if (scroll) {
      const row = $("nodeList").querySelector('.node-row[data-id="' + id + '"]');
      if (row) row.scrollIntoView({ block: "nearest" });
    }
    const r = pingResults[id];
    $("pingVal").textContent = r && r.rtt !== undefined && r.rtt !== null ? r.rtt.toFixed(1) : "--";
    $("pingLoss").textContent = r && r.loss !== undefined ? r.loss : "--";
  }

  // ------------------------------------------------------------------ 过滤器
  function fillProvinces() {
    const set = [...new Set(NODES.map((n) => n.pname).filter(Boolean))];
    set.sort((a, b) => a.localeCompare(b, "zh-CN"));
    const sel = $("fProvince");
    for (const p of set) {
      const o = document.createElement("option");
      o.value = p; o.textContent = p;
      sel.appendChild(o);
    }
  }

  // ------------------------------------------------------------------ 延迟探测
  async function startPing(ids) {
    if (pingRunning) return;
    if (!ids || !ids.length) { headerMsg("没有可探测的节点"); return; }
    pingRunning = true;
    // 标记为探测中
    for (const id of ids) pingResults[id] = { rtt: undefined, loss: undefined };
    try { renderList(); } catch (e) { console.error(e); }
    let r;
    try {
      r = await api("/api/ping/start", { ids, count: 2, timeout: 1.5 });
    } catch (e) {
      pingRunning = false; renderList(); headerMsg("延迟探测请求失败"); return;
    }
    if (!r.ok) { pingRunning = false; renderList(); headerMsg(r.error || "延迟探测启动失败"); return; }
    pollPing();
  }
  async function pollPing() {
    const st = await api("/api/ping/status");
    for (const k of Object.keys(st.results || {})) pingResults[Number(k)] = st.results[k];
    // 更新可见行的显示
    $("nodeList").querySelectorAll(".node-row").forEach((row) => {
      const id = Number(row.dataset.id);
      const el = row.querySelector(".node-ping");
      el.className = "node-ping " + pingClass(pingResults[id]);
      el.textContent = pingText(NODES[id]);
    });
    if (selectedId !== null) selectNode(selectedId, false);
    if (st.running) {
      $("stepText").textContent = "正在探测节点延迟… " + st.done + " / " + st.total;
      setTimeout(pollPing, 350);
    } else {
      pingRunning = false;
      $("stepText").textContent = "延迟探测完成";
      if ($("sortBy").value !== "default") renderList();
      renderList();
    }
  }

  function headerMsg(msg) {
    $("stepText").textContent = msg;
  }

  // ------------------------------------------------------------------ 推荐 / 匹配节点
  async function matchNodes() {
    const info = ipInfo || await api("/api/ipinfo");
    ipInfo = info;
    if (!info.ip) { headerMsg("无法获取公网 IP，请在列表中手动选择节点"); return; }
    const q = new URLSearchParams({
      ip: info.ip, province: info.province || "", city: info.city || "", oper: info.oper || "",
    });
    headerMsg("正在按出口 IP / 归属地匹配官方推荐节点…");
    const r = await api("/api/match?" + q.toString());
    if (r.error) { headerMsg("节点匹配失败：" + r.error); return; }
    const ids = (r.candidates || []).map((c) => c.id).filter((x) => x !== null && x !== undefined);
    if (!ids.length) { headerMsg("官方未返回匹配节点，可在列表中手动选择"); return; }
    headerMsg("已匹配 " + ids.length + " 个推荐节点，正在探测延迟…");
    // 清空筛选以免推荐节点被过滤掉
    $("fProvince").value = ""; $("fOper").value = ""; $("fSearch").value = "";
    renderList();
    selectNode(ids[0], true);
    startPing(ids);
  }

  // ------------------------------------------------------------------ 测速
  async function startTest() {
    if (testRunning) return;
    if (selectedId === null) { headerMsg("请先在左侧选择一个测速节点"); return; }
    const body = {
      id: selectedId, mode: testMode,
      warmup_ms: 2000,
      duration_ms: Number($("setDuration").value),
      threads_down: Number($("setTd").value),
      threads_up: Number($("setTu").value),
      bandwidth: 200, model: "Android",
    };
    // 重置界面
    samples = [];
    resetStats();
    $("btnStart").disabled = true;
    $("btnStop").disabled = false;
    setPhase("running", "测速中");
    const r = await api("/api/test/start", body);
    if (!r.ok) {
      $("btnStart").disabled = false; $("btnStop").disabled = true;
      setPhase("err", "启动失败");
      headerMsg(r.error || "测速启动失败");
      return;
    }
    testRunning = true;
    gaugePhase = body.mode === "up" ? "上行" : (body.mode === "down" ? "下行" : "下行");
    pollTest();
  }

  async function stopTest() {
    if (!testRunning) return;
    $("btnStop").disabled = true;
    await api("/api/test/stop", {});
    headerMsg("正在停止…");
  }

  let pollTimer = null;
  async function pollTest() {
    clearTimeout(pollTimer);
    let st;
    try { st = await api("/api/test/status"); } catch (e) { pollTimer = setTimeout(pollTest, 600); return; }
    lastStatus = st;
    samples = st.samples || [];

    // 状态栏
    if (st.phase === "down") { gaugePhase = "下行"; setPhase("running", "下行测速中"); }
    else if (st.phase === "up") { gaugePhase = "上行"; setPhase("running", "上行测速中"); }
    else if (st.phase === "connecting" || st.phase === "starting") setPhase("running", "建立会话");
    else if (st.phase === "finishing") setPhase("running", "收尾");
    else if (st.phase === "done") setPhase("done", "已完成");
    else if (st.phase === "error") setPhase("err", "失败");
    if (st.step) $("stepText").textContent = st.step + (st.node ? "　→　" + st.node.hostname : "");

    // 卡片
    if (st.down) {
      $("downAvg").textContent = fmt(st.down.avg, 1);
      $("downMax").textContent = fmt(st.down.max, 1);
    }
    if (st.up) {
      $("upAvg").textContent = fmt(st.up.avg, 1);
      $("upMax").textContent = fmt(st.up.max, 1);
    }

    // 当前速率（最后一个采样，平滑）
    if (st.running && samples.length) {
      const last = samples[samples.length - 1];
      gaugeTarget = last.mbps || 0;
    }

    drawChart();
    if (st.running) {
      pollTimer = setTimeout(pollTest, 220);
    } else {
      testRunning = false;
      clearTimeout(pollTimer);
      $("btnStart").disabled = false;
      $("btnStop").disabled = true;
      if (st.phase === "done") {
        if (st.mode !== "up" && st.down) gaugeTarget = st.down.avg;
        else if (st.up) gaugeTarget = st.up.avg;
        else gaugeTarget = 0;
        const parts = [];
        if (st.down) parts.push("下行 " + fmt(st.down.avg, 1) + " Mbps");
        if (st.up) parts.push("上行 " + fmt(st.up.avg, 1) + " Mbps");
        $("stepText").textContent = "测速完成：" + parts.join(" / ") + "　→　" + (st.node ? st.node.hostname : "");
      } else if (st.phase === "error") {
        gaugeTarget = 0;
        headerMsg("测速失败：" + (st.error || "未知错误"));
      } else {
        gaugeTarget = 0;
      }
    }
  }

  function resetStats() {
    $("downAvg").textContent = "--"; $("downMax").textContent = "--";
    $("upAvg").textContent = "--"; $("upMax").textContent = "--";
    gaugeTarget = 0;
    drawChart();
  }

  function setPhase(kind, text) {
    const p = $("phasePill");
    p.className = "pill" + (kind === "running" ? " run" : kind === "done" ? " done" : kind === "err" ? " err" : "");
    p.textContent = text;
  }

  // ------------------------------------------------------------------ 仪表盘绘制
  const gauge = $("gauge");
  const gctx = gauge.getContext("2d");
  let gaugeValue = 0;
  let gaugeTarget = 0;
  let gaugePhase = "下行";
  let gaugeMaxScale = 1000;
  const TICKS = [0, 10, 50, 100, 200, 500, 1000, 2000, 5000, 10000];

  function gaugePos(v) {
    // 非线性刻度：开平方，小速率也能看清
    const m = gaugeMaxScale;
    return Math.sqrt(Math.max(0, Math.min(v, m)) / m);
  }
  function niceScale(v) {
    let s = 1000;
    while (v > s * 0.92) s *= 2;
    return s;
  }

  function drawGauge() {
    const W = gauge.width, H = gauge.height;
    const cx = W / 2, cy = 186, R = 140;
    const a0 = Math.PI * 0.75, a1 = Math.PI * 2.25; // 270°
    gctx.clearRect(0, 0, W, H);

    // 目标刻度自适应
    if (gaugeTarget > gaugeMaxScale * 0.92) gaugeMaxScale = niceScale(gaugeTarget);
    else if (gaugeMaxScale > 1000 && gaugeTarget < gaugeMaxScale * 0.35) gaugeMaxScale = Math.max(1000, gaugeMaxScale / 2);

    // 背景弧
    gctx.lineCap = "round";
    gctx.lineWidth = 16;
    gctx.strokeStyle = "#172742";
    gctx.beginPath();
    gctx.arc(cx, cy, R, a0, a1);
    gctx.stroke();

    // 刻度
    const ticks = TICKS.filter((t) => t <= gaugeMaxScale);
    gctx.font = "600 11px system-ui, sans-serif";
    gctx.textAlign = "center";
    gctx.textBaseline = "middle";
    for (const t of ticks) {
      const ang = a0 + (a1 - a0) * gaugePos(t);
      const c = Math.cos(ang), s = Math.sin(ang);
      gctx.strokeStyle = "#2a3d5c";
      gctx.lineWidth = 2;
      gctx.beginPath();
      gctx.moveTo(cx + c * (R + 13), cy + s * (R + 13));
      gctx.lineTo(cx + c * (R + 19), cy + s * (R + 19));
      gctx.stroke();
      gctx.fillStyle = "#7186a6";
      const lr = R + 33;
      gctx.fillText(String(t), cx + c * lr, cy + s * lr);
    }

    // 数值弧（渐变色）
    const frac = gaugePos(gaugeValue);
    if (frac > 0.001) {
      const grad = gctx.createLinearGradient(cx - R, cy, cx + R, cy);
      grad.addColorStop(0, gaugePhase === "上行" ? "#8b5cf6" : "#22d3ee");
      grad.addColorStop(0.55, gaugePhase === "上行" ? "#a78bfa" : "#2dd4bf");
      grad.addColorStop(1, "#fbbf24");
      gctx.strokeStyle = grad;
      gctx.lineWidth = 16;
      gctx.shadowColor = gaugePhase === "上行" ? "rgba(167,139,250,.55)" : "rgba(34,211,238,.55)";
      gctx.shadowBlur = 16;
      gctx.beginPath();
      gctx.arc(cx, cy, R, a0, a0 + (a1 - a0) * frac);
      gctx.stroke();
      gctx.shadowBlur = 0;
    }

    // 指针
    const ang = a0 + (a1 - a0) * frac;
    const c = Math.cos(ang), s = Math.sin(ang);
    gctx.strokeStyle = "#e6eefc";
    gctx.lineWidth = 3;
    gctx.beginPath();
    gctx.moveTo(cx + c * (R - 34), cy + s * (R - 34));
    gctx.lineTo(cx + c * (R - 4), cy + s * (R - 4));
    gctx.stroke();
    gctx.fillStyle = "#e6eefc";
    gctx.beginPath();
    gctx.arc(cx + c * (R - 4), cy + s * (R - 4), 4.5, 0, Math.PI * 2);
    gctx.fill();
    gctx.fillStyle = "#0e1a2f";
    gctx.beginPath();
    gctx.arc(cx, cy, 7, 0, Math.PI * 2);
    gctx.fill();
    gctx.strokeStyle = "#2a3d5c";
    gctx.lineWidth = 2;
    gctx.stroke();

    $("gaugeValue").textContent = gaugeValue > 0.05 ? gaugeValue.toFixed(1) : (testRunning ? "0.0" : "--");
    $("gaugePhase").textContent = gaugePhase;
  }

  function gaugeLoop() {
    gaugeValue += (gaugeTarget - gaugeValue) * 0.16;
    if (Math.abs(gaugeTarget - gaugeValue) < 0.05) gaugeValue = gaugeTarget;
    drawGauge();
    requestAnimationFrame(gaugeLoop);
  }

  // ------------------------------------------------------------------ 曲线绘制
  const chart = $("chart");
  const cctx = chart.getContext("2d");
  function sizeChart() {
    const dpr = window.devicePixelRatio || 1;
    const rect = chart.getBoundingClientRect();
    const w = Math.max(200, Math.floor(rect.width));
    const h = Math.max(80, Math.floor(rect.height));
    if (chart.width !== w * dpr || chart.height !== h * dpr) {
      chart.width = w * dpr; chart.height = h * dpr;
    }
    cctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    return { w, h };
  }

  function drawChart() {
    const { w, h } = sizeChart();
    cctx.clearRect(0, 0, w, h);
    const padL = 46, padR = 12, padT = 8, padB = 20;
    const iw = w - padL - padR, ih = h - padT - padB;

    // 把各阶段（下行/上行）的采样拼到同一条绝对时间轴上
    let off = 0, lastAbs = 0, prevDir = null;
    const pts = samples.map((s) => {
      if (prevDir !== null && s.dir !== prevDir) off = lastAbs;
      prevDir = s.dir;
      const at = off + (s.t || 0);
      lastAbs = at;
      return Object.assign({}, s, { at });
    });
    const down = pts.filter((s) => s.dir === "down");
    const up = pts.filter((s) => s.dir === "up");
    const all = pts;
    const maxVal = Math.max(10, ...all.map((s) => s.mbps || 0));
    let ymax = Math.pow(10, Math.floor(Math.log10(maxVal)));
    while (ymax < maxVal * 1.12) ymax += Math.pow(10, Math.floor(Math.log10(maxVal))) / 2;
    ymax = Math.ceil(ymax / (ymax / 5)) * (ymax / 5);

    // 网格与 Y 轴
    cctx.font = "11px system-ui, sans-serif";
    cctx.textAlign = "right";
    cctx.textBaseline = "middle";
    cctx.lineWidth = 1;
    for (let i = 0; i <= 4; i++) {
      const y = padT + ih - (ih * i / 4);
      cctx.strokeStyle = "rgba(35, 54, 84, .75)";
      cctx.beginPath();
      cctx.moveTo(padL, y); cctx.lineTo(w - padR, y); cctx.stroke();
      cctx.fillStyle = "#7186a6";
      cctx.fillText(fmt(ymax * i / 4, ymax < 20 ? 1 : 0), padL - 7, y);
    }
    // X 轴时间刻度
    cctx.textAlign = "center"; cctx.textBaseline = "top";
    if (all.length) {
      const totalT = all[all.length - 1].at || 1;
      const stepT = totalT > 20000 ? 5000 : (totalT > 10000 ? 2000 : 1000);
      for (let t = 0; t <= totalT; t += stepT) {
        const x = padL + iw * (t / totalT);
        cctx.fillStyle = "#7186a6";
        cctx.fillText((t / 1000).toFixed(0) + "s", x, padT + ih + 6);
      }
    }

    const maxT = all.length ? Math.max(all[all.length - 1].at || 1, 1) : 1;
    const X = (t) => padL + iw * (Math.min(t, maxT) / maxT);
    const Y = (v) => padT + ih - ih * Math.min(v, ymax) / ymax;

    function series(arr, color) {
      if (!arr.length) return;
      // 预热段（灰）与实际段（彩色）
      const warm = arr.filter((s) => s.preheat);
      const real = arr.filter((s) => !s.preheat);
      const path = (a) => {
        cctx.beginPath();
        a.forEach((s, i) => {
          const x = X(s.at), y = Y(s.mbps);
          if (i === 0) cctx.moveTo(x, y); else cctx.lineTo(x, y);
        });
      };
      if (warm.length) {
        path(warm);
        cctx.strokeStyle = "#475569";
        cctx.lineWidth = 1.4;
        cctx.setLineDash([4, 4]);
        cctx.stroke();
        cctx.setLineDash([]);
      }
      if (real.length) {
        // 面积
        const grad = cctx.createLinearGradient(0, padT, 0, padT + ih);
        grad.addColorStop(0, color + "44");
        grad.addColorStop(1, color + "00");
        path(real);
        const last = real[real.length - 1];
        const first = real[0];
        cctx.lineTo(X(last.at), padT + ih);
        cctx.lineTo(X(first.at), padT + ih);
        cctx.closePath();
        cctx.fillStyle = grad;
        cctx.fill();
        // 线
        path(real);
        cctx.strokeStyle = color;
        cctx.lineWidth = 2;
        cctx.lineJoin = "round";
        cctx.stroke();
        // 末端点
        cctx.fillStyle = color;
        cctx.beginPath();
        cctx.arc(X(last.at), Y(last.mbps), 3, 0, Math.PI * 2);
        cctx.fill();
      }
    }
    series(down, "#22d3ee");
    series(up, "#a78bfa");
  }

  // ------------------------------------------------------------------ 初始化
  async function init() {
    bindEvents();
    gaugeLoop();
    try {
      const r = await api("/api/nodes");
      NODES = r.nodes || [];
      fillProvinces();
      // 默认选第一个
      renderList();
      if (NODES.length) selectNode(NODES[0].id, false);
      $("stepText").textContent = "已加载 " + NODES.length + " 个测速节点，选择节点后开始测速";
    } catch (e) {
      headerMsg("节点加载失败：" + e);
    }
    // 如果服务端已有进行中的测速（例如页面刷新后），自动接上状态
    try {
      const st = await api("/api/test/status");
      if (st.running) {
        testRunning = true;
        $("btnStart").disabled = true;
        $("btnStop").disabled = false;
        samples = st.samples || [];
        gaugePhase = st.phase === "up" ? "上行" : "下行";
        if (st.node) selectNode(st.node.id, true);
        pollTest();
      } else {
        drawChart();
      }
    } catch (e) { drawChart(); }
    try {
      ipInfo = await api("/api/ipinfo");
      if (ipInfo.ip) {
        $("ipText").textContent = ipInfo.ip;
        const parts = [];
        for (const s of [ipInfo.country, ipInfo.province, ipInfo.city, ipInfo.district, ipInfo.isp]) {
          if (s && parts[parts.length - 1] !== s) parts.push(s);
        }
        $("ispText").textContent = parts.join(" · ");
      } else {
        $("ipText").textContent = "未识别到公网 IP";
      }
    } catch (e) { $("ipText").textContent = "出口 IP 识别失败"; }
    window.addEventListener("resize", drawChart);
  }

  function bindEvents() {
    $("nodeList").addEventListener("click", (e) => {
      const row = e.target.closest(".node-row");
      if (!row) return;
      selectNode(Number(row.dataset.id), false);
    });
    $("fProvince").addEventListener("change", renderList);
    $("fOper").addEventListener("change", renderList);
    $("fSearch").addEventListener("input", renderList);
    $("onlyAlive").addEventListener("change", renderList);
    $("sortBy").addEventListener("change", renderList);

    $("btnPing").addEventListener("click", () => {
      // 探测当前筛选出的节点；未筛选且数量过多时只取前 120 个 + 提醒
      let arr = filteredNodes();
      if (!arr.length) { headerMsg("当前筛选结果为空"); return; }
      if (arr.length > 200 && !confirm("当前筛选有 " + arr.length + " 个节点，批量探测约需 " + Math.ceil(arr.length / 64 * 1.5) + " 秒，继续？")) return;
      startPing(arr.map((n) => n.id));
    });
    $("btnMatch").addEventListener("click", matchNodes);

    document.querySelectorAll(".mode").forEach((b) => {
      b.addEventListener("click", () => {
        if (testRunning) return;
        document.querySelectorAll(".mode").forEach((x) => x.classList.remove("active"));
        b.classList.add("active");
        testMode = b.dataset.mode;
        gaugePhase = testMode === "up" ? "上行" : "下行";
      });
    });
    $("btnStart").addEventListener("click", startTest);
    $("btnStop").addEventListener("click", stopTest);

    $("btnRefresh").addEventListener("click", async () => {
      const msg = $("refreshMsg");
      msg.textContent = "正在拉取官方节点表…";
      const r = await api("/api/nodes/refresh", {});
      if (r.ok) {
        msg.textContent = "已更新：" + r.count + " 个节点";
        const nr = await api("/api/nodes");
        NODES = nr.nodes || NODES;
        selectedId = null;
        pingResults = {};
        fillProvinces();
        renderList();
        if (NODES.length) selectNode(NODES[0].id, false);
      } else {
        msg.textContent = "刷新失败：" + (r.error || "未知错误");
      }
    });
    document.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && !testRunning) startTest();
    });
  }

  init();
})();
