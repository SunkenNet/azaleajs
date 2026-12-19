package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"azaleajs/internal/js/jsonv"
)

var exe string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "azaleajs-bin")
	if err != nil {
		panic(err)
	}
	exe = filepath.Join(dir, "azaleajs")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	build := exec.Command("go", "build", "-o", exe, ".")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func command(args ...string) *exec.Cmd {
	cmd := exec.Command(exe, args...)
	var env []string
	for _, pair := range os.Environ() {
		if !strings.HasPrefix(pair, "AZALEAJS_SERVER=") {
			env = append(env, pair)
		}
	}
	cmd.Env = append(env, "AZALEAJS_NO_UPDATE_CHECK=1")
	return cmd
}

func azaleajs(args ...string) (int, string, string) {
	cmd := command(args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		code = -1
	}
	return code, stdout.String(), stderr.String()
}

func closedPort(t *testing.T) int {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	return port
}

func TestUsageErrorsExit2(t *testing.T) {
	for _, c := range []struct {
		args    []string
		message string
	}{
		{[]string{"run"}, "nothing to run"},
		{[]string{"run", "idle", "--mix", "idle:1"}, "give a spec or --mix, not both"},
		{[]string{"run", "idle", "--count", "20001"}, "--count is 1 to 20000"},
		{[]string{"run", "idle", "--threads", "65"}, "--threads is 1 to 64"},
		{[]string{"run", "idle", "--name", "a_long_prefix"}, "--name is at most 11"},
		{[]string{"run", "idle", "--session", "60s"}, "--session needs --rejoin"},
		{[]string{"run", "--mix", "wanderer:1.5"}, "--mix is ARCHETYPE[:WEIGHT],..."},
		{[]string{"run", "idle", "--watch"}, "--watch needs a --scripts folder"},
		{[]string{"run", "idle", "-o", "radius"}, "-o radius: give key=value"},
		{[]string{"run", "idle", "--auth", "microsoft"}, "--auth microsoft needs --email"},
	} {
		code, _, stderr := azaleajs(c.args...)
		if code != 2 || !strings.Contains(stderr, "azaleajs: "+c.message) {
			t.Errorf("%v: %d %s", c.args, code, stderr)
		}
	}
	for _, args := range [][]string{{"run", "idle", "--frobnicate"}, {"run", "idle", "--duration", "soon"}, {"mcp-bridge"}} {
		if code, _, stderr := azaleajs(args...); code != 2 {
			t.Errorf("%v: %d %s", args, code, stderr)
		}
	}
}

func TestErrorsAndFailedRunsExit1(t *testing.T) {
	server := fmt.Sprintf("127.0.0.1:%d", closedPort(t))
	code, _, stderr := azaleajs("run", "nosuch-archetype:1", "--server", server, "--duration", "1s", "--report", os.DevNull)
	if code != 1 || !strings.Contains(stderr, `no archetype "nosuch-archetype"`) {
		t.Errorf("%d %s", code, stderr)
	}
	code, _, stderr = azaleajs("run", "idle", "--scripts", "/no/such/folder")
	if code != 1 || !strings.Contains(stderr, "no scripts folder /no/such/folder") {
		t.Errorf("%d %s", code, stderr)
	}
}

func TestARefusedJoinFailsTheRunAtOnce(t *testing.T) {
	server := fmt.Sprintf("127.0.0.1:%d", closedPort(t))
	started := time.Now()
	code, stdout, stderr := azaleajs("run", "idle:1", "--server", server, "--duration", "20s", "--report", os.DevNull)
	took := time.Since(started)
	if code != 1 || took > 10*time.Second {
		t.Fatalf("exit %d after %v: %s%s", code, took, stdout, stderr)
	}
	if !strings.Contains(stderr, "idle-1: 1 bot to "+server+" for 20s, 4 threads") ||
		!strings.Contains(stderr, "bot_0: connect failed: ") {
		t.Fatal(stderr)
	}
	if !strings.HasPrefix(stdout, "scenario idle-1: FAILED after ") || !strings.Contains(stdout, "join-failed x1") ||
		!strings.HasSuffix(strings.TrimRight(stdout, " \n"), "report: "+os.DevNull) {
		t.Fatal(stdout)
	}
}

func TestJSONPrintsTheReport(t *testing.T) {
	server := fmt.Sprintf("127.0.0.1:%d", closedPort(t))
	code, stdout, stderr := azaleajs("run", "--mix", "idle:1", "--count", "2", "--server", server, "--duration", "1s",
		"--json", "--report", os.DevNull)
	if code != 1 {
		t.Fatal(stderr)
	}
	report, err := jsonv.Parse(stdout)
	if err != nil {
		t.Fatalf("%v: %s", err, stdout)
	}
	if jsonv.Get(report, "passed") != false {
		t.Fatal("passed")
	}
	bots, _ := jsonv.AsArray(jsonv.Get(report, "bots"))
	if len(bots) != 2 || jsonv.Get(bots[1], "name") != "bot_1" {
		t.Fatal(jsonv.Marshal(jsonv.Get(report, "bots")))
	}
	if failed, _ := jsonv.AsU64(jsonv.Path(report, "totals", "counters", "failed_connect")); failed < 1 {
		t.Fatal(jsonv.Marshal(jsonv.Get(report, "totals")))
	}
}

func TestListPrintsTheCatalogue(t *testing.T) {
	code, stdout, stderr := azaleajs("list")
	if code != 0 || !strings.HasPrefix(stdout, "archetypes:\n  ") || !strings.Contains(stdout, "\n\nscenarios:\n  ") ||
		!strings.Contains(stdout, "  wanderer ") {
		t.Fatalf("%d %s %s", code, stdout, stderr)
	}
	code, stdout, _ = azaleajs("list", "--json")
	catalog, err := jsonv.Parse(stdout)
	if code != 0 || err != nil {
		t.Fatal(code, err)
	}
	archetypes, _ := jsonv.AsArray(jsonv.Get(catalog, "archetypes"))
	found := false
	for _, archetype := range archetypes {
		found = found || jsonv.Get(archetype, "id") == "miner"
	}
	if !found {
		t.Fatal("no miner")
	}
}

func TestMcpBridgePipesStdioToThePort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	seen := make(chan []string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			seen <- nil
			return
		}
		var lines []string
		reader := bufio.NewReader(conn)
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				break
			}
			line = strings.TrimRight(line, "\r\n")
			lines = append(lines, line)
			fmt.Fprintf(conn, "{\"echo\":%s}\n", line)
		}
		conn.Close()
		seen <- lines
	}()
	cmd := command("mcp-bridge", "--port", fmt.Sprint(port))
	stdin, _ := cmd.StdinPipe()
	stdoutPipe, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stdout := bufio.NewReader(stdoutPipe)
	fmt.Fprintln(stdin, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	answer, _ := stdout.ReadString('\n')
	if strings.TrimRight(answer, "\r\n") != `{"echo":{"jsonrpc":"2.0","id":1,"method":"ping"}}` {
		t.Fatal(answer)
	}
	stdin.Close()
	_, _ = io.ReadAll(stdout)
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if lines := <-seen; len(lines) != 1 || lines[0] != `{"jsonrpc":"2.0","id":1,"method":"ping"}` {
		t.Fatal(lines)
	}
	listener.Close()
	code, _, stderr := azaleajs("mcp-bridge", "--port", fmt.Sprint(closedPort(t)))
	if code != 1 || !strings.Contains(stderr, "cannot reach 127.0.0.1:") {
		t.Fatal(code, stderr)
	}
}

func silentServer(t *testing.T) int {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var held []net.Conn
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			held = append(held, conn)
		}
	}()
	t.Cleanup(func() {
		listener.Close()
		for _, conn := range held {
			conn.Close()
		}
	})
	return listener.Addr().(*net.TCPAddr).Port
}

func TestCtrlCStopsTheRunGracefully(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals are unix")
	}
	server := fmt.Sprintf("127.0.0.1:%d", silentServer(t))
	cmd := command("run", "idle:1", "--server", server, "--duration", "20s", "--report", os.DevNull)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
	_ = cmd.Process.Signal(syscall.SIGINT)
	err := cmd.Wait()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("%v: %s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "stopping the bots (again to quit at once)") {
		t.Fatal(stderr.String())
	}
	if !strings.Contains(stdout.String(), "FAILED") {
		t.Fatal("the report still printed")
	}
}

type intention struct {
	protocol  int32
	host      string
	port      uint16
	intention int32
}

func varInt(reader io.ByteReader) (int32, error) {
	var value int32
	for index := range 5 {
		b, err := reader.ReadByte()
		if err != nil {
			return 0, err
		}
		value |= int32(b&0x7f) << (7 * index)
		if b&0x80 == 0 {
			return value, nil
		}
	}
	return 0, errors.New("VarInt too long")
}

func readIntention(listener net.Listener) (intention, error) {
	conn, err := listener.Accept()
	if err != nil {
		return intention{}, err
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	stream := bufio.NewReader(conn)
	length, err := varInt(stream)
	if err != nil {
		return intention{}, err
	}
	packet := make([]byte, length)
	if _, err := io.ReadFull(stream, packet); err != nil {
		return intention{}, err
	}
	body := bytes.NewReader(packet)
	if id, err := varInt(body); err != nil || id != 0 {
		return intention{}, fmt.Errorf("the handshake is packet 0, not %d (%v)", id, err)
	}
	protocol, _ := varInt(body)
	hostLength, _ := varInt(body)
	host := make([]byte, hostLength)
	_, _ = io.ReadFull(body, host)
	var port uint16
	_ = binary.Read(body, binary.BigEndian, &port)
	next, err := varInt(body)
	return intention{protocol: protocol, host: string(host), port: port, intention: next}, err
}

func TestTheHandshakeCarriesTheServerAsTyped(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	type read struct {
		intention intention
		err       error
	}
	result := make(chan read, 1)
	go func() {
		got, err := readIntention(listener)
		result <- read{got, err}
	}()
	cmd := command("run", "idle:1", "--server", fmt.Sprintf("127.0.0.1:%d", port), "--duration", "2s", "--report", os.DevNull)
	cmd.Dir = t.TempDir()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var got read
	select {
	case got = <-result:
	case <-time.After(30 * time.Second):
		got.err = errors.New("the bot did not connect")
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.intention.port != uint16(port) || got.intention.intention != 2 || got.intention.protocol <= 0 ||
		got.intention.host != "127.0.0.1" {
		t.Fatalf("%+v", got.intention)
	}
}
