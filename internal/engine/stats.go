package engine

import (
	"errors"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"azaleajs/internal/js"
	"azaleajs/internal/osthread"
)

const histogramBuckets = 112

type Histogram struct {
	buckets [histogramBuckets]atomic.Uint64
}

func NewHistogram() *Histogram {
	return &Histogram{}
}

func histogramIndex(micros uint64) int {
	if micros == 0 {
		return 0
	}
	top := 63 - bits.LeadingZeros64(micros)
	var nextTwo int
	if top >= 2 {
		nextTwo = int((micros >> (top - 2)) & 3)
	} else {
		nextTwo = int((micros << (2 - top)) & 3)
	}
	return min(top*4+nextTwo+1, histogramBuckets-1)
}

func upperEdgeMicros(index int) float64 {
	if index == 0 {
		return 0
	}
	top := (index - 1) / 4
	fraction := (index - 1) % 4
	return math.Pow(2, float64(top)) * (1 + (float64(fraction)+1)/4)
}

func (h *Histogram) RecordMicros(micros uint64) {
	h.buckets[histogramIndex(micros)].Add(1)
}

func (h *Histogram) Snapshot() []uint64 {
	counts := make([]uint64, histogramBuckets)
	for index := range h.buckets {
		counts[index] = h.buckets[index].Load()
	}
	return counts
}

func QuantileMs(counts []uint64, p float64) float64 {
	var total uint64
	for _, count := range counts {
		total += count
	}
	if total == 0 {
		return 0
	}
	wanted := max(floatToU64(math.Ceil(p*float64(total))), 1)
	var seen uint64
	for index, count := range counts {
		seen += count
		if seen >= wanted {
			return upperEdgeMicros(index) / 1000
		}
	}
	return upperEdgeMicros(histogramBuckets-1) / 1000
}

// Rust's `as u64`: saturating, NaN and negatives to 0.
func floatToU64(value float64) uint64 {
	switch {
	case !(value > 0):
		return 0
	case value >= math.MaxUint64:
		return math.MaxUint64
	default:
		return uint64(value)
	}
}

func storeMax(target *atomic.Uint64, value uint64) {
	for {
		current := target.Load()
		if value <= current || target.CompareAndSwap(current, value) {
			return
		}
	}
}

type IDSet struct {
	mu  sync.Mutex
	ids map[uint64]struct{}
}

func NewIDSet() *IDSet {
	return &IDSet{ids: map[uint64]struct{}{}}
}

func (s *IDSet) Insert(id uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, present := s.ids[id]; present {
		return false
	}
	s.ids[id] = struct{}{}
	return true
}

func (s *IDSet) Remove(id uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, present := s.ids[id]; !present {
		return false
	}
	delete(s.ids, id)
	return true
}

func (s *IDSet) Contains(id uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, present := s.ids[id]
	return present
}

const (
	ConnectLines   uint64 = 3
	BadStreamLines uint64 = 3
	JoinsKept             = 65_536
	Ring                  = 1024
	TickBudgetMs          = 50.0
	Window                = 10 * time.Second
)

type Stats struct {
	started  time.Time
	Quitting *IDSet

	Connected          atomic.Uint64 `counter:"connected"`
	InPlay             atomic.Uint64 `counter:"in_play"`
	FailedConnect      atomic.Uint64 `counter:"failed_connect"`
	Lost               atomic.Uint64 `counter:"lost"`
	Kicks              atomic.Uint64 `counter:"kicks"`
	KicksTimeout       atomic.Uint64 `counter:"kicks_timeout"`
	KicksRefused       atomic.Uint64 `counter:"kicks_refused"`
	KicksOther         atomic.Uint64 `counter:"kicks_other"`
	Online             atomic.Uint64 `counter:"online"`
	Sessions           atomic.Uint64 `counter:"sessions"`
	Rejoins            atomic.Uint64 `counter:"rejoins,script"`
	Ticks              atomic.Uint64 `counter:"ticks"`
	Moves              atomic.Uint64 `counter:"moves"`
	Digs               atomic.Uint64 `counter:"digs,script"`
	Places             atomic.Uint64 `counter:"places,script"`
	Attacks            atomic.Uint64 `counter:"attacks,script"`
	Chats              atomic.Uint64 `counter:"chats,script"`
	Commands           atomic.Uint64 `counter:"commands,script"`
	Deaths             atomic.Uint64 `counter:"deaths"`
	Chunks             atomic.Uint64 `counter:"chunks"`
	Packets            atomic.Uint64 `counter:"packets"`
	RxBytes            atomic.Uint64 `counter:"rx_bytes"`
	PathsFound         atomic.Uint64 `counter:"paths_found,script"`
	PathsPartial       atomic.Uint64 `counter:"paths_partial,script"`
	PathsNone          atomic.Uint64 `counter:"paths_none,script"`
	PlanNs             atomic.Uint64 `counter:"plan_ns,script"`
	GoalsReached       atomic.Uint64 `counter:"goals_reached,script"`
	GoalsFailed        atomic.Uint64 `counter:"goals_failed,script"`
	EntitiesAdded      atomic.Uint64 `counter:"entities_added"`
	GameTicks          atomic.Uint64 `counter:"game_ticks"`
	GameWallNs         atomic.Uint64 `counter:"game_wall_ns"`
	BadStream          atomic.Uint64 `counter:"bad_stream"`
	Problems           atomic.Uint64 `counter:"problems,script"`
	PathNodes          atomic.Uint64 `counter:"path_nodes"`
	DecodeSkipped      atomic.Uint64 `counter:"decode_skipped"`
	TicksGivenUp       atomic.Uint64 `counter:"ticks_given_up"`
	Logins             atomic.Uint64 `counter:"logins"`
	ConnectAttempts    atomic.Uint64 `counter:"connect_attempts"`
	Disconnects        atomic.Uint64 `counter:"disconnects"`
	Errors             atomic.Uint64 `counter:"errors,script"`
	PositionPackets    atomic.Uint64 `counter:"position_packets"`
	PlaceAttempts      atomic.Uint64 `counter:"place_attempts,script"`
	BreakAttempts      atomic.Uint64 `counter:"break_attempts,script"`
	PlannerInvocations atomic.Uint64 `counter:"planner_invocations"`
	PlannerFailures    atomic.Uint64 `counter:"planner_failures"`
	PathRequests       atomic.Uint64 `counter:"path_requests"`
	PathCancels        atomic.Uint64 `counter:"path_cancels"`

	RTTHistogram *Histogram
	AckHistogram *Histogram
	UpdateTime   *Histogram
	TickTime     *Histogram

	Joins      *Samples
	LoginTimes *Samples
	PathTimes  *Samples
	PlanTimes  *Samples

	Configuring *IDSet

	linesMu    sync.Mutex
	badStreams []js.BadStream
	notes      []ConnectionNote

	encryptionMu      sync.Mutex
	encryptionRefused map[string]struct{}

	inPlayMu    sync.Mutex
	everInPlay  map[string]struct{}
	workersMu   sync.RWMutex
	workers     map[string]int
	countsMu    sync.Mutex
	workerCount map[int]*workerLines

	windowMu   sync.Mutex
	windowFrom *Reading
	windowNext *Reading

	Sprinting     atomic.Bool
	GameTimeFirst atomic.Uint64
	GameTimeLast  atomic.Uint64
}

type workerLines struct {
	failedConnects uint64
	badStreams     uint64
}

const noWorker = -1

// counterField is a counter of Stats: its name, where it is in Stats, and whether scripts may add to it (AddNamed).
type counterField struct {
	name   string
	offset uintptr
	script bool
}

func (f counterField) of(s *Stats) *atomic.Uint64 {
	return (*atomic.Uint64)(unsafe.Add(unsafe.Pointer(s), f.offset))
}

// counterFields are the fields of Stats tagged `counter`, in their order; counterByName finds them by name.
var counterFields, counterByName = func() ([]counterField, map[string]counterField) {
	var fields []counterField
	byName := map[string]counterField{}
	stats := reflect.TypeFor[Stats]()
	for index := range stats.NumField() {
		field := stats.Field(index)
		name, options, tagged := strings.Cut(field.Tag.Get("counter"), ",")
		if name == "" {
			continue
		}
		counter := counterField{name: name, offset: field.Offset, script: tagged && options == "script"}
		fields = append(fields, counter)
		byName[name] = counter
	}
	return fields, byName
}()

var _ js.Stats = (*Stats)(nil)

func NewStats() *Stats {
	started := time.Now()
	return &Stats{
		started:           started,
		Quitting:          NewIDSet(),
		RTTHistogram:      NewHistogram(),
		AckHistogram:      NewHistogram(),
		UpdateTime:        NewHistogram(),
		TickTime:          NewHistogram(),
		Joins:             NewSamples(JoinsKept),
		LoginTimes:        NewSamples(Ring),
		PathTimes:         NewSamples(Ring),
		PlanTimes:         NewSamples(Ring),
		Configuring:       NewIDSet(),
		encryptionRefused: map[string]struct{}{},
		everInPlay:        map[string]struct{}{},
		workers:           map[string]int{},
		workerCount:       map[int]*workerLines{},
		windowFrom:        zeroReading(started),
		windowNext:        zeroReading(started),
	}
}

func (s *Stats) Started() time.Time {
	return s.started
}

func (s *Stats) Values() []js.Counter {
	values := make([]js.Counter, len(counterFields))
	for index, counter := range counterFields {
		values[index] = js.Counter{Name: counter.name, Value: counter.of(s).Load()}
	}
	return values
}

// game_time_first and game_time_last are not counters (Rust reads the atomics directly); the Go run reads them by name.
func (s *Stats) Get(name string) uint64 {
	switch name {
	case "game_time_first":
		return s.GameTimeFirst.Load()
	case "game_time_last":
		return s.GameTimeLast.Load()
	}
	if counter, ok := counterByName[name]; ok {
		return counter.of(s).Load()
	}
	return 0
}

func (s *Stats) AddNamed(name string, amount uint64) {
	if counter, ok := counterByName[name]; ok && counter.script {
		counter.of(s).Add(amount)
	}
}

// Count adds delta to the counter called name, as the Rust build's Bedrock session does with fetch_add and fetch_sub
// (a negative delta wraps the same way).
func (s *Stats) Count(name string, delta int64) {
	if counter, ok := counterByName[name]; ok {
		counter.of(s).Add(uint64(delta))
	}
}

func (s *Stats) RecordLoginTime(millis uint64) {
	s.LoginTimes.Record(millis)
}

func (s *Stats) RecordInPlay(bot string) bool {
	s.inPlayMu.Lock()
	_, seen := s.everInPlay[bot]
	if !seen {
		s.everInPlay[bot] = struct{}{}
	}
	s.inPlayMu.Unlock()
	if !seen {
		s.InPlay.Add(1)
	}
	return !seen
}

func (s *Stats) RecordJoin(millis uint64) {
	s.Joins.Record(millis)
}

func (s *Stats) JoinTimes() js.JoinTimes {
	return s.Joins.Times()
}

func (s *Stats) JoinTimesRecent(count int) js.JoinTimes {
	return s.Joins.Recent(count)
}

func (s *Stats) RecordPlan(millis uint64, found bool) {
	s.PlannerInvocations.Add(1)
	if !found {
		s.PlannerFailures.Add(1)
	}
	s.PlanTimes.Record(millis)
}

func (s *Stats) RecordAck(micros uint64) {
	s.AckHistogram.RecordMicros(micros)
}

func (s *Stats) RecordRTT(micros uint64) {
	s.RTTHistogram.RecordMicros(micros)
}

func (s *Stats) SetSprinting(on bool) {
	s.Sprinting.Store(on)
}

func (s *Stats) RTT() []uint64 {
	return s.RTTHistogram.Snapshot()
}

func (s *Stats) Ack() []uint64 {
	return s.AckHistogram.Snapshot()
}

func (s *Stats) QuantileMillis(counts []uint64, p float64) float64 {
	return QuantileMs(counts, p)
}

func (s *Stats) RecentLogins(count int) js.JoinTimes {
	return s.LoginTimes.Recent(count)
}

// Latencies are the report's login, path and plan times. The Rust build reads them through Metrics::of, which moves the
// metrics window on as any metrics read does; so does this.
func (s *Stats) Latencies() js.Latencies {
	s.Recent()
	return js.Latencies{Login: s.LoginTimes.Recent(Ring), Path: s.PathTimes.Recent(Ring), Plan: s.PlanTimes.Recent(Ring)}
}

func (s *Stats) SetWorkers(workers []js.BotWorker) {
	dealt := make(map[string]int, len(workers))
	for _, worker := range workers {
		dealt[worker.Bot] = worker.Worker
	}
	s.workersMu.Lock()
	s.workers = dealt
	s.workersMu.Unlock()
	s.countsMu.Lock()
	clear(s.workerCount)
	s.countsMu.Unlock()
}

func (s *Stats) countOnWorker(bot string, badStream bool) uint64 {
	s.workersMu.RLock()
	worker, dealt := s.workers[bot]
	s.workersMu.RUnlock()
	if !dealt {
		worker = noWorker
	}
	s.countsMu.Lock()
	defer s.countsMu.Unlock()
	lines, present := s.workerCount[worker]
	if !present {
		lines = &workerLines{}
		s.workerCount[worker] = lines
	}
	count := &lines.failedConnects
	if badStream {
		count = &lines.badStreams
	}
	*count++
	return *count - 1
}

func (s *Stats) RecordFailedConnect(bot, err string) {
	s.FailedConnect.Add(1)
	if s.countOnWorker(bot, false) < ConnectLines {
		s.addNote(ConnectFailed{Bot: bot, Error: err})
	}
}

func (s *Stats) RecordDisconnected(bot, state, reason string) {
	switch KickReasonOf(reason) {
	case KickTimeout:
		s.KicksTimeout.Add(1)
	case KickRefused:
		s.KicksRefused.Add(1)
	case KickOther:
		s.KicksOther.Add(1)
	}
	s.encryptionMu.Lock()
	_, refused := s.encryptionRefused[bot]
	delete(s.encryptionRefused, bot)
	s.encryptionMu.Unlock()
	if refused {
		return
	}
	s.addNote(Disconnected{Bot: bot, State: state, Reason: reason})
}

func (s *Stats) RecordEncryptionRequest(bot string) {
	s.encryptionMu.Lock()
	s.encryptionRefused[bot] = struct{}{}
	s.encryptionMu.Unlock()
	s.addNote(Encryption{Bot: bot})
}

func (s *Stats) RecordBadStream(bot, state string) {
	s.Errors.Add(1)
	s.BadStream.Add(1)
	if s.countOnWorker(bot, true) < BadStreamLines {
		s.linesMu.Lock()
		s.badStreams = append(s.badStreams, js.BadStream{Bot: bot, State: state})
		s.linesMu.Unlock()
	}
}

func (s *Stats) addNote(note ConnectionNote) {
	s.linesMu.Lock()
	s.notes = append(s.notes, note)
	s.linesMu.Unlock()
}

func (s *Stats) TakeBadStreams() []js.BadStream {
	s.linesMu.Lock()
	defer s.linesMu.Unlock()
	taken := s.badStreams
	s.badStreams = nil
	return taken
}

func (s *Stats) TakeConnectionNotes() []ConnectionNote {
	s.linesMu.Lock()
	defer s.linesMu.Unlock()
	taken := s.notes
	s.notes = nil
	return taken
}

func (s *Stats) TakeNotes() []string {
	notes := s.TakeConnectionNotes()
	lines := make([]string, len(notes))
	for index, note := range notes {
		lines[index] = note.Line()
	}
	return lines
}

func (s *Stats) ClearConnectionLines() {
	s.linesMu.Lock()
	s.notes = nil
	s.badStreams = nil
	s.linesMu.Unlock()
}

// Only threads a goroutine owns count: Go's scheduler threads carry the executable's name too, but each runs a share
// of every goroutine, so none stands for one part of the program as the Rust build's named threads do.
func (s *Stats) CPUMaxPercent() float64 {
	elapsed := float64(time.Since(s.started).Nanoseconds())
	if elapsed <= 0 {
		return 0
	}
	return float64(busiestOwnedThreadNs()) * 100 / elapsed
}

func busiestOwnedThreadNs() uint64 {
	var busiest uint64
	for _, thread := range ThreadCPUNs() {
		if strings.HasPrefix(thread.Name, "azaleajs") && osthread.Owned(thread.ID) && thread.Nanos > busiest {
			busiest = thread.Nanos
		}
	}
	return busiest
}

func (s *Stats) RSSMB() uint64 {
	return ProcessRSSMB()
}

type ConnectionNote interface {
	NoteBot() string
	Line() string
}

type ConnectFailed struct {
	Bot   string
	Error string
}

type Disconnected struct {
	Bot    string
	State  string
	Reason string
}

type Encryption struct {
	Bot string
}

func (n ConnectFailed) NoteBot() string { return n.Bot }
func (n Disconnected) NoteBot() string  { return n.Bot }
func (n Encryption) NoteBot() string    { return n.Bot }

func (n ConnectFailed) Line() string {
	return n.Bot + ": connect failed: " + n.Error
}

func (n Disconnected) Line() string {
	var text strings.Builder
	kept := 0
	for _, char := range n.Reason {
		if kept == 200 {
			break
		}
		if char >= ' ' && char <= '~' {
			text.WriteRune(char)
			kept++
		}
	}
	return n.Bot + ": disconnected in " + n.State + ": " + text.String()
}

func (n Encryption) Line() string {
	return n.Bot + ": the server asked for encryption: it is in online mode (set online-mode=false, or use --auth microsoft)"
}

var errnoNames = map[syscall.Errno]string{
	1:   "PERM",
	4:   "INTR",
	11:  "AGAIN",
	13:  "ACCES",
	23:  "NFILE",
	24:  "MFILE",
	98:  "ADDRINUSE",
	99:  "ADDRNOTAVAIL",
	100: "NETDOWN",
	101: "NETUNREACH",
	103: "CONNABORTED",
	104: "CONNRESET",
	105: "NOBUFS",
	110: "TIMEDOUT",
	111: "CONNREFUSED",
	112: "HOSTDOWN",
	113: "HOSTUNREACH",
}

func ErrnoName(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		if name, known := errnoNames[errno]; known {
			return name
		}
	}
	return err.Error()
}

type KickReason uint8

const (
	KickTimeout KickReason = iota
	KickRefused
	KickOther
)

var (
	timeoutWords = []string{"timed out", "timeout", "took too long to log in", "slow_login"}
	refusedWords = []string{"server is full", "server_full", "throttled", "too fast"}
)

func KickReasonOf(reason string) KickReason {
	text := kickText(reason)
	contains := func(word string) bool { return strings.Contains(text, word) }
	switch {
	case slices.ContainsFunc(timeoutWords, contains):
		return KickTimeout
	case slices.ContainsFunc(refusedWords, contains):
		return KickRefused
	default:
		return KickOther
	}
}

// strings.ToLower also folds non-ASCII (the Kelvin sign becomes `k`); Rust's to_ascii_lowercase does not.
func kickText(text string) string {
	lowered := []byte(text)
	for index, char := range lowered {
		if char >= 'A' && char <= 'Z' {
			lowered[index] = char + ('a' - 'A')
		}
	}
	return string(lowered)
}

type Samples struct {
	kept     int
	mu       sync.Mutex
	ring     []uint64
	start    int
	recorded atomic.Uint64
}

func NewSamples(kept int) *Samples {
	return &Samples{kept: max(kept, 1)}
}

func (s *Samples) Record(millis uint64) {
	s.mu.Lock()
	if len(s.ring) < s.kept {
		s.ring = append(s.ring, millis)
	} else {
		s.ring[s.start] = millis
		s.start = (s.start + 1) % s.kept
	}
	s.recorded.Add(1)
	s.mu.Unlock()
}

func (s *Samples) Recorded() uint64 {
	return s.recorded.Load()
}

func (s *Samples) newest(count uint64) []uint64 {
	length := uint64(len(s.ring))
	take := min(count, length)
	newest := make([]uint64, 0, take)
	for offset := length - take; offset < length; offset++ {
		newest = append(newest, s.ring[(uint64(s.start)+offset)%length])
	}
	return newest
}

func (s *Samples) Since(mark uint64) js.JoinTimes {
	s.mu.Lock()
	defer s.mu.Unlock()
	return JoinTimesOf(s.newest(saturatingSub(s.recorded.Load(), mark)))
}

func (s *Samples) Times() js.JoinTimes {
	return s.Recent(s.kept)
}

func (s *Samples) Recent(count int) js.JoinTimes {
	s.mu.Lock()
	defer s.mu.Unlock()
	return JoinTimesOf(s.newest(uint64(max(count, 0))))
}

func JoinTimesOf(samples []uint64) js.JoinTimes {
	if len(samples) == 0 {
		return js.JoinTimes{}
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)
	n := len(sorted)
	at := func(p float64) uint64 { return sorted[min(int(float64(n)*p), n-1)] }
	var sum uint64
	for _, sample := range sorted {
		sum += sample
	}
	return js.JoinTimes{Samples: n, P50Ms: at(0.5), P99Ms: at(0.99), MaxMs: sorted[n-1], AvgMs: sum / uint64(n)}
}

type Reading struct {
	At       time.Time
	values   []js.Counter
	rtt      []uint64
	ack      []uint64
	tickTime []uint64
	logins   uint64
	cpuNs    uint64
}

func TakeReading(s *Stats) *Reading {
	return &Reading{
		At:       time.Now(),
		values:   s.Values(),
		rtt:      s.RTTHistogram.Snapshot(),
		ack:      s.AckHistogram.Snapshot(),
		tickTime: s.TickTime.Snapshot(),
		logins:   s.LoginTimes.Recorded(),
		cpuNs:    ProcessCPUNs(),
	}
}

func zeroReading(at time.Time) *Reading {
	return &Reading{
		At:       at,
		rtt:      make([]uint64, histogramBuckets),
		ack:      make([]uint64, histogramBuckets),
		tickTime: make([]uint64, histogramBuckets),
		cpuNs:    ProcessCPUNs(),
	}
}

func (r *Reading) Get(name string) uint64 {
	for _, counter := range r.values {
		if counter.Name == name {
			return counter.Value
		}
	}
	return 0
}

func (r *Reading) RTT() []uint64 {
	return r.rtt
}

func (r *Reading) Ack() []uint64 {
	return r.ack
}

func (s *Stats) Reading() js.Reading {
	return TakeReading(s)
}

func (s *Stats) Interval(before, now js.Reading) js.Interval {
	return s.Between(before.(*Reading), now.(*Reading))
}

func histogramQuantile(counts []uint64, p float64) *float64 {
	for _, count := range counts {
		if count > 0 {
			quantile := QuantileMs(counts, p)
			return &quantile
		}
	}
	return nil
}

func minusCounts(now, before []uint64) []uint64 {
	difference := make([]uint64, len(now))
	for index, value := range now {
		var earlier uint64
		if index < len(before) {
			earlier = before[index]
		}
		difference[index] = saturatingSub(value, earlier)
	}
	return difference
}

func (s *Stats) Between(before, now *Reading) js.Interval {
	seconds := max(now.At.Sub(before.At), 0).Seconds()
	deltas := make(map[string]uint64, len(now.values))
	for _, counter := range now.values {
		deltas[counter.Name] = saturatingSub(counter.Value, before.Get(counter.Name))
	}
	wall := float64(deltas["game_wall_ns"])
	cpu := float64(saturatingSub(now.cpuNs, before.cpuNs))
	mark := max(before.logins, saturatingSub(now.logins, Ring))
	var login js.JoinTimes
	if now.logins > before.logins {
		login = s.LoginTimes.Since(mark)
	}
	var tps *float64
	if wall > 0 {
		rate := float64(deltas["game_ticks"]) * 1e9 / wall
		tps = &rate
	}
	var cpuPercent float64
	if seconds > 0 {
		cpuPercent = cpu * 100 / (seconds * 1e9)
	}
	rtt := minusCounts(now.rtt, before.rtt)
	ack := minusCounts(now.ack, before.ack)
	tick := minusCounts(now.tickTime, before.tickTime)
	interval := js.Interval{
		TPS:        tps,
		RTTP50Ms:   histogramQuantile(rtt, 0.5),
		RTTP99Ms:   histogramQuantile(rtt, 0.99),
		AckP50Ms:   histogramQuantile(ack, 0.5),
		AckP99Ms:   histogramQuantile(ack, 0.99),
		TickP99Ms:  histogramQuantile(tick, 0.99),
		Login:      login,
		CPUPercent: cpuPercent,
		Deltas:     deltas,
	}
	interval.ClientBehind = clientBehind(interval, s.Sprinting.Load())
	return interval
}

func clientBehind(interval js.Interval, sprinting bool) bool {
	if sprinting {
		return false
	}
	return interval.Delta("ticks_given_up") > 0 || (interval.TickP99Ms != nil && *interval.TickP99Ms > TickBudgetMs)
}

func (s *Stats) Recent() js.Interval {
	now := TakeReading(s)
	s.windowMu.Lock()
	if max(now.At.Sub(s.windowNext.At), 0) >= Window {
		s.windowFrom = s.windowNext
		s.windowNext = now
	}
	from := s.windowFrom
	s.windowMu.Unlock()
	return s.Between(from, now)
}

const clockTicksPerSecond = 100

func cpuNsOfStat(stat string) (uint64, bool) {
	closing := strings.LastIndexByte(stat, ')')
	if closing < 0 || closing+2 > len(stat) {
		return 0, false
	}
	fields := strings.Fields(stat[closing+2:])
	if len(fields) < 13 {
		return 0, false
	}
	user, _ := strconv.ParseUint(fields[11], 10, 64)
	system, _ := strconv.ParseUint(fields[12], 10, 64)
	return (user + system) * 1_000_000_000 / clockTicksPerSecond, true
}

func ProcessCPUNs() uint64 {
	stat, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return 0
	}
	nanos, _ := cpuNsOfStat(string(stat))
	return nanos
}

func ProcessRSSMB() uint64 {
	text, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(text))
	if len(fields) < 2 {
		return 0
	}
	pages, _ := strconv.ParseUint(fields[1], 10, 64)
	return pages * 4096 / (1024 * 1024)
}

type ThreadCPU struct {
	ID    int
	Name  string
	Nanos uint64
}

func ThreadCPUNs() []ThreadCPU {
	entries, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return nil
	}
	var threads []ThreadCPU
	for _, entry := range entries {
		path := filepath.Join("/proc/self/task", entry.Name())
		comm, _ := os.ReadFile(filepath.Join(path, "comm"))
		stat, err := os.ReadFile(filepath.Join(path, "stat"))
		if err != nil {
			continue
		}
		nanos, parsed := cpuNsOfStat(string(stat))
		if !parsed {
			continue
		}
		id, _ := strconv.Atoi(entry.Name())
		threads = append(threads, ThreadCPU{ID: id, Name: strings.TrimSpace(string(comm)), Nanos: nanos})
	}
	return threads
}
