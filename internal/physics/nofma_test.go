package physics

import (
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// fusedMultiplyAdd matches arm64's fused multiply-adds with the source line
// the compiler attributes them to.
var fusedMultiplyAdd = regexp.MustCompile(`\(([^()]+\.go:\d+)\)\s+(FN?M(?:ADD|SUB)[DS])\b`)

// TestNoFusedMultiplyAdd compiles the packages that must match azalea bit
// for bit for arm64 and fails on any fused multiply-add in them. Go fuses
// x*y + z there unless the product is converted, as in float64(x*y) + z;
// Rust never fuses, and amd64 does not either, so a fused instruction is a
// difference from azalea that only shows on arm64.
func TestNoFusedMultiplyAdd(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles four packages for arm64")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go tool")
	}
	packages := []string{
		"azaleajs/internal/physics", "azaleajs/internal/core",
		"azaleajs/internal/entity", "azaleajs/internal/pathfinder",
	}
	args := []string{"build"}
	for _, p := range packages {
		args = append(args, "-gcflags="+p+"=-S")
	}
	cmd := exec.Command(goTool, append(args, packages...)...)
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0", "GOFLAGS=-buildvcs=false")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build for arm64: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "STEXT") {
		t.Fatalf("go build printed no assembly:\n%.2000s", out)
	}
	found := map[string]bool{}
	for _, m := range fusedMultiplyAdd.FindAllStringSubmatch(string(out), -1) {
		found[m[1]+" "+m[2]] = true
	}
	sites := make([]string, 0, len(found))
	for site := range found {
		sites = append(sites, site)
	}
	sort.Strings(sites)
	for _, site := range sites {
		t.Errorf("fused multiply-add at %s: convert the product feeding it, which may be in an inlined function, as in float64(x*y)", site)
	}
}
