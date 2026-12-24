package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const version = "1.0.0"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(0)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	var code int
	switch cmd {
	case "list":
		code = cmdList(args)
	case "ping":
		code = cmdPing(args)
	case "speed":
		code = cmdSpeed(args)
	case "ip":
		code = cmdIP(args)
	case "refresh":
		code = cmdRefresh(args)
	case "version", "-v", "--version":
		fmt.Printf("gnt-go %s (%s %s/%s)\n", version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
		code = 0
	case "-h", "--help", "help":
		usage()
		code = 0
	default:
		fmt.Fprintf(os.Stderr, "未知子命令: %s\n\n", cmd)
		usage()
		code = 2
	}
	os.Exit(code)
}

func usage() {
	fmt.Print(`全球网测 · 命令行版（Go）—— 中国信通院测速节点，非官方兼容实现

用法：
  gnt-go <子命令> [选项]

子命令：
  list      列出 / 筛选测速节点
  ping      批量探测节点 TCP 握手延迟并按延迟排序
  speed     对节点测速（下行 / 上行 / 双向）
  ip        显示本机出口 IP / 归属地 / 运营商（ip138）
  refresh   从官方拉取并解密最新节点表（写入 ./nodes.json）
  version   显示版本

公共筛选选项（list / ping / speed）：
  -p, --province 省     按省份筛选（如 上海 / 广东）
  -o, --oper 运营商     电信 / 移动 / 联通 / 教育网 / 广电网
  -s, --search 关键词   搜索节点名 / IP / 城市

示例：
  gnt-go list -p 上海
  gnt-go ping --all --top 10
  gnt-go ping --province 上海 --json
  gnt-go speed --id 0 --mode down --duration 5
  gnt-go speed --search 上海电信
  gnt-go speed --auto --json
  gnt-go speed -p 上海 -o 电信 --mode both
  gnt-go speed --auto --csv ~/gnt-history.csv
  gnt-go ip
  gnt-go refresh

各子命令帮助：gnt-go <子命令> -h
`)
}

// ---------------------------------------------------------------------------
// 公共工具
// ---------------------------------------------------------------------------
func eprint(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format, a...)
}

func progress(msg string) {
	if isTTY(os.Stderr) {
		fmt.Fprint(os.Stderr, "\r\x1b[K"+msg)
	}
}

func progressDone() {
	if isTTY(os.Stderr) {
		fmt.Fprint(os.Stderr, "\r\x1b[K")
	}
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	_ = enc.Encode(v)
}

type filterFlags struct {
	province, oper, search string
}

func (f *filterFlags) bind(fs *flag.FlagSet) {
	fs.StringVar(&f.province, "province", "", "按省份筛选")
	fs.StringVar(&f.province, "p", "", "按省份筛选（缩写）")
	fs.StringVar(&f.oper, "oper", "", "按运营商筛选")
	fs.StringVar(&f.oper, "o", "", "按运营商筛选（缩写）")
	fs.StringVar(&f.search, "search", "", "关键词搜索节点名 / IP / 城市")
	fs.StringVar(&f.search, "s", "", "关键词搜索（缩写）")
}

func parseFlagSet(name string, args []string) (*flag.FlagSet, int) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	err := fs.Parse(args)
	if err != nil {
		if err == flag.ErrHelp {
			return nil, 0
		}
		return nil, 2
	}
	return fs, -1
}

// newFS 创建 FlagSet；旗标注册完后再调用 doParse。
func newFS(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}

// doParse 返回 >=0 表示应当直接以该退出码结束（-h 或参数错误）；-1 表示解析成功。
func doParse(fs *flag.FlagSet, args []string) int {
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	return -1
}

func portOf(n Node) int {
	p, err := strconv.Atoi(n.Port)
	if err != nil || p <= 0 {
		return 65499
	}
	return p
}

func mustLoadNodes() ([]Node, int) {
	ns, err := loadNodes()
	if err != nil {
		eprint("加载节点表失败：%v\n", err)
		return nil, 1
	}
	return ns, -1
}

// ---------------------------------------------------------------------------
// list
// ---------------------------------------------------------------------------
func cmdList(args []string) int {
	fs := newFS("list")
	var ff filterFlags
	ff.bind(fs)
	jsonOut := fs.Bool("json", false, "输出 JSON")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法：gnt-go list [-p 省] [-o 运营商] [-s 关键词] [--json]")
		fs.PrintDefaults()
	}
	if code := doParse(fs, args); code >= 0 {
		return code
	}
	nodes, c := mustLoadNodes()
	if c >= 0 {
		return c
	}
	arr := filterNodes(nodes, ff.province, ff.oper, ff.search)
	if *jsonOut {
		printJSON(arr)
		return 0
	}
	if len(arr) == 0 {
		eprint("没有匹配的节点\n")
		return 2
	}
	fmt.Printf(" %5s  %-8s %-6s %-16s %-16s %s\n", "ID", "省份", "运营", "节点名", "IP", "端口")
	fmt.Println(" " + strings.Repeat("-", 72))
	for _, n := range arr {
		oper := n.Oper
		if oper == "" {
			oper = "-"
		}
		fmt.Printf(" %5d  %-8s %-6s %-16s %-16s %s\n", n.ID, n.Pname, oper, n.Hostname, n.HostIP, n.Port)
	}
	scope := "全部"
	if ff.province != "" || ff.oper != "" || ff.search != "" {
		scope = "筛选结果"
	}
	fmt.Printf("\n共 %d 个节点（%s）\n", len(arr), scope)
	return 0
}

// ---------------------------------------------------------------------------
// ping
// ---------------------------------------------------------------------------
type pingRow struct {
	ID       int      `json:"id"`
	Pname    string   `json:"pname"`
	Oper     string   `json:"oper"`
	Hostname string   `json:"hostname"`
	HostIP   string   `json:"hostip"`
	Port     string   `json:"port"`
	RTT      *float64 `json:"rtt"`
	Min      *float64 `json:"min"`
	Loss     float64  `json:"loss"`
}

func parseIDs(nodes []Node, text string) []int {
	var out []int
	text = strings.ReplaceAll(text, "，", ",")
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "-") {
			ab := strings.SplitN(part, "-", 2)
			a, e1 := strconv.Atoi(strings.TrimSpace(ab[0]))
			b, e2 := strconv.Atoi(strings.TrimSpace(ab[1]))
			if e1 != nil || e2 != nil {
				continue
			}
			for i := a; i <= b; i++ {
				if i >= 0 && i < len(nodes) {
					out = append(out, i)
				}
			}
		} else if i, err := strconv.Atoi(part); err == nil {
			if i >= 0 && i < len(nodes) {
				out = append(out, i)
			}
		}
	}
	return out
}

func cmdPing(args []string) int {
	fs := newFS("ping")
	var ff filterFlags
	ff.bind(fs)
	id := fs.Int("id", -1, "只探测指定 id 的节点")
	ids := fs.String("ids", "", "探测多个 id，如 0,1,2 或 10-20")
	all := fs.Bool("all", false, "显示全部结果（默认只显示前 --top 个）")
	top := fs.Int("top", 20, "显示前 N 个（默认 20）")
	count := fs.Int("count", 2, "每个节点探测次数（默认 2）")
	timeout := fs.Float64("timeout", 1.5, "单次超时秒数（默认 1.5）")
	jsonOut := fs.Bool("json", false, "输出 JSON")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法：gnt-go ping [-p 省] [-o 运营商] [-s 关键词] [--id N | --ids 0,1,2] [--top N] [--all] [--count N] [--timeout 秒] [--json]")
		fs.PrintDefaults()
	}
	if code := doParse(fs, args); code >= 0 {
		return code
	}
	nodes, c := mustLoadNodes()
	if c >= 0 {
		return c
	}

	var targets []Node
	if *ids != "" {
		for _, i := range parseIDs(nodes, *ids) {
			targets = append(targets, nodes[i])
		}
	} else if *id >= 0 {
		if *id >= len(nodes) {
			eprint("节点 id 超出范围（0..%d）\n", len(nodes)-1)
			return 2
		}
		targets = []Node{nodes[*id]}
	} else {
		targets = filterNodes(nodes, ff.province, ff.oper, ff.search)
	}
	if len(targets) == 0 {
		eprint("没有匹配的节点\n")
		return 2
	}

	total := len(targets)
	results := make([]PingResult, total)
	jobs := make(chan int)
	var wg sync.WaitGroup
	var done int64
	workers := 64
	if total < workers {
		workers = total
	}
	tck := time.Duration(*timeout * float64(time.Second))
	live := isTTY(os.Stderr) && !*jsonOut
	if live {
		progress(fmt.Sprintf("正在探测 %d 个节点（并发 %d，超时 %.1f s）…", total, workers, *timeout))
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				nd := targets[i]
				results[i] = tcpRTT(nd.HostIP, portOf(nd), *count, tck)
				d := atomic.AddInt64(&done, 1)
				if live {
					progress(fmt.Sprintf("探测延迟 %d/%d …", d, total))
				}
			}
		}()
	}
	for i := range targets {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	progressDone()

	rows := make([]pingRow, 0, total)
	for i, nd := range targets {
		r := results[i]
		rows = append(rows, pingRow{
			ID: nd.ID, Pname: nd.Pname, Oper: nd.Oper, Hostname: nd.Hostname,
			HostIP: nd.HostIP, Port: nd.Port, RTT: r.RTT, Min: r.Min, Loss: r.Loss,
		})
	}
	var online, offline []pingRow
	for _, r := range rows {
		if r.RTT != nil {
			online = append(online, r)
		} else {
			offline = append(offline, r)
		}
	}
	sort.SliceStable(online, func(i, j int) bool { return *online[i].RTT < *online[j].RTT })
	rowsSorted := append(online, offline...)

	if *jsonOut {
		printJSON(rowsSorted)
		if len(online) > 0 {
			return 0
		}
		return 1
	}

	show := rowsSorted
	if !*all {
		if *top < 1 {
			*top = 1
		}
		if len(show) > *top {
			show = show[:*top]
		}
	}
	fmt.Printf(" %5s  %-8s %-6s %-16s %-10s %-16s %s\n", "排名", "省份", "运营", "节点名", "延迟(ms)", "IP", "丢包")
	fmt.Println(" " + strings.Repeat("-", 78))
	for i, r := range show {
		rank := "-"
		rttTxt := "超时"
		if r.RTT != nil {
			rank = strconv.Itoa(i + 1)
			rttTxt = fmt.Sprintf("%.1f", *r.RTT)
		}
		oper := r.Oper
		if oper == "" {
			oper = "-"
		}
		fmt.Printf(" %5s  %-8s %-6s %-16s %-10s %-16s %.0f%%\n", rank, r.Pname, oper, r.Hostname, rttTxt, r.HostIP, r.Loss)
	}
	suffix := ""
	if !*all {
		suffix = "（--all 显示全部）"
	}
	fmt.Printf("\n在线 %d / %d，已显示 %d 个%s\n", len(online), total, len(show), suffix)
	if len(online) > 0 {
		return 0
	}
	return 1
}

// ---------------------------------------------------------------------------
// speed
// ---------------------------------------------------------------------------
type phaseJSON struct {
	Avg        float64   `json:"avg"`
	Max        float64   `json:"max"`
	Min        float64   `json:"min"`
	Samples    []float64 `json:"samples"`
	TotalBytes int64     `json:"total_bytes"`
}

type speedResult struct {
	Node        nodeJSON   `json:"node"`
	Mode        string     `json:"mode"`
	DurationS   float64    `json:"duration_s"`
	WarmupS     float64    `json:"warmup_s"`
	ThreadsDown int        `json:"threads_down"`
	ThreadsUp   int        `json:"threads_up"`
	OK          bool       `json:"ok"`
	Error       any        `json:"error"`
	Down        *phaseJSON `json:"down"`
	Up          *phaseJSON `json:"up"`
	ElapsedS    float64    `json:"elapsed_s"`
}

func phaseToJSON(p PhaseResult) *phaseJSON {
	if p.Samples == nil {
		p.Samples = []float64{}
	}
	return &phaseJSON{Avg: p.Avg, Max: p.Max, Min: p.Min, Samples: p.Samples, TotalBytes: p.TotalBytes}
}

func pickNode(nodes []Node, ff filterFlags, id int, ids string, auto bool) (Node, string, int) {
	if id >= 0 {
		if id >= len(nodes) {
			eprint("节点 id 超出范围（0..%d）\n", len(nodes)-1)
			return Node{}, "", 2
		}
		return nodes[id], fmt.Sprintf("指定 id=%d", id), 0
	}
	if ids != "" {
		for _, i := range parseIDs(nodes, ids) {
			return nodes[i], fmt.Sprintf("指定 id=%d", i), 0
		}
	}
	if auto {
		return autoNode(nodes)
	}
	if ff.search != "" {
		kw := strings.ToLower(strings.TrimSpace(ff.search))
		var cand []Node
		for _, n := range nodes {
			if strings.ToLower(n.Hostname) == kw {
				cand = append(cand, n)
			}
		}
		if len(cand) == 0 {
			for _, n := range nodes {
				hay := strings.ToLower(n.Hostname + " " + n.HostIP + " " + n.Pname + " " + n.Location)
				if strings.Contains(hay, kw) {
					cand = append(cand, n)
				}
			}
		}
		if len(cand) == 0 {
			eprint("没有匹配 “%s” 的节点\n", ff.search)
			return Node{}, "", 2
		}
		return cand[0], fmt.Sprintf("搜索 “%s”", ff.search), 0
	}
	if ff.province != "" || ff.oper != "" {
		cands := filterNodes(nodes, ff.province, ff.oper, "")
		if len(cands) == 0 {
			eprint("没有匹配筛选条件的节点\n")
			return Node{}, "", 2
		}
		if len(cands) == 1 {
			return cands[0], "筛选命中 1 个节点", 0
		}
		if isTTY(os.Stderr) {
			progress(fmt.Sprintf("筛选命中 %d 个节点，正在探测延迟选最低…", len(cands)))
		}
		rtts := make([]PingResult, len(cands))
		sem := make(chan struct{}, 32)
		var wg sync.WaitGroup
		for i := range cands {
			wg.Add(1)
			sem <- struct{}{}
			go func(i int) {
				defer wg.Done()
				defer func() { <-sem }()
				rtts[i] = tcpRTT(cands[i].HostIP, portOf(cands[i]), 1, 1200*time.Millisecond)
			}(i)
		}
		wg.Wait()
		progressDone()
		best := -1
		bestR := 0.0
		for i, r := range rtts {
			if r.RTT != nil && (best < 0 || *r.RTT < bestR) {
				best, bestR = i, *r.RTT
			}
		}
		if best >= 0 {
			return cands[best], fmt.Sprintf("筛选 + 最低延迟 %.1f ms", bestR), 0
		}
		return cands[0], "筛选命中（均超时，取第一个）", 0
	}
	eprint("请指定节点：--id N / --ids 0,1,2 / --search 关键词 / --auto / -p 省 -o 运营商\n")
	return Node{}, "", 2
}

func autoNode(nodes []Node) (Node, string, int) {
	if isTTY(os.Stderr) {
		progress("识别本机出口 IP 与归属地…")
	}
	info := detectIPInfo()
	progressDone()
	if info.IP == "" {
		eprint("无法识别本机公网 IP，请改用 --id 或 --search\n")
		return Node{}, "", 1
	}
	var parts []string
	for _, s := range []string{info.Country, info.Province, info.City, info.District, info.ISP} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	region := strings.Join(parts, " ")
	if region == "" {
		region = "-"
	}
	eprint("本机出口：%s  %s\n", info.IP, region)
	cands, err := matchServers(info.IP, info.Province, info.City, info.Oper, 12*time.Second)
	if err != nil {
		eprint("官方节点匹配接口失败：%v\n", err)
		return Node{}, "", 1
	}
	if len(cands) == 0 {
		eprint("官方未返回候选节点，请改用 --id 或 --search\n")
		return Node{}, "", 1
	}
	index := map[string]Node{}
	for _, n := range nodes {
		index[n.HostIP+"|"+n.Port] = n
	}
	var cnodes []Node
	for _, c := range cands {
		port := c.Port
		if port == "" {
			port = "65499"
		}
		key := c.HostIP + "|" + port
		if n, ok := index[key]; ok {
			cnodes = append(cnodes, n)
		} else if c.HostIP != "" {
			cnodes = append(cnodes, Node{
				ID: -1, HostID: c.HostID, HostIP: c.HostIP, Hostname: c.Hostname,
				Location: c.City, Oper: info.Oper, Pname: c.Pname, Port: port,
			})
		}
	}
	if len(cnodes) == 0 {
		eprint("候选节点无有效地址\n")
		return Node{}, "", 1
	}
	if isTTY(os.Stderr) {
		progress(fmt.Sprintf("探测 %d 个候选节点延迟…", len(cnodes)))
	}
	rtts := make([]PingResult, len(cnodes))
	var wg sync.WaitGroup
	for i := range cnodes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rtts[i] = tcpRTT(cnodes[i].HostIP, portOf(cnodes[i]), 1, 1200*time.Millisecond)
		}(i)
	}
	wg.Wait()
	progressDone()
	best := -1
	bestR := 0.0
	for i, r := range rtts {
		if r.RTT != nil && (best < 0 || *r.RTT < bestR) {
			best, bestR = i, *r.RTT
		}
	}
	if best < 0 {
		eprint("候选节点全部不可达，改用列表中手动指定节点\n")
		return Node{}, "", 1
	}
	return cnodes[best], fmt.Sprintf("自动匹配（出口 %s，延迟 %.1f ms）", info.IP, bestR), 0
}

func cmdSpeed(args []string) int {
	fs := newFS("speed")
	var ff filterFlags
	ff.bind(fs)
	id := fs.Int("id", -1, "节点 id（gnt-go list 查看）")
	ids := fs.String("ids", "", "节点 id 列表，取第一个")
	auto := fs.Bool("auto", false, "按本机出口 IP/归属地自动匹配并选延迟最低的节点")
	mode := fs.String("mode", "both", "测速模式：down / up / both")
	duration := fs.Float64("duration", 8.0, "每阶段正式时长秒（默认 8）")
	warmup := fs.Float64("warmup", 2.0, "预热秒数（默认 2）")
	threadsDown := fs.Int("threads-down", 8, "下行线程数（默认 8）")
	threadsUp := fs.Int("threads-up", 4, "上行线程数（默认 4）")
	bandwidth := fs.Int("bandwidth", 200, "会话声明带宽 Mbps（默认 200，仅声明用）")
	jsonOut := fs.Bool("json", false, "输出 JSON（进度写 stderr）")
	csvPath := fs.String("csv", "", "把结果追加到指定 CSV 文件")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法：gnt-go speed [--id N | --ids 0,1,2 | --search 关键词 | --auto | -p 省 -o 运营商]\n"+
			"                    [--mode down|up|both] [--duration 秒] [--warmup 秒]\n"+
			"                    [--threads-down N] [--threads-up N] [--json] [--csv 文件]")
		fs.PrintDefaults()
	}
	if code := doParse(fs, args); code >= 0 {
		return code
	}
	if *mode != "down" && *mode != "up" && *mode != "both" {
		eprint("--mode 只能是 down / up / both\n")
		return 2
	}
	nodes, c := mustLoadNodes()
	if c >= 0 {
		return c
	}
	node, why, c := pickNode(nodes, ff, *id, *ids, *auto)
	if c != 0 {
		return c
	}
	modeVal := *mode
	durationMs := int(math.Round(*duration * 1000))
	warmupMs := int(math.Round(*warmup * 1000))
	td, tu := *threadsDown, *threadsUp
	if td < 1 {
		td = 1
	}
	if tu < 1 {
		tu = 1
	}
	host, port := node.HostIP, portOf(node)
	live := !*jsonOut && isTTY(os.Stderr)

	if !*jsonOut {
		fmt.Printf("节点：%s  %s:%d  （%s）\n", node.Hostname, host, port, why)
		modeName := map[string]string{"down": "仅下行", "up": "仅上行", "both": "下行+上行"}[modeVal]
		fmt.Printf("模式：%s   时长：%.1f s（预热 %.1f s）   线程：下行 %d / 上行 %d\n",
			modeName, *duration, *warmup, td, tu)
	}

	tStart := time.Now()
	var interrupted atomic.Bool
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		interrupted.Store(true)
	}()

	res := speedResult{
		Node: nodeJSON{
			ID: node.ID, Hostname: node.Hostname, Pname: node.Pname,
			Oper: node.Oper, HostIP: host, Port: strconv.Itoa(port),
		},
		Mode: modeVal, DurationS: *duration, WarmupS: *warmup,
		ThreadsDown: td, ThreadsUp: tu,
	}

	var uuid string
	finish := func(errVal any, exitCode int) int {
		res.OK = errVal == nil
		res.Error = errVal
		res.ElapsedS = round2(time.Since(tStart).Seconds())
		if *jsonOut {
			printJSON(res)
		} else if errVal != nil {
			if msg, ok := errVal.(string); ok && msg == "interrupted" {
				eprint("\n已中断\n")
			} else {
				eprint("测速失败：%v\n", errVal)
			}
		}
		return exitCode
	}

	makePrinter := func(label string) func(Sample, int) {
		return func(smp Sample, elapsedMs int) {
			if !live {
				return
			}
			totalMs := warmupMs + durationMs
			frac := math.Min(1, float64(elapsedMs)/float64(totalMs))
			nb := int(frac * 20)
			bar := strings.Repeat("█", nb) + strings.Repeat("░", 20-nb)
			tag := "测速"
			if smp.Preheat {
				tag = "预热"
			}
			progress(fmt.Sprintf("%s [%s] %6.1f Mbps  %4.1f/%4.1fs  %s",
				label, bar, smp.Mbps, float64(elapsedMs)/1000, float64(totalMs)/1000, tag))
		}
	}

	if live {
		progress("正在向节点申请测速会话…")
	}
	var err error
	uuid, err = sessionOpen(host, port, *bandwidth, "Android", 4*time.Second)
	progressDone()
	if err != nil {
		return finish(err.Error(), 1)
	}
	if *jsonOut {
		eprint("会话已建立（%s），开始测速…\n", uuid)
	}

	if modeVal == "down" || modeVal == "both" {
		if !*jsonOut {
			fmt.Println("开始下行测速…")
		}
		d := runTransfer(host, port, false, uuid, td, warmupMs, durationMs, &interrupted, makePrinter("下行"))
		res.Down = phaseToJSON(d)
		if !*jsonOut {
			fmt.Printf("下行：平均 %.2f Mbps   峰值 %.2f Mbps   传输 %.1f MB\n", d.Avg, d.Max, float64(d.TotalBytes)/1e6)
		}
		if !interrupted.Load() {
			time.Sleep(300 * time.Millisecond)
		}
	}
	if modeVal == "up" || modeVal == "both" {
		if interrupted.Load() {
			goto done
		}
		if !*jsonOut {
			fmt.Println("开始上行测速…")
		}
		u := runTransfer(host, port, true, uuid, tu, warmupMs, durationMs, &interrupted, makePrinter("上行"))
		res.Up = phaseToJSON(u)
		if !*jsonOut {
			fmt.Printf("上行：平均 %.2f Mbps   峰值 %.2f Mbps   传输 %.1f MB\n", u.Avg, u.Max, float64(u.TotalBytes)/1e6)
		}
		if !interrupted.Load() {
			time.Sleep(200 * time.Millisecond)
		}
	}

done:
	if live {
		progress("正在结束会话…")
	}
	sessionClose(host, port, uuid)
	progressDone()
	if interrupted.Load() {
		return finish("interrupted", 130)
	}
	if *jsonOut {
		res.OK = true
		res.Error = nil
		res.ElapsedS = round2(time.Since(tStart).Seconds())
		printJSON(res)
		return 0
	}

	res.OK = true
	res.ElapsedS = round2(time.Since(tStart).Seconds())
	fmt.Println("\n========== 测速结果 ==========")
	fmt.Printf("节点  %s（%s %s） %s:%d\n", node.Hostname, node.Pname, node.Oper, host, port)
	if res.Down != nil {
		fmt.Printf("下行  平均 %.2f Mbps  峰值 %.2f Mbps\n", res.Down.Avg, res.Down.Max)
	}
	if res.Up != nil {
		fmt.Printf("上行  平均 %.2f Mbps  峰值 %.2f Mbps\n", res.Up.Avg, res.Up.Max)
	}
	fmt.Printf("耗时  %.1f s\n", res.ElapsedS)

	if *csvPath != "" {
		if err := appendSpeedCSV(*csvPath, node, host, port, modeVal, res); err != nil {
			eprint("写 CSV 失败：%v\n", err)
			return 1
		}
		fmt.Printf("结果已追加到 %s\n", *csvPath)
	}
	return 0
}

func appendSpeedCSV(path string, node Node, host string, port int, mode string, res speedResult) error {
	_, statErr := os.Stat(path)
	isNew := os.IsNotExist(statErr)
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if isNew {
		if _, err := f.WriteString("\ufeff"); err != nil {
			return err
		}
	}
	w := csv.NewWriter(f)
	if isNew {
		_ = w.Write([]string{"时间", "节点", "省份", "运营商", "IP", "端口", "模式",
			"下行平均Mbps", "下行峰值Mbps", "上行平均Mbps", "上行峰值Mbps", "耗时s"})
	}
	f2 := func(v float64) string { return fmt.Sprintf("%.2f", v) }
	downAvg, downMax, upAvg, upMax := "", "", "", ""
	if res.Down != nil {
		downAvg, downMax = f2(res.Down.Avg), f2(res.Down.Max)
	}
	if res.Up != nil {
		upAvg, upMax = f2(res.Up.Avg), f2(res.Up.Max)
	}
	_ = w.Write([]string{
		time.Now().Format("2006-01-02 15:04:05"), node.Hostname, node.Pname, node.Oper,
		host, strconv.Itoa(port), mode, downAvg, downMax, upAvg, upMax,
		fmt.Sprintf("%.2f", res.ElapsedS),
	})
	w.Flush()
	return w.Error()
}

// ---------------------------------------------------------------------------
// ip / refresh
// ---------------------------------------------------------------------------
func cmdIP(args []string) int {
	fs := newFS("ip")
	jsonOut := fs.Bool("json", false, "输出 JSON")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法：gnt-go ip [--json]")
		fs.PrintDefaults()
	}
	if code := doParse(fs, args); code >= 0 {
		return code
	}
	info := detectIPInfo()
	if info.IP == "" {
		eprint("无法识别公网 IP\n")
		return 1
	}
	if *jsonOut {
		printJSON(info)
		return 0
	}
	var loc []string
	for _, s := range []string{info.Country, info.Province, info.City, info.District} {
		if s != "" {
			loc = append(loc, s)
		}
	}
	isp := info.ISP
	if isp == "" {
		isp = "-"
	}
	src := info.Source
	if src == "" {
		src = "-"
	}
	fmt.Printf("IP       %s\n", info.IP)
	fmt.Printf("归属地   %s\n", strings.Join(loc, " "))
	fmt.Printf("运营商   %s\n", isp)
	fmt.Printf("来源     %s\n", src)
	return 0
}

func cmdRefresh(args []string) int {
	fs := newFS("refresh")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法：gnt-go refresh")
		fs.PrintDefaults()
	}
	if code := doParse(fs, args); code >= 0 {
		return code
	}
	if isTTY(os.Stderr) {
		progress("正在拉取官方节点表并解密…")
	}
	ns, err := refreshNodes()
	progressDone()
	if err != nil {
		eprint("刷新失败：%v\n", err)
		return 1
	}
	fmt.Printf("已更新节点表：%d 个节点（写入 ./nodes.json，旧表备份为 nodes.json.bak）\n", len(ns))
	return 0
}
