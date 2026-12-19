package render

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
)

// defaultScreenshotFrames is how many frames are drawn before the screenshot when only Screenshot is set.
const defaultScreenshotFrames = 300

func envFlag(name string) bool {
	v := os.Getenv(name)
	return v != "" && v != "0"
}

// hasDisplay is whether a window can open: X11 or Wayland on Linux and the BSDs, always elsewhere.
func hasDisplay() bool {
	switch runtime.GOOS {
	case "windows", "darwin":
		return true
	}
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

// resolveAssetsDir accepts the folder assets.Fetch returned or its minecraft/ child.
func resolveAssetsDir(dir string) (string, error) {
	for _, candidate := range []string{filepath.Join(dir, "minecraft"), dir} {
		if info, err := os.Stat(filepath.Join(candidate, "blockstates")); err == nil && info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s doesn't contain the client assets (expected minecraft/blockstates); run `azaleajs assets fetch`", dir)
}

func saveScreenshot(img *image.NRGBA, path string) error {
	if img == nil {
		return errors.New("the last frame could not be captured")
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	file, err := os.Create(path)
	if err == nil {
		err = png.Encode(file, img)
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	logf("saved screenshot to %s", path)
	return nil
}

func logf(format string, args ...any) {
	slog.Info("render: " + fmt.Sprintf(format, args...))
}
