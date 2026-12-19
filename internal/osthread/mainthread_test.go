package osthread

import "runtime"

// As cmd/azaleajs does: the main goroutine keeps the main thread, so no goroutine that owns a thread (osthread) lands
// there.
func init() {
	runtime.LockOSThread()
}
