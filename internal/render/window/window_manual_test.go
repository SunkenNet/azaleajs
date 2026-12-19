//go:build render && manual && (linux || darwin || windows)

package window

import (
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	vkStructureApplicationInfo    = 0
	vkStructureInstanceCreateInfo = 1
	vkAPIVersion10                = 1 << 22
)

type vkApplicationInfo struct {
	sType              uint32
	pNext              uintptr
	applicationName    *byte
	applicationVersion uint32
	engineName         *byte
	engineVersion      uint32
	apiVersion         uint32
}

type vkInstanceCreateInfo struct {
	sType                 uint32
	pNext                 uintptr
	flags                 uint32
	applicationInfo       *vkApplicationInfo
	enabledLayerCount     uint32
	enabledLayerNames     **byte
	enabledExtensionCount uint32
	enabledExtensionNames **byte
}

func cString(s string) *byte {
	return &append([]byte(s), 0)[0]
}

func instanceProc(getInstanceProcAddr, instance uintptr, name string) uintptr {
	proc, _, _ := purego.SyscallN(getInstanceProcAddr, instance, uintptr(unsafe.Pointer(cString(name))))
	return proc
}

func createInstance(t *testing.T, getInstanceProcAddr uintptr, extensions []string) uintptr {
	t.Helper()
	create := instanceProc(getInstanceProcAddr, 0, "vkCreateInstance")
	if create == 0 {
		t.Fatal("vkGetInstanceProcAddr has no vkCreateInstance")
	}
	names := make([]*byte, len(extensions))
	for i, extension := range extensions {
		names[i] = cString(extension)
	}
	info := &vkInstanceCreateInfo{
		sType: vkStructureInstanceCreateInfo,
		applicationInfo: &vkApplicationInfo{
			sType:           vkStructureApplicationInfo,
			applicationName: cString("azaleajs window test"),
			engineName:      cString("azaleajs"),
			apiVersion:      vkAPIVersion10,
		},
		enabledExtensionCount: uint32(len(names)),
		enabledExtensionNames: &names[0],
	}
	var instance uintptr
	result, _, _ := purego.SyscallN(create, uintptr(unsafe.Pointer(info)), 0, uintptr(unsafe.Pointer(&instance)))
	if int32(result) != 0 {
		t.Fatalf("vkCreateInstance(%v): VkResult %d", extensions, int32(result))
	}
	return instance
}

func TestWindowWithVulkanSurface(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	w, err := Open("azaleajs window test", 320, 240)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	width, height := w.Size()
	t.Logf("opened %dx%d, extensions %v", width, height, w.InstanceExtensions())

	getInstanceProcAddr := loadVulkan(t)
	instance := createInstance(t, getInstanceProcAddr, w.InstanceExtensions())
	destroyInstance := instanceProc(getInstanceProcAddr, instance, "vkDestroyInstance")
	defer purego.SyscallN(destroyInstance, instance, 0)

	surface, err := w.CreateSurface(instance, getInstanceProcAddr)
	if err != nil {
		t.Fatal(err)
	}
	if surface == 0 {
		t.Fatal("CreateSurface returned a null VkSurfaceKHR")
	}
	t.Logf("surface %#x", surface)

	deadline := time.Now().Add(time.Second)
	grabbedAt := time.Now().Add(400 * time.Millisecond)
	grabbed := false
	for time.Now().Before(deadline) {
		for _, event := range w.PollEvents() {
			t.Logf("event %#v", event)
		}
		if !grabbed && time.Now().After(grabbedAt) {
			if err := w.SetCursorGrab(true); err != nil {
				t.Errorf("SetCursorGrab(true): %v", err)
			}
			grabbed = true
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := w.SetCursorGrab(false); err != nil {
		t.Errorf("SetCursorGrab(false): %v", err)
	}
	width, height = w.Size()
	t.Logf("size after polling %dx%d", width, height)

	destroySurface := instanceProc(getInstanceProcAddr, instance, "vkDestroySurfaceKHR")
	purego.SyscallN(destroySurface, instance, uintptr(surface), 0)
}
