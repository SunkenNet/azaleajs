//go:build render && manual && windows

package window

import (
	"syscall"
	"testing"
)

func loadVulkan(t *testing.T) uintptr {
	t.Helper()
	library, err := syscall.LoadDLL("vulkan-1.dll")
	if err != nil {
		t.Fatalf("load vulkan-1.dll: %v", err)
	}
	proc, err := library.FindProc("vkGetInstanceProcAddr")
	if err != nil {
		t.Fatal(err)
	}
	return proc.Addr()
}
