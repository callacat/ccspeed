package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCmpVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.18", "1.0.17", 1},
		{"v1.0.18", "1.0.17", 1},
		{"1.0.17", "v1.0.18", -1},
		{"1.0.17", "1.0.17", 0},
		{"1.0", "1.0.0", 0},
		{"1.10.0", "1.9.9", 1},
	}
	for _, c := range cases {
		if got := cmpVersion(c.a, c.b); got != c.want {
			t.Errorf("cmpVersion(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func resetUpdateCache() {
	updateCache.mu.Lock()
	updateCache.at = time.Time{}
	updateCache.val = updateInfo{}
	updateCache.mu.Unlock()
}

func withUpdateServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	oldURL, oldVersion := updateReleaseAPI, version
	updateReleaseAPI, version = srv.URL, "1.0.17"
	t.Cleanup(func() {
		updateReleaseAPI, version = oldURL, oldVersion
		resetUpdateCache()
	})
	resetUpdateCache()
}

func TestCheckUpdateFetchesOnceAndCaches(t *testing.T) {
	var hits int32
	withUpdateServer(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if r.Header.Get("User-Agent") == "" {
			http.Error(w, "missing UA", http.StatusForbidden)
			return
		}
		w.Write([]byte(`{"tag_name":"v1.0.18","html_url":"https://example.com/releases/tag/v1.0.18"}`))
	})

	got := checkUpdate()
	if !got.HasUpdate || got.Latest != "1.0.18" || got.Current != "1.0.17" ||
		got.URL != "https://example.com/releases/tag/v1.0.18" {
		t.Fatalf("unexpected: %+v", got)
	}
	checkUpdate()
	if n := atomic.LoadInt32(&hits); n != 1 {
		t.Fatalf("release fetched %d times, want 1 (6h cache)", n)
	}
}

func TestCheckUpdateFailureIsSilent(t *testing.T) {
	withUpdateServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})

	got := checkUpdate()
	if got.HasUpdate || got.Latest != "" || got.Current != "1.0.17" {
		t.Fatalf("want silent no-update, got %+v", got)
	}
}
