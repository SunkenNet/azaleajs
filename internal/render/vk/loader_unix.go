//go:build render && !windows

package vk

import (
	"errors"
	"os"
	"runtime"
	"strings"

	"github.com/ebitengine/purego"
)

func loaderNames() []string {
	if name := os.Getenv("AZALEAJS_VULKAN_LIBRARY"); name != "" {
		return []string{name}
	}
	if runtime.GOOS == "darwin" {
		return []string{"libvulkan.1.dylib", "libvulkan.dylib", "libMoltenVK.dylib", "/usr/local/lib/libvulkan.1.dylib", "/opt/homebrew/lib/libvulkan.1.dylib"}
	}
	return []string{"libvulkan.so.1", "libvulkan.so"}
}

func openLoader() (uintptr, error) {
	var failures []string
	for _, name := range loaderNames() {
		handle, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err == nil {
			symbol, err := purego.Dlsym(handle, "vkGetInstanceProcAddr")
			if err == nil {
				return symbol, nil
			}
			failures = append(failures, err.Error())
			continue
		}
		failures = append(failures, err.Error())
	}
	return 0, errors.New("no Vulkan loader: " + strings.Join(failures, "; "))
}
