package js

import (
	"fmt"
	"io"
	"os"
	"sort"
	"sync"
	"time"
)

var opStatsEnabled = sync.OnceValue(func() bool {
	_, set := os.LookupEnv("AZALEAJS_OP_STATS")
	return set
})

// opTimes is per op: calls, total time and the slowest call (AZALEAJS_OP_STATS=1 prints them when the process ends).
type opTimes struct {
	calls uint64
	total time.Duration
	max   time.Duration
}

var (
	opStatsMu sync.Mutex
	opStats   = map[string]*opTimes{}
)

func recordOp(name string, spent time.Duration) {
	opStatsMu.Lock()
	defer opStatsMu.Unlock()
	entry, ok := opStats[name]
	if !ok {
		entry = &opTimes{}
		opStats[name] = entry
	}
	entry.calls++
	entry.total += spent
	entry.max = max(entry.max, spent)
}

// PrintOpStats prints the op timings, slowest total first (only when AZALEAJS_OP_STATS is set).
func PrintOpStats() {
	if !opStatsEnabled() {
		return
	}
	writeOpStats(os.Stderr)
}

func writeOpStats(out io.Writer) {
	opStatsMu.Lock()
	defer opStatsMu.Unlock()
	type row struct {
		name  string
		times opTimes
	}
	rows := make([]row, 0, len(opStats))
	for name, times := range opStats {
		rows = append(rows, row{name: name, times: *times})
	}
	sort.SliceStable(rows, func(a, b int) bool { return rows[a].times.total > rows[b].times.total })
	fmt.Fprintln(out, "op stats (calls, total ms, avg us, max ms):")
	for _, entry := range rows {
		total := entry.times.total.Seconds()
		fmt.Fprintf(out, "  %-20s %9d %10.1f %9.1f %9.2f\n", entry.name, entry.times.calls, total*1000,
			total*1e6/float64(max(entry.times.calls, 1)), entry.times.max.Seconds()*1000)
	}
}
