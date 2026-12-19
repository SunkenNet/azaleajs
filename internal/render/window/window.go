//go:build render

package window

import (
	"errors"
	"fmt"
	"unsafe"

	"github.com/ebitengine/purego"
)

type KeyCode int

const (
	KeyUnknown KeyCode = iota
	KeyTab
	KeyEscape
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyW
	KeyA
	KeyS
	KeyD
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeySpace
	KeyShiftLeft
	KeyShiftRight
)

type Event interface{ isEvent() }

type CloseRequested struct{}

type Resized struct{ Width, Height uint32 }

type Key struct {
	Code    KeyCode
	Pressed bool
	Repeat  bool
}

type MouseButton struct {
	Button  int
	Pressed bool
}

type MouseMotion struct{ DX, DY float64 }

type MouseWheel struct{ Lines float64 }

func (CloseRequested) isEvent() {}
func (Resized) isEvent()        {}
func (Key) isEvent()            {}
func (MouseButton) isEvent()    {}
func (MouseMotion) isEvent()    {}
func (MouseWheel) isEvent()     {}

type Window interface {
	PollEvents() []Event
	Size() (uint32, uint32)
	SetCursorGrab(grab bool) error
	InstanceExtensions() []string
	CreateSurface(instance uintptr, getInstanceProcAddr uintptr) (uint64, error)
	Close()
}

func Open(title string, width, height uint32) (Window, error) {
	if width == 0 || height == 0 {
		return nil, fmt.Errorf("window: size %dx%d must be positive", width, height)
	}
	return open(title, width, height)
}

func appendKey(events []Event, code KeyCode, pressed, repeat bool) []Event {
	if code == KeyUnknown {
		return events
	}
	return append(events, Key{Code: code, Pressed: pressed, Repeat: repeat})
}

// createSurface runs the instance's vkCreate*SurfaceKHR command named command on info.
func createSurface(open bool, command string, extensions []string, instance, getInstanceProcAddr uintptr, info unsafe.Pointer) (uint64, error) {
	if !open {
		return 0, errors.New("window: closed")
	}
	if instance == 0 || getInstanceProcAddr == 0 {
		return 0, errors.New("window: CreateSurface needs a VkInstance and vkGetInstanceProcAddr")
	}
	name := append([]byte(command), 0)
	create, _, _ := purego.SyscallN(getInstanceProcAddr, instance, uintptr(unsafe.Pointer(&name[0])))
	if create == 0 {
		return 0, fmt.Errorf("window: %s is unavailable: enable %v on the instance", command, extensions)
	}
	var surface uint64
	result, _, _ := purego.SyscallN(create, instance, uintptr(info), 0, uintptr(unsafe.Pointer(&surface)))
	if int32(result) != 0 {
		return 0, fmt.Errorf("window: %s failed: VkResult %d", command, int32(result))
	}
	return surface, nil
}
