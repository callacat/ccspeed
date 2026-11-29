package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// updateManifestURL 最新版本清单（gist，匿名可读）；变量形式便于测试替换。
var updateManifestURL = "https://gist.githubusercontent.com/callacat/f1003d314da0a2ee0898e8101f490d14/raw/version.json"

// updateCacheTTL 6 小时：控制台/APK 刷新再频繁也不重复打 gist。
const updateCacheTTL = 6 * time.Hour

type updateInfo struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	HasUpdate bool   `json:"has_update"`
	URL       string `json:"url"`
}

var updateCache struct {
	mu  sync.Mutex
	at  time.Time
	val updateInfo
}

// cmpVersion 去掉前导 v 后按 x.y.z 数字逐段比较（缺段按 0）。a>b → 1，相等 → 0，a<b → -1。
func cmpVersion(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	return 0
}

func versionParts(v string) []int {
	v = strings.TrimLeft(strings.TrimSpace(v), "vV")
	if v == "" {
		return nil
	}
	segs := strings.Split(v, ".")
	out := make([]int, 0, len(segs))
	for _, s := range segs {
		n, _ := strconv.Atoi(s)
		if n < 0 {
			n = 0
		}
		out = append(out, n)
	}
	return out
}

// fetchLatest 拉版本清单；任何失败都返回空串，界面静默不报错。
func fetchLatest() (string, string) {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(updateManifestURL)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", ""
	}
	var m struct {
		Version string `json:"version"`
		URL     string `json:"url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return "", ""
	}
	return strings.TrimSpace(m.Version), strings.TrimSpace(m.URL)
}

// checkUpdate 带 6h 缓存（成功与失败都缓存，避免失败时每刷都重试）。
func checkUpdate() updateInfo {
	updateCache.mu.Lock()
	defer updateCache.mu.Unlock()
	if !updateCache.at.IsZero() && time.Since(updateCache.at) < updateCacheTTL {
		return updateCache.val
	}
	res := updateInfo{Current: version}
	if latest, url := fetchLatest(); latest != "" {
		res.Latest = latest
		res.URL = url
		res.HasUpdate = cmpVersion(latest, version) > 0
	}
	updateCache.at = time.Now()
	updateCache.val = res
	return res
}

func apiUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, checkUpdate())
}
