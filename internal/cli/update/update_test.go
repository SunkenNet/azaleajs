package update

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAssetNamesFollowTheTarget(t *testing.T) {
	if got := assetNameFor("x86_64-unknown-linux-gnu"); got != "azaleajs-x86_64-unknown-linux-gnu" {
		t.Fatalf("linux asset %q", got)
	}
	if got := assetNameFor("x86_64-pc-windows-msvc"); got != "azaleajs-x86_64-pc-windows-msvc.exe" {
		t.Fatalf("windows asset %q", got)
	}
	if !strings.HasPrefix(AssetName(), "azaleajs-") {
		t.Fatalf("asset %q", AssetName())
	}
}

func TestAssetTemplateNamesOtherBuilds(t *testing.T) {
	saved := AssetTemplate
	t.Cleanup(func() { AssetTemplate = saved })
	AssetTemplate = "azaleajs-go-{target}{exe}"
	if got := assetNameFor("aarch64-pc-windows-msvc"); got != "azaleajs-go-aarch64-pc-windows-msvc.exe" {
		t.Fatalf("templated asset %q", got)
	}
}

func TestSumsAreFoundByName(t *testing.T) {
	sums := "aa11  azaleajs-x86_64-unknown-linux-gnu\nBB22 *azaleajs-x86_64-pc-windows-msvc.exe\n"
	if got, ok := expectedSum(sums, "azaleajs-x86_64-unknown-linux-gnu"); !ok || got != "aa11" {
		t.Fatalf("linux sum %q %v", got, ok)
	}
	if got, ok := expectedSum(sums, "azaleajs-x86_64-pc-windows-msvc.exe"); !ok || got != "bb22" {
		t.Fatalf("windows sum %q %v", got, ok)
	}
	if got, ok := expectedSum(sums, "azaleajs-aarch64-apple-darwin"); ok {
		t.Fatalf("darwin sum %q", got)
	}
}

func TestTagsParseWithOrWithoutV(t *testing.T) {
	if got, err := parseVersion("v1.2.3"); err != nil || got != (Semver{Major: 1, Minor: 2, Patch: 3}) {
		t.Fatalf("v1.2.3: %v %v", got, err)
	}
	if got, err := parseVersion("0.2.0"); err != nil || got != (Semver{Minor: 2}) {
		t.Fatalf("0.2.0: %v %v", got, err)
	}
	_, err := parseVersion("nightly")
	want := "release tag nightly is not a version: unexpected character 'n' while parsing major version number"
	if err == nil || err.Error() != want {
		t.Fatalf("nightly: %v", err)
	}
	newer, _ := parseVersion("v0.10.0")
	older, _ := parseVersion("v0.9.9")
	if newer.Compare(older) <= 0 {
		t.Fatal("0.10.0 is not newer than 0.9.9")
	}
}

func TestReplaceSwapsTheBinaryInPlace(t *testing.T) {
	dir := t.TempDir()
	name := "azaleajs"
	if runtime.GOOS == "windows" {
		name = "azaleajs.exe"
	}
	exe := filepath.Join(dir, name)
	if err := os.WriteFile(exe, []byte("old"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := replace(exe, []byte("new")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(exe)
	if err != nil || string(got) != "new" {
		t.Fatalf("replaced binary %q %v", got, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(exe)
		if err != nil || info.Mode().Perm() != 0o755 {
			t.Fatalf("mode %v %v", info.Mode(), err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".azaleajs-update") {
			t.Fatalf("leftover %s", entry.Name())
		}
	}
}

func TestTheBuildKnowsItsRepositoryAndTarget(t *testing.T) {
	if !strings.Contains(Repo, "/") {
		t.Fatal(Repo)
	}
	if Target == "" {
		t.Fatal("no target")
	}
}

func TestHostTargetsAreRustTriples(t *testing.T) {
	cases := map[[2]string]string{
		{"linux", "amd64"}:   "x86_64-unknown-linux-gnu",
		{"linux", "arm64"}:   "aarch64-unknown-linux-gnu",
		{"darwin", "arm64"}:  "aarch64-apple-darwin",
		{"darwin", "amd64"}:  "x86_64-apple-darwin",
		{"windows", "amd64"}: "x86_64-pc-windows-msvc",
		{"windows", "arm64"}: "aarch64-pc-windows-msvc",
		{"freebsd", "amd64"}: "x86_64-unknown-freebsd",
		{"linux", "riscv64"}: "riscv64-unknown-linux",
	}
	for platform, want := range cases {
		if got := hostTarget(platform[0], platform[1]); got != want {
			t.Errorf("%v: %q, want %q", platform, got, want)
		}
	}
}

func TestSemverErrorsMatchTheCrate(t *testing.T) {
	cases := map[string]string{
		"":                           "empty string, expected a semver version",
		"  ":                         "unexpected character ' ' while parsing major version number",
		"1":                          "unexpected end of input while parsing major version number",
		"1.2":                        "unexpected end of input while parsing minor version number",
		"1.2.3-":                     "empty identifier segment in pre-release identifier",
		"a.b.c":                      "unexpected character 'a' while parsing major version number",
		"1.2.3 abc":                  "unexpected character ' ' after patch version number",
		"1.2.3-01":                   "invalid leading zero in pre-release identifier",
		"1.2.3++":                    "empty identifier segment in build metadata",
		"07":                         "invalid leading zero in major version number",
		"111111111111111111111.0.0":  "value of major version number exceeds u64::MAX",
		"8\x00":                      `unexpected character '\0' after major version number`,
		"1.2.3-a..b":                 "empty identifier segment in pre-release identifier",
		"1.2.3-a+":                   "empty identifier segment in build metadata",
		"1.2.3-a_b":                  "unexpected character '_' after pre-release identifier",
		"18446744073709551615.0.0-a": "",
		"18446744073709551616.0.0":   "value of major version number exceeds u64::MAX",
	}
	for text, want := range cases {
		_, err := ParseSemver(text)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestSemverDisplay(t *testing.T) {
	for _, text := range []string{"1.2.3", "1.2.3-alpha1", "1.2.3+build.42", "1.2.3-alpha1+42", "0.0.0-0.a.1+001"} {
		version, err := ParseSemver(text)
		if err != nil || version.String() != text {
			t.Errorf("%q: %q %v", text, version, err)
		}
	}
}

func TestSemverOrdersAsTheCrate(t *testing.T) {
	ascending := [][]string{
		{"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11",
			"1.0.0-rc.1", "1.0.0"},
		{"0.0.0", "1.0.0", "1.2.0", "1.2.3-alpha1", "1.2.3-alpha2", "1.2.3"},
		{"1.2.3+23", "1.2.3+42"},
		{"1.0.0", "1.0.0+0", "1.0.0+00", "1.0.0+1", "1.0.0+01", "1.0.0+001", "1.0.0+2", "1.0.0+10", "1.0.0+a"},
		{"1.0.0-a", "1.0.0-a+b"},
		{"0.9.9", "0.10.0"},
	}
	for _, chain := range ascending {
		for index := 1; index < len(chain); index++ {
			lower, _ := ParseSemver(chain[index-1])
			higher, _ := ParseSemver(chain[index])
			if lower.Compare(higher) >= 0 || higher.Compare(lower) <= 0 {
				t.Errorf("%s is not below %s", lower, higher)
			}
		}
	}
	same, _ := ParseSemver("1.2.3-alpha2")
	if same.Compare(same) != 0 {
		t.Error("a version differs from itself")
	}
}

func TestCacheIsWrittenAsSerdeWritesIt(t *testing.T) {
	latest := "0.1.5"
	if got := (cache{checkedAt: 1700000000, latest: &latest}).encode(); got != `{"checked_at":1700000000,"latest":"0.1.5"}` {
		t.Fatal(got)
	}
	if got := (cache{checkedAt: 7}).encode(); got != `{"checked_at":7,"latest":null}` {
		t.Fatal(got)
	}
}

func TestCacheReadsAsSerdeReadsIt(t *testing.T) {
	cases := []struct {
		text   string
		ok     bool
		at     uint64
		latest string
	}{
		{`{"checked_at":5,"latest":"0.2.0"}`, true, 5, "0.2.0"},
		{`{"checked_at":5}`, true, 5, ""},
		{` {"latest":null,"checked_at":5,"other":[1,{"a":2}]} `, true, 5, ""},
		{`{"latest":"0.2.0"}`, false, 0, ""},
		{`{"checked_at":-1,"latest":null}`, false, 0, ""},
		{`{"checked_at":1.5}`, false, 0, ""},
		{`{"checked_at":5,"checked_at":6}`, false, 0, ""},
		{`{"Checked_At":5}`, false, 0, ""},
		{`{"checked_at":5} x`, false, 0, ""},
		{``, false, 0, ""},
	}
	for _, c := range cases {
		got, ok := decodeCache(c.text)
		latest := ""
		if got.latest != nil {
			latest = *got.latest
		}
		if ok != c.ok || got.checkedAt != c.at || latest != c.latest {
			t.Errorf("%q: %+v %q %v", c.text, got, latest, ok)
		}
	}
}

func TestReleaseErrorsReadAsSerdes(t *testing.T) {
	cases := map[string]string{
		`{"html_url":"x"}`:                                         "missing field `tag_name` at line 1 column 16",
		"{\n  \"tag_name\": \"v1\"\n}":                             "missing field `html_url` at line 3 column 1",
		`{"tag_name":5,"html_url":"x"}`:                            "invalid type: integer `5`, expected a string at line 1 column 13",
		`{"tag_name":null,"html_url":"x"}`:                         "invalid type: null, expected a string at line 1 column 16",
		`{"tag_name":1.0e3,"html_url":"x"}`:                        "invalid type: floating point `1000.0`, expected a string at line 1 column 17",
		`{"tag_name":"v1","html_url":["x"]}`:                       "invalid type: sequence, expected a string at line 1 column 28",
		`{"tag_name":"v1","html_url":"x","assets":{}}`:             "invalid type: map, expected a sequence at line 1 column 41",
		`{"tag_name":"v1","html_url":"x","assets":[{"name":"a"}]}`: "missing field `url` at line 1 column 54",
		`{"tag_name":"v1","html_url":"x"} x`:                       "trailing characters at line 1 column 34",
		`{"tag_name":"v1","tag_name":"v2","html_url":"x"}`:         "duplicate field `tag_name` at line 1 column 27",
		`"v1"`: `invalid type: string "v1", expected struct Release at line 1 column 4`,
		``:     "EOF while parsing a value at line 1 column 0",
	}
	for text, want := range cases {
		_, err := decodeRelease(text)
		if err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
	found, err := decodeRelease(`{"id":1,"author":{"a":[1,{"b":2}]},"tag_name":"v1.0.0","html_url":"https://x",` +
		`"assets":[{"name":"a","url":"https://a","size":3},{"url":"https://b","name":"b"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	want := release{tagName: "v1.0.0", htmlURL: "https://x", assets: []asset{{"a", "https://a"}, {"b", "https://b"}}}
	if fmt.Sprint(found) != fmt.Sprint(want) {
		t.Fatalf("%+v", found)
	}
	if _, err := found.asset("c"); err == nil || err.Error() != "release v1.0.0 has no c (no build for this platform)" {
		t.Fatal(err)
	}
}

type fakeGitHub struct {
	server  *httptest.Server
	release string
	status  int
	files   map[string][]byte
	headers http.Header
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	fake := &fakeGitHub{status: http.StatusOK, files: map[string][]byte{}}
	fake.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasPrefix(request.URL.Path, "/repos/owner/name/releases/") {
			fake.headers = request.Header.Clone()
			writer.WriteHeader(fake.status)
			fmt.Fprint(writer, fake.release)
			return
		}
		file, ok := fake.files[request.URL.Path]
		if !ok {
			writer.WriteHeader(http.StatusNotFound)
			return
		}
		writer.Write(file)
	}))
	t.Cleanup(fake.server.Close)
	savedBase, savedRepo := apiBase, Repo
	t.Cleanup(func() { apiBase, Repo = savedBase, savedRepo })
	apiBase, Repo = fake.server.URL, "owner/name"
	for _, name := range []string{"AZALEAJS_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"} {
		t.Setenv(name, "")
	}
	return fake
}

func (f *fakeGitHub) publish(tag string, files map[string][]byte) {
	var assets []string
	for name, content := range files {
		f.files["/assets/"+name] = content
		assets = append(assets, fmt.Sprintf(`{"name":%q,"url":"%s/assets/%s"}`, name, f.server.URL, name))
	}
	f.release = fmt.Sprintf(`{"tag_name":%q,"html_url":"https://github.com/owner/name/releases/tag/%s","assets":[%s]}`,
		tag, tag, strings.Join(assets, ","))
}

func TestUpdateCheckReportsTheLatestRelease(t *testing.T) {
	fake := newFakeGitHub(t)
	t.Setenv("GITHUB_TOKEN", "  secret ")
	fake.publish("v99.0.0", nil)
	var out bytes.Buffer
	code, err := UpdateCommand(true, nil, false, &out)
	if err != nil || code != 0 {
		t.Fatal(code, err)
	}
	want := "azaleajs 99.0.0 is available (this is " + Version + "): https://github.com/owner/name/releases/tag/v99.0.0\n"
	if out.String() != want {
		t.Fatalf("%q", out.String())
	}
	expectedHeaders := map[string]string{
		"Accept":               "application/vnd.github+json",
		"X-Github-Api-Version": "2022-11-28",
		"User-Agent":           "azaleajs/" + Version,
		"Authorization":        "Bearer secret",
	}
	for name, value := range expectedHeaders {
		if got := fake.headers.Get(name); got != value {
			t.Errorf("%s: %q, want %q", name, got, value)
		}
	}

	fake.publish("v0.0.1", nil)
	out.Reset()
	if _, err := UpdateCommand(true, nil, false, &out); err != nil || out.String() != "azaleajs "+Version+" is up to date\n" {
		t.Fatalf("%q %v", out.String(), err)
	}
	out.Reset()
	if _, err := UpdateCommand(false, nil, false, &out); err != nil || out.String() != "azaleajs "+Version+" is up to date\n" {
		t.Fatalf("%q %v", out.String(), err)
	}
}

func TestUpdateErrorsReadAsTheRustBuilds(t *testing.T) {
	fake := newFakeGitHub(t)
	fake.status = http.StatusNotFound
	_, err := UpdateCommand(true, nil, false, &bytes.Buffer{})
	want := "could not read the release from GitHub (a private repository needs AZALEAJS_GITHUB_TOKEN or GITHUB_TOKEN): " +
		"GET " + fake.server.URL + "/repos/owner/name/releases/latest: http status: 404"
	if err == nil || err.Error() != want {
		t.Fatalf("%v", err)
	}

	fake.status = http.StatusOK
	fake.release = `{"tag_name":"nightly","html_url":"x"}`
	tag := "nightly"
	_, err = UpdateCommand(true, &tag, false, &bytes.Buffer{})
	if err == nil || err.Error() != "release tag nightly is not a version: unexpected character 'n' while parsing major version number" {
		t.Fatalf("%v", err)
	}

	fake.publish("v99.0.0", map[string][]byte{"other": []byte("x")})
	_, err = UpdateCommand(false, nil, false, &bytes.Buffer{})
	if err == nil || err.Error() != "release v99.0.0 has no "+AssetName()+" (no build for this platform)" {
		t.Fatalf("%v", err)
	}

	binary := []byte("the new binary")
	fake.publish("v99.0.0", map[string][]byte{AssetName(): binary, "SHA256SUMS": []byte("abc  something-else\n")})
	_, err = UpdateCommand(false, nil, false, &bytes.Buffer{})
	if err == nil || err.Error() != "SHA256SUMS has no line for "+AssetName() {
		t.Fatalf("%v", err)
	}

	fake.publish("v99.0.0", map[string][]byte{AssetName(): binary, "SHA256SUMS": []byte("\xff")})
	_, err = UpdateCommand(false, nil, false, &bytes.Buffer{})
	if err == nil || err.Error() != "SHA256SUMS is not text: invalid utf-8 sequence of 1 bytes from index 0" {
		t.Fatalf("%v", err)
	}

	wrong := strings.Repeat("AB", 32)
	fake.publish("v99.0.0", map[string][]byte{AssetName(): binary, "SHA256SUMS": []byte(wrong + " *" + AssetName() + "\n")})
	_, err = UpdateCommand(false, nil, false, &bytes.Buffer{})
	digest := sha256.Sum256(binary)
	want = fmt.Sprintf("checksum mismatch for %s: SHA256SUMS says %s, the download is %s; nothing was changed",
		AssetName(), strings.ToLower(wrong), hex.EncodeToString(digest[:]))
	if err == nil || err.Error() != want {
		t.Fatalf("%v", err)
	}

	delete(fake.files, "/assets/"+AssetName())
	_, err = UpdateCommand(false, nil, false, &bytes.Buffer{})
	want = "GET " + fake.server.URL + "/assets/" + AssetName() + ": http status: 404"
	if err == nil || err.Error() != want {
		t.Fatalf("%v", err)
	}

	Repo = ""
	_, err = UpdateCommand(true, nil, false, &bytes.Buffer{})
	if err == nil || err.Error() != "this build does not know where its releases are (built without a repository)" {
		t.Fatalf("%v", err)
	}
}

func TestReleaseTagsGetTheirV(t *testing.T) {
	fake := newFakeGitHub(t)
	fake.status = http.StatusNotFound
	tag := "1.2.3"
	_, err := UpdateCommand(true, &tag, false, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "/repos/owner/name/releases/tags/v1.2.3: http status: 404") {
		t.Fatalf("%v", err)
	}
}

func TestNoticeUsesTheDaysCheck(t *testing.T) {
	fake := newFakeGitHub(t)
	fake.publish("v99.1.0", nil)
	path := filepath.Join(t.TempDir(), "azaleajs", "update-check.json")
	stale := "98.0.0"
	notice := startCheck(path, cache{checkedAt: now() - checkEvery, latest: &stale})
	latest, ok := notice.latest()
	if !ok || latest.String() != "99.1.0" {
		t.Fatalf("%v %v", latest, ok)
	}
	written, ok := decodeCache(readFile(t, path))
	if !ok || written.latest == nil || *written.latest != "99.1.0" || now()-written.checkedAt > 5 {
		t.Fatalf("%+v %v", written, ok)
	}
}

func TestNoticeFallsBackToTheLastCheck(t *testing.T) {
	fake := newFakeGitHub(t)
	fake.status = http.StatusInternalServerError
	path := filepath.Join(t.TempDir(), "update-check.json")
	stale := "98.0.0"
	latest, ok := startCheck(path, cache{latest: &stale}).latest()
	if !ok || latest.String() != "98.0.0" {
		t.Fatalf("%v %v", latest, ok)
	}
	if got := readFile(t, path); !strings.HasSuffix(got, `,"latest":null}`) {
		t.Fatal(got)
	}
}

func TestNoticeSkipsACheckFromToday(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update-check.json")
	notice := startCheck(path, cache{checkedAt: now() - checkEvery + 60})
	if notice.fresh != nil {
		t.Fatal("checked again within the day")
	}
	if _, ok := notice.latest(); ok {
		t.Fatal("a release appeared from nowhere")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the cache was written without a check")
	}
}

func TestNoticeGivesUpAfterTheGrace(t *testing.T) {
	notice := &Notice{started: time.Now().Add(-checkGrace), fresh: make(chan checkResult)}
	if _, ok := notice.latest(); ok {
		t.Fatal("an unfinished check reported a release")
	}
}

func TestCacheDirFollowsTheEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", `C:\Users\someone\AppData\Local`)
		if dir, ok := CacheDir(); !ok || dir != `C:\Users\someone\AppData\Local\azaleajs` {
			t.Fatal(dir, ok)
		}
		return
	}
	t.Setenv("XDG_CACHE_HOME", "/tmp/xdg/")
	if dir, ok := CacheDir(); !ok || dir != "/tmp/xdg/azaleajs" {
		t.Fatal(dir, ok)
	}
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "/home/someone")
	if dir, ok := CacheDir(); !ok || dir != "/home/someone/.cache/azaleajs" {
		t.Fatal(dir, ok)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}
