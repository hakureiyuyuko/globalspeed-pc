package main

import (
	"bytes"
	"crypto/des"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	baseURL = "https://dlcv2.cnspeedtest.cn:8443"
	cdnURL  = "https://down.cnspeedtest.cn:8043"
	desKey  = "dw!@#$%^"
	pkgName = "com.cnspeedtest.globalspeed"
	appName = "globalspeed"
	salt    = "12345555"

	uaDL = "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/100.0.4896.60 Safari/537.36"
	uaUL = "Dalvik/1.6.0 (Linux; U; Android 4.2.2; GT-I9505 Build/JDQ39)"
)

// ---------------------------------------------------------------------------
// 基础工具
// ---------------------------------------------------------------------------
func md5hex(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// authToken = md5( md5("model=..&imei=..") + md5("stime=..&band=..&rand=12345555") )
func authToken(model, imei string, t int64, bw int) string {
	b1 := fmt.Sprintf("model=%s&imei=%s", model, imei)
	b2 := fmt.Sprintf("stime=%d&band=%d&rand=%s", t, bw, salt)
	return md5hex(md5hex(b1) + md5hex(b2))
}

func newUUID4() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func configDir() string {
	if d, err := os.UserConfigDir(); err == nil && d != "" {
		return filepath.Join(d, "globalspeed-pc")
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".config", "globalspeed-pc")
	}
	return "."
}

var imeiRe = regexp.MustCompile(`^TS[0-9A-F]{16}$`)

// loadIMEI 与官方一致：TS + 16 位大写 hex，本地稳定生成。
func loadIMEI() string {
	p := filepath.Join(configDir(), "device_id")
	if b, err := os.ReadFile(p); err == nil {
		if v := strings.TrimSpace(string(b)); imeiRe.MatchString(v) {
			return v
		}
	}
	v := "TS" + strings.ToUpper(md5hex(newUUID4())[:16])
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
		_ = os.WriteFile(p, []byte(v), 0o644)
	}
	return v
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func httpGetText(rawurl string, timeout time.Duration, limit int64) (string, error) {
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest("GET", rawurl, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "GlobalSpeedTest-PC/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ---------------------------------------------------------------------------
// 出口 IP / 归属地（ip138 优先，回退 ip-api → ipify）
// ---------------------------------------------------------------------------
type IPInfo struct {
	IP       string `json:"ip"`
	Country  string `json:"country"`
	Province string `json:"province"`
	City     string `json:"city"`
	District string `json:"district"`
	ISP      string `json:"isp"`
	Oper     string `json:"oper"`
	Source   string `json:"source"`
}

func operOf(s string) string {
	s = strings.ReplaceAll(s, " ", "")
	switch {
	case strings.Contains(s, "电信"):
		return "电信"
	case strings.Contains(s, "联通"), strings.Contains(s, "网通"):
		return "联通"
	case strings.Contains(s, "移动"):
		return "移动"
	case strings.Contains(s, "教育"), strings.Contains(strings.ToUpper(s), "CERNET"):
		return "教育网"
	case strings.Contains(s, "广电"):
		return "广电网"
	}
	return ""
}

func normProvince(s string) string {
	s = strings.TrimSpace(s)
	for _, suf := range []string{"维吾尔自治区", "回族自治区", "壮族自治区", "特别行政区", "自治区", "省"} {
		if strings.HasSuffix(s, suf) && len(s) > len(suf) {
			return s[:len(s)-len(suf)]
		}
	}
	if strings.HasSuffix(s, "市") && len(s) == len("市")+2 {
		base := s[:len(s)-len("市")]
		switch base {
		case "北京", "上海", "天津", "重庆":
			return base
		}
	}
	return s
}

var (
	reIP138MyIP   = regexp.MustCompile(`您的iP地址是：\s*\[\s*(?:<a[^>]*>)?\s*(\d{1,3}(?:\.\d{1,3}){3})`)
	reIP138MyIP2  = regexp.MustCompile(`ip=(\d{1,3}(?:\.\d{1,3}){3})&(?:amp;)?action=2`)
	reIP138Region = regexp.MustCompile(`来自：\s*([^<\r\n]+)`)
	reIP138Loc    = regexp.MustCompile(`ASN归属地\s*</td>\s*<td>\s*(?:<span>)?\s*([^<\r\n]+)`)
	reIP138Oper   = regexp.MustCompile(`运营商\s*</td>\s*<td>\s*(?:<span>)?\s*([^<\r\n]+)`)
	reIPv4        = regexp.MustCompile(`^\d{1,3}(?:\.\d{1,3}){3}$`)
)

func parseIP138MyIP(html string) (IPInfo, bool) {
	m := reIP138MyIP.FindStringSubmatch(html)
	if m == nil {
		m = reIP138MyIP2.FindStringSubmatch(html)
	}
	if m == nil {
		return IPInfo{}, false
	}
	info := IPInfo{IP: m[1], Source: "ip138"}
	var region string
	if mm := reIP138Region.FindStringSubmatch(html); mm != nil {
		region = strings.TrimSpace(mm[1])
	}
	toks := strings.Fields(region)
	if len(toks) > 0 && (strings.Contains(toks[0], "中国") || toks[0] == "香港" || toks[0] == "台湾" || toks[0] == "澳门") {
		info.Country = toks[0]
		toks = toks[1:]
	}
	if len(toks) > 0 {
		last := toks[len(toks)-1]
		for _, k := range []string{"移动", "联通", "电信", "广电", "教育", "铁通", "鹏博士"} {
			if strings.Contains(last, k) {
				info.ISP = last
				info.Oper = operOf(last)
				toks = toks[:len(toks)-1]
				break
			}
		}
	}
	if len(toks) > 0 {
		info.Province = normProvince(toks[0])
	}
	if len(toks) > 1 {
		info.City = normProvince(toks[1])
	} else {
		info.City = info.Province
	}
	if len(toks) > 2 {
		info.District = toks[2]
	}
	return info, true
}

func detectIPInfo() IPInfo {
	// 1) ip138
	if html, err := httpGetText("https://2026.ip138.com/", 6*time.Second, 512*1024); err == nil {
		if info, ok := parseIP138MyIP(html); ok {
			if lk, err := httpGetText("https://www.ip138.com/iplookup.php?ip="+url.QueryEscape(info.IP)+"&action=2", 6*time.Second, 512*1024); err == nil {
				if m := reIP138Oper.FindStringSubmatch(lk); m != nil {
					op := strings.TrimSpace(m[1])
					if op != "" {
						info.ISP = op
						info.Oper = operOf(op)
					}
				}
				if m := reIP138Loc.FindStringSubmatch(lk); m != nil {
					parts := strings.Fields(strings.TrimSpace(m[1]))
					if len(parts) >= 2 {
						if info.Country == "" {
							info.Country = parts[0]
						}
						if info.Province == "" {
							info.Province = normProvince(parts[1])
						}
						if info.City == "" {
							info.City = info.Province
						}
					}
				}
			}
			return info
		}
	}
	// 2) ip-api
	if txt, err := httpGetText("http://ip-api.com/json/?lang=zh-CN", 5*time.Second, 256*1024); err == nil {
		var v struct {
			Query      string `json:"query"`
			Country    string `json:"country"`
			RegionName string `json:"regionName"`
			City       string `json:"city"`
			ISP        string `json:"isp"`
			Org        string `json:"org"`
		}
		if json.Unmarshal([]byte(txt), &v) == nil && v.Query != "" {
			isp := v.ISP
			if isp == "" {
				isp = v.Org
			}
			return IPInfo{
				IP: v.Query, Country: v.Country, Province: normProvince(v.RegionName),
				City: v.City, ISP: isp, Oper: operOf(isp), Source: "ip-api",
			}
		}
	}
	// 3) ipify
	if txt, err := httpGetText("https://api.ipify.org", 4*time.Second, 128); err == nil {
		if ip := strings.TrimSpace(txt); reIPv4.MatchString(ip) {
			return IPInfo{IP: ip, Source: "ipify"}
		}
	}
	return IPInfo{}
}

// ---------------------------------------------------------------------------
// 节点匹配（官方 mobilematch_many.php）
// ---------------------------------------------------------------------------
type MatchNode struct {
	HostID   string `json:"hostid"`
	Pname    string `json:"pname"`
	City     string `json:"city"`
	Port     string `json:"port"`
	Hostname string `json:"hostname"`
	HostIP   string `json:"hostip"`
}

func matchServers(ip, province, city, oper string, timeout time.Duration) ([]MatchNode, error) {
	q := url.Values{}
	q.Set("ip", ip)
	q.Set("network", "5")
	q.Set("province", province)
	q.Set("city", city)
	q.Set("wifioper", oper)
	q.Set("mobileoperid", "0")
	q.Set("ipv6", "0")
	q.Set("model", "Android")
	q.Set("pkg", pkgName)
	txt, err := httpGetText(baseURL+"/dataServer/mobilematch_many.php?"+q.Encode(), timeout, 1024*1024)
	if err != nil {
		return nil, err
	}
	var arr []MatchNode
	if err := json.Unmarshal([]byte(txt), &arr); err != nil {
		return nil, fmt.Errorf("解析匹配结果失败: %w", err)
	}
	return arr, nil
}

// ---------------------------------------------------------------------------
// 节点会话（裸 TCP HTTP/1.1，明文的节点服务）
// ---------------------------------------------------------------------------
func hostHeader(host string) string {
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

func readHTTPBody(conn net.Conn, maxWait time.Duration) []byte {
	deadline := time.Now().Add(maxWait)
	conn.SetReadDeadline(deadline)
	var buf []byte
	tmp := make([]byte, 4096)
	// 读到响应头结束
	for !bytes.Contains(buf, []byte("\r\n\r\n")) {
		n, err := conn.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
		}
		if err != nil || len(buf) > 128*1024 {
			break
		}
	}
	idx := bytes.Index(buf, []byte("\r\n\r\n"))
	if idx < 0 {
		return buf
	}
	head := strings.ToLower(string(buf[:idx]))
	body := buf[idx+4:]
	if !strings.Contains(head, "transfer-encoding: chunked") {
		return body
	}
	// 解析 chunked
	var out []byte
	data := body
	readMore := func() bool {
		conn.SetReadDeadline(time.Now().Add(maxWait))
		n, err := conn.Read(tmp)
		if n > 0 {
			data = append(data, tmp[:n]...)
			return true
		}
		return err == nil
	}
	for {
		for !bytes.Contains(data, []byte("\r\n")) {
			if !readMore() {
				return out
			}
		}
		i := bytes.Index(data, []byte("\r\n"))
		line := string(data[:i])
		data = data[i+2:]
		szTxt := strings.TrimSpace(strings.SplitN(line, ";", 2)[0])
		sz, err := strconv.ParseInt(szTxt, 16, 64)
		if err != nil || sz <= 0 {
			break
		}
		for int64(len(data)) < sz+2 {
			if !readMore() {
				break
			}
		}
		if int64(len(data)) < sz {
			break
		}
		out = append(out, data[:sz]...)
		if int64(len(data)) >= sz+2 {
			data = data[sz+2:]
		} else {
			data = data[sz:]
		}
	}
	return out
}

func sessionOpen(host string, port int, bandwidth int, model string, timeout time.Duration) (string, error) {
	t := time.Now().Unix()
	tok := authToken(model, loadIMEI(), t, bandwidth)
	path := fmt.Sprintf("/speed/dovalid?key=&flag=true&bandwidth=%d&model=%s&imei=%s&time=%d&app=%s&token=%s&pkg=%s",
		bandwidth, url.QueryEscape(model), url.QueryEscape(loadIMEI()), t, appName, tok, pkgName)
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return "", fmt.Errorf("连接节点失败: %w", err)
	}
	defer conn.Close()
	req := fmt.Sprintf("GET %s HTTP/1.1\r\nAccept: */*\r\nConnection: close\r\nUser-Agent: %s\r\nHost: %s:%d\r\n\r\n",
		path, uaDL, hostHeader(host), port)
	if _, err := conn.Write([]byte(req)); err != nil {
		return "", err
	}
	body := strings.TrimSpace(string(readHTTPBody(conn, timeout)))
	if len(body) > 2 && body[0] == '1' {
		return strings.TrimSpace(body[2:]), nil
	}
	if len(body) > 60 {
		body = body[:60]
	}
	return "", fmt.Errorf("节点拒绝会话: %q", body)
}

func sessionClose(host string, port int, uuid string) {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return
	}
	defer conn.Close()
	req := fmt.Sprintf("POST /speed/dovalid?key=%s HTTP/1.1\r\nHost: %s:%d\r\nConnection: close\r\nContent-Length: 0\r\n\r\n",
		uuid, hostHeader(host), port)
	conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	conn.Write([]byte(req))
}

func dlPath(uuid string) string {
	return fmt.Sprintf("/speed/File(1G).dl?r=%d&key=%s", time.Now().Unix(), uuid)
}

// ---------------------------------------------------------------------------
// 节点表刷新（ConfigMD5.php → serverlist_encrypt.json → DES/ECB/PKCS5）
// ---------------------------------------------------------------------------
func desDecryptHex(hexText string) ([]byte, error) {
	hexText = strings.TrimSpace(hexText)
	ct, err := hex.DecodeString(hexText)
	if err != nil {
		return nil, fmt.Errorf("节点表不是合法 hex")
	}
	if len(ct) == 0 || len(ct)%8 != 0 {
		return nil, fmt.Errorf("密文长度非法")
	}
	block, err := des.NewCipher([]byte(desKey))
	if err != nil {
		return nil, err
	}
	// ECB：逐块解密
	for i := 0; i < len(ct); i += 8 {
		block.Decrypt(ct[i:i+8], ct[i:i+8])
	}
	if pad := int(ct[len(ct)-1]); pad > 0 && pad <= 8 && pad <= len(ct) {
		ct = ct[:len(ct)-pad]
	}
	return ct, nil
}

type configItem struct {
	Name     string `json:"name"`
	Filename string `json:"filename"`
	MD5      string `json:"md5"`
}

func refreshNodes() ([]Node, error) {
	q := url.Values{}
	q.Set("province", "北京")
	q.Set("city", "北京")
	q.Set("imei", "TS0000000000000000")
	q.Set("appname", "全球网测")
	q.Set("vercode", "40408")
	q.Set("type", "globalspeed")
	q.Set("ipv6", "0")
	txt, err := httpGetText(baseURL+"/TaierAndroid/Config/ConfigMD5.php?"+q.Encode(), 12*time.Second, 512*1024)
	if err != nil {
		return nil, err
	}
	var manifest []configItem
	if err := json.Unmarshal([]byte(txt), &manifest); err != nil {
		return nil, fmt.Errorf("解析配置清单失败: %w", err)
	}
	itemURL := ""
	for _, it := range manifest {
		if it.Name == "serverlist_encrypt_url" {
			itemURL = it.Filename
			break
		}
	}
	if itemURL == "" {
		return nil, fmt.Errorf("配置清单里没有节点表")
	}
	if !strings.HasPrefix(itemURL, "http") {
		itemURL = cdnURL + "/TaierAndroid/Config/" + itemURL
	}
	enc, err := httpGetText(itemURL, 25*time.Second, 4*1024*1024)
	if err != nil {
		return nil, err
	}
	pt, err := desDecryptHex(enc)
	if err != nil {
		return nil, err
	}
	var ns []Node
	if err := json.Unmarshal(pt, &ns); err != nil {
		return nil, fmt.Errorf("节点表 JSON 解析失败: %w", err)
	}
	if len(ns) < 50 {
		return nil, fmt.Errorf("节点表数量异常: %d", len(ns))
	}
	// 备份旧表
	dest := "nodes.json"
	if b, err := os.ReadFile(dest); err == nil {
		_ = os.WriteFile(dest+".bak", b, 0o644)
	}
	if err := os.WriteFile(dest, append(pt, '\n'), 0o644); err != nil {
		return nil, err
	}
	for i := range ns {
		ns[i].ID = i
	}
	return ns, nil
}

// 用于 JSON 输出（与 Python 版一致）
type nodeJSON struct {
	ID       int    `json:"id"`
	Hostname string `json:"hostname"`
	Pname    string `json:"pname"`
	Oper     string `json:"oper"`
	HostIP   string `json:"hostip"`
	Port     string `json:"port"`
}
