package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// updateReleaseAPI 最新 Release（公开仓匿名可查）；变量形式便于测试替换。
var updateReleaseAPI = "https://api.github.com/repos/callacat/ccspeed/releases/latest"

// updateCacheTTL 6 小时：GitHub 匿名 API 限 60 次/小时/IP，不缓存会被限流。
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

// fetchLatest 拉 GitHub latest Release；任何失败都返回空串，界面静默不报错。
// 必须带 User-Agent，GitHub API 对无 UA 请求返回 403。
func fetchLatest() (string, string) {
	req, err := http.NewRequest(http.MethodGet, updateReleaseAPI, nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("User-Agent", "ccspeed-update-check")
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", ""
	}
	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", ""
	}
	latest := strings.TrimLeft(strings.TrimSpace(rel.TagName), "vV")
	if latest == "" {
		return "", ""
	}
	return latest, strings.TrimSpace(rel.HTMLURL)
}

// checkUpdate 只缓存成功结果（6h）；失败不缓存，冷启动核心/外网未就绪时下一次调用能真正重拉。
// 持锁拉取：并发请求不会同时打 GitHub（3s 超时上限，可接受）。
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
		updateCache.at = time.Now()
		updateCache.val = res
	}
	return res
}

func apiUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, checkUpdate())
}
