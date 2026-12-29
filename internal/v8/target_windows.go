package v8

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// openLibrary takes the libraries that this one needs from the system's folder alone.
func openLibrary(path string) (uintptr, error) {
	library, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	return uintptr(library), err
}

func symbolOf(library uintptr, name string) (uintptr, error) {
	return windows.GetProcAddress(windows.Handle(library), name)
}

// placeLibrary keeps the library in the user's cache folder, where the next start finds it: Windows loads none from
// memory, and does not delete one that a process uses.
func placeLibrary(packed io.ReadSeeker) (path string, release func(), err error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", nil, err
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, packed); err != nil {
		return "", nil, err
	}
	folder := filepath.Join(cache, "azaleajs")
	path = filepath.Join(folder, "v8-"+hex.EncodeToString(sum.Sum(nil)[:8])+".dll")
	// gzip ends with the size of what it holds.
	var size uint32
	if _, err := packed.Seek(-4, io.SeekEnd); err != nil {
		return "", nil, err
	}
	if err := binary.Read(packed, binary.LittleEndian, &size); err != nil {
		return "", nil, err
	}
	whole := func() bool {
		info, err := os.Stat(path)
		return err == nil && info.Size() == int64(size)
	}
	if whole() {
		return path, func() {}, nil
	}
	if _, err := packed.Seek(0, io.SeekStart); err != nil {
		return "", nil, err
	}
	if err := writeLibrary(packed, folder, path); err != nil && !whole() {
		return "", nil, err
	}
	// The libraries of other versions, but for those that run now.
	others, _ := filepath.Glob(filepath.Join(folder, "v8-*.dll"))
	for _, other := range others {
		if other != path {
			os.Remove(other)
		}
	}
	return path, func() {}, nil
}

// writeLibrary lets nobody see half a library. It fails when another process was first and has loaded it already.
func writeLibrary(packed io.Reader, folder, path string) error {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(folder, "v8-*.tmp")
	if err != nil {
		return err
	}
	err = unpack(packed, file)
	if err == nil {
		// The name must not reach the disk before the content does: a file of the right size is taken for whole.
		err = file.Sync()
	}
	if closed := file.Close(); err == nil {
		err = closed
	}
	if err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		os.Remove(file.Name())
	}
	return err
}
