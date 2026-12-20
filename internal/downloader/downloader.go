package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	xproxy "golang.org/x/net/proxy"
	"svc/internal/logger"
)

// ProgressCallback is the download progress callback function
type ProgressCallback func(downloadedBytes, totalBytes int64, speedBytesPerSec int64)

// ProxyConfig holds proxy configuration
type ProxyConfig struct {
	Enabled  bool   // whether to enable proxy
	Mode     string // "system" | "custom"
	URL      string // custom proxy URL
	Protocol string // "http" | "socks5" (used when custom proxy has no scheme)
}

// Downloader is an HTTP file downloader
type Downloader struct{}

// NewDownloader creates a downloader
func NewDownloader() *Downloader {
	return &Downloader{}
}

// BuildClient builds an HTTP client based on the proxy configuration
func BuildClient(proxy ProxyConfig) *http.Client {
	transport := &http.Transport{}
	if err := ApplyProxyConfig(transport, proxy); err != nil {
		logger.Warn("Proxy configuration not applied: %v", err)
	}

	return &http.Client{
		Transport: transport,
		// M9: No global client timeout. The 5min default was too short for
		// large SDK archives (JDK, Android cmdline-tools ~150MB+) and aborted
		// legitimate downloads mid-flight. Per-call timeouts are set by
		// callers: 30s for API/version-list fetches (sdk_ops.go), 10s for the
		// proxy check (proxy.go). For file downloads, the caller's context
		// cancellation (InstallSdk installCtx) is the timeout authority.
		Timeout: 0,
	}
}

// ApplyProxyConfig configures transport according to proxy. It is the single
// implementation for turning a ProxyConfig into transport settings, shared by
// BuildClient and by the update checker's transport (buildProxyTransport in
// proxy.go) so the two cannot drift apart. Returns an error if a custom
// proxy URL cannot be parsed.
func ApplyProxyConfig(transport *http.Transport, proxy ProxyConfig) error {
	if !proxy.Enabled {
		return nil
	}
	switch proxy.Mode {
	case "system":
		applySystemProxy(transport)
	case "custom":
		if proxy.URL == "" {
			return nil
		}
		proxyStr := proxy.URL
		if !hasScheme(proxyStr) {
			scheme := "http"
			if proxy.Protocol == "socks5" {
				scheme = "socks5"
			}
			proxyStr = scheme + "://" + proxyStr
		}
		proxyURL, err := url.Parse(proxyStr)
		if err != nil {
			return fmt.Errorf("invalid proxy URL %q: %w", proxy.URL, err)
		}
		applyProxy(transport, proxyURL)
	}
	return nil
}

// applyProxy applies a proxy URL to the transport, auto-detecting HTTP and SOCKS5
func applyProxy(transport *http.Transport, proxyURL *url.URL) {
	if proxyURL.Scheme == "socks5" || proxyURL.Scheme == "socks5h" {
		// Forward credentials embedded in the proxy URL
		// (socks5://user:pass@host:port). Previously nil was passed,
		// silently dropping authentication for credentialed proxies.
		var auth *xproxy.Auth
		if proxyURL.User != nil {
			auth = &xproxy.Auth{User: proxyURL.User.Username()}
			if pw, ok := proxyURL.User.Password(); ok {
				auth.Password = pw
			}
		}
		dialer, err := xproxy.SOCKS5("tcp", proxyURL.Host, auth, xproxy.Direct)
		if err == nil {
			// H6: Use context-aware dialing if available, so that
			// context cancellation/timeout works through SOCKS5 proxies.
			if cd, ok := dialer.(xproxy.ContextDialer); ok {
				transport.DialContext = cd.DialContext
			} else {
				transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
					return dialer.Dial(network, addr)
				}
			}
		}
	} else {
		transport.Proxy = http.ProxyURL(proxyURL)
	}
}

// hasScheme reports whether s carries an RFC 3986 URL scheme prefix (e.g.
// "http://", "socks5://"). It requires the "://" separator so a bare
// "host:port" (e.g. "localhost:7890") is NOT misclassified as scheme="localhost"
// — which previously skipped auto-prepending "http://" and produced a proxy
// URL the net/http transport would reject.
func hasScheme(s string) bool {
	idx := strings.Index(s, "://")
	if idx <= 0 {
		return false
	}
	// Validate the prefix before "://" is a valid RFC 3986 scheme:
	// letter, followed by letters, digits, '+', '-' or '.'.
	for i := 0; i < idx; i++ {
		c := s[i]
		if i == 0 {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
				return false
			}
			continue
		}
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

const minMultiThreadSize = 5 * 1024 * 1024 // files smaller than 5MB are not split

// Download downloads a file to the specified path; threads is the concurrent thread count (<=1 means single-threaded)
func (d *Downloader) Download(ctx context.Context, downloadURL, destPath string, callback ProgressCallback, proxy ProxyConfig, threads int) error {
	client := BuildClient(proxy)

	// Ensure the directory exists
	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	logger.Info("Starting download: %s", filepath.Base(destPath))
	logger.Info("Download threads: %d", threads)

	// Try multi-threaded download
	if threads > 1 {
		err := d.downloadMultiThread(ctx, client, downloadURL, destPath, callback, threads)
		if err == nil {
			return nil
		}
		// Fall back to single-threaded when range requests are not supported
		if strings.Contains(err.Error(), "fallback") {
			logger.Warn("Multi-thread download fallback: %v", err)
		} else {
			return err
		}
	}

	logger.Info("Using single-thread download")
	return d.downloadSingleWithResume(ctx, client, downloadURL, destPath, callback)
}

// downloadSingleWithResume retries a stalled single-thread download from the
// bytes already on disk. A stall is the one failure where retrying from zero
// would punish the user for the network's mistake: the .part file is exactly
// the resume point the server's Range support expects.
func (d *Downloader) downloadSingleWithResume(ctx context.Context, client *http.Client, downloadURL, destPath string, callback ProgressCallback) error {
	const maxAttempts = 3
	var resumeFrom int64
	for attempt := 1; ; attempt++ {
		err := d.downloadSingle(ctx, client, downloadURL, destPath, callback, resumeFrom)
		if err == nil || !errors.Is(err, errStalled) || attempt >= maxAttempts {
			return err
		}
		if info, statErr := os.Stat(destPath + ".part"); statErr == nil {
			resumeFrom = info.Size()
		} else {
			resumeFrom = 0
		}
		logger.Warn("Download stalled (attempt %d/%d), resuming from byte %d", attempt, maxAttempts, resumeFrom)
	}
}

// tripped reports whether the watch cancelled the run.
func (w *stallWatch) tripped() bool {
	select {
	case <-w.stalled:
		return true
	default:
		return false
	}
}

// downloadSingle single-threaded download. resumeFrom>0 asks the server for
// the remaining bytes (a stall retry keeps the .part file); a server that
// answers 200 instead of 206 restarts from zero.
func (d *Downloader) downloadSingle(ctx context.Context, client *http.Client, downloadURL, destPath string, callback ProgressCallback, resumeFrom int64) (err error) {
	var progress atomic.Int64
	wctx, watch := newStallWatch(ctx, progress.Load, stallTimeout)
	defer watch.stop()

	req, err := http.NewRequestWithContext(wctx, "GET", downloadURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	if resumeFrom > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", resumeFrom))
	}

	resp, err := client.Do(req)
	if err != nil {
		select {
		case <-watch.stalled:
			return fmt.Errorf("%w (no response headers): %s", errStalled, downloadURL)
		default:
		}
		return fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()

	resuming := resumeFrom > 0 && resp.StatusCode == http.StatusPartialContent
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("download failed, HTTP status code: %d", resp.StatusCode)
	}

	// H4: Write to a .part temp file, rename on success, delete on error.
	// Prevents partial downloads from being mistaken for complete files.
	// A stall keeps the .part so the retry can resume from it.
	partPath := destPath + ".part"
	flags := os.O_CREATE | os.O_WRONLY
	if resuming {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
		resumeFrom = 0
	}
	out, err := os.OpenFile(partPath, flags, 0644)
	if err != nil {
		return fmt.Errorf("failed to create file: %w", err)
	}
	// C1+H1 fix: always close out and try to remove .part on exit, except
	// after a stall, where the partial bytes are the resume point.
	defer func() {
		out.Close()
		if !errors.Is(err, errStalled) {
			os.Remove(partPath)
		}
	}()

	totalBytes := resp.ContentLength
	if resuming {
		totalBytes += resumeFrom
	}
	var downloaded int64 = resumeFrom
	progress.Store(downloaded)
	buf := make([]byte, 32*1024)

	startTime := time.Now()
	var lastCallbackTime time.Time

	for {
		select {
		case <-watch.stalled:
			return fmt.Errorf("%w after %d bytes: %s", errStalled, downloaded, downloadURL)
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			progress.Add(int64(n))
			_, writeErr := out.Write(buf[:n])
			if writeErr != nil {
				return fmt.Errorf("failed to write file: %w", writeErr)
			}
			downloaded += int64(n)

			now := time.Now()
			if callback != nil && (lastCallbackTime.IsZero() || now.Sub(lastCallbackTime) >= 500*time.Millisecond) {
				var speed int64
				elapsed := now.Sub(startTime).Seconds()
				if elapsed > 0 {
					speed = int64(float64(downloaded) / elapsed)
				}
				callback(downloaded, totalBytes, speed)
				lastCallbackTime = now
			}
		}
		if readErr != nil {
			if watch.tripped() {
				return fmt.Errorf("%w after %d bytes: %s", errStalled, downloaded, downloadURL)
			}
			if readErr == io.EOF {
				if callback != nil {
					elapsed := time.Since(startTime).Seconds()
					var speed int64
					if elapsed > 0 {
						speed = int64(float64(downloaded) / elapsed)
					}
					callback(downloaded, totalBytes, speed)
				}
				break
			}
			return fmt.Errorf("failed to read response: %w", readErr)
		}
	}

	// Verify the body length against Content-Length when the value is
	// trustworthy. A positive resp.ContentLength means the body was delivered
	// verbatim: Go's transport sets ContentLength to -1 when it transparently
	// decompresses a gzip response, so a re-encoded body is never compared.
	// This catches truncated responses (e.g. a proxy closing the stream
	// without an error) that would otherwise be renamed into place as a
	// complete, silently-corrupt download.
	if resp.ContentLength > 0 && downloaded != resp.ContentLength {
		return fmt.Errorf("download incomplete: got %d bytes, want %d (Content-Length)", downloaded, resp.ContentLength)
	}

	// H4: Close out before rename (Windows: can't rename open file),
	// then atomically rename .part to final destination.
	out.Close()
	if err := os.Rename(partPath, destPath); err != nil {
		return fmt.Errorf("failed to rename download file: %w", err)
	}
	return nil
}

// downloadMultiThread multi-threaded segmented download
func (d *Downloader) downloadMultiThread(ctx context.Context, client *http.Client, downloadURL, destPath string, callback ProgressCallback, threads int) error {
	// HEAD request to get file size and Range support
	headReq, err := http.NewRequestWithContext(ctx, "HEAD", downloadURL, nil)
	if err != nil {
		return fmt.Errorf("fallback: %w", err)
	}
	headResp, err := client.Do(headReq)
	if err != nil {
		return fmt.Errorf("fallback: %w", err)
	}
	headResp.Body.Close()

	if headResp.StatusCode != http.StatusOK {
		return fmt.Errorf("fallback: HEAD status %d", headResp.StatusCode)
	}

	totalBytes := headResp.ContentLength
	acceptRanges := headResp.Header.Get("Accept-Ranges")
	if totalBytes <= 0 || !strings.EqualFold(acceptRanges, "bytes") {
		return fmt.Errorf("fallback: server does not support range requests")
	}

	if totalBytes < minMultiThreadSize {
		return fmt.Errorf("fallback: file too small for multi-thread")
	}

	// M1: Write to .part temp file, rename on success (same as downloadSingle).
	partPath := destPath + ".part"
	os.Remove(partPath) // clear stale .part from previous failed attempt
	out, err := os.Create(partPath)
	if err != nil {
		return fmt.Errorf("failed to create file: %w", err)
	}
	// C1+H1 fix: always close out and try to remove .part on exit.
	// On success, rename consumes .part so Remove is a no-op.
	// On error, .part is cleaned up. This avoids the named-return capture
	// problem where scoped `err :=` in if/case blocks didn't update the
	// outer err that the defer checked.
	defer func() {
		out.Close()
		os.Remove(partPath)
	}()
	if err := out.Truncate(totalBytes); err != nil {
		return fmt.Errorf("failed to pre-allocate file: %w", err)
	}

	// Calculate segments
	chunkSize := totalBytes / int64(threads)
	type chunk struct {
		start int64
		end   int64
	}
	var chunks []chunk
	for i := 0; i < threads; i++ {
		start := int64(i) * chunkSize
		end := start + chunkSize - 1
		if i == threads-1 {
			end = totalBytes - 1
		}
		chunks = append(chunks, chunk{start, end})
	}

	// Concurrent download
	var totalDownloaded atomic.Int64
	ctx, watch := newStallWatch(ctx, totalDownloaded.Load, stallTimeout)
	defer watch.stop()
	var wg sync.WaitGroup
	errCh := make(chan error, threads)
	startTime := time.Now()
	var stopProgress atomic.Bool

	// Progress reporter goroutine
	go func() {
		for {
			time.Sleep(500 * time.Millisecond)
			// Re-check the completion flag after sleeping: if the download
			// finished during the sleep, the main goroutine already emitted
			// the final callback; emitting another "downloading" event after
			// that would race with the terminal state.
			if stopProgress.Load() {
				return
			}
			if callback != nil {
				downloaded := totalDownloaded.Load()
				elapsed := time.Since(startTime).Seconds()
				var speed int64
				if elapsed > 0 {
					speed = int64(float64(downloaded) / elapsed)
				}
				callback(downloaded, totalBytes, speed)
			}
		}
	}()

	for _, c := range chunks {
		wg.Add(1)
		go func(start, end int64) {
			defer wg.Done()

			req, err := http.NewRequestWithContext(ctx, "GET", downloadURL, nil)
			if err != nil {
				errCh <- err
				return
			}
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))

			resp, err := client.Do(req)
			if err != nil {
				errCh <- err
				return
			}
			defer resp.Body.Close()

			// O6: If server returns 200 instead of 206, it ignored the Range
			// header and is sending the full file. Writing it at the chunk offset
			// would corrupt the output. Fall back to single-thread.
			if resp.StatusCode == http.StatusOK {
				errCh <- fmt.Errorf("fallback: server returned 200 instead of 206, range not supported")
				return
			}
			if resp.StatusCode != http.StatusPartialContent {
				errCh <- fmt.Errorf("segmented download failed, HTTP status code: %d", resp.StatusCode)
				return
			}

			f, err := os.OpenFile(partPath, os.O_WRONLY, 0)
			if err != nil {
				errCh <- err
				return
			}
			defer f.Close()

			buf := make([]byte, 32*1024)
			offset := start
			for {
				n, readErr := resp.Body.Read(buf)
				if n > 0 {
					_, writeErr := f.WriteAt(buf[:n], offset)
					if writeErr != nil {
						errCh <- writeErr
						return
					}
					offset += int64(n)
					totalDownloaded.Add(int64(n))
				}
				if readErr != nil {
					if readErr == io.EOF {
						break
					}
					errCh <- readErr
					return
				}
			}

			// Verify the worker received exactly the requested range. A
			// chunked-encoded 206 response can terminate cleanly (io.EOF)
			// but early; accepting that as success would leave a zero hole
			// in the pre-allocated .part file — a silently corrupt download.
			if offset != end+1 {
				errCh <- fmt.Errorf("downloaded segment %d-%d incomplete: got %d bytes, want %d",
					start, end, offset-start, end-start+1)
				return
			}
		}(c.start, c.end)
	}

	wg.Wait()
	stopProgress.Store(true)

	// Check errors
	select {
	case err := <-errCh:
		if watch.tripped() {
			return fmt.Errorf("%w after %d bytes: %s", errStalled, totalDownloaded.Load(), downloadURL)
		}
		return err
	default:
	}

	// Final callback
	if callback != nil {
		elapsed := time.Since(startTime).Seconds()
		var speed int64
		if elapsed > 0 {
			speed = int64(float64(totalBytes) / elapsed)
		}
		callback(totalBytes, totalBytes, speed)
	}

	logger.Info("Multi-thread download completed: %s (%d threads, %d bytes)", filepath.Base(destPath), threads, totalBytes)
	// C1 fix: Close out before rename (Windows: can't rename open file),
	// then atomically rename .part to final destination.
	out.Close()
	if err := os.Rename(partPath, destPath); err != nil {
		return fmt.Errorf("failed to rename download file: %w", err)
	}
	return nil
}
