//go:build render && linux && (amd64 || arm64)

package window

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	xKeyPressMask        = 1 << 0
	xKeyReleaseMask      = 1 << 1
	xButtonPressMask     = 1 << 2
	xButtonReleaseMask   = 1 << 3
	xPointerMotionMask   = 1 << 6
	xStructureNotifyMask = 1 << 17
	xFocusChangeMask     = 1 << 21
)

const (
	xPropModeReplace  = 0
	xGrabModeAsync    = 1
	xGrabSuccess      = 0
	xGrabNotViewable  = 3
	xCurrentTime      = 0
	xNone             = 0
	xGrabAttempts     = 20
	xGrabRetryPause   = 10 * time.Millisecond
	vkStructureXlib   = 1000004000
	xlibLibraryName   = "libX11.so.6"
	xlibSurfaceCreate = "vkCreateXlibSurfaceKHR"
)

type xEvent [xEventSize / 8]uint64

func (e *xEvent) bytes() []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(e)), xEventSize)
}

type xColor struct {
	pixel            uintptr
	red, green, blue uint16
	flags, pad       uint8
}

type xlibSurfaceCreateInfo struct {
	sType   uint32
	pNext   uintptr
	flags   uint32
	display uintptr
	window  uintptr
}

// xlibFuncs holds each Xlib function under its C name.
type xlibFuncs struct {
	XInitThreads               func() int32
	XOpenDisplay               func(name uintptr) uintptr
	XCloseDisplay              func(display uintptr) int32
	XDefaultScreen             func(display uintptr) int32
	XRootWindow                func(display uintptr, screen int32) uintptr
	XBlackPixel                func(display uintptr, screen int32) uintptr
	XCreateSimpleWindow        func(display, parent uintptr, x, y int32, width, height, borderWidth uint32, border, background uintptr) uintptr
	XDestroyWindow             func(display, window uintptr) int32
	XStoreName                 func(display, window uintptr, name string) int32
	XChangeProperty            func(display, window, property, propertyType uintptr, format, mode int32, data *byte, count int32) int32
	XInternAtom                func(display uintptr, name string, onlyIfExists int32) uintptr
	XSetWMProtocols            func(display, window uintptr, protocols *uintptr, count int32) int32
	XSelectInput               func(display, window uintptr, mask int64) int32
	XMapWindow                 func(display, window uintptr) int32
	XPending                   func(display uintptr) int32
	XNextEvent                 func(display uintptr, event *xEvent) int32
	XPeekEvent                 func(display uintptr, event *xEvent) int32
	XNextRequest               func(display uintptr) uint64
	XLookupKeysym              func(event *xEvent, index int32) uint64
	XkbSetDetectableAutoRepeat func(display uintptr, detectable int32, supported *int32) int32
	XGrabPointer               func(display, window uintptr, ownerEvents int32, mask uint32, pointerMode, keyboardMode int32, confineTo, cursor, time uintptr) int32
	XUngrabPointer             func(display, time uintptr) int32
	XWarpPointer               func(display, source, destination uintptr, sourceX, sourceY int32, sourceWidth, sourceHeight uint32, destinationX, destinationY int32) int32
	XDefineCursor              func(display, window, cursor uintptr) int32
	XUndefineCursor            func(display, window uintptr) int32
	XCreateBitmapFromData      func(display, drawable uintptr, data *byte, width, height uint32) uintptr
	XCreatePixmapCursor        func(display, source, mask uintptr, foreground, background *xColor, x, y uint32) uintptr
	XFreePixmap                func(display, pixmap uintptr) int32
	XFreeCursor                func(display, cursor uintptr) int32
	XFlush                     func(display uintptr) int32
	XSync                      func(display uintptr, discard int32) int32
}

var (
	xl       xlibFuncs
	xlibOnce sync.Once
	xlibErr  error
)

func loadXlib() error {
	xlibOnce.Do(func() { xlibErr = bindXlib() })
	return xlibErr
}

func bindXlib() error {
	library, err := purego.Dlopen(xlibLibraryName, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return fmt.Errorf("window: load %s (install libx11-6): %w", xlibLibraryName, err)
	}
	functions := reflect.ValueOf(&xl).Elem()
	for i := range functions.NumField() {
		name := functions.Type().Field(i).Name
		address, err := purego.Dlsym(library, name)
		if err != nil {
			return fmt.Errorf("window: %s has no %s: %w", xlibLibraryName, name, err)
		}
		purego.RegisterFunc(functions.Field(i).Addr().Interface(), address)
	}
	return nil
}

type x11Window struct {
	display         uintptr
	window          uintptr
	wmProtocols     uintptr
	wmDeleteWindow  uintptr
	invisibleCursor uintptr
	width, height   uint32
	event, peeked   xEvent
	held            map[uint32]KeyCode
	focused         bool
	grabbed         bool
	pointerGrabbed  bool
	warpPending     bool
	warpSerial      uint64
	haveLast        bool
	lastX, lastY    int32
}

func open(title string, width, height uint32) (Window, error) {
	if err := loadXlib(); err != nil {
		return nil, err
	}
	xl.XInitThreads()
	display := xl.XOpenDisplay(0)
	if display == 0 {
		return nil, fmt.Errorf("window: cannot open X display %q: set DISPLAY to a running X server (XWayland works)", os.Getenv("DISPLAY"))
	}
	screen := xl.XDefaultScreen(display)
	window := xl.XCreateSimpleWindow(display, xl.XRootWindow(display, screen), 0, 0, width, height, 0, 0, xl.XBlackPixel(display, screen))
	if window == 0 {
		xl.XCloseDisplay(display)
		return nil, errors.New("window: XCreateSimpleWindow failed")
	}
	w := &x11Window{
		display: display,
		window:  window,
		width:   width,
		height:  height,
		held:    map[uint32]KeyCode{},
	}
	w.setTitle(title)
	w.wmProtocols = xl.XInternAtom(display, "WM_PROTOCOLS", 0)
	w.wmDeleteWindow = xl.XInternAtom(display, "WM_DELETE_WINDOW", 0)
	xl.XSetWMProtocols(display, window, &w.wmDeleteWindow, 1)
	xl.XSelectInput(display, window, xKeyPressMask|xKeyReleaseMask|xButtonPressMask|xButtonReleaseMask|
		xPointerMotionMask|xStructureNotifyMask|xFocusChangeMask)
	var supported int32
	xl.XkbSetDetectableAutoRepeat(display, 1, &supported)
	w.invisibleCursor = createInvisibleCursor(display, window)
	xl.XMapWindow(display, window)
	xl.XFlush(display)
	return w, nil
}

func (w *x11Window) setTitle(title string) {
	xl.XStoreName(w.display, w.window, title)
	if title == "" {
		return
	}
	utf8 := []byte(title)
	xl.XChangeProperty(w.display, w.window, xl.XInternAtom(w.display, "_NET_WM_NAME", 0), xl.XInternAtom(w.display, "UTF8_STRING", 0),
		8, xPropModeReplace, &utf8[0], int32(len(utf8)))
}

func createInvisibleCursor(display, window uintptr) uintptr {
	var bits [1]byte
	pixmap := xl.XCreateBitmapFromData(display, window, &bits[0], 1, 1)
	var black xColor
	cursor := xl.XCreatePixmapCursor(display, pixmap, pixmap, &black, &black, 0, 0)
	xl.XFreePixmap(display, pixmap)
	return cursor
}

func (w *x11Window) PollEvents() []Event {
	var events []Event
	for w.display != 0 && xl.XPending(w.display) > 0 {
		xl.XNextEvent(w.display, &w.event)
		events = w.handle(events, decodeXEvent(w.event.bytes()))
	}
	if w.grabbed && w.focused && !w.pointerGrabbed {
		_ = w.grabPointer(1)
	}
	if w.pointerGrabbed && !w.warpPending && w.haveLast {
		centreX, centreY := w.centre()
		if w.lastX != centreX || w.lastY != centreY {
			w.warpToCentre()
		}
	}
	return events
}

func (w *x11Window) handle(events []Event, event xEventFields) []Event {
	switch event.kind {
	case xKeyPress:
		code, held := w.held[event.detail]
		if !held {
			code = keyFromKeysym(xl.XLookupKeysym(&w.event, 0))
			w.held[event.detail] = code
		}
		return appendKey(events, code, true, held)
	case xKeyRelease:
		if w.nextIsAutoRepeat(event) {
			return events
		}
		code, held := w.held[event.detail]
		if !held {
			code = keyFromKeysym(xl.XLookupKeysym(&w.event, 0))
		}
		delete(w.held, event.detail)
		return appendKey(events, code, false, false)
	case xButtonPress, xButtonRelease:
		if button, ok := xButtonEvent(event.detail, event.kind == xButtonPress); ok {
			return append(events, button)
		}
	case xMotionNotify:
		return w.pointerMoved(events, event)
	case xFocusIn:
		if !isGrabFocusChange(event.focusMode) {
			w.focused = true
		}
	case xFocusOut:
		if !isGrabFocusChange(event.focusMode) {
			w.focused = false
			events = w.releaseHeldKeys(events)
			w.releasePointer()
		}
	case xConfigureNotify:
		if event.window == uint64(w.window) && (event.width != w.width || event.height != w.height) {
			w.width, w.height = event.width, event.height
			return append(events, Resized{Width: event.width, Height: event.height})
		}
	case xClientMessage:
		if event.messageType == uint64(w.wmProtocols) && event.messageData0 == uint64(w.wmDeleteWindow) {
			return append(events, CloseRequested{})
		}
	}
	return events
}

func (w *x11Window) nextIsAutoRepeat(release xEventFields) bool {
	if xl.XPending(w.display) == 0 {
		return false
	}
	xl.XPeekEvent(w.display, &w.peeked)
	return isAutoRepeatPair(release, decodeXEvent(w.peeked.bytes()))
}

func (w *x11Window) releaseHeldKeys(events []Event) []Event {
	for keycode, code := range w.held {
		events = appendKey(events, code, false, false)
		delete(w.held, keycode)
	}
	return events
}

// Motion is measured against the last reported position. Events generated before the warp to the
// centre was processed by the server carry a smaller serial, so they still count from the old position.
func (w *x11Window) pointerMoved(events []Event, event xEventFields) []Event {
	if !w.pointerGrabbed {
		return events
	}
	if w.warpPending && event.serial >= w.warpSerial {
		w.warpPending = false
		w.lastX, w.lastY = w.centre()
		w.haveLast = true
	}
	if !w.haveLast {
		w.lastX, w.lastY, w.haveLast = event.x, event.y, true
		return events
	}
	deltaX, deltaY := event.x-w.lastX, event.y-w.lastY
	w.lastX, w.lastY = event.x, event.y
	if deltaX == 0 && deltaY == 0 {
		return events
	}
	return append(events, MouseMotion{DX: float64(deltaX), DY: float64(deltaY)})
}

func (w *x11Window) centre() (int32, int32) {
	return int32(w.width / 2), int32(w.height / 2)
}

func (w *x11Window) warpToCentre() {
	centreX, centreY := w.centre()
	w.warpSerial = xl.XNextRequest(w.display)
	w.warpPending = true
	xl.XWarpPointer(w.display, xNone, w.window, 0, 0, 0, 0, centreX, centreY)
	xl.XFlush(w.display)
}

func (w *x11Window) grabPointer(attempts int) error {
	var status int32
	for attempt := range attempts {
		if attempt > 0 {
			time.Sleep(xGrabRetryPause)
			xl.XSync(w.display, 0)
		}
		status = xl.XGrabPointer(w.display, w.window, 1, xButtonPressMask|xButtonReleaseMask|xPointerMotionMask,
			xGrabModeAsync, xGrabModeAsync, w.window, w.invisibleCursor, xCurrentTime)
		if status == xGrabSuccess {
			w.pointerGrabbed = true
			w.haveLast = false
			w.warpToCentre()
			return nil
		}
		if status != xGrabNotViewable {
			break
		}
	}
	return fmt.Errorf("window: XGrabPointer failed: %s", grabStatusName(status))
}

func (w *x11Window) releasePointer() {
	if !w.pointerGrabbed {
		return
	}
	xl.XUngrabPointer(w.display, xCurrentTime)
	xl.XFlush(w.display)
	w.pointerGrabbed = false
	w.warpPending = false
}

func grabStatusName(status int32) string {
	switch status {
	case 1:
		return "AlreadyGrabbed"
	case 2:
		return "GrabInvalidTime"
	case 3:
		return "GrabNotViewable"
	case 4:
		return "GrabFrozen"
	}
	return fmt.Sprintf("status %d", status)
}

func (w *x11Window) Size() (uint32, uint32) {
	return w.width, w.height
}

func (w *x11Window) SetCursorGrab(grab bool) error {
	if w.display == 0 {
		return errors.New("window: closed")
	}
	if grab == w.grabbed {
		return nil
	}
	if !grab {
		w.grabbed = false
		w.releasePointer()
		xl.XUndefineCursor(w.display, w.window)
		xl.XFlush(w.display)
		return nil
	}
	xl.XDefineCursor(w.display, w.window, w.invisibleCursor)
	if err := w.grabPointer(xGrabAttempts); err != nil {
		xl.XUndefineCursor(w.display, w.window)
		xl.XFlush(w.display)
		return err
	}
	w.grabbed = true
	return nil
}

func (w *x11Window) InstanceExtensions() []string {
	return []string{"VK_KHR_surface", "VK_KHR_xlib_surface"}
}

func (w *x11Window) CreateSurface(instance uintptr, getInstanceProcAddr uintptr) (uint64, error) {
	info := &xlibSurfaceCreateInfo{sType: vkStructureXlib, display: w.display, window: w.window}
	return createSurface(w.display != 0, xlibSurfaceCreate, w.InstanceExtensions(), instance, getInstanceProcAddr, unsafe.Pointer(info))
}

func (w *x11Window) Close() {
	if w.display == 0 {
		return
	}
	w.releasePointer()
	xl.XFreeCursor(w.display, w.invisibleCursor)
	xl.XDestroyWindow(w.display, w.window)
	xl.XCloseDisplay(w.display)
	w.display = 0
}
