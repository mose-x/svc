package downloader

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// TestStallWatchTripsOnZeroProgress pins the watchdog: progress that stops
// moving cancels the run; progress that keeps moving never trips.
func TestStallWatchTripsOnZeroProgress(t *testing.T) {
	old := stallTimeout
	stallTimeout = 150 * time.Millisecond
	t.Cleanup(func() { stallTimeout = old })

	var progress atomic.Int64
	_, w := newStallWatch(context.Background(), progress.Load, stallTimeout)
	select {
	case <-w.stalled:
		t.Fatal("tripped before the timeout window")
	case <-time.After(100 * time.Millisecond):
	}
	// Moving progress resets the window.
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		progress.Add(1)
		time.Sleep(40 * time.Millisecond)
	}
	if w.tripped() {
		t.Fatal("moving progress tripped the watch")
	}
	// Silence beyond the timeout trips it.
	select {
	case <-w.stalled:
	case <-time.After(2 * time.Second):
		t.Fatal("a silent download did not trip the watch")
	}
	w.stop()
}

// stallingServer sends prefix bytes, then freezes; with a Range header it
// serves the remainder, which is what the resume retry relies on.
func stallingServer(t *testing.T, body []byte, freezeAt int) *httptest.Server {
	t.Helper()
	var ranged atomic.Int64
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			ranged.Add(1)
			var from int
			fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &from)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(body)-1, len(body)))
			w.WriteHeader(http.StatusPartialContent)
			w.Write(body[from:])
			return
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
		w.WriteHeader(http.StatusOK)
		w.Write(body[:freezeAt])
		w.(http.Flusher).Flush()
		<-r.Context().Done() // freeze until the client gives up
	}))
}

func TestDownloadStallRetriesWithResume(t *testing.T) {
	old := stallTimeout
	stallTimeout = 200 * time.Millisecond
	t.Cleanup(func() { stallTimeout = old })

	body := make([]byte, 64*1024)
	for i := range body {
		body[i] = byte(i % 251)
	}
	srv := stallingServer(t, body, 1024)
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "out.bin")
	d := &Downloader{}
	err := d.Download(context.Background(), srv.URL, dest, nil, ProxyConfig{}, 1)
	if err != nil {
		t.Fatalf("Download with a stalling server: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(body) {
		t.Fatalf("downloaded %d bytes, want %d", len(got), len(body))
	}
	for i := range body {
		if got[i] != body[i] {
			t.Fatalf("byte %d differs after resume", i)
		}
	}
	// The .part must not survive a completed download.
	if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
		t.Errorf(".part left behind: %v", err)
	}
}

// TestDownloadStallWithoutRangeSupportFails: a server that stalls AND ignores
// Range cannot be resumed; the attempt budget exhausts into an error rather
// than hanging forever.
func TestDownloadStallWithoutRangeSupportFails(t *testing.T) {
	old := stallTimeout
	stallTimeout = 150 * time.Millisecond
	t.Cleanup(func() { stallTimeout = old })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "out.bin")
	d := &Downloader{}
	done := make(chan error, 1)
	go func() { done <- d.Download(context.Background(), srv.URL, dest, nil, ProxyConfig{}, 1) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a permanently stalling server reported success")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Download hung past the attempt budget")
	}
}
