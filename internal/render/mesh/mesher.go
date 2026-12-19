package mesh

import (
	"cmp"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"azaleajs/internal/core"
	"azaleajs/internal/world"
)

type job struct {
	prio float32
	spos core.ChunkSectionPos
}

type sharedQueue struct {
	mu      sync.Mutex
	wake    *sync.Cond
	jobs    []job
	next    int
	stopped bool
}

func newSharedQueue() *sharedQueue {
	q := &sharedQueue{}
	q.wake = sync.NewCond(&q.mu)
	return q
}

func (q *sharedQueue) pop(quit *atomic.Bool) (job, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for {
		if q.stopped || quit.Load() {
			return job{}, false
		}
		if q.next < len(q.jobs) {
			j := q.jobs[q.next]
			q.next++
			return j, true
		}
		q.wake.Wait()
	}
}

func (q *sharedQueue) replace(jobs []job) {
	q.mu.Lock()
	q.jobs = jobs
	q.next = 0
	q.mu.Unlock()
	q.wake.Broadcast()
}

func (q *sharedQueue) stop() {
	q.mu.Lock()
	q.stopped = true
	q.mu.Unlock()
	q.wake.Broadcast()
}

func prioritize(vis *VisibilitySnapshot, dirty map[core.ChunkSectionPos]struct{}) []job {
	var jobs []job
	side := int(vis.Radius*2 + 1)
	for i, entry := range vis.Data {
		if entry == 0 {
			continue
		}
		y := i / (side * side)
		rem := i % (side * side)
		z := rem / side
		x := rem % side
		spos := core.ChunkSectionPos{X: vis.CX + int32(x) - vis.Radius, Y: vis.MinY + int32(y), Z: vis.CZ + int32(z) - vis.Radius}
		if _, ok := dirty[spos]; !ok {
			continue
		}
		prio, _ := vis.SectionDepth(spos)
		jobs = append(jobs, job{prio: prio, spos: spos})
	}
	slices.SortStableFunc(jobs, func(a, b job) int {
		if a.prio != a.prio || b.prio != b.prio {
			return 0
		}
		return cmp.Compare(b.prio, a.prio)
	})
	return jobs
}

type worker struct {
	quit atomic.Bool
}

// Mesher meshes dirty sections on worker goroutines. Sections only become jobs when a visibility snapshot arrives:
// each snapshot replaces the queue with the dirty sections it sees, deepest first.
type Mesher struct {
	assets *BlockAssets
	world  *world.World
	biomes []BiomeElement

	dirtyMu sync.Mutex
	dirty   map[core.ChunkSectionPos]struct{}

	queue *sharedQueue

	visMu     sync.Mutex
	latestVis *VisibilitySnapshot
	visWake   chan struct{}

	resultsMu sync.Mutex
	results   []MeshResult

	workersMu sync.Mutex
	workers   []*worker
	wg        sync.WaitGroup

	closed    chan struct{}
	closeOnce sync.Once

	totalMeshNanos atomic.Uint64
	totalMeshes    atomic.Uint64
}

// NewMesher starts workers goroutines; workers <= 0 means half the CPUs, at least one.
func NewMesher(a *BlockAssets, w *world.World, workers int) *Mesher {
	if workers <= 0 {
		workers = max(runtime.NumCPU()/2, 1)
	}
	m := &Mesher{
		assets:  a,
		world:   w,
		biomes:  BiomeRegistry(w.Registries()),
		dirty:   map[core.ChunkSectionPos]struct{}{},
		queue:   newSharedQueue(),
		visWake: make(chan struct{}, 1),
		closed:  make(chan struct{}),
	}
	m.wg.Add(1)
	go m.visibilityLoop()
	m.SetWorkers(workers)
	return m
}

func (m *Mesher) World() *world.World { return m.world }

func (m *Mesher) SubmitSection(spos core.ChunkSectionPos) {
	m.dirtyMu.Lock()
	m.dirty[spos] = struct{}{}
	m.dirtyMu.Unlock()
}

func (m *Mesher) SubmitChunk(pos core.ChunkPos) {
	minY := m.world.Chunks.MinY() / 16
	maxY := minY + int32(m.world.Chunks.Height()/16)
	m.dirtyMu.Lock()
	for y := minY; y < maxY; y++ {
		m.dirty[core.ChunkSectionPos{X: pos.X, Y: y, Z: pos.Z}] = struct{}{}
	}
	m.dirtyMu.Unlock()
}

// UpdateVisibility hands a snapshot to the reprioritising goroutine. Snapshots not yet taken are replaced, since
// each one rebuilds the whole queue.
func (m *Mesher) UpdateVisibility(s VisibilitySnapshot) {
	m.visMu.Lock()
	m.latestVis = &s
	m.visMu.Unlock()
	select {
	case m.visWake <- struct{}{}:
	default:
	}
}

func (m *Mesher) visibilityLoop() {
	defer m.wg.Done()
	for {
		select {
		case <-m.closed:
			return
		case <-m.visWake:
		}
		m.visMu.Lock()
		vis := m.latestVis
		m.latestVis = nil
		m.visMu.Unlock()
		if vis == nil {
			continue
		}
		m.dirtyMu.Lock()
		dirty := make(map[core.ChunkSectionPos]struct{}, len(m.dirty))
		for spos := range m.dirty {
			dirty[spos] = struct{}{}
		}
		m.dirtyMu.Unlock()
		m.queue.replace(prioritize(vis, dirty))
	}
}

func (m *Mesher) Poll() (MeshResult, bool) {
	m.resultsMu.Lock()
	defer m.resultsMu.Unlock()
	if len(m.results) == 0 {
		return MeshResult{}, false
	}
	result := m.results[0]
	m.results[0] = MeshResult{}
	m.results = m.results[1:]
	if len(m.results) == 0 {
		m.results = nil
	}
	return result, true
}

func (m *Mesher) takeDirty(spos core.ChunkSectionPos) bool {
	m.dirtyMu.Lock()
	defer m.dirtyMu.Unlock()
	if _, ok := m.dirty[spos]; !ok {
		return false
	}
	delete(m.dirty, spos)
	return true
}

func (m *Mesher) runWorker(w *worker) {
	defer m.wg.Done()
	for {
		j, ok := m.queue.pop(&w.quit)
		if !ok {
			return
		}
		if !m.takeDirty(j.spos) {
			continue
		}
		local, ok := BuildLocalSection(m.world, j.spos)
		if !ok {
			continue
		}
		start := time.Now()
		result := MeshSection(local, m.biomes, m.assets)
		m.totalMeshNanos.Add(uint64(time.Since(start).Nanoseconds()))
		m.totalMeshes.Add(1)
		m.resultsMu.Lock()
		m.results = append(m.results, result)
		m.resultsMu.Unlock()
	}
}

func (m *Mesher) SetWorkers(n int) {
	n = max(n, 0)
	m.workersMu.Lock()
	defer m.workersMu.Unlock()
	select {
	case <-m.closed:
		return
	default:
	}
	for len(m.workers) < n {
		w := &worker{}
		m.workers = append(m.workers, w)
		m.wg.Add(1)
		go m.runWorker(w)
	}
	if len(m.workers) > n {
		for _, w := range m.workers[n:] {
			w.quit.Store(true)
		}
		m.workers = m.workers[:n]
		m.queue.mu.Lock()
		m.queue.mu.Unlock()
		m.queue.wake.Broadcast()
	}
}

func (m *Mesher) Workers() int {
	m.workersMu.Lock()
	defer m.workersMu.Unlock()
	return len(m.workers)
}

func (m *Mesher) AverageMeshTimeMs() float32 {
	count := m.totalMeshes.Load()
	if count == 0 {
		return 0
	}
	return float32(m.totalMeshNanos.Load()) / float32(count) / 1_000_000
}

func (m *Mesher) Close() {
	m.closeOnce.Do(func() {
		m.workersMu.Lock()
		close(m.closed)
		for _, w := range m.workers {
			w.quit.Store(true)
		}
		m.workers = nil
		m.workersMu.Unlock()
		m.queue.stop()
	})
	m.wg.Wait()
}
