//go:build render && windows

package window

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

const (
	wmMove        = 0x0003
	wmSize        = 0x0005
	wmSetFocus    = 0x0007
	wmKillFocus   = 0x0008
	wmClose       = 0x0010
	wmEraseBkgnd  = 0x0014
	wmInput       = 0x00ff
	wmKeyDown     = 0x0100
	wmKeyUp       = 0x0101
	wmSysKeyDown  = 0x0104
	wmSysKeyUp    = 0x0105
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmRButtonDown = 0x0204
	wmRButtonUp   = 0x0205
	wmMButtonDown = 0x0207
	wmMButtonUp   = 0x0208
	wmMouseWheel  = 0x020a
	wmXButtonDown = 0x020b
	wmXButtonUp   = 0x020c
)

const (
	csVRedraw           = 0x0001
	csHRedraw           = 0x0002
	csOwnDC             = 0x0020
	wsOverlappedWindow  = 0x00cf0000
	cwUseDefault        = 0x80000000
	swShowNormal        = 1
	pmRemove            = 1
	idcArrow            = 32512
	smCxScreen          = 0
	smCyScreen          = 1
	smCxVirtualScreen   = 78
	smCyVirtualScreen   = 79
	ridInput            = 0x10000003
	ridevRemove         = 0x00000001
	hidUsagePageGeneric = 0x01
	hidUsageMouse       = 0x02
	errorClassExists    = 1410
	vkStructureWin32    = 1000009000
	win32SurfaceCreate  = "vkCreateWin32SurfaceKHR"
	windowClassName     = "azaleajs-render-window"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procShowWindow                    = user32.NewProc("ShowWindow")
	procPeekMessageW                  = user32.NewProc("PeekMessageW")
	procTranslateMessage              = user32.NewProc("TranslateMessage")
	procDispatchMessageW              = user32.NewProc("DispatchMessageW")
	procLoadCursorW                   = user32.NewProc("LoadCursorW")
	procAdjustWindowRectEx            = user32.NewProc("AdjustWindowRectEx")
	procGetClientRect                 = user32.NewProc("GetClientRect")
	procClientToScreen                = user32.NewProc("ClientToScreen")
	procClipCursor                    = user32.NewProc("ClipCursor")
	procShowCursor                    = user32.NewProc("ShowCursor")
	procSetCursorPos                  = user32.NewProc("SetCursorPos")
	procRegisterRawInputDevices       = user32.NewProc("RegisterRawInputDevices")
	procGetRawInputData               = user32.NewProc("GetRawInputData")
	procGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetModuleHandleW              = kernel32.NewProc("GetModuleHandleW")
)

type wndClassEx struct {
	size        uint32
	style       uint32
	windowProc  uintptr
	classExtra  int32
	windowExtra int32
	instance    uintptr
	icon        uintptr
	cursor      uintptr
	background  uintptr
	menuName    *uint16
	className   *uint16
	iconSmall   uintptr
}

type winPoint struct{ x, y int32 }

type winRect struct{ left, top, right, bottom int32 }

type winMessage struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	point   winPoint
	private uint32
}

type rawInputHeader struct {
	kind   uint32
	size   uint32
	device uintptr
	wParam uintptr
}

type rawInputDevice struct {
	usagePage uint16
	usage     uint16
	flags     uint32
	target    uintptr
}

type win32SurfaceCreateInfo struct {
	sType    uint32
	pNext    uintptr
	flags    uint32
	instance uintptr
	hwnd     uintptr
}

var (
	classRegistered bool
	moduleHandle    uintptr
	className       *uint16
	windowsByHandle = map[uintptr]*win32Window{}
)

type win32Window struct {
	hwnd          uintptr
	width, height uint32
	events        []Event
	held          map[KeyCode]bool
	focused       bool
	grabbed       bool
	cursorHidden  bool
	haveAbsolute  bool
	lastAbsoluteX float64
	lastAbsoluteY float64
	rawBuffer     [16]uint64
}

func registerClass() error {
	if classRegistered {
		return nil
	}
	if procSetProcessDpiAwarenessContext.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 is (HANDLE)-4: the swapchain then gets real pixels.
		procSetProcessDpiAwarenessContext.Call(^uintptr(3))
	}
	module, _, err := procGetModuleHandleW.Call(0)
	if module == 0 {
		return fmt.Errorf("window: GetModuleHandleW: %w", err)
	}
	name, err := syscall.UTF16PtrFromString(windowClassName)
	if err != nil {
		return err
	}
	cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
	class := wndClassEx{
		style:      csHRedraw | csVRedraw | csOwnDC,
		windowProc: syscall.NewCallback(windowProc),
		instance:   module,
		cursor:     cursor,
		className:  name,
	}
	class.size = uint32(unsafe.Sizeof(class))
	if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&class))); atom == 0 && !errors.Is(err, syscall.Errno(errorClassExists)) {
		return fmt.Errorf("window: RegisterClassExW: %w", err)
	}
	moduleHandle, className, classRegistered = module, name, true
	return nil
}

func open(title string, width, height uint32) (Window, error) {
	if err := registerClass(); err != nil {
		return nil, err
	}
	titleUTF16, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return nil, fmt.Errorf("window: title: %w", err)
	}
	frame := winRect{right: int32(width), bottom: int32(height)}
	procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&frame)), wsOverlappedWindow, 0, 0)
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(titleUTF16)),
		wsOverlappedWindow, cwUseDefault, cwUseDefault, uintptr(frame.right-frame.left), uintptr(frame.bottom-frame.top),
		0, 0, moduleHandle, 0)
	if hwnd == 0 {
		return nil, fmt.Errorf("window: CreateWindowExW: %w", err)
	}
	w := &win32Window{hwnd: hwnd, held: map[KeyCode]bool{}}
	windowsByHandle[hwnd] = w
	w.width, w.height = w.clientSize()
	procShowWindow.Call(hwnd, swShowNormal)
	return w, nil
}

func windowProc(hwnd, message, wParam, lParam uintptr) uintptr {
	if w := windowsByHandle[hwnd]; w != nil {
		if result, handled := w.handle(uint32(message), wParam, lParam); handled {
			return result
		}
	}
	result, _, _ := procDefWindowProcW.Call(hwnd, message, wParam, lParam)
	return result
}

func (w *win32Window) handle(message uint32, wParam, lParam uintptr) (uintptr, bool) {
	switch message {
	case wmClose:
		w.events = append(w.events, CloseRequested{})
		return 0, true
	case wmSize:
		width, height := lowWord(lParam), highWord(lParam)
		if width != w.width || height != w.height {
			w.width, w.height = width, height
			w.events = append(w.events, Resized{Width: width, Height: height})
		}
		if w.grabbed && w.focused {
			_ = w.clipToClient()
		}
		return 0, true
	case wmMove:
		if w.grabbed && w.focused {
			_ = w.clipToClient()
		}
	case wmKeyDown, wmSysKeyDown, wmKeyUp, wmSysKeyUp:
		w.keyChanged(wParam, lParam, message == wmKeyDown || message == wmSysKeyDown)
		// Alt+F4 and the other system keys still need DefWindowProc; F10 alone would open the menu loop.
		if (message == wmSysKeyDown || message == wmSysKeyUp) && wParam != vkF10 {
			return 0, false
		}
		return 0, true
	case wmLButtonDown, wmLButtonUp:
		w.events = append(w.events, MouseButton{Button: 0, Pressed: message == wmLButtonDown})
		return 0, true
	case wmRButtonDown, wmRButtonUp:
		w.events = append(w.events, MouseButton{Button: 1, Pressed: message == wmRButtonDown})
		return 0, true
	case wmMButtonDown, wmMButtonUp:
		w.events = append(w.events, MouseButton{Button: 2, Pressed: message == wmMButtonDown})
		return 0, true
	case wmXButtonDown, wmXButtonUp:
		w.events = append(w.events, MouseButton{Button: xButtonIndex(wParam), Pressed: message == wmXButtonDown})
		return 1, true
	case wmMouseWheel:
		w.events = append(w.events, MouseWheel{Lines: wheelLines(wParam)})
		return 0, true
	case wmInput:
		if w.grabbed && w.focused {
			w.rawInput(lParam)
		}
	case wmSetFocus:
		w.focused = true
		if w.grabbed {
			_ = w.confine()
		}
	case wmKillFocus:
		w.focused = false
		for code := range w.held {
			w.events = appendKey(w.events, code, false, false)
		}
		clear(w.held)
		w.haveAbsolute = false
		if w.grabbed {
			w.unconfine()
		}
	case wmEraseBkgnd:
		return 1, true
	}
	return 0, false
}

func (w *win32Window) keyChanged(wParam, lParam uintptr, pressed bool) {
	code := keyFromVirtualKey(wParam, lParam)
	if code == KeyUnknown {
		return
	}
	if !pressed {
		delete(w.held, code)
		w.events = appendKey(w.events, code, false, false)
		return
	}
	repeat := keyWasDown(lParam) && w.held[code]
	w.held[code] = true
	w.events = appendKey(w.events, code, true, repeat)
}

func (w *win32Window) rawInput(handle uintptr) {
	size := uint32(unsafe.Sizeof(w.rawBuffer))
	headerSize := unsafe.Sizeof(rawInputHeader{})
	read, _, _ := procGetRawInputData.Call(handle, ridInput, uintptr(unsafe.Pointer(&w.rawBuffer)), uintptr(unsafe.Pointer(&size)), headerSize)
	if uint32(read) == ^uint32(0) || read == 0 {
		return
	}
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&w.rawBuffer)), int(read))
	mouse, ok := decodeRawMouse(buf, int(headerSize))
	if !ok {
		return
	}
	deltaX, deltaY := float64(mouse.x), float64(mouse.y)
	if mouse.flags&mouseMoveAbsolute != 0 {
		deltaX, deltaY, ok = w.absoluteDelta(mouse)
		if !ok {
			return
		}
	}
	if deltaX != 0 || deltaY != 0 {
		w.events = append(w.events, MouseMotion{DX: deltaX, DY: deltaY})
	}
}

// Remote desktop sessions and some VMs report the pointer as absolute 0..65535 coordinates.
func (w *win32Window) absoluteDelta(mouse rawMouse) (float64, float64, bool) {
	widthMetric, heightMetric := uintptr(smCxScreen), uintptr(smCyScreen)
	if mouse.flags&mouseVirtualDesktop != 0 {
		widthMetric, heightMetric = smCxVirtualScreen, smCyVirtualScreen
	}
	width, _, _ := procGetSystemMetrics.Call(widthMetric)
	height, _, _ := procGetSystemMetrics.Call(heightMetric)
	x, y := absoluteToPixels(mouse.x, int32(width)), absoluteToPixels(mouse.y, int32(height))
	previousX, previousY, had := w.lastAbsoluteX, w.lastAbsoluteY, w.haveAbsolute
	w.lastAbsoluteX, w.lastAbsoluteY, w.haveAbsolute = x, y, true
	return x - previousX, y - previousY, had
}

func (w *win32Window) clientSize() (uint32, uint32) {
	var client winRect
	procGetClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&client)))
	return uint32(max(client.right-client.left, 0)), uint32(max(client.bottom-client.top, 0))
}

func (w *win32Window) clientToScreen(x, y int32) winPoint {
	point := winPoint{x: x, y: y}
	procClientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&point)))
	return point
}

func (w *win32Window) clipToClient() error {
	topLeft := w.clientToScreen(0, 0)
	bottomRight := w.clientToScreen(int32(w.width), int32(w.height))
	clip := winRect{left: topLeft.x, top: topLeft.y, right: bottomRight.x, bottom: bottomRight.y}
	if ok, _, err := procClipCursor.Call(uintptr(unsafe.Pointer(&clip))); ok == 0 {
		return fmt.Errorf("window: ClipCursor: %w", err)
	}
	return nil
}

func (w *win32Window) confine() error {
	if err := w.clipToClient(); err != nil {
		return err
	}
	if !w.cursorHidden {
		procShowCursor.Call(0)
		w.cursorHidden = true
	}
	return nil
}

func (w *win32Window) unconfine() {
	procClipCursor.Call(0)
	if w.cursorHidden {
		procShowCursor.Call(1)
		w.cursorHidden = false
	}
}

func (w *win32Window) registerRawMouse(flags uint32, target uintptr) error {
	device := rawInputDevice{usagePage: hidUsagePageGeneric, usage: hidUsageMouse, flags: flags, target: target}
	if ok, _, err := procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&device)), 1, unsafe.Sizeof(device)); ok == 0 {
		return fmt.Errorf("window: RegisterRawInputDevices: %w", err)
	}
	return nil
}

func (w *win32Window) PollEvents() []Event {
	var message winMessage
	for w.hwnd != 0 {
		got, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0, pmRemove)
		if got == 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&message)))
	}
	events := w.events
	w.events = nil
	return events
}

func (w *win32Window) Size() (uint32, uint32) {
	return w.width, w.height
}

func (w *win32Window) SetCursorGrab(grab bool) error {
	if w.hwnd == 0 {
		return errors.New("window: closed")
	}
	if grab == w.grabbed {
		return nil
	}
	if !grab {
		w.grabbed = false
		w.unconfine()
		return w.registerRawMouse(ridevRemove, 0)
	}
	if err := w.registerRawMouse(0, w.hwnd); err != nil {
		return err
	}
	w.grabbed = true
	w.haveAbsolute = false
	if !w.focused {
		return nil
	}
	if err := w.confine(); err != nil {
		w.grabbed = false
		_ = w.registerRawMouse(ridevRemove, 0)
		return err
	}
	centre := w.clientToScreen(int32(w.width/2), int32(w.height/2))
	procSetCursorPos.Call(uintptr(centre.x), uintptr(centre.y))
	return nil
}

func (w *win32Window) InstanceExtensions() []string {
	return []string{"VK_KHR_surface", "VK_KHR_win32_surface"}
}

func (w *win32Window) CreateSurface(instance uintptr, getInstanceProcAddr uintptr) (uint64, error) {
	info := &win32SurfaceCreateInfo{sType: vkStructureWin32, instance: moduleHandle, hwnd: w.hwnd}
	return createSurface(w.hwnd != 0, win32SurfaceCreate, w.InstanceExtensions(), instance, getInstanceProcAddr, unsafe.Pointer(info))
}

func (w *win32Window) Close() {
	if w.hwnd == 0 {
		return
	}
	if w.grabbed {
		w.grabbed = false
		w.unconfine()
		_ = w.registerRawMouse(ridevRemove, 0)
	}
	procDestroyWindow.Call(w.hwnd)
	delete(windowsByHandle, w.hwnd)
	w.hwnd = 0
}
