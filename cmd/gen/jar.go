package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed Extract.java
var extractSource []byte

type extract struct {
	Protocol      int             `json:"protocol"`
	Blocks        []extractBlock  `json:"blocks"`
	StateFlags    []string        `json:"stateFlags"`
	States        []extractState  `json:"states"`
	Serializers   []string        `json:"serializers"`
	MobCategories []string        `json:"mobCategories"`
	Entities      []extractEntity `json:"entities"`
	Classes       []extractClass  `json:"classes"`
}

type extractBlock struct {
	Name                  string  `json:"name"`
	DestroyTime           float32 `json:"destroyTime"`
	ExplosionResistance   float32 `json:"explosionResistance"`
	Friction              float32 `json:"friction"`
	SpeedFactor           float32 `json:"speedFactor"`
	JumpFactor            float32 `json:"jumpFactor"`
	BounceRestitution     float32 `json:"bounceRestitution"`
	FallDistanceReduction float32 `json:"fallDistanceReduction"`
	HasCollision          bool    `json:"hasCollision"`
	DynamicShape          bool    `json:"dynamicShape"`
	OffsetType            int     `json:"offsetType"`
	MaxHorizontalOffset   float32 `json:"maxHorizontalOffset"`
	MaxVerticalOffset     float32 `json:"maxVerticalOffset"`
	Item                  int     `json:"item"`
	DefaultState          int     `json:"defaultState"`
}

type extractState struct {
	Block          int          `json:"block"`
	Collision      [][6]float64 `json:"collision"`
	Outline        [][6]float64 `json:"outline"`
	Flags          int          `json:"flags"`
	LightEmission  int          `json:"lightEmission"`
	LightDampening int          `json:"lightDampening"`
	Fluid          int          `json:"fluid"`
	FluidAmount    int          `json:"fluidAmount"`
	FluidFalling   bool         `json:"fluidFalling"`
}

type extractEntity struct {
	Name                string   `json:"name"`
	Class               string   `json:"class"`
	Width               float32  `json:"width"`
	Height              float32  `json:"height"`
	EyeHeight           float32  `json:"eyeHeight"`
	Fixed               bool     `json:"fixed"`
	Category            string   `json:"category"`
	FireImmune          bool     `json:"fireImmune"`
	ClientTrackingRange int      `json:"clientTrackingRange"`
	UpdateInterval      int      `json:"updateInterval"`
	Defaults            []string `json:"defaults"`
}

type extractClass struct {
	Name   string `json:"name"`
	Parent string `json:"parent"`
	Fields []struct {
		Index      int    `json:"index"`
		Serializer int    `json:"serializer"`
		Name       string `json:"name"`
	} `json:"fields"`
}

func shortSum(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func findJava(flagValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	exe := "java"
	if filepath.Separator == '\\' {
		exe = "java.exe"
	}
	if home := os.Getenv("JAVA_HOME"); home != "" {
		path := filepath.Join(home, "bin", exe)
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}
	path, err := exec.LookPath("java")
	if err != nil {
		return "", errors.New("no java found: pass -java or set JAVA_HOME to a JDK 25")
	}
	return path, nil
}

// extractJar runs Extract.java against the server and caches its output per
// jar and extractor source, since bootstrapping the game takes a while.
func extractJar(cfg config) (*extract, error) {
	return runExtractor[extract](cfg, extractSource, "Extract.java", "extract", "src-", "extract")
}

// runExtractor runs the Java source on the unpacked server jar and decodes the
// JSON it writes, cached under name plus the jar's and the source's sums.
func runExtractor[T any](cfg config, source []byte, file, name, srcPrefix, what string) (*T, error) {
	cache := cfg.cache
	if cache == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			return nil, err
		}
		cache = filepath.Join(dir, "azaleajs", "gen")
	}
	jarSum, err := fileSum(cfg.jar)
	if err != nil {
		return nil, err
	}
	out := filepath.Join(cache, name+"-"+jarSum[:16]+"-"+shortSum(source)+".json")
	if data, err := os.ReadFile(out); err == nil {
		cfg.log("using cached %s %s", what, out)
		return decodeJSON[T](data, what)
	}
	classpath, err := unpackBundler(cfg.jar, filepath.Join(cache, "jar-"+jarSum[:16]))
	if err != nil {
		return nil, err
	}
	java, err := findJava(cfg.java)
	if err != nil {
		return nil, err
	}
	srcDir := filepath.Join(cache, srcPrefix+shortSum(source))
	runDir := filepath.Join(cache, "run")
	for _, dir := range []string{srcDir, runDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	src := filepath.Join(srcDir, file)
	if err := os.WriteFile(src, source, 0o644); err != nil {
		return nil, err
	}
	tmp := out + ".tmp"
	cfg.log("running %s on %s", src, cfg.jar)
	cmd := exec.Command(java, "-cp", strings.Join(classpath, string(os.PathListSeparator)), src, tmp)
	cmd.Dir = runDir
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	runErr := cmd.Run()
	logPath := filepath.Join(cache, name+".log")
	_ = os.WriteFile(logPath, output.Bytes(), 0o644)
	if runErr != nil {
		return nil, fmt.Errorf("%s extractor failed (%v); its output is in %s", what, runErr, logPath)
	}
	for line := range strings.Lines(output.String()) {
		if i := strings.Index(line, "no metadata defaults"); i >= 0 {
			cfg.log("%s", strings.TrimRight(line[i:], "\r\n"))
		}
	}
	if err := os.Rename(tmp, out); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	return decodeJSON[T](data, what)
}

func decodeJSON[T any](data []byte, what string) (*T, error) {
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return &v, nil
}

func unpackBundler(jar, dir string) ([]string, error) {
	zr, err := zip.OpenReader(jar)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var classpath []string
	for _, list := range []string{"versions", "libraries"} {
		data, err := readZipFile(&zr.Reader, "META-INF/"+list+".list")
		if err != nil {
			return nil, fmt.Errorf("%s is not a bundler jar: %w", jar, err)
		}
		for line := range strings.Lines(string(data)) {
			fields := strings.Split(strings.TrimSpace(line), "\t")
			if len(fields) != 3 {
				continue
			}
			sum, path := fields[0], fields[2]
			dst := filepath.Join(dir, list, filepath.FromSlash(path))
			if got, err := fileSum(dst); err != nil || got != sum {
				if err := unpackEntry(zr, "META-INF/"+list+"/"+path, dst, sum); err != nil {
					return nil, err
				}
			}
			classpath = append(classpath, dst)
		}
	}
	return classpath, nil
}

func unpackEntry(zr *zip.ReadCloser, name, dst, sum string) error {
	src, err := zr.Open(name)
	if err != nil {
		return err
	}
	defer src.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return fmt.Errorf("%s: sha256 %s, the bundler lists %s", name, got, sum)
	}
	return os.Rename(tmp, dst)
}
