package v8

import "os"

func libraryTarget() (*os.File, string, error) {
	file, err := os.CreateTemp("", "azaleajs-v8-*.dylib")
	if err != nil {
		return nil, "", err
	}
	return file, file.Name(), nil
}
