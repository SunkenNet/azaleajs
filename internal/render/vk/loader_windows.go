//go:build render && windows

package vk

import (
	"fmt"
	"os"
	"syscall"
)

func openLoader() (uintptr, error) {
	name := "vulkan-1.dll"
	if override := os.Getenv("AZALEAJS_VULKAN_LIBRARY"); override != "" {
		name = override
	}
	library, err := syscall.LoadLibrary(name)
	if err != nil {
		return 0, fmt.Errorf("no Vulkan loader: %s: %w", name, err)
	}
	symbol, err := syscall.GetProcAddress(library, "vkGetInstanceProcAddr")
	if err != nil {
		return 0, fmt.Errorf("no Vulkan loader: %s: vkGetInstanceProcAddr: %w", name, err)
	}
	return symbol, nil
}
