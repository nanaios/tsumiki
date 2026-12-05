package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseFlags(t *testing.T) {
	tests := []struct {
		args    []string
		pos     string
		modid   string
		mcpJSON bool
	}{
		{nil, "", "", false},
		{[]string{"dir"}, "dir", "", false},
		{[]string{"dir", "--modid", "x", "--mcp-json"}, "dir", "x", true},
		{[]string{"--modid=x", "dir"}, "dir", "x", false},
		{[]string{"a", "--mcp-json", "b"}, "a b", "", true},
		{[]string{"--", "--modid"}, "--modid", "", false},
	}
	for _, tt := range tests {
		fs := newFlags("init")
		modid := fs.String("modid", "", "")
		mcpJSON := fs.Bool("mcp-json", false, "")
		pos, err := parseFlags(fs, tt.args)
		if err != nil {
			t.Errorf("%v: %v", tt.args, err)
			continue
		}
		if strings.Join(pos, " ") != tt.pos || *modid != tt.modid || *mcpJSON != tt.mcpJSON {
			t.Errorf("%v: pos %q modid %q mcp-json %v", tt.args, pos, *modid, *mcpJSON)
		}
	}
	if _, err := parseFlags(newFlags("init"), []string{"--nope"}); err == nil {
		t.Error("an unknown flag was accepted")
	}
}

func TestRunUsage(t *testing.T) {
	tests := []struct {
		args []string
		code int
		out  string // in stdout
		err  string // in stderr
	}{
		{nil, exitUsage, "", "Usage: tsumiki <command>"},
		{[]string{"--help"}, exitOK, "Commands:", ""},
		{[]string{"help"}, exitOK, "Commands:", ""},
		{[]string{"help", "serve"}, exitOK, "Usage: tsumiki serve [--workspace dir] [--log-file file]", ""},
		{[]string{"help", "nope"}, exitUsage, "", `unknown command "nope"`},
		{[]string{"nope"}, exitUsage, "", `tsumiki: unknown command "nope"`},
		{[]string{"version"}, exitOK, "tsumiki " + version, ""},
		{[]string{"--version"}, exitOK, "tsumiki " + version, ""},
		{[]string{"version", "x"}, exitUsage, "", "no arguments expected"},
		{[]string{"init", "-h"}, exitOK, "--mcp-json", ""},
		{[]string{"init", "--bogus"}, exitUsage, "", "flag provided but not defined: -bogus"},
		{[]string{"init", "a", "b"}, exitUsage, "", "too many arguments"},
		{[]string{"open", "a/../b"}, exitFail, "", `invalid model ID "a/../b"`},
		{[]string{"mcp", "extra"}, exitUsage, "", "no arguments expected"},
	}
	for _, tt := range tests {
		var stdout, stderr bytes.Buffer
		code := run(tt.args, &stdout, &stderr)
		if code != tt.code || !strings.Contains(stdout.String(), tt.out) || !strings.Contains(stderr.String(), tt.err) {
			t.Errorf("%v: code %d\nstdout: %s\nstderr: %s", tt.args, code, stdout.String(), stderr.String())
		}
	}
}

func TestCommandsWithoutWorkspace(t *testing.T) {
	t.Setenv("TSUMIKI_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	for _, name := range []string{"status", "stop", "open", "serve"} {
		var stdout, stderr bytes.Buffer
		code := run([]string{name}, &stdout, &stderr)
		if code != exitFail || !strings.Contains(stderr.String(), "no .tsumiki folder found above") ||
			!strings.Contains(stderr.String(), `Run "tsumiki init"`) {
			t.Errorf("%s: code %d, stderr %q", name, code, stderr.String())
		}
	}
}

func TestEditorURL(t *testing.T) {
	tests := map[string]string{
		"":              "http://127.0.0.1:47300/",
		"entity/wolf":   "http://127.0.0.1:47300/?model=entity/wolf",
		"block/a b":     "http://127.0.0.1:47300/?model=block/a%20b",
		"item/x&y=1+2#": "http://127.0.0.1:47300/?model=item/x%26y%3D1%2B2%23",
	}
	for id, want := range tests {
		if got := editorURL(47300, id); got != want {
			t.Errorf("editorURL(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestMergeMCPJSON(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".mcp.json")

	// A new file.
	changed, err := mergeMCPJSON(p)
	if err != nil || !changed {
		t.Fatalf("new file: %v %v", changed, err)
	}
	want := "{\n  \"mcpServers\": {\n    \"tsumiki\": {\n      \"command\": \"tsumiki\",\n      \"args\": [\n        \"mcp\"\n      ]\n    }\n  }\n}\n"
	if got, _ := os.ReadFile(p); string(got) != want {
		t.Errorf("new file:\n%s", got)
	}
	// Again: nothing to do.
	if changed, err := mergeMCPJSON(p); err != nil || changed {
		t.Errorf("second merge: %v %v", changed, err)
	}

	// An existing file keeps its other servers, keys and their order.
	existing := "\xef\xbb\xbf{\"zeta\": 1, \"mcpServers\": {\"other\": {\"command\": \"x\"}}, \"alpha\": [true]}"
	if err := os.WriteFile(p, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := mergeMCPJSON(p); err != nil || !changed {
		t.Fatalf("existing file: %v %v", changed, err)
	}
	got, _ := os.ReadFile(p)
	s := string(got)
	order := []string{`"zeta"`, `"mcpServers"`, `"other"`, `"tsumiki"`, `"alpha"`}
	last := -1
	for _, k := range order {
		i := strings.Index(s, k)
		if i <= last {
			t.Fatalf("key %s missing or out of order:\n%s", k, s)
		}
		last = i
	}

	// Files that are not JSON objects are refused and left alone.
	for _, bad := range []string{"[1]", "{", `{"mcpServers": 3}`, `{} {}`} {
		if err := os.WriteFile(p, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := mergeMCPJSON(p); err == nil {
			t.Errorf("%q: no error", bad)
		}
		if got, _ := os.ReadFile(p); string(got) != bad {
			t.Errorf("%q was changed to %q", bad, got)
		}
	}
}
