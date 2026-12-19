// Command azaleajs: Minecraft bots on azalea, scripted in JavaScript.
package main

import (
	"os"
	"runtime"

	"azaleajs/internal/cli"
)

// The renderer's window must live on the process's main thread, which only the main goroutine locked during init
// is sure to keep.
func init() {
	runtime.LockOSThread()
}

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
