package engine

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"azaleajs/internal/js"
)

var DiagEnabled = sync.OnceValue(func() bool {
	_, set := os.LookupEnv("AZALEAJS_DIAG")
	return set
})

var (
	EventBacklog    atomic.Int64
	EventBacklogMax atomic.Uint64
	EventsRead      atomic.Uint64
	UpdateMaxUs     atomic.Uint64
	TickMaxUs       atomic.Uint64
)

type kindTime struct {
	count uint64
	nanos uint64
}

type runtimeSlot struct {
	registry *diagRegistry
	queue    func() int
	busyNs   atomic.Uint64

	localMu     sync.Mutex
	local       map[string]kindTime
	flushed     time.Time
	everFlushed bool
}

type diagRegistry struct {
	mu       sync.Mutex
	runtimes []*runtimeSlot
	kinds    map[string]kindTime
}

var diagRegistryOnce = sync.OnceValue(func() *diagRegistry {
	registry := &diagRegistry{kinds: map[string]kindTime{}}
	go reportDiag(registry)
	return registry
})

type Diagnostics struct{}

func NewDiag() js.Diag {
	return Diagnostics{}
}

func (Diagnostics) Enabled() bool {
	return DiagEnabled()
}

func (Diagnostics) Register(queueLen func() int) js.RuntimeDiag {
	return RegisterRuntimeDiag(queueLen)
}

type RuntimeDiag struct {
	slot *runtimeSlot
}

func RegisterRuntimeDiag(queueLen func() int) RuntimeDiag {
	if !DiagEnabled() {
		return RuntimeDiag{}
	}
	registry := diagRegistryOnce()
	slot := &runtimeSlot{registry: registry, queue: queueLen, local: map[string]kindTime{}}
	registry.mu.Lock()
	registry.runtimes = append(registry.runtimes, slot)
	registry.mu.Unlock()
	return RuntimeDiag{slot: slot}
}

func (d RuntimeDiag) Busy(spent time.Duration) {
	if d.slot != nil {
		d.slot.busyNs.Add(uint64(spent.Nanoseconds()))
	}
}

// Batched per runtime and merged every 500 ms, so the runtimes do not contend on the registry for every message.
func (d RuntimeDiag) Handled(kind string, spent time.Duration) {
	slot := d.slot
	if slot == nil {
		return
	}
	slot.localMu.Lock()
	defer slot.localMu.Unlock()
	entry := slot.local[kind]
	entry.count++
	entry.nanos += uint64(spent.Nanoseconds())
	slot.local[kind] = entry
	if slot.everFlushed && time.Since(slot.flushed) <= 500*time.Millisecond {
		return
	}
	slot.everFlushed = true
	slot.flushed = time.Now()
	registry := slot.registry
	registry.mu.Lock()
	for name, local := range slot.local {
		total := registry.kinds[name]
		total.count += local.count
		total.nanos += local.nanos
		registry.kinds[name] = total
	}
	registry.mu.Unlock()
	clear(slot.local)
}

func DiagEventBacklog(before, now int) {
	EventBacklog.Add(int64(now) - int64(before))
	storeMax(&EventBacklogMax, uint64(now))
	EventsRead.Add(1)
}

type kindLine struct {
	kind string
	kindTime
}

func reportDiag(registry *diagRegistry) {
	started := time.Now()
	last := time.Now()
	var lastRead uint64
	for {
		time.Sleep(5 * time.Second)
		now := time.Now()
		dt := now.Sub(last).Seconds()
		last = now
		read := EventsRead.Load()
		registry.mu.Lock()
		queues := make([]int, len(registry.runtimes))
		busy := make([]uint64, len(registry.runtimes))
		for index, slot := range registry.runtimes {
			queues[index] = slot.queue()
			busy[index] = slot.busyNs.Swap(0)
		}
		kinds := make([]kindLine, 0, len(registry.kinds))
		for kind, times := range registry.kinds {
			kinds = append(kinds, kindLine{kind: kind, kindTime: times})
		}
		clear(registry.kinds)
		registry.mu.Unlock()
		fmt.Fprintln(os.Stderr, diagLine(time.Since(started).Seconds(), dt, read-lastRead, queues, busy, kinds))
		lastRead = read
	}
}

func diagLine(elapsed, dt float64, read uint64, queues []int, busy []uint64, kinds []kindLine) string {
	slices.SortStableFunc(kinds, func(a, b kindLine) int { return cmp.Compare(b.nanos, a.nanos) })
	totalQueue, maxQueue := 0, 0
	for _, queue := range queues {
		totalQueue += queue
		maxQueue = max(maxQueue, queue)
	}
	busyPercent := make([]string, len(busy))
	for index, nanos := range busy {
		busyPercent[index] = strconv.FormatFloat(float64(nanos)/1e9/dt*100, 'f', 0, 64)
	}
	top := make([]string, 0, 12)
	for _, kind := range kinds[:min(len(kinds), 12)] {
		top = append(top, fmt.Sprintf("%s=%.0f/s,%.0fms/s", kind.kind, float64(kind.count)/dt, float64(kind.nanos)/1e6/dt))
	}
	return fmt.Sprintf("[diag t=%.0f] js_queue sum=%d max=%d | event_backlog sum=%d max=%d read=%.0f/s | ecs update_max=%.1fms "+
		"tick_max=%.1fms | js busy%% [%s] | %s",
		elapsed, totalQueue, maxQueue, EventBacklog.Load(), EventBacklogMax.Swap(0), float64(read)/dt,
		float64(UpdateMaxUs.Swap(0))/1000, float64(TickMaxUs.Swap(0))/1000, strings.Join(busyPercent, " "),
		strings.Join(top, " "))
}
