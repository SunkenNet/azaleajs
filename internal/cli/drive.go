package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"azaleajs/internal/assets"
	"azaleajs/internal/cli/common"
	"azaleajs/internal/cli/jsonc"
	"azaleajs/internal/engine"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
)

const driveCallTimeout = 150 * time.Second

func driveAnswer(host *js.Host, player string, message jsonv.Value) (jsonv.Value, bool) {
	var id jsonv.Value
	object, isObject := jsonv.AsObject(message)
	if isObject {
		id, _ = object.Get("id")
	}
	tool, hasTool := jsonv.AsString(jsonv.Get(message, "tool"))
	if !hasTool {
		if op, ok := jsonv.AsString(jsonv.Get(message, "op")); ok {
			if op == "quit" {
				_, _ = host.Call(0, "__azaleajs_mc", jsonv.Obj("tool", "mc_close", "input", jsonv.Obj("player", player)),
					driveCallTimeout)
				return jsonv.Obj("id", id, "ok", true, "result", "bye"), true
			}
			tool, hasTool = "mc_"+op, true
		}
	}
	if !hasTool {
		return jsonv.Obj("id", id, "ok", false, "error", "a line needs `tool` (an mc_* name) or `op`"), false
	}
	input := message
	if isObject {
		if given, ok := object.Get("input"); ok {
			input = given
		}
	}
	input = jsonv.Clone(input)
	if inputObject, ok := jsonv.AsObject(input); ok {
		inputObject.Delete("op")
		inputObject.Delete("id")
		inputObject.Set("player", player)
	}
	result, err := host.Call(0, "__azaleajs_mc", jsonv.Obj("tool", tool, "input", input), driveCallTimeout)
	if err != nil {
		return jsonv.Obj("id", id, "ok", false, "error", err.Error()), false
	}
	return jsonv.Obj("id", id, "ok", true, "result", result), false
}

func driveServe(host *js.Host, player string, conn net.Conn) (bool, error) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadString('\n')
		if err != nil && (line == "" || !errors.Is(err, io.EOF)) {
			if errors.Is(err, io.EOF) {
				return false, nil
			}
			return false, assets.IOError(err)
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if strings.TrimSpace(line) != "" {
			var reply jsonv.Value
			quit := false
			if message, parseErr := jsonc.Strict(line); parseErr != nil {
				reply = jsonv.Obj("ok", false, "error", "not JSON: "+parseErr.Error())
			} else {
				reply, quit = driveAnswer(host, player, message)
			}
			if _, err := conn.Write([]byte(jsonv.Marshal(reply) + "\n")); err != nil {
				return false, assets.IOError(err)
			}
			if quit {
				return true, nil
			}
		}
		if err != nil {
			return false, nil
		}
	}
}

func driveCommand(args common.DriveArgs) (int, error) {
	packs := ""
	if args.ResourcePacks != nil {
		packs = *args.ResourcePacks
	}
	engine.SetTextureSources("", packs)
	cwd, err := os.Getwd()
	if err != nil {
		return 1, assets.IOError(err)
	}
	started, err := common.Start(1, nil, cwd, nil)
	if err != nil {
		return 1, err
	}
	defer started.Close()
	host := started.Host
	connection, err := common.Connection(args.Connect)
	if err != nil {
		return 1, err
	}
	host.Shared.SetConnection(connection)
	host.Shared.SetSettings(common.Settings(nil, false))
	if _, err := host.Call(0, "__azaleajs_import", jsonv.Obj("specifier", "azaleajs:mc"), driveCallTimeout); err != nil {
		return 1, err
	}
	launched, err := host.Call(0, "__azaleajs_mc", jsonv.Obj("tool", "mc_launch", "input", jsonv.Obj("player", args.Name)),
		driveCallTimeout)
	if err != nil {
		return 1, fmt.Errorf("%s could not join: %w", args.Name, err)
	}
	fmt.Fprintf(os.Stderr, "joined: %s\n", jsonv.Marshal(launched))
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", args.Listen))
	if err != nil {
		return 1, assets.IOError(err)
	}
	defer listener.Close()
	fmt.Printf("listening %s\n", listener.Addr())
	for {
		conn, err := listener.Accept()
		if err != nil {
			return 1, assets.IOError(err)
		}
		quit, err := driveServe(host, args.Name, conn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "drive: %s\n", err)
			continue
		}
		if quit {
			return 0, nil
		}
	}
}
