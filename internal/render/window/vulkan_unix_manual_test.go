//go:build render && manual && (linux || darwin)

package window

import (
	"runtime"
	"testing"

	"github.com/ebitengine/purego"
)

func loadVulkan(t *testing.T) uintptr {
	t.Helper()
	name := "libvulkan.so.1"
	if runtime.GOOS == "darwin" {
		name = "libvulkan.1.dylib"
	}
	library, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatalf("load %s: %v", name, err)
	}
	getInstanceProcAddr, err := purego.Dlsym(library, "vkGetInstanceProcAddr")
	if err != nil {
		t.Fatal(err)
	}
	return getInstanceProcAddr
}
