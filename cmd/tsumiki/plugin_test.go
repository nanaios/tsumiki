package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// The plugin tests check the Claude Code plugin in plugins/tsumiki: the
// manifests Claude Code reads, and the launcher (bin/tsumiki, bin/tsumiki.cmd,
// scripts/install.ps1) that downloads the tsumiki program of the plugin's
// version from a release, here a local server with the release's file names.

// pluginDir returns plugins/tsumiki of this repository.
func pluginDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "plugins", "tsumiki"))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func readJSONFile(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// pluginVersion returns the version in the plugin's plugin.json.
func pluginVersion(t *testing.T) string {
	t.Helper()
	var p struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	readJSONFile(t, filepath.Join(pluginDir(t), ".claude-plugin", "plugin.json"), &p)
	if p.Name != "tsumiki" {
		t.Fatalf("plugin.json name = %q, want tsumiki", p.Name)
	}
	// The launchers read the version with sed and findstr, and the release
	// workflow compares it with the tag.
	if !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`).MatchString(p.Version) {
		t.Fatalf("plugin.json version = %q, want a version like 1.2.3", p.Version)
	}
	return p.Version
}

func TestPluginManifests(t *testing.T) {
	dir := pluginDir(t)
	version := pluginVersion(t)

	data, err := os.ReadFile(filepath.Join(dir, ".claude-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), `"version"`); n != 1 {
		t.Errorf(`plugin.json has %d "version" keys; the launchers expect exactly one`, n)
	}
	if !regexp.MustCompile(`(?m)^\s*"version"\s*:\s*"` + regexp.QuoteMeta(version) + `",?\s*$`).Match(data) {
		t.Errorf(`plugin.json: "version" must be on a line of its own for the launchers`)
	}

	var market struct {
		Name    string `json:"name"`
		Plugins []struct {
			Name    string `json:"name"`
			Source  string `json:"source"`
			Version string `json:"version"`
		} `json:"plugins"`
	}
	readJSONFile(t, filepath.Join(dir, "..", "..", ".claude-plugin", "marketplace.json"), &market)
	if market.Name != "tsumiki" || len(market.Plugins) != 1 {
		t.Fatalf("marketplace.json: name %q with %d plugins, want tsumiki with 1", market.Name, len(market.Plugins))
	}
	if p := market.Plugins[0]; p.Name != "tsumiki" || p.Source != "./plugins/tsumiki" || p.Version != "" {
		t.Errorf("marketplace.json plugin = %+v; want name tsumiki, source ./plugins/tsumiki and no version (plugin.json has it)", p)
	}

	var mcpConfig struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	readJSONFile(t, filepath.Join(dir, ".mcp.json"), &mcpConfig)
	s, ok := mcpConfig.Servers["tsumiki"]
	if !ok || s.Command != "${CLAUDE_PLUGIN_ROOT}/bin/tsumiki" || strings.Join(s.Args, " ") != "mcp" {
		t.Errorf(".mcp.json tsumiki server = %+v (found %v); want ${CLAUDE_PLUGIN_ROOT}/bin/tsumiki mcp", s, ok)
	}

	// Line endings come from .gitattributes: the shell launcher breaks with
	// CR, and cmd.exe misreads batch files without it.
	sh, err := os.ReadFile(filepath.Join(dir, "bin", "tsumiki"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(sh, []byte("#!/bin/sh\n")) || bytes.Contains(sh, []byte("\r")) {
		t.Error("bin/tsumiki must start with #!/bin/sh and use LF line endings")
	}
	cmd, err := os.ReadFile(filepath.Join(dir, "bin", "tsumiki.cmd"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(cmd, []byte("\n")) != bytes.Count(cmd, []byte("\r\n")) {
		t.Error("bin/tsumiki.cmd must use CRLF line endings")
	}
	if _, err := os.Stat(filepath.Join(dir, "scripts", "install.ps1")); err != nil {
		t.Error(err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(dir, "bin", "tsumiki"))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode()&0o111 == 0 {
			t.Error("bin/tsumiki is not executable (git update-index --chmod=+x plugins/tsumiki/bin/tsumiki)")
		}
	}
}

// releaseArchive writes the release archive of this OS and architecture with
// the given program into dir, as the release workflow does, and returns its
// file name and SHA-256.
func releaseArchive(t *testing.T, dir, name, program string) (file, sum string) {
	t.Helper()
	data, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if runtime.GOOS == "windows" {
		file = name + ".zip"
		zw := zip.NewWriter(&buf)
		w, err := zw.Create(name + "/tsumiki.exe")
		if err == nil {
			_, err = w.Write(data)
		}
		if err == nil {
			err = zw.Close()
		}
		if err != nil {
			t.Fatal(err)
		}
	} else {
		file = name + ".tar.gz"
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name + "/", Mode: 0o755})
		if err == nil {
			err = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name + "/tsumiki", Mode: 0o755, Size: int64(len(data))})
		}
		if err == nil {
			_, err = tw.Write(data)
		}
		if err == nil {
			err = tw.Close()
		}
		if err == nil {
			err = gz.Close()
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, file), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(buf.Bytes())
	return file, hex.EncodeToString(h[:])
}

// releaseServer serves the files of dir and the given checksums.txt, and
// counts the requests.
func releaseServer(t *testing.T, dir, checksums string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	requests := new(atomic.Int32)
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/checksums.txt" {
			_, _ = io.WriteString(w, checksums)
			return
		}
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, requests
}

// launcherEnv is the environment of a launcher run: the parent's without
// Tsumiki's variables, plus the given ones.
func launcherEnv(vars ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(strings.ToUpper(k), "TSUMIKI_") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, vars...)
}

func TestPluginLauncher(t *testing.T) {
	program := tsumikiBin(t)
	dir := pluginDir(t)
	version := pluginVersion(t)
	name := fmt.Sprintf("tsumiki_%s_%s_%s", version, runtime.GOOS, runtime.GOARCH)
	release := t.TempDir()
	file, sum := releaseArchive(t, release, name, program)
	good, requests := releaseServer(t, release, fmt.Sprintf("%s  %s\n", sum, file))
	bad, _ := releaseServer(t, release, fmt.Sprintf("%s  %s\n", strings.Repeat("0", 64), file))
	unreachable := "http://127.0.0.1:1"

	// Claude Code starts bin/tsumiki: on Windows that finds tsumiki.cmd.
	// Git Bash on Windows runs the shell launcher, which uses install.ps1.
	launchers := map[string][]string{"native": {filepath.Join(dir, "bin", "tsumiki")}}
	if runtime.GOOS == "windows" {
		if sh, err := exec.LookPath("sh"); err == nil {
			launchers["git-bash"] = []string{sh, filepath.Join(dir, "bin", "tsumiki")}
		}
	}
	exeName := "tsumiki"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	wantOut := "tsumiki " + e2eVersion + "\n"

	for label, launcher := range launchers {
		t.Run(label, func(t *testing.T) {
			run := func(t *testing.T, env []string) (string, string, error) {
				t.Helper()
				args := append(append([]string{}, launcher[1:]...), "version")
				return runCLI(t, launcher[0], t.TempDir(), env, args...)
			}

			home := t.TempDir()
			before := requests.Load()
			stdout, stderr, err := run(t, launcherEnv("TSUMIKI_HOME="+home, "TSUMIKI_DOWNLOAD_URL="+good.URL+"/"))
			if err != nil || strings.ReplaceAll(stdout, "\r", "") != wantOut {
				t.Fatalf("first run: %v, stdout %q, stderr:\n%s", err, stdout, stderr)
			}
			if n := requests.Load() - before; n != 2 {
				t.Errorf("first run made %d requests, want 2 (archive and checksums)", n)
			}
			kept := filepath.Join(home, "bin", version, exeName)
			if _, err := os.Stat(kept); err != nil {
				t.Fatalf("the program is not kept: %v", err)
			}
			if matches, _ := filepath.Glob(filepath.Join(home, "bin", ".download.*")); len(matches) > 0 {
				t.Errorf("download folders left behind: %v", matches)
			}

			// Later runs use the kept program without downloading.
			stdout, stderr, err = run(t, launcherEnv("TSUMIKI_HOME="+home, "TSUMIKI_DOWNLOAD_URL="+unreachable))
			if err != nil || strings.ReplaceAll(stdout, "\r", "") != wantOut {
				t.Fatalf("second run: %v, stdout %q, stderr:\n%s", err, stdout, stderr)
			}

			// TSUMIKI_BIN replaces the download.
			empty := t.TempDir()
			stdout, stderr, err = run(t, launcherEnv("TSUMIKI_HOME="+empty, "TSUMIKI_DOWNLOAD_URL="+unreachable, "TSUMIKI_BIN="+program))
			if err != nil || strings.ReplaceAll(stdout, "\r", "") != wantOut {
				t.Fatalf("TSUMIKI_BIN run: %v, stdout %q, stderr:\n%s", err, stdout, stderr)
			}
			if _, err := os.Stat(filepath.Join(empty, "bin")); err == nil {
				t.Error("TSUMIKI_BIN run created the bin folder")
			}

			// A wrong checksum installs nothing.
			home = t.TempDir()
			stdout, stderr, err = run(t, launcherEnv("TSUMIKI_HOME="+home, "TSUMIKI_DOWNLOAD_URL="+bad.URL))
			if err == nil || stdout != "" || !strings.Contains(stderr, "checksum") {
				t.Fatalf("bad checksum run: %v, stdout %q, stderr:\n%s", err, stdout, stderr)
			}
			if _, err := os.Stat(filepath.Join(home, "bin", version)); err == nil {
				t.Error("bad checksum run kept a program")
			}

			// An unreachable release fails with a message and no output.
			stdout, stderr, err = run(t, launcherEnv("TSUMIKI_HOME="+home, "TSUMIKI_DOWNLOAD_URL="+unreachable))
			if err == nil || stdout != "" || !strings.Contains(stderr, "could not download") {
				t.Fatalf("unreachable run: %v, stdout %q, stderr:\n%s", err, stdout, stderr)
			}
		})
	}
}
