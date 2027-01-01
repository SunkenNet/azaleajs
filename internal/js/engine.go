package js

import (
	"math"
	"sync/atomic"
	"time"

	"azaleajs/internal/js/jsonv"
)

// The boundary with the engine, which is not ported yet: what the runtimes and the run need of
// azaleajs_engine, as interfaces the engine (and the Bedrock client) will implement, and the plain data they pass.

type BotID = uint64

// Auth is how a bot logs in: AuthOffline or AuthMicrosoft.
type Auth interface {
	isAuth()
}

type AuthOffline struct{}

// AuthMicrosoft is a Microsoft login through the device-code flow, cached by email.
type AuthMicrosoft struct {
	Email string
}

func (AuthOffline) isAuth()   {}
func (AuthMicrosoft) isAuth() {}

// BotSpec is everything needed to start one bot.
type BotSpec struct {
	Username string
	// What a player types: `host`, `host:port` or an IP.
	Address      string
	Auth         Auth
	ViewDistance uint8
	// A bot with no server (tests).
	Simulated bool
	// The host the handshake names instead of the address's (nil: the address's).
	HandshakeHost *string
	// A folder or zip with Bedrock's vanilla resource pack (empty: none).
	BedrockAssets string
}

// ScanParams is the world scan's box and limits (azaleajs_engine::classes).
type ScanParams struct {
	Radius    int32
	Down      int32
	Up        int32
	PerClass  int
	Rays      int
	DarkRange int32
}

// BotMsg is what the engine tells a runtime about one of its bots: Started, an event, Tick or Ended.
type BotMsg interface {
	Bot() BotID
}

// Started: the bot's entity exists and ops can be sent to it (it may still be logging in).
type Started struct {
	ID  BotID
	Ctl Backend
}

// Event is azalea's Event name or the clientbound packet's, with its JSON.
type Event struct {
	ID   BotID
	Name string
	Data jsonv.Value
}

// PositionedSound carries the packet's fixed-point coordinates in eighths of a block.
// In crowds these arrive by the thousand, so keep the numbers native up to the JS listener.
type PositionedSound struct {
	ID            BotID
	Name          string
	X, Y, Z       int32
	Volume, Pitch float32
}

func (m PositionedSound) Bot() BotID { return m.ID }

// BlockUpdates is blocks the server changed, in its order: x, y, z and the new state of each. A `blockUpdate` for each
// of them is most of what a crowd's scripts are told.
type BlockUpdates struct {
	ID     BotID
	Blocks []int32
}

func (m BlockUpdates) Bot() BotID { return m.ID }

// Tick: game ticks passed for the bot. While one Tick is still queued later ticks only add to Ticks, which the
// runtime takes with a swap to 0.
type Tick struct {
	ID    BotID
	Ticks *atomic.Uint32
}

// Ended: the bot is gone. No more messages follow for it.
type Ended struct {
	ID     BotID
	Reason string
}

func (m Started) Bot() BotID { return m.ID }
func (m Event) Bot() BotID   { return m.ID }
func (m Tick) Bot() BotID    { return m.ID }
func (m Ended) Bot() BotID   { return m.ID }

// BotSink takes a runtime's bot messages; it never blocks.
type BotSink interface {
	Send(message BotMsg)
}

// TickSink is a BotSink that can take the ticks of a group of bots as one: waking its runtime for each of them costs
// more than most take there.
type TickSink interface {
	BotSink
	// HoldTicks has the sink keep each Tick from now on until ticks are handed over or something else comes.
	HoldTicks()
	// HandOverTicks gives the runtime what is held, if anything is, and with last set ends one HoldTicks.
	HandOverTicks(last bool)
}

// Engine is one ECS of bots.
type Engine interface {
	NextBotID() BotID
	// Spawn starts a bot; its messages go to sink.
	Spawn(id BotID, spec BotSpec, sink BotSink)
	// QuitBeforeStart closes a bot its script let go of before its client started: marked as quitting, then
	// disconnected.
	QuitBeforeStart(ctl Backend)
	Stats() Stats
	Sprint() Sprint
	// SnapshotTick is the tick of the engine's latest world snapshot.
	SnapshotTick() uint64
}

// ScriptIdle is what a runtime reports to sprint's gate while it sleeps with nothing due.
const ScriptIdle uint64 = math.MaxUint64

// Sprint is an engine's sprint gate (`run --sprint`).
type Sprint interface {
	// Ticks are the engine's game ticks since sprint went on.
	Ticks() uint64
	SetOn(on bool)
	// RegisterScript gives a runtime the tick it has handled everything for, which it keeps up to date.
	RegisterScript() *atomic.Uint64
	// Refused is why the run cannot sprint, if it cannot.
	Refused() (string, bool)
	EndedByServer() uint64
	Report() jsonv.Value
}

type Counter struct {
	Name  string
	Value uint64
}

// JoinTimes are latencies in milliseconds over some samples.
type JoinTimes struct {
	Samples int
	P50Ms   uint64
	P99Ms   uint64
	MaxMs   uint64
	AvgMs   uint64
}

type Latencies struct {
	Login JoinTimes
	Path  JoinTimes
	Plan  JoinTimes
}

type BadStream struct {
	Bot   string
	State string
}

type BotWorker struct {
	Bot    string
	Worker int
}

// Reading is the counters at one moment.
type Reading interface {
	Get(name string) uint64
}

// Interval is what happened between two readings; a nil measure was not measured.
type Interval struct {
	TPS          *float64
	RTTP50Ms     *float64
	RTTP99Ms     *float64
	AckP50Ms     *float64
	AckP99Ms     *float64
	TickP99Ms    *float64
	Login        JoinTimes
	CPUPercent   float64
	Deltas       map[string]uint64
	ClientBehind bool
}

func (i Interval) Delta(name string) uint64 {
	return i.Deltas[name]
}

// Stats are an engine's counters and histograms (azaleajs_engine::stats). Get knows every counter's name, the gauges
// (`online`) and the raw ones the run reads (`game_ticks`, `game_wall_ns`, `game_time_first`, `game_time_last`,
// `connect_attempts`, `sessions`, `lost`).
type Stats interface {
	Values() []Counter
	Get(name string) uint64
	AddNamed(name string, amount uint64)
	RecordPlan(millis uint64, found bool)
	RecordAck(micros uint64)
	SetSprinting(on bool)
	// RTT and Ack are histogram snapshots, read by QuantileMillis.
	RTT() []uint64
	Ack() []uint64
	QuantileMillis(counts []uint64, p float64) float64
	RecentLogins(count int) JoinTimes
	Latencies() Latencies
	Started() time.Time
	// CPUMaxPercent is the busiest azaleajs thread's CPU since the start, in percent of one core.
	CPUMaxPercent() float64
	RSSMB() uint64
	SetWorkers(workers []BotWorker)
	TakeBadStreams() []BadStream
	// TakeNotes are the connection lines noted since the last take.
	TakeNotes() []string
	ClearConnectionLines()
	Reading() Reading
	Interval(before, now Reading) Interval
}

// GameData is the process's game data: azalea's registries, the tool table, block states, the shared class table
// and the server jar's data (azaleajs_engine::registry, classes, gamedata).
type GameData interface {
	RegistryJSON() string
	// MiningJSON is the tool table of a block, or nil.
	MiningJSON(block string) jsonv.Value
	// StateInfo is a block state as JSON, or nil for no such state.
	StateInfo(id uint32) jsonv.Value
	SetClassTable(blocks, items, entities []uint16) (uint64, error)
	ClassTable() (ClassTable, bool)
	Query(what string, args jsonv.Value) (jsonv.Value, error)
}

type ClassTable struct {
	Generation uint64
	Blocks     []uint16
	Items      []uint16
	Entities   []uint16
}

// Diag is the engine's runtime diagnostics (azaleajs_engine::diag).
type Diag interface {
	Enabled() bool
	Register(queueLen func() int) RuntimeDiag
}

type RuntimeDiag interface {
	Busy(spent time.Duration)
	Handled(kind string, spent time.Duration)
}

// Bedrock starts Bedrock clients, which run in process and take ops at once.
type Bedrock interface {
	// Available says why a Bedrock run cannot start, if it cannot.
	Available() error
	Spawn(id BotID, spec BotSpec, sink BotSink, stats Stats) (Backend, error)
}
