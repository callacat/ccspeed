package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------- 日志 ring buffer ----------

type ringLog struct {
	mu   sync.Mutex
	line []string
	max  int
}

var ringBuf = &ringLog{max: 500}

func (r *ringLog) Write(p []byte) (int, error) {
	s := strings.TrimRight(string(p), "\n")
	r.mu.Lock()
	r.line = append(r.line, s)
	if len(r.line) > r.max {
		r.line = r.line[len(r.line)-r.max:]
	}
	r.mu.Unlock()
	return len(p), nil
}

// tail 返回最后 n 行。
func (r *ringLog) tail(n int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n > len(r.line) {
		n = len(r.line)
	}
	out := make([]string, n)
	copy(out, r.line[len(r.line)-n:])
	return out
}

// tee 同时写给多个 writer。
type teeWriter struct {
	ws []interface{ Write([]byte) (int, error) }
}

func newTee(ws ...interface{ Write([]byte) (int, error) }) teeWriter {
	return teeWriter{ws: ws}
}

func (t teeWriter) Write(p []byte) (int, error) {
	for _, w := range t.ws {
		if _, err := w.Write(p); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// ---------- 配置文件 ----------

type configFile struct {
	APIAuth   string `json:"api_auth"`
	APIComm   string `json:"api_comm"`
	APIBase   string `json:"api_base,omitempty"`
	SocksUser string `json:"socks_user,omitempty"`
	SocksPass string `json:"socks_pass,omitempty"`
	WebAddr   string `json:"web_addr,omitempty"`
	// NodesURL 用户自建订阅：JSON（["ip:port"] 或 [{"addr":"ip:port","name":"..."}]）
	// 优先级最高：订阅成功就完全替代内置/API 节点。
	NodesURL string `json:"nodes_url,omitempty"`
	// Upstream 全流量上游 SOCKS5（-upstream 的持久化形式）：Android 壳只传
	// -listen/-web，配在这里即可让手机走上游而不必改命令行。
	Upstream string `json:"upstream,omitempty"`
}

// configPath 返回配置文件路径。
// Android 上通过 CcspeedRuntime.start 设置 HOME=filesDir，优先使用 $HOME/ccspeed.json。
// 其他平台使用 可执行文件同目录下的 ccspeed.json。
func configPath() string {
	if home := os.Getenv("HOME"); home != "" {
		return filepath.Join(home, "ccspeed.json")
	}
	exe, err := os.Executable()
	if err != nil {
		return "ccspeed.json"
	}
	return exe + ".json"
}

func loadConfig() configFile {
	var cfg configFile
	b, err := os.ReadFile(configPath())
	if err != nil {
		return cfg
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		log.Printf("config parse: %v", err)
	}
	return cfg
}

func saveConfig(c configFile) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	p := configPath()
	if err := os.WriteFile(p, b, 0600); err != nil {
		return err
	}
	return os.Chmod(p, 0600)
}

// ---------- 国家分组（本地关键字映射，节点无 country 字段） ----------

// regionOf 按 name 关键字分组；命中不了归 "其他"。
func regionOf(name string) string {
	kw := [][2]string{
		{"香港", "中国香港"}, {"港", "中国香港"}, {"HK", "中国香港"}, {"HongKong", "中国香港"},
		{"台湾", "中国台湾"}, {"台北", "中国台湾"}, {"Taiwan", "中国台湾"},
		{"澳门", "中国澳门"},
		{"日本", "日本"}, {"东京", "日本"}, {"大阪", "日本"}, {"Japan", "日本"}, {"JP", "日本"},
		{"韩国", "韩国"}, {"首尔", "韩国"}, {"Korea", "韩国"}, {"KR", "韩国"},
		{"新加坡", "新加坡"}, {"狮城", "新加坡"}, {"Singapore", "新加坡"}, {"SG", "新加坡"},
		{"马来西亚", "马来西亚"}, {"吉隆坡", "马来西亚"}, {"Malaysia", "马来西亚"}, {"马来", "马来西亚"},
		{"泰国", "泰国"}, {"曼谷", "泰国"}, {"Thailand", "泰国"},
		{"越南", "越南"}, {"Vietnam", "越南"},
		{"菲律宾", "菲律宾"}, {"马尼拉", "菲律宾"}, {"Philippines", "菲律宾"},
		{"印尼", "印度尼西亚"}, {"印度尼西亚", "印度尼西亚"}, {"雅加达", "印度尼西亚"},
		{"印度", "印度"}, {"India", "印度"},
		{"美国", "美国"}, {"洛杉矶", "美国"}, {"硅谷", "美国"}, {"圣何塞", "美国"}, {"西雅图", "美国"}, {"USA", "美国"}, {"US", "美国"},
		{"加拿大", "加拿大"}, {"多伦多", "加拿大"}, {"温哥华", "加拿大"}, {"Canada", "加拿大"},
		{"英国", "英国"}, {"伦敦", "英国"}, {"UK", "英国"}, {"Britain", "英国"},
		{"德国", "德国"}, {"法兰克福", "德国"}, {"Germany", "德国"}, {"DE", "德国"},
		{"法国", "法国"}, {"巴黎", "法国"}, {"France", "法国"},
		{"荷兰", "荷兰"}, {"阿姆斯特丹", "荷兰"}, {"Netherlands", "荷兰"},
		{"俄罗斯", "俄罗斯"}, {"莫斯科", "俄罗斯"}, {"Russia", "俄罗斯"}, {"RU", "俄罗斯"},
		{"澳洲", "澳大利亚"}, {"澳大利亚", "澳大利亚"}, {"悉尼", "澳大利亚"}, {"Australia", "澳大利亚"}, {"AU", "澳大利亚"},
		{"土耳其", "土耳其"}, {"Turkey", "土耳其"},
		{"巴西", "巴西"}, {"Brazil", "巴西"},
		{"阿根廷", "阿根廷"},
	}
	for _, p := range kw {
		if strings.Contains(strings.ToLower(name), strings.ToLower(p[0])) {
			return p[1]
		}
	}
	return "其他"
}

// ---------- HTTP handlers ----------

type nodeInfo struct {
	Addr  string `json:"addr"`
	Name  string `json:"name"`
	Group string `json:"group"`
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

func apiStatus(w http.ResponseWriter, r *http.Request) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	writeJSON(w, map[string]any{
		"listen":       listenAddr(),
		"node":         st.chosen,
		"node_name":    st.chosenName,
		"node_group":   regionOf(st.chosenName),
		"latency_ms":   st.latency.Milliseconds(),
		"loss_pct":     st.lossValueLocked(),
		"rotating":     st.rotate,
		"nodes":        len(st.nodes),
		"since":        st.chosenTime.UTC().Format(time.RFC3339),
		"socks_auth":   st.socksUser != "",
		"udp_node":     st.udpNode,
		"cred_state":   credStateVal,
		"cred_error":   credErrorVal,
		"nodes_source": nodesSourceVal,
		"core_version": version,
	})
}

// ---------- 丢包测量 ----------
//
// 口径：对当前节点做 N 次 TCP 握手（节点入口连通性），失败占比即丢包率。
// 不做端到端探测——10s 一轮 × 5 次 TLS+HTTP 会持续占用节点带宽。
// 拿不到（未测 / 超过 lossTTL / 节点已切换）一律返回 -1，前端显示 —，禁止编数据。

const (
	lossProbes = 5
	lossTTL    = 30 * time.Second
	lossPeriod = 10 * time.Second
)

// measureLoss 并发对 addr 做 n 次 TCP 握手，返回失败次数。2s 超时按丢包计。
func measureLoss(addr string, n int) int {
	var lost int32
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := net.DialTimeout("tcp", addr, 2*time.Second)
			if err != nil {
				atomic.AddInt32(&lost, 1)
				return
			}
			c.Close()
		}()
	}
	wg.Wait()
	return int(atomic.LoadInt32(&lost))
}

// lossValueLocked 返回可信的丢包率；调用方需持有 st.mu（读锁即可）。
func (s *state) lossValueLocked() int {
	if s.lossPct < 0 || s.lossNode == "" || s.lossNode != s.chosen {
		return -1
	}
	// 测量必须晚于本次节点选择，否则是上一节点/上一次选择的旧数据。
	if s.lossTime.Before(s.chosenTime) || time.Since(s.lossTime) > lossTTL {
		return -1
	}
	return s.lossPct
}

// lossLoop 周期测量当前节点丢包率；测量期间节点被切走则丢弃结果。
// upstream 模式节点不承载流量，测它没有意义，保持 -1。
func lossLoop() {
	for {
		st.mu.RLock()
		node := st.chosen
		st.mu.RUnlock()
		if upstreamProxy == "" && node != "" {
			lost := measureLoss(node, lossProbes)
			st.mu.Lock()
			if st.chosen == node {
				st.lossPct = lost * 100 / lossProbes
				st.lossNode = node
				st.lossTime = time.Now()
			}
			st.mu.Unlock()
		}
		time.Sleep(lossPeriod)
	}
}

// listenAddr 由 -listen flag 记录，/api/status 展示。
var listenAddrVal string

func listenAddr() string { return listenAddrVal }

func apiNodes(w http.ResponseWriter, r *http.Request) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	out := make([]nodeInfo, 0, len(st.nodes))
	for _, n := range st.nodes {
		name := nodeLabel(n)
		out = append(out, nodeInfo{Addr: n, Name: name, Group: regionOf(name)})
	}
	writeJSON(w, out)
}

type selectReq struct {
	Addr  string `json:"addr"`
	Group string `json:"group"`
}

// applySelection 落账一次节点选择（/api/select 两种入参共用）。
func applySelection(addr string, d time.Duration) {
	st.mu.Lock()
	st.chosen = addr
	st.chosenName = nodeLabel(addr)
	st.chosenTime = time.Now()
	st.latency = d
	if !st.rotate {
		st.active = []string{addr}
	}
	st.mu.Unlock()
}

// apiSelect 切换节点：{"addr":"host:port"} 指定节点；{"group":"日本"} 在该地区内
// 并发测速选最快（主界面地区横选用，复用 pickFastest 的探测逻辑）。
func apiSelect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req selectReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.Addr == "" && req.Group == "" {
		http.Error(w, "addr or group required", http.StatusBadRequest)
		return
	}
	if req.Addr == "" {
		st.mu.RLock()
		var cands []string
		for _, n := range st.nodes {
			if regionOf(nodeLabel(n)) == req.Group {
				cands = append(cands, n)
			}
		}
		id := st.id
		st.mu.RUnlock()
		if len(cands) == 0 {
			http.Error(w, "group not in list", http.StatusNotFound)
			return
		}
		chosen, d := pickFastest(cands, id)
		applySelection(chosen, d)
		log.Printf("selected group %s -> %s (%s) latency=%s", req.Group, chosen, nodeLabel(chosen), d.Round(time.Millisecond))
		writeJSON(w, map[string]any{"ok": true, "node": chosen, "group": req.Group, "latency_ms": d.Milliseconds()})
		return
	}
	st.mu.Lock()
	found := false
	for _, n := range st.nodes {
		if n == req.Addr {
			found = true
			break
		}
	}
	if !found {
		st.mu.Unlock()
		http.Error(w, "node not in list", http.StatusNotFound)
		return
	}
	st.mu.Unlock()
	d, _ := probeLatency(req.Addr, st.tunnelID(), nil)
	applySelection(req.Addr, d)
	log.Printf("selected node %s (%s) latency=%s", req.Addr, nodeLabel(req.Addr), d.Round(time.Millisecond))
	writeJSON(w, map[string]any{"ok": true, "node": req.Addr, "latency_ms": d.Milliseconds()})
}

// apiStats 会话统计：连接数 + 上下行字节 + 核心运行时长（Android 壳的时长/流量行）。
func apiStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"started_at":   traffic.startedAt.Unix(),
		"uptime_s":     int64(time.Since(traffic.startedAt).Seconds()),
		"conns_active": atomic.LoadInt64(&traffic.active),
		"conns_total":  atomic.LoadInt64(&traffic.total),
		"bytes_up":     atomic.LoadInt64(&traffic.up),
		"bytes_down":   atomic.LoadInt64(&traffic.down),
	})
}

// apiLatency 单节点测速：只探测不改选中状态。
func apiLatency(w http.ResponseWriter, r *http.Request) {
	addr := r.URL.Query().Get("addr")
	if addr == "" {
		http.Error(w, "addr required", http.StatusBadRequest)
		return
	}
	st.mu.RLock()
	found := false
	for _, n := range st.nodes {
		if n == addr {
			found = true
			break
		}
	}
	st.mu.RUnlock()
	if !found {
		http.Error(w, "node not in list", http.StatusNotFound)
		return
	}
	d, err := probeLatency(addr, st.tunnelID(), nil)
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "addr": addr, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "addr": addr, "latency_ms": d.Milliseconds()})
}

func apiLogs(w http.ResponseWriter, r *http.Request) {
	n := 200
	writeJSON(w, map[string]any{"lines": ringBuf.tail(n)})
}

// configResp 回给前端：凭据做脱敏（是否存在），不回真实值。
func apiConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := loadConfig()
		// -api-auth/-api-comm flag 或 env 优先于配置文件
		apiAuth, apiComm := currentCreds()
		writeJSON(w, map[string]any{
			"api_auth_set":   apiAuth != "",
			"api_comm_set":   apiComm != "",
			"api_base":       apiBaseVal,
			"web_addr":       webAddrVal,
			"socks_user_set": st.socksUser != "",
			"upstream_set":   upstreamProxy != "",
			"upstream":       cfg.Upstream,
			"from_file":      cfg.APIAuth != "",
			"config_path":    configPath(),
		})
	case http.MethodPost:
		var in struct {
			APIAuth   string  `json:"api_auth"`
			APIComm   string  `json:"api_comm"`
			APIBase   string  `json:"api_base"`
			SocksUser string  `json:"socks_user"`
			SocksPass string  `json:"socks_pass"`
			WebAddr   string  `json:"web_addr"`
			NodesURL  *string `json:"nodes_url"`
			Upstream  *string `json:"upstream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		cur := loadConfig()
		if in.APIAuth != "" {
			cur.APIAuth = in.APIAuth
		}
		if in.APIComm != "" {
			cur.APIComm = in.APIComm
		}
		if in.APIBase != "" {
			cur.APIBase = in.APIBase
		}
		cur.SocksUser = in.SocksUser
		cur.SocksPass = in.SocksPass
		if in.NodesURL != nil {
			// 传空字符串 = 清除订阅（回退内置/API）
			cur.NodesURL = *in.NodesURL
		}
		if in.Upstream != nil {
			// 传空字符串 = 清除上游（重启后回 CC 节点模式）
			cur.Upstream = *in.Upstream
		}
		if in.WebAddr != "" {
			cur.WebAddr = in.WebAddr
		}
		if err := saveConfig(cur); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		st.mu.Lock()
		st.socksUser = cur.SocksUser
		st.socksPass = cur.SocksPass
		st.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "saved": configPath(), "note": "api 凭据、上游与 Web 端口重启后生效；SOCKS5 鉴权即时生效"})
	default:
		http.Error(w, "GET/POST only", http.StatusMethodNotAllowed)
	}
}

var apiAuthVal, apiCommVal, apiBaseVal, webAddrVal string

// webURLVal 是控制台实际监听地址（端口取 0 时与 -web 传入值不同）；托盘「打开控制台」用它。
var webURLVal string

func webURL() string { return webURLVal }

// 凭据状态：none=未填 / ok=API 拉取成功 / invalid=凭据无效已回退内置节点
var credStateVal, credErrorVal string

// nodesSourceVal 记录本次节点来源：builtin / subscription / api
var nodesSourceVal = "builtin"

func currentCreds() (string, string) { return apiAuthVal, apiCommVal }

// ---------- 启动 ----------

func startWeb(addr string) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		log.Printf("web console disabled: -web %q 需要 host:port 或 :port 形态: %v", addr, err)
		return
	}
	if n, e := strconv.Atoi(port); e != nil || n < 0 || n > 65535 {
		log.Printf("web console disabled: -web %q 端口 %s 超出合法范围 0-65535", addr, port)
		return
	}
	// 不再把 127.0.0.1 改写成 0.0.0.0：控制台无鉴权（socks_auth 默认关），
	// 绑全网卡等于同网段任何人可改 API 凭据/切节点/看日志。
	// App 侧 addDisallowedApplication 之后走独立网络栈，回环访问不受 VPN 影响。
	listenAddr := net.JoinHostPort(host, port)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(uiHTML))
	})
	mux.HandleFunc("/api/status", apiStatus)
	mux.HandleFunc("/api/nodes", apiNodes)
	mux.HandleFunc("/api/select", apiSelect)
	mux.HandleFunc("/api/stats", apiStats)
	mux.HandleFunc("/api/latency", apiLatency)
	mux.HandleFunc("/api/logs", apiLogs)
	mux.HandleFunc("/api/config", apiConfig)
	mux.HandleFunc("/api/update", apiUpdate)
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Printf("web console disabled: %v", err)
		return
	}
	log.Printf("web console http://%s", ln.Addr())
	webURLVal = "http://" + ln.Addr().String()
	go lossLoop()
	openBrowser(webURLVal)
	if err := (&http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}).Serve(ln); err != nil {
		log.Printf("web serve: %v", err)
	}
}

func openBrowser(url string) {
	var name string
	var args []string
	switch runtime.GOOS {
	case "windows":
		// -H=windowsgui 版里 cmd /c start 会闪一个控制台窗口；rundll32 直接调 URL 处理器不闪。
		if p, err := exec.LookPath("rundll32"); err == nil {
			go exec.Command(p, "url.dll,FileProtocolHandler", url).Start()
			return
		}
		name, args = "cmd", []string{"/c", "start", "", url}
	case "darwin":
		name, args = "open", []string{url}
	default:
		name, args = "xdg-open", []string{url}
	}
	if p, err := exec.LookPath(name); err == nil {
		go func() { exec.Command(p, args...).Start() }()
	} else {
		fmt.Fprintf(os.Stderr, "open browser manually: %s\n", url)
	}
}
