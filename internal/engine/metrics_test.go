package engine

import (
	"math"
	"testing"
)

func sampleMetrics() Metrics {
	stats := NewStats()
	stats.Online.Store(3)
	stats.ConnectAttempts.Store(5)
	stats.Logins.Store(4)
	stats.Sessions.Store(4)
	stats.Disconnects.Store(1)
	stats.Rejoins.Store(2)
	stats.Kicks.Store(1)
	stats.Errors.Store(6)
	stats.PositionPackets.Store(1234)
	stats.PathsFound.Store(7)
	stats.PathsPartial.Store(2)
	stats.PathsNone.Store(1)
	stats.PlaceAttempts.Store(8)
	stats.BreakAttempts.Store(9)
	for _, millis := range []uint64{100, 300, 200, 400} {
		stats.LoginTimes.Record(millis)
	}
	for _, millis := range []uint64{10, 30} {
		stats.PathTimes.Record(millis)
	}
	stats.RecordPlan(2, true)
	stats.RecordPlan(4, false)
	stats.RecordPlan(6, true)
	stats.RecordDisconnected("bot_0", "play", "Timed out")
	stats.TicksGivenUp.Store(5)
	for range 10 {
		stats.RTTHistogram.RecordMicros(2000)
	}
	stats.GameTicks.Store(200)
	stats.GameWallNs.Store(10_000_000_000)
	metrics := MetricsOf(stats)
	metrics.CPUPercent, metrics.RSSMB = 12, 300
	return metrics
}

const expectedPrometheus = `# HELP azaleajs_in_play Bots currently in play state
# TYPE azaleajs_in_play gauge
azaleajs_in_play 3
# HELP azaleajs_connect_attempts_total Cumulative connect attempts
# TYPE azaleajs_connect_attempts_total counter
azaleajs_connect_attempts_total 5
# HELP azaleajs_logins_total Cumulative login completions
# TYPE azaleajs_logins_total counter
azaleajs_logins_total 4
# HELP azaleajs_spawns_total Cumulative spawns received
# TYPE azaleajs_spawns_total counter
azaleajs_spawns_total 4
# HELP azaleajs_disconnects_total Cumulative disconnects
# TYPE azaleajs_disconnects_total counter
azaleajs_disconnects_total 1
# HELP azaleajs_reconnects_total Cumulative reconnect attempts
# TYPE azaleajs_reconnects_total counter
azaleajs_reconnects_total 2
# HELP azaleajs_kicks_total Cumulative kicks (server-initiated disconnects)
# TYPE azaleajs_kicks_total counter
azaleajs_kicks_total 1
# HELP azaleajs_errors_total Cumulative bot errors
# TYPE azaleajs_errors_total counter
azaleajs_errors_total 6
# HELP azaleajs_position_packets_total Cumulative position packets sent
# TYPE azaleajs_position_packets_total counter
azaleajs_position_packets_total 1234
# HELP azaleajs_pathfinder_invocations_total Cumulative pathfinder calls
# TYPE azaleajs_pathfinder_invocations_total counter
azaleajs_pathfinder_invocations_total 10
# HELP azaleajs_pathfinder_failures_total Cumulative pathfinder failures
# TYPE azaleajs_pathfinder_failures_total counter
azaleajs_pathfinder_failures_total 1
# HELP azaleajs_planner_invocations_total Cumulative GOAP planner calls
# TYPE azaleajs_planner_invocations_total counter
azaleajs_planner_invocations_total 3
# HELP azaleajs_planner_failures_total Cumulative GOAP planner failures
# TYPE azaleajs_planner_failures_total counter
azaleajs_planner_failures_total 1
# HELP azaleajs_place_attempts_total Cumulative block place attempts
# TYPE azaleajs_place_attempts_total counter
azaleajs_place_attempts_total 8
# HELP azaleajs_break_attempts_total Cumulative block break attempts
# TYPE azaleajs_break_attempts_total counter
azaleajs_break_attempts_total 9
# HELP azaleajs_login_latency_p99_ms Login latency p99
# TYPE azaleajs_login_latency_p99_ms gauge
azaleajs_login_latency_p99_ms 400
# HELP azaleajs_login_latency_avg_ms Login latency avg
# TYPE azaleajs_login_latency_avg_ms gauge
azaleajs_login_latency_avg_ms 250
# HELP azaleajs_login_latency_max_ms Login latency max
# TYPE azaleajs_login_latency_max_ms gauge
azaleajs_login_latency_max_ms 400
# HELP azaleajs_pathfinder_latency_p99_ms Pathfinder latency p99
# TYPE azaleajs_pathfinder_latency_p99_ms gauge
azaleajs_pathfinder_latency_p99_ms 30
# HELP azaleajs_pathfinder_latency_avg_ms Pathfinder latency avg
# TYPE azaleajs_pathfinder_latency_avg_ms gauge
azaleajs_pathfinder_latency_avg_ms 20
# HELP azaleajs_planner_latency_p99_ms Planner latency p99
# TYPE azaleajs_planner_latency_p99_ms gauge
azaleajs_planner_latency_p99_ms 6
# HELP azaleajs_planner_latency_avg_ms Planner latency avg
# TYPE azaleajs_planner_latency_avg_ms gauge
azaleajs_planner_latency_avg_ms 4
# HELP azaleajs_ticks_given_up_total Cumulative game ticks the client skipped to catch up (per bot)
# TYPE azaleajs_ticks_given_up_total counter
azaleajs_ticks_given_up_total 5
# HELP azaleajs_kicks_by_reason_total Cumulative kicks by reason (timeout; refused: full or throttled; other)
# TYPE azaleajs_kicks_by_reason_total counter
azaleajs_kicks_by_reason_total{reason="timeout"} 1
azaleajs_kicks_by_reason_total{reason="refused"} 0
azaleajs_kicks_by_reason_total{reason="other"} 0
# HELP azaleajs_server_tps Server ticks per second (recent window)
# TYPE azaleajs_server_tps gauge
azaleajs_server_tps 20
# HELP azaleajs_rtt_p50_ms Ping round trip p50 (recent window)
# TYPE azaleajs_rtt_p50_ms gauge
azaleajs_rtt_p50_ms 2.05
# HELP azaleajs_rtt_p99_ms Ping round trip p99 (recent window)
# TYPE azaleajs_rtt_p99_ms gauge
azaleajs_rtt_p99_ms 2.05
# HELP azaleajs_ack_p50_ms Block change ack p50 (recent window)
# TYPE azaleajs_ack_p50_ms gauge
azaleajs_ack_p50_ms NaN
# HELP azaleajs_ack_p99_ms Block change ack p99 (recent window)
# TYPE azaleajs_ack_p99_ms gauge
azaleajs_ack_p99_ms NaN
# HELP azaleajs_client_tick_p99_ms Client game tick time p99 (recent window)
# TYPE azaleajs_client_tick_p99_ms gauge
azaleajs_client_tick_p99_ms NaN
# HELP azaleajs_cpu_percent Process CPU in percent of one core (recent window)
# TYPE azaleajs_cpu_percent gauge
azaleajs_cpu_percent 12
# HELP azaleajs_rss_mb Process resident memory in MB
# TYPE azaleajs_rss_mb gauge
azaleajs_rss_mb 300
`

func TestTheExporterTextIsPrometheusFormat(t *testing.T) {
	if text := sampleMetrics().Prometheus(); text != expectedPrometheus {
		t.Errorf("got\n%s\nwant\n%s", text, expectedPrometheus)
	}
}

func TestLatenciesAreTheNewest1024(t *testing.T) {
	stats := NewStats()
	for range Ring {
		stats.LoginTimes.Record(1000)
	}
	for range Ring {
		stats.LoginTimes.Record(10)
	}
	metrics := MetricsOf(stats)
	if metrics.Login.P99Ms != 10 || metrics.Login.AvgMs != 10 || metrics.Login.MaxMs != 10 {
		t.Errorf("login %+v", metrics.Login)
	}
	if latencies := stats.Latencies(); latencies.Login != metrics.Login {
		t.Errorf("latencies %+v", latencies.Login)
	}
}

func TestFloatsPrintAsRustDisplays(t *testing.T) {
	tenth, fifth := 0.1, 0.2
	cases := []struct {
		value float64
		text  string
	}{
		{20, "20"}, {2.05, "2.05"}, {tenth + fifth, "0.30000000000000004"}, {1e21, "1000000000000000000000"},
		{1e-7, "0.0000001"}, {math.Copysign(0, -1), "-0"}, {math.NaN(), "NaN"}, {math.Inf(1), "inf"},
		{math.Inf(-1), "-inf"}, {300, "300"}, {-1.5, "-1.5"},
	}
	for _, c := range cases {
		if text := metricFloat(c.value); text != c.text {
			t.Errorf("%v printed %q, want %q", c.value, text, c.text)
		}
	}
}
