package runtime

import (
	"sync"
	"time"
)

// Throttle is an adaptive token-bucket rate limiter.
// The refill rate is reduced when the error rate rises and restored when it falls.
type Throttle struct {
	mu         sync.Mutex
	tokens     float64
	maxTokens  float64
	refillRate float64 // tokens per second
	lastRefill time.Time

	// sliding window for error rate
	win        *slidingWindow
	maxRate    float64
	minRate    float64
}

func NewThrottle(maxRPS, minRPS float64) *Throttle {
	t := &Throttle{
		tokens:     maxRPS,
		maxTokens:  maxRPS,
		refillRate: maxRPS,
		lastRefill: time.Now(),
		win:        newSlidingWindow(60 * time.Second),
		maxRate:    maxRPS,
		minRate:    minRPS,
	}
	go t.adapt()
	return t
}

// Allow reports whether a request may proceed.
func (t *Throttle) Allow() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(t.lastRefill).Seconds()
	t.tokens = min(t.maxTokens, t.tokens+elapsed*t.refillRate)
	t.lastRefill = now

	if t.tokens < 1 {
		return false
	}
	t.tokens--
	return true
}

// RecordResult feeds success/failure signal into the error-rate window.
func (t *Throttle) RecordResult(success bool) {
	t.win.record(success)
}

// CurrentRPS returns the current configured refill rate.
func (t *Throttle) CurrentRPS() float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.refillRate
}

func (t *Throttle) adapt() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		rate := t.win.errorRate()
		t.mu.Lock()
		if rate > 0.05 {
			t.refillRate = max(t.minRate, t.refillRate*0.8)
		} else if rate < 0.01 {
			t.refillRate = min(t.maxRate, t.refillRate*1.05)
		}
		t.mu.Unlock()
	}
}

// slidingWindow tracks success/failure counts over a time window.
type slidingWindow struct {
	mu       sync.Mutex
	duration time.Duration
	events   []event
}

type event struct {
	ts      time.Time
	success bool
}

func newSlidingWindow(d time.Duration) *slidingWindow {
	return &slidingWindow{duration: d}
}

func (w *slidingWindow) record(success bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.events = append(w.events, event{ts: time.Now(), success: success})
	w.trim()
}

func (w *slidingWindow) errorRate() float64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.trim()
	if len(w.events) == 0 {
		return 0
	}
	failures := 0
	for _, e := range w.events {
		if !e.success {
			failures++
		}
	}
	return float64(failures) / float64(len(w.events))
}

func (w *slidingWindow) trim() {
	cutoff := time.Now().Add(-w.duration)
	i := 0
	for i < len(w.events) && w.events[i].ts.Before(cutoff) {
		i++
	}
	w.events = w.events[i:]
}

func min(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func max(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
