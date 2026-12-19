package engine

import (
	"math"
	"strconv"
	"strings"

	"azaleajs/internal/js"
)

type Metrics struct {
	InPlay                uint64
	ConnectAttempts       uint64
	LoginsCompleted       uint64
	Spawns                uint64
	Disconnects           uint64
	Reconnects            uint64
	Kicks                 uint64
	Errors                uint64
	PositionPacketsSent   uint64
	PathfinderInvocations uint64
	PathfinderFailures    uint64
	PlannerInvocations    uint64
	PlannerFailures       uint64
	PlaceAttempts         uint64
	BreakAttempts         uint64
	Login                 js.JoinTimes
	Path                  js.JoinTimes
	Plan                  js.JoinTimes
	KicksTimeout          uint64
	KicksRefused          uint64
	KicksOther            uint64
	TicksGivenUp          uint64
	ServerTPS             *float64
	RTTP50Ms              *float64
	RTTP99Ms              *float64
	AckP50Ms              *float64
	AckP99Ms              *float64
	ClientTickP99Ms       *float64
	CPUPercent            float64
	RSSMB                 uint64
}

func metricRound(value float64) float64 {
	return math.Round(value*100) / 100
}

func metricRoundOf(value *float64) *float64 {
	if value == nil {
		return nil
	}
	rounded := metricRound(*value)
	return &rounded
}

func MetricsOf(s *Stats) Metrics {
	recent := s.Recent()
	return Metrics{
		InPlay:                s.Online.Load(),
		ConnectAttempts:       s.ConnectAttempts.Load(),
		LoginsCompleted:       s.Logins.Load(),
		Spawns:                s.Sessions.Load(),
		Disconnects:           s.Disconnects.Load(),
		Reconnects:            s.Rejoins.Load(),
		Kicks:                 s.Kicks.Load(),
		Errors:                s.Errors.Load(),
		PositionPacketsSent:   s.PositionPackets.Load(),
		PathfinderInvocations: s.PathsFound.Load() + s.PathsPartial.Load() + s.PathsNone.Load(),
		PathfinderFailures:    s.PathsNone.Load(),
		PlannerInvocations:    s.PlannerInvocations.Load(),
		PlannerFailures:       s.PlannerFailures.Load(),
		PlaceAttempts:         s.PlaceAttempts.Load(),
		BreakAttempts:         s.BreakAttempts.Load(),
		Login:                 s.LoginTimes.Recent(Ring),
		Path:                  s.PathTimes.Recent(Ring),
		Plan:                  s.PlanTimes.Recent(Ring),
		KicksTimeout:          s.KicksTimeout.Load(),
		KicksRefused:          s.KicksRefused.Load(),
		KicksOther:            s.KicksOther.Load(),
		TicksGivenUp:          s.TicksGivenUp.Load(),
		ServerTPS:             metricRoundOf(recent.TPS),
		RTTP50Ms:              metricRoundOf(recent.RTTP50Ms),
		RTTP99Ms:              metricRoundOf(recent.RTTP99Ms),
		AckP50Ms:              metricRoundOf(recent.AckP50Ms),
		AckP99Ms:              metricRoundOf(recent.AckP99Ms),
		ClientTickP99Ms:       metricRoundOf(recent.TickP99Ms),
		CPUPercent:            math.Round(recent.CPUPercent),
		RSSMB:                 ProcessRSSMB(),
	}
}

func metricFloat(value float64) string {
	switch {
	case math.IsNaN(value):
		return "NaN"
	case math.IsInf(value, 1):
		return "inf"
	case math.IsInf(value, -1):
		return "-inf"
	default:
		return strconv.FormatFloat(value, 'f', -1, 64)
	}
}

func (m Metrics) Prometheus() string {
	var text strings.Builder
	text.Grow(2048)
	metric := func(name, kind, help string, value uint64) {
		text.WriteString("# HELP " + name + " " + help + "\n# TYPE " + name + " " + kind + "\n" + name + " " +
			strconv.FormatUint(value, 10) + "\n")
	}
	metric("azaleajs_in_play", "gauge", "Bots currently in play state", m.InPlay)
	metric("azaleajs_connect_attempts_total", "counter", "Cumulative connect attempts", m.ConnectAttempts)
	metric("azaleajs_logins_total", "counter", "Cumulative login completions", m.LoginsCompleted)
	metric("azaleajs_spawns_total", "counter", "Cumulative spawns received", m.Spawns)
	metric("azaleajs_disconnects_total", "counter", "Cumulative disconnects", m.Disconnects)
	metric("azaleajs_reconnects_total", "counter", "Cumulative reconnect attempts", m.Reconnects)
	metric("azaleajs_kicks_total", "counter", "Cumulative kicks (server-initiated disconnects)", m.Kicks)
	metric("azaleajs_errors_total", "counter", "Cumulative bot errors", m.Errors)
	metric("azaleajs_position_packets_total", "counter", "Cumulative position packets sent", m.PositionPacketsSent)
	metric("azaleajs_pathfinder_invocations_total", "counter", "Cumulative pathfinder calls", m.PathfinderInvocations)
	metric("azaleajs_pathfinder_failures_total", "counter", "Cumulative pathfinder failures", m.PathfinderFailures)
	metric("azaleajs_planner_invocations_total", "counter", "Cumulative GOAP planner calls", m.PlannerInvocations)
	metric("azaleajs_planner_failures_total", "counter", "Cumulative GOAP planner failures", m.PlannerFailures)
	metric("azaleajs_place_attempts_total", "counter", "Cumulative block place attempts", m.PlaceAttempts)
	metric("azaleajs_break_attempts_total", "counter", "Cumulative block break attempts", m.BreakAttempts)
	metric("azaleajs_login_latency_p99_ms", "gauge", "Login latency p99", m.Login.P99Ms)
	metric("azaleajs_login_latency_avg_ms", "gauge", "Login latency avg", m.Login.AvgMs)
	metric("azaleajs_login_latency_max_ms", "gauge", "Login latency max", m.Login.MaxMs)
	metric("azaleajs_pathfinder_latency_p99_ms", "gauge", "Pathfinder latency p99", m.Path.P99Ms)
	metric("azaleajs_pathfinder_latency_avg_ms", "gauge", "Pathfinder latency avg", m.Path.AvgMs)
	metric("azaleajs_planner_latency_p99_ms", "gauge", "Planner latency p99", m.Plan.P99Ms)
	metric("azaleajs_planner_latency_avg_ms", "gauge", "Planner latency avg", m.Plan.AvgMs)
	metric("azaleajs_ticks_given_up_total", "counter",
		"Cumulative game ticks the client skipped to catch up (per bot)", m.TicksGivenUp)
	text.WriteString("# HELP azaleajs_kicks_by_reason_total Cumulative kicks by reason (timeout; refused: full or " +
		"throttled; other)\n# TYPE azaleajs_kicks_by_reason_total counter\n")
	for _, kick := range []struct {
		reason string
		value  uint64
	}{{"timeout", m.KicksTimeout}, {"refused", m.KicksRefused}, {"other", m.KicksOther}} {
		text.WriteString("azaleajs_kicks_by_reason_total{reason=\"" + kick.reason + "\"} " +
			strconv.FormatUint(kick.value, 10) + "\n")
	}
	gauge := func(name, help string, value *float64) {
		shown := "NaN"
		if value != nil {
			shown = metricFloat(*value)
		}
		text.WriteString("# HELP " + name + " " + help + "\n# TYPE " + name + " gauge\n" + name + " " + shown + "\n")
	}
	cpu := m.CPUPercent
	rss := float64(m.RSSMB)
	gauge("azaleajs_server_tps", "Server ticks per second (recent window)", m.ServerTPS)
	gauge("azaleajs_rtt_p50_ms", "Ping round trip p50 (recent window)", m.RTTP50Ms)
	gauge("azaleajs_rtt_p99_ms", "Ping round trip p99 (recent window)", m.RTTP99Ms)
	gauge("azaleajs_ack_p50_ms", "Block change ack p50 (recent window)", m.AckP50Ms)
	gauge("azaleajs_ack_p99_ms", "Block change ack p99 (recent window)", m.AckP99Ms)
	gauge("azaleajs_client_tick_p99_ms", "Client game tick time p99 (recent window)", m.ClientTickP99Ms)
	gauge("azaleajs_cpu_percent", "Process CPU in percent of one core (recent window)", &cpu)
	gauge("azaleajs_rss_mb", "Process resident memory in MB", &rss)
	return text.String()
}
