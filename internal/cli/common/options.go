// Package common is what the azaleajs commands share: their flags as plain values, the connection, the engines and
// runtimes, the settings the scripts read, and the run's report files.
package common

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"azaleajs/internal/cli/highlight"
	"azaleajs/internal/js"
)

type Edition int

const (
	EditionJava Edition = iota
	EditionBedrock
)

type AuthKind int

const (
	AuthOffline AuthKind = iota
	AuthMicrosoft
)

type ConnectArgs struct {
	Edition      Edition
	Server       *string
	Auth         AuthKind
	Email        *string
	ViewDistance uint8
	// BedrockAssets is a folder or zip with Bedrock's vanilla resource pack.
	BedrockAssets *string
}

func DefaultConnectArgs() ConnectArgs {
	return ConnectArgs{ViewDistance: 4}
}

type RunArgs struct {
	Spec            *string
	Connect         ConnectArgs
	Mix             *string
	Count           *int
	Threads         int
	Duration        *time.Duration
	Ramp            *js.Ramp
	Hold            *time.Duration
	Sprint          bool
	CurveEvery      time.Duration
	JoinRate        *float64
	MaxLogins       *int
	Name            *string
	Seed            *uint64
	Session         *time.Duration
	Rejoin          *time.Duration
	Options         []string
	Scripts         []string
	Watch           bool
	Report          *string
	JSON            bool
	Quiet           bool
	ProgressEvery   time.Duration
	PingEvery       time.Duration
	Rcvbuf          *uint32
	PrometheusPort  *uint16
	McpPort         *uint16
	Render          bool
	Screenshot      *string
	ExitAfterFrames *uint32
	Assets          *string
}

func DefaultRunArgs() RunArgs {
	return RunArgs{
		Connect:       DefaultConnectArgs(),
		Threads:       4,
		CurveEvery:    5 * time.Second,
		ProgressEvery: 5 * time.Second,
		PingEvery:     5 * time.Second,
	}
}

type ListArgs struct {
	Scripts []string
	JSON    bool
}

type McpArgs struct {
	Connect       ConnectArgs
	Scripts       string
	Threads       int
	NoWatch       bool
	ResourcePacks *string
}

type McpBridgeArgs struct {
	Host string
	Port uint16
}

type DriveArgs struct {
	Connect       ConnectArgs
	Name          string
	Listen        uint16
	ResourcePacks *string
}

func ParseDuration(text string) (time.Duration, error) {
	text = strings.TrimSpace(text)
	split := strings.IndexFunc(text, func(c rune) bool { return c < 128 && (c|0x20) >= 'a' && (c|0x20) <= 'z' })
	if split < 0 {
		split = len(text)
	}
	number, unit := strings.TrimSpace(text[:split]), text[split:]
	wrong := fmt.Errorf("not a duration: %s (90s, 2m, 1h, 500ms or seconds)", text)
	if !highlight.ParsesAsF64(number) {
		return 0, wrong
	}
	value, err := strconv.ParseFloat(number, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, wrong
	}
	if value != value || value < 0 || value > 1.7976931348623157e308 {
		return 0, fmt.Errorf("not a duration: %s", text)
	}
	var seconds float64
	switch unit {
	case "", "s":
		seconds = value
	case "ms":
		seconds = value / 1000
	case "m":
		seconds = value * 60
	case "h":
		seconds = value * 3600
	default:
		return 0, wrong
	}
	return durationFromSeconds(seconds), nil
}

func durationFromSeconds(seconds float64) time.Duration {
	const most = float64(1<<63-1) / 1e9
	if seconds >= most {
		return time.Duration(1<<63 - 1)
	}
	return time.Duration(seconds*1e9 + 0.5)
}

func ParseRamp(text string) (js.Ramp, error) {
	return js.ParseRamp(text, ParseDuration)
}
