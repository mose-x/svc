package downloader

import (
	"context"
	"errors"
	"time"
)

// errStalled marks a download that received no bytes for stallTimeout. It is
// retryable (with a Range resume), unlike a plain transport error.
var errStalled = errors.New("download stalled: no data received")

// stallTimeout is how long a download may go without receiving a single byte
// before it is aborted and retried. A hung connection (NAT drop, server half-
// close) otherwise blocks the install forever: the request context only ends
// when the user cancels, and Timeout=0 is deliberate for large archives
// (see BuildClient). Progress that merely slows down is NOT a stall — only
// zero bytes for the whole window is.
var stallTimeout = 60 * time.Second

// stallWatch cancels ctx when the sampled progress makes no forward movement
// for stallTimeout. The returned channel is closed the moment the watch
// trips, so callers can report errStalled instead of a bare cancellation.
type stallWatch struct {
	cancel  context.CancelFunc
	stalled chan struct{}
}

// The returned context is cancelled when the watch trips; requests MUST be
// made with it, or a blocked body read would never wake up.
func newStallWatch(ctx context.Context, sample func() int64, timeout time.Duration) (context.Context, *stallWatch) {
	ctx, cancel := context.WithCancel(ctx)
	w := &stallWatch{cancel: cancel, stalled: make(chan struct{})}
	go func() {
		tick := timeout / 4
		if tick < 50*time.Millisecond {
			tick = 50 * time.Millisecond
		}
		ticker := time.NewTicker(tick)
		defer ticker.Stop()
		last := sample()
		lastMove := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cur := sample()
				if cur != last {
					last = cur
					lastMove = time.Now()
					continue
				}
				if time.Since(lastMove) >= timeout {
					close(w.stalled)
					cancel()
					return
				}
			}
		}
	}()
	return ctx, w
}

func (w *stallWatch) stop() { w.cancel() }
