package v8

import (
	"io"
	"os"
)

// placeLibrary puts the library into a file that goes once it is loaded.
func placeLibrary(packed io.ReadSeeker) (path string, release func(), err error) {
	file, err := os.CreateTemp("", "azaleajs-v8-*.dylib")
	if err != nil {
		return "", nil, err
	}
	release = func() {
		file.Close()
		os.Remove(file.Name())
	}
	if err := unpack(packed, file); err != nil {
		release()
		return "", nil, err
	}
	return file.Name(), release, nil
}
