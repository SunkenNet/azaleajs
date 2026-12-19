//go:build ignore

// gen compiles the GLSL shaders in this folder to the committed SPIR-V with a pinned glslang (16.7.0), downloading
// and checking it into ~/.cache/azaleajs/tools on first use. GLSLANG overrides the compiler (any glslangValidator
// 16.7.0, e.g. on macOS where Khronos publishes no build).
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const version = "16.7.0"

type release struct {
	asset  string
	sha256 string
	binary string
}

var releases = map[string]release{
	"linux/amd64": {
		asset:  "glslang-16.7.0-linux-x86_64-release.tar.gz",
		sha256: "d0b5b4e5c49555481787cbe609dc1852e5b3c2c077d2ff2c1c1286f2d8697b9c",
		binary: "bin/glslang",
	},
	"windows/amd64": {
		asset:  "glslang-16.7.0-windows-x86_64-release.zip",
		sha256: "33ac52645145fe2f31f4d7bd451d9b5b8843a38d43efb8945aab49cc9fe28ae1",
		binary: "bin/glslang.exe",
	},
}

var sources = []string{
	"terrain.vert", "block.frag", "water.frag",
	"entity.vert", "entity.frag",
	"ui.vert", "ui.frag",
	"hiz_copy.comp", "hiz_reduce.comp", "visibility.comp",
	"aabb.vert", "aabb.frag",
}

func main() {
	compiler, err := glslang()
	if err != nil {
		fmt.Fprintln(os.Stderr, "shaders:", err)
		os.Exit(1)
	}
	for _, source := range sources {
		output := strings.ReplaceAll(source, ".", "_") + ".spv"
		command := exec.Command(compiler, "-V", "--target-env", "vulkan1.1", "-Os", "-o", output, source)
		command.Stdout = os.Stderr
		command.Stderr = os.Stderr
		if err := command.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "shaders: compiling %s: %v\n", source, err)
			os.Exit(1)
		}
	}
}

func glslang() (string, error) {
	if path := os.Getenv("GLSLANG"); path != "" {
		return path, nil
	}
	platform := runtime.GOOS + "/" + runtime.GOARCH
	pinned, ok := releases[platform]
	if !ok {
		return "", fmt.Errorf("no pinned glslang %s for %s: set GLSLANG to a glslangValidator %s", version, platform, version)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".cache", "azaleajs", "tools", "glslang-"+version)
	binary := filepath.Join(dir, filepath.FromSlash(pinned.binary))
	if _, err := os.Stat(binary); err == nil {
		return binary, nil
	}
	url := "https://github.com/KhronosGroup/glslang/releases/download/" + version + "/" + pinned.asset
	response, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", url, response.Status)
	}
	archive, err := io.ReadAll(response.Body)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(archive)
	if hex.EncodeToString(sum[:]) != pinned.sha256 {
		return "", fmt.Errorf("%s: sha256 %x, want %s", url, sum, pinned.sha256)
	}
	content, err := extract(archive, pinned)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(binary, content, 0o755); err != nil {
		return "", err
	}
	return binary, nil
}

func extract(archive []byte, pinned release) ([]byte, error) {
	if strings.HasSuffix(pinned.asset, ".zip") {
		reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, file := range reader.File {
			if file.Name == pinned.binary {
				opened, err := file.Open()
				if err != nil {
					return nil, err
				}
				defer opened.Close()
				return io.ReadAll(opened)
			}
		}
		return nil, fmt.Errorf("%s has no %s", pinned.asset, pinned.binary)
	}
	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	reader := tar.NewReader(unzipped)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("%s has no %s", pinned.asset, pinned.binary)
		}
		if err != nil {
			return nil, err
		}
		if strings.TrimPrefix(header.Name, "./") == pinned.binary {
			return io.ReadAll(reader)
		}
	}
}
