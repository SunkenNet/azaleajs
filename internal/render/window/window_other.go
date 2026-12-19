//go:build render && !windows && !(linux && (amd64 || arm64))

package window

import (
	"fmt"
	"runtime"
)

func open(string, uint32, uint32) (Window, error) {
	platform := runtime.GOOS
	if platform == "linux" {
		platform += "/" + runtime.GOARCH
	}
	return nil, fmt.Errorf("the render window is not supported on %s yet (use AZALEAJS_RENDER_HEADLESS=1)", platform)
}
