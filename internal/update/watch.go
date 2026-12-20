package update

import "time"

// WatchPolicy is the legacy component auto-check schedule: check soon after
// launch, then every Interval (±Jitter) after a successful round, and from
// BackoffBase doubling up to BackoffCap after failed rounds (a success resets
// the failure count).
type WatchPolicy struct {
	Initial     time.Duration
	Interval    time.Duration
	Jitter      float64
	BackoffBase time.Duration
	BackoffCap  time.Duration
}

// ToolWatchPolicy mirrors the old PyQt6 constants: first check 2s after
// launch; 4h ±15% after a successful check; failures 5m × 2^(failures-1),
// capped at 1h.
var ToolWatchPolicy = WatchPolicy{
	Initial:     2 * time.Second,
	Interval:    4 * time.Hour,
	Jitter:      0.15,
	BackoffBase: 5 * time.Minute,
	BackoffCap:  time.Hour,
}

// NextDelay returns the delay before the next automatic check and the new
// consecutive failure count. r is a random value in [0,1) used for the
// successful-interval jitter.
func (p WatchPolicy) NextDelay(ok bool, failures int, r float64) (delay time.Duration, nextFailures int) {
	if ok {
		if r < 0 {
			r = 0
		}
		if r > 1 {
			r = 1
		}
		factor := 1 + (r*2-1)*p.Jitter
		return time.Duration(float64(p.Interval) * factor), 0
	}
	if failures < 0 {
		failures = 0
	}
	failures++
	delay = p.BackoffBase
	if delay <= 0 {
		delay = time.Millisecond
	}
	for i := 1; i < failures && delay < p.BackoffCap; i++ {
		if delay > p.BackoffCap/2 {
			delay = p.BackoffCap
			break
		}
		delay *= 2
	}
	if p.BackoffCap > 0 && delay > p.BackoffCap {
		delay = p.BackoffCap
	}
	return delay, failures
}
