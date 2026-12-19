package engine

import (
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"azaleajs/internal/bedrock/backend"
	"azaleajs/internal/osthread"
)

var _ backend.Lifecycle = (*Stats)(nil)

func threadNs(id int) uint64 {
	for _, thread := range ThreadCPUNs() {
		if thread.ID == id {
			return thread.Nanos
		}
	}
	return 0
}

// spinUntil keeps a core busy until done says so, or for at most 20 s.
func spinUntil(done func() bool) {
	until := time.Now().Add(20 * time.Second)
	for !done() && time.Now().Before(until) {
		for range 1_000_000 {
		}
	}
}

// cpu_max is the busiest azaleajs thread's CPU since the start, in percent of one core (read from /proc, so 0 outside
// Linux, as in the Rust build). A goroutine's own thread counts; goroutines on Go's shared scheduler threads, which
// carry the executable's name, do not.
func TestCPUMaxIsTheBusiestThreadAGoroutineOwns(t *testing.T) {
	stats := NewStats()
	if runtime.GOOS != "linux" {
		release := osthread.Own("azaleajs-test")
		defer release()
		spinUntil(func() bool { return time.Since(stats.Started()) > 100*time.Millisecond })
		if got := stats.CPUMaxPercent(); got != 0 {
			t.Error("no /proc, no CPU:", got)
		}
		return
	}

	before := busiestOwnedThreadNs()
	processBefore := ProcessCPUNs()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { spinUntil(func() bool { return ProcessCPUNs()-processBefore >= 400_000_000 }) })
	}
	wg.Wait()
	if grew := busiestOwnedThreadNs() - before; grew > 50_000_000 {
		t.Errorf("goroutines on shared threads moved cpu_max by %d ns", grew)
	}

	busy := make(chan int)
	finish := make(chan struct{})
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		defer osthread.Own("azaleajs-js-test")()
		id := 0
		for _, thread := range ThreadCPUNs() {
			if osthread.Owned(thread.ID) && strings.HasPrefix(thread.Name, "azaleajs-js-tes") {
				id = thread.ID
			}
		}
		spinUntil(func() bool { return threadNs(id) >= 300_000_000 })
		busy <- id
		<-finish
	}()
	id := <-busy
	elapsed := time.Since(stats.Started())
	percent := stats.CPUMaxPercent()
	used := percent / 100 * float64(elapsed.Nanoseconds())
	close(finish)
	<-gone
	if id == 0 {
		t.Fatal("the owned thread is listed under its name")
	}
	if used < 290_000_000 {
		t.Errorf("cpu_max %.1f%% over %v is %.0f ns, not the owned thread's 300 ms", percent, elapsed, used)
	}
}

// The Bedrock session counts its connection through the engine's Stats, as the Rust build's adds to the same atomics.
func TestBedrockSessionsReachTheConnectionCounters(t *testing.T) {
	stats := NewStats()
	var lifecycle backend.Lifecycle = stats
	lifecycle.Count("connect_attempts", 1)
	lifecycle.Count("online", 1)
	lifecycle.Count("sessions", 1)
	lifecycle.RecordLoginTime(250)
	lifecycle.RecordJoin(250)
	lifecycle.RecordInPlay("bedrock_0")
	lifecycle.Count("online", -1)
	lifecycle.Count("lost", 1)
	lifecycle.Count("unknown", 1)
	for name, want := range map[string]uint64{"connect_attempts": 1, "online": 0, "sessions": 1, "lost": 1, "in_play": 1} {
		if got := stats.Get(name); got != want {
			t.Errorf("%s: %d, want %d", name, got, want)
		}
	}
	if login := stats.RecentLogins(pacerSamplesForTest); login.P99Ms != 250 || login.Samples != 1 {
		t.Errorf("%+v", login)
	}
}

const pacerSamplesForTest = 1024
