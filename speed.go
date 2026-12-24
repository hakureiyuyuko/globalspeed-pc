package main

import (
	"crypto/rand"
	"fmt"
	"math"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// ---------------------------------------------------------------------------
// TCP 握手 RTT（对应官方 MyPingHelper.do_tcpping）
// ---------------------------------------------------------------------------
type PingResult struct {
	RTT  *float64 `json:"rtt"`
	Min  *float64 `json:"min"`
	Loss float64  `json:"loss"`
}

func tcpRTT(host string, port int, count int, timeout time.Duration) PingResult {
	if count < 1 {
		count = 1
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	var samples []float64
	for i := 0; i < count; i++ {
		start := time.Now()
		conn, err := net.DialTimeout("tcp", addr, timeout)
		if err == nil {
			ms := float64(time.Since(start).Microseconds()) / 1000.0
			samples = append(samples, round1(ms))
			conn.Close()
		}
		if i+1 < count {
			time.Sleep(100 * time.Millisecond)
		}
	}
	loss := 100.0 * float64(count-len(samples)) / float64(count)
	if len(samples) == 0 {
		return PingResult{Loss: round1(loss)}
	}
	sum := 0.0
	minv := samples[0]
	for _, v := range samples {
		sum += v
		if v < minv {
			minv = v
		}
	}
	avg := round1(sum / float64(len(samples)))
	return PingResult{RTT: &avg, Min: &minv, Loss: round1(loss)}
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

// ---------------------------------------------------------------------------
// 传输引擎：多线程下行 GET / 上行 POST 随机流
// ---------------------------------------------------------------------------
var randBlock = func() []byte {
	b := make([]byte, 64*1024)
	rand.Read(b)
	return b
}()

type transfer struct {
	counts []int64
	conns  map[net.Conn]struct{}
	mu     sync.Mutex
	stop   atomic.Bool
	wg     sync.WaitGroup
}

func newTransfer(n int) *transfer {
	return &transfer{counts: make([]int64, n), conns: make(map[net.Conn]struct{})}
}

func (t *transfer) register(c net.Conn) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stop.Load() {
		c.Close()
		return false
	}
	t.conns[c] = struct{}{}
	return true
}

func (t *transfer) total() int64 {
	var s int64
	for i := range t.counts {
		s += atomic.LoadInt64(&t.counts[i])
	}
	return s
}

func (t *transfer) shutdown() {
	t.stop.Store(true)
	t.mu.Lock()
	conns := make([]net.Conn, 0, len(t.conns))
	for c := range t.conns {
		conns = append(conns, c)
	}
	t.conns = map[net.Conn]struct{}{}
	t.mu.Unlock()
	for _, c := range conns {
		c.Close()
	}
}

func dlWorker(tr *transfer, idx int, host string, port int, path, ua string) {
	defer tr.wg.Done()
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", addr, 4*time.Second)
	if err != nil {
		return
	}
	if !tr.register(conn) {
		return
	}
	defer conn.Close()
	req := fmt.Sprintf("GET %s HTTP/1.1\r\nAccept: */*\r\nConnection: close\r\nUser-Agent: %s\r\nHost: %s:%d\r\n\r\n",
		path, ua, hostHeader(host), port)
	if _, err := conn.Write([]byte(req)); err != nil {
		return
	}
	var n int64
	buf := make([]byte, 256*1024)
	for !tr.stop.Load() {
		m, err := conn.Read(buf)
		if m > 0 {
			n += int64(m)
			atomic.StoreInt64(&tr.counts[idx], n)
		}
		if err != nil {
			break
		}
	}
}

func ulWorker(tr *transfer, idx int, host string, port int, uuid, ua string) {
	defer tr.wg.Done()
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", addr, 4*time.Second)
	if err != nil {
		return
	}
	if !tr.register(conn) {
		return
	}
	defer conn.Close()
	if tc, ok := conn.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
	}
	head := fmt.Sprintf("POST /speed/doAnalsLoad.do HTTP/1.1\r\nConnection: close\r\n"+
		"Cache-Control: no-cache\r\nCharset: UTF-8\r\nKey: %s\r\n"+
		"Content-Type: multipart/form-data;boundary=00content0boundary00\r\n"+
		"User-Agent: %s\r\nHost: %s:%d\r\nAccept-Encoding: gzip\r\n"+
		"Content-Length: 900000000\r\n\r\n--00content0boundary00\r\n"+
		"Content-Disposition: form-data; name=\"upload\";filename=\"SPEED_%d\"\r\n\r\n",
		uuid, ua, hostHeader(host), port, time.Now().Unix())
	if _, err := conn.Write([]byte(head)); err != nil {
		return
	}
	var n int64
	for !tr.stop.Load() {
		if _, err := conn.Write(randBlock); err != nil {
			break
		}
		n += int64(len(randBlock))
		atomic.StoreInt64(&tr.counts[idx], n)
	}
}

type Sample struct {
	Index   int     `json:"i"`
	T       int     `json:"t"` // 相对本阶段起点毫秒
	Mbps    float64 `json:"mbps"`
	Preheat bool    `json:"preheat"`
	Dir     string  `json:"dir"`
}

type PhaseResult struct {
	Avg        float64
	Max        float64
	Min        float64
	Samples    []float64
	TotalBytes int64
}

// runPhase：250ms 采样，1s 真实时间滑动窗口；前 warmup 不计入统计，尾部半个窗口丢弃。
func runPhase(tr *transfer, direction string, warmupMs, durationMs int,
	interrupted *atomic.Bool, onSample func(Sample, int)) PhaseResult {

	start := time.Now()
	type histPt struct {
		t     float64
		total int64
	}
	var hist []histPt
	var samples []Sample
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		<-ticker.C
		if interrupted != nil && interrupted.Load() {
			break
		}
		t := time.Since(start).Seconds()
		total := tr.total()
		hist = append(hist, histPt{t, total})
		cutoff := t - 1.0
		base := hist[0]
		for i := len(hist) - 1; i >= 0; i-- {
			if hist[i].t <= cutoff {
				base = hist[i]
				break
			}
		}
		span := t - base.t
		if span < 0.2 {
			span = 0.2
		}
		mbps := float64(total-base.total) * 8.0 / span / 1e6
		elapsedMs := int(math.Round(t * 1000))
		preheat := float64(elapsedMs) <= float64(warmupMs)
		smp := Sample{Index: len(samples) + 1, T: elapsedMs, Mbps: round2(mbps), Preheat: preheat, Dir: direction}
		samples = append(samples, smp)
		if onSample != nil {
			onSample(smp, elapsedMs)
		}
		if elapsedMs >= warmupMs+durationMs {
			break
		}
	}
	tr.shutdown()
	tr.wg.Wait()

	var core []float64
	for _, s := range samples {
		if !s.Preheat {
			core = append(core, s.Mbps)
		}
	}
	if len(core) > 4 {
		core = core[:len(core)-1]
	}
	if len(core) == 0 {
		for _, s := range samples {
			core = append(core, s.Mbps)
		}
	}
	res := PhaseResult{Samples: core, TotalBytes: tr.total()}
	if len(core) > 0 {
		sum := 0.0
		res.Max = core[0]
		res.Min = core[0]
		for _, v := range core {
			sum += v
			if v > res.Max {
				res.Max = v
			}
			if v < res.Min {
				res.Min = v
			}
		}
		res.Avg = round2(sum / float64(len(core)))
		res.Max = round2(res.Max)
		res.Min = round2(res.Min)
	}
	return res
}

// runTransfer 启线程 + 采样，返回阶段结果。
func runTransfer(host string, port int, upload bool, uuid string, nthreads, warmupMs, durationMs int,
	interrupted *atomic.Bool, onSample func(Sample, int)) PhaseResult {

	if nthreads < 1 {
		nthreads = 1
	}
	if nthreads > 64 {
		nthreads = 64
	}
	tr := newTransfer(nthreads)
	for i := 0; i < nthreads; i++ {
		tr.wg.Add(1)
		if upload {
			go ulWorker(tr, i, host, port, uuid, uaUL)
		} else {
			go dlWorker(tr, i, host, port, dlPath(uuid), uaDL)
		}
	}
	dir := "down"
	if upload {
		dir = "up"
	}
	return runPhase(tr, dir, warmupMs, durationMs, interrupted, onSample)
}
