package update

import (
	"testing"
	"time"
)

func TestToolWatchPolicyValues(t *testing.T) {
	p := ToolWatchPolicy
	if p.Initial != 2*time.Second || p.Interval != 4*time.Hour || p.Jitter != 0.15 ||
		p.BackoffBase != 5*time.Minute || p.BackoffCap != time.Hour {
		t.Fatalf("unexpected legacy policy: %+v", p)
	}
}

func TestToolWatchPolicySuccessJitter(t *testing.T) {
	p := ToolWatchPolicy
	type testCase struct {
		r    float64
		want time.Duration
	}
	base := 4 * time.Hour
	cases := []testCase{
		{0, time.Duration(float64(base) * 0.85)},
		{0.5, 4 * time.Hour},
	}
	cases = append(cases, testCase{1, time.Duration(float64(base) * 1.15)})
	for _, tc := range cases {
		got, failures := p.NextDelay(true, 9, tc.r)
		if got != tc.want || failures != 0 {
			t.Errorf("NextDelay(true,9,%v) = %v,%d; want %v,0", tc.r, got, failures, tc.want)
		}
	}
}

func TestToolWatchPolicyFailureBackoff(t *testing.T) {
	p := ToolWatchPolicy
	wants := []time.Duration{5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 40 * time.Minute, time.Hour, time.Hour, time.Hour}
	failures := 0
	for i, want := range wants {
		delay, nf := p.NextDelay(false, failures, 0.7)
		if delay != want || nf != i+1 {
			t.Fatalf("failure %d: got %v,%d want %v,%d", i+1, delay, nf, want, i+1)
		}
		failures = nf
	}
	// A success clears the backoff history.
	if _, nf := p.NextDelay(true, failures, 0.5); nf != 0 {
		t.Fatalf("success did not reset failures: %d", nf)
	}
}
