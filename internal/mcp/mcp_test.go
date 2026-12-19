package mcp

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/cli/common"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
)

func testServer() *server {
	return newServer(common.DefaultConnectArgs(), os.TempDir(), 1)
}

func mustParse(t *testing.T, text string) jsonv.Value {
	t.Helper()
	value, err := jsonv.Parse(text)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return value
}

func rpc(t *testing.T, s *server, name string, arguments string) jsonv.Value {
	t.Helper()
	return handle(s, mustParse(t, fmt.Sprintf(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, arguments)))
}

func textOf(answer jsonv.Value) string {
	text, _ := jsonv.AsString(jsonv.Get(jsonv.At(jsonv.Path(answer, "result", "content"), 0), "text"))
	return text
}

func isErrorOf(answer jsonv.Value) jsonv.Value {
	return jsonv.Path(answer, "result", "isError")
}

// scriptsFolder is an empty scripts folder under the repository's run/ (not /tmp).
func scriptsFolder(t *testing.T, label string) string {
	t.Helper()
	folder := filepath.Join("..", "..", "run", "test-mcp", fmt.Sprintf("%s-%d", label, os.Getpid()))
	_ = os.RemoveAll(folder)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := common.Canonicalize(folder)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func testHost(t *testing.T) *js.Host {
	t.Helper()
	started, err := common.Start(1, nil, os.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(started.Close)
	return started.Host
}

func TestJSONRPCOverLines(t *testing.T) {
	locked := &lockedServer{server: testServer()}
	input := "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\"}\n{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}\nnot json\n"
	var output strings.Builder
	if err := serveLines(locked, strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var lines []jsonv.Value
	for _, line := range strings.Split(strings.TrimSuffix(output.String(), "\n"), "\n") {
		lines = append(lines, mustParse(t, line))
	}
	if len(lines) != 2 {
		t.Fatalf("%d lines: %s", len(lines), output.String())
	}
	if got := jsonv.Path(lines[0], "result", "protocolVersion"); got != protocolVersion {
		t.Fatalf("protocolVersion %v", got)
	}
	if got := jsonv.Path(lines[0], "result", "serverInfo", "name"); got != "azaleajs" {
		t.Fatalf("name %v", got)
	}
	if got := jsonv.Marshal(jsonv.Path(lines[1], "error", "code")); got != "-32700" {
		t.Fatalf("code %s", got)
	}
}

func TestToolNamesAreMCPNamesAndUnknownOnesAreRPCErrors(t *testing.T) {
	for _, entry := range tools() {
		name, _ := jsonv.AsString(jsonv.Get(entry, "name"))
		for _, c := range name {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
				t.Fatal(name)
			}
		}
	}
	stdio := testServer()
	answer := rpc(t, stdio, "nope", "{}")
	if got := jsonv.Marshal(jsonv.Get(answer, "error")); got != `{"code":-32602,"message":"unknown tool: nope"}` {
		t.Fatal(jsonv.Marshal(answer))
	}
	unknownMethod := handle(stdio, mustParse(t, `{"jsonrpc":"2.0","id":1,"method":"frob"}`))
	if got := jsonv.Marshal(jsonv.Get(unknownMethod, "error")); got != `{"code":-32601,"message":"unknown method: frob"}` {
		t.Fatal(got)
	}
}

func TestScriptTools(t *testing.T) {
	folder := scriptsFolder(t, "scripts")
	stdio := newServer(common.DefaultConnectArgs(), folder, 1)
	expect := func(got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	expect(textOf(rpc(t, stdio, "script_write", `{"name":"greeter","content":"// héllo\n"}`)), "wrote greeter.ts (9 chars)")
	expect(textOf(rpc(t, stdio, "script_write", `{"name":"archetypes/pacer.js","content":"a"}`)), "wrote archetypes/pacer.js (1 chars)")
	listed := mustParse(t, textOf(rpc(t, stdio, "script_list", "{}")))
	expect(jsonv.Marshal(listed), `["archetypes/pacer.js","greeter.ts"]`)
	expect(textOf(rpc(t, stdio, "script_read", `{"name":"greeter.ts"}`)), "// héllo\n")
	expect(textOf(rpc(t, stdio, "script_read", `{"name":"missing.ts"}`)), "script not found: missing.ts")
	if !strings.Contains(textOf(rpc(t, stdio, "script_read", `{"name":"azaleajs:archetypes/wanderer"}`)), "class Wanderer") {
		t.Fatal("no Wanderer")
	}
	bundled := textOf(rpc(t, stdio, "script_bundled", "{}"))
	if !strings.Contains(bundled, "azaleajs:archetypes/wanderer") || !strings.Contains(bundled, "azaleajs:player") {
		t.Fatal(bundled)
	}
	expect(textOf(rpc(t, stdio, "script_delete", `{"name":"greeter.ts"}`)), "deleted greeter.ts")
	expect(textOf(rpc(t, stdio, "script_delete", `{"name":"greeter.ts"}`)), "not found: greeter.ts")
	escaped := rpc(t, stdio, "script_read", `{"name":"../../etc/passwd"}`)
	if isErrorOf(escaped) != true {
		t.Fatal(jsonv.Marshal(escaped))
	}
	expect(textOf(escaped), "path escapes scripts directory: ../../etc/passwd")
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
}

func TestRunsAreNamedByIDElseTheNewest(t *testing.T) {
	stdio := testServer()
	answer := rpc(t, stdio, "bots_report", "{}")
	if isErrorOf(answer) != true || textOf(answer) != "no run yet; start one with bots_run" {
		t.Fatal(jsonv.Marshal(answer))
	}
	stdio.runs[1] = &runHandle{host: testHost(t), begun: time.Now(), description: "idle:1"}
	if id, err := stdio.runID(mustParse(t, `{"run":1}`)); err != nil || id != 1 {
		t.Fatal(id, err)
	}
	if id, err := stdio.runID(mustParse(t, `{}`)); err != nil || id != 1 {
		t.Fatal("no run given: the newest", id, err)
	}
	if _, err := stdio.runID(mustParse(t, `{"run":2}`)); err == nil || err.Error() != "no run 2" {
		t.Fatal(err)
	}
	for _, seconds := range []string{"0.5", "3601"} {
		answer := rpc(t, stdio, "bots_run", `{"bots":"idle:1","seconds":`+seconds+`}`)
		if !strings.Contains(textOf(answer), "seconds is 1 to 3600") {
			t.Fatalf("%s: %s", seconds, jsonv.Marshal(answer))
		}
	}
	answer = rpc(t, stdio, "bots_run", "{}")
	if !strings.HasPrefix(textOf(answer), "give bots") {
		t.Fatal(jsonv.Marshal(answer))
	}
}

// `run --mcp-port`: newline-delimited JSON-RPC on a TCP port, every tool, the live run as run 1.
func TestMcpPortServesTheRunOverTCP(t *testing.T) {
	live := testHost(t)
	live.Shared.SetBotNames([]string{"bot_0", "bot_1"})
	served, err := ServeTCP(0, live, common.DefaultConnectArgs(), os.TempDir(), "survival:2")
	if err != nil {
		t.Fatal(err)
	}
	defer served.Stop()
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(served.Port)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)
	ask := func(request string) jsonv.Value {
		t.Helper()
		if _, err := conn.Write([]byte(request + "\n")); err != nil {
			t.Fatal(err)
		}
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return mustParse(t, line)
	}
	initialized := ask(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`)
	if jsonv.Path(initialized, "result", "serverInfo", "name") != "azaleajs" {
		t.Fatal(jsonv.Marshal(initialized))
	}
	listed := ask(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if list, _ := jsonv.AsArray(jsonv.Path(listed, "result", "tools")); len(list) != len(tools()) {
		t.Fatal(len(list))
	}
	call := func(name string) jsonv.Value {
		t.Helper()
		answer := ask(fmt.Sprintf(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, name))
		return mustParse(t, textOf(answer))
	}
	metrics := call("metrics_snapshot")
	if jsonv.Marshal(jsonv.Get(metrics, "run")) != "1" || jsonv.Marshal(jsonv.Get(metrics, "in_play")) != "0" {
		t.Fatal(jsonv.Marshal(metrics))
	}
	paths, _ := jsonv.AsObject(call("pathfinder_stats"))
	if got := strings.Join(paths.Keys(), ","); got != "in_flight,total_requests,total_successes,total_failures,total_cancels" {
		t.Fatal(got)
	}
	runs := call("bots_runs")
	if jsonv.Get(jsonv.At(runs, 0), "state") != "running" {
		t.Fatal(jsonv.Marshal(runs))
	}
}

// An agent starts the registered server with every session: until a tool is called it leaves nothing behind.
func TestTheServerSleepsUntilTheFirstToolCall(t *testing.T) {
	parent := filepath.Join("..", "..", "run", "test-mcp", fmt.Sprintf("asleep-%d", os.Getpid()))
	folder := filepath.Join(parent, "scripts")
	_ = os.RemoveAll(folder)
	stdio := asleepServer(common.DefaultConnectArgs(), folder, 1, true)
	initialized := handle(stdio, mustParse(t, `{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
	if text, _ := jsonv.AsString(jsonv.Path(initialized, "result", "instructions")); !strings.Contains(text, "stress") {
		t.Fatal(text)
	}
	listed := handle(stdio, mustParse(t, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`))
	if list, _ := jsonv.AsArray(jsonv.Path(listed, "result", "tools")); len(list) != len(tools()) {
		t.Fatal(len(list))
	}
	if answer := handle(stdio, mustParse(t, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)); answer != nil {
		t.Fatal(jsonv.Marshal(answer))
	}
	if handle(stdio, mustParse(t, `{"jsonrpc":"2.0","id":3,"method":"ping"}`)) == nil {
		t.Fatal("no answer to ping")
	}
	rpc(t, stdio, "nope", "{}")
	if !stdio.asleep || stdio.watcher != nil || stdio.driver != nil {
		t.Fatal("woke up")
	}
	if _, err := os.Stat(folder); err == nil {
		t.Fatalf("a sleeping server made %s", folder)
	}

	if got := textOf(rpc(t, stdio, "script_list", "{}")); got != "[]" {
		t.Fatal(got)
	}
	if stdio.asleep || stdio.watcher == nil {
		t.Fatal("still asleep")
	}
	if !isDir(folder) {
		t.Fatal("no folder")
	}
	if resolved, _ := common.Canonicalize(folder); stdio.scripts != resolved {
		t.Fatal(stdio.scripts, resolved)
	}
	stdio.close()
	if err := os.RemoveAll(parent); err != nil {
		t.Fatal(err)
	}
}

// bots_run and bots_play take sprint (a boolean), next to the ramp.
func TestTheRunsTakeSprint(t *testing.T) {
	for _, name := range []string{"bots_run", "bots_play"} {
		entry := findTool(t, name)
		if jsonv.Path(entry, "inputSchema", "properties", "sprint", "type") != "boolean" {
			t.Fatal(name)
		}
	}
}

func findTool(t *testing.T, name string) jsonv.Value {
	t.Helper()
	for _, entry := range tools() {
		if jsonv.Get(entry, "name") == name {
			return entry
		}
	}
	t.Fatal(name)
	return nil
}

func TestEditionSelectsALocalBDSWithoutChangingTheJavaDefault(t *testing.T) {
	defaults := common.DefaultConnectArgs()
	connection, err := common.Connection(defaults)
	if err != nil || connection.Address != "localhost:25565" {
		t.Fatal(connection.Address, err)
	}
	options, err := toolConnection(defaults, mustParse(t, `{"edition":"bedrock"}`))
	if err != nil {
		t.Fatal(err)
	}
	bds, err := common.Connection(options)
	if err != nil || !bds.Bedrock || bds.Address != "127.0.0.1:19132" {
		t.Fatal(bds, err)
	}
	other, err := toolConnection(options, mustParse(t, `{"server":"localhost:19200"}`))
	if err != nil {
		t.Fatal(err)
	}
	if connection, err := common.Connection(other); err != nil || connection.Address != "127.0.0.1:19200" {
		t.Fatal(connection.Address, err)
	}
	remote, err := toolConnection(options, mustParse(t, `{"server":"192.0.2.1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := common.Connection(remote); err == nil {
		t.Fatal("a remote BDS was accepted")
	}
	email := "test@example.org"
	online := options
	online.Auth = common.AuthMicrosoft
	online.Email = &email
	if _, err := common.Connection(online); err == nil {
		t.Fatal("a Microsoft login on Bedrock was accepted")
	}
	if _, err := toolConnection(defaults, mustParse(t, `{"edition":"other"}`)); err == nil {
		t.Fatal("edition other was accepted")
	}
	for _, name := range []string{"mc_launch", "bots_run", "bots_play"} {
		if got := jsonv.Marshal(jsonv.Path(findTool(t, name), "inputSchema", "properties", "edition", "enum")); got != `["java","bedrock"]` {
			t.Fatal(name, got)
		}
	}
}
