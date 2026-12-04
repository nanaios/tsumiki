package workspace

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// firstFree returns the first port from BasePort that can be bound and is
// not in skip.
func firstFree(t *testing.T, skip ...int) int {
	t.Helper()
	for p := BasePort; p <= 65535; p++ {
		taken := false
		for _, s := range skip {
			taken = taken || s == p
		}
		if !taken && portFree(p) {
			return p
		}
	}
	t.Fatal("no free port")
	return 0
}

func readRegistryFile(t *testing.T, home string) registryData {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, registryFile))
	if err != nil {
		t.Fatal(err)
	}
	var reg registryData
	if err := json.Unmarshal(data, &reg); err != nil {
		t.Fatalf("registry %s: %v", data, err)
	}
	if !strings.HasPrefix(string(data), "{\n  \"workspaces\": [") {
		t.Errorf("registry layout:\n%s", data)
	}
	return reg
}

func TestUserDir(t *testing.T) {
	home := filepath.Join(t.TempDir(), "user", "tsumiki")
	t.Setenv(envHome, home)
	dir, err := UserDir()
	if err != nil || dir != home {
		t.Fatalf("UserDir() = %q, %v; want %q", dir, err, home)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("user folder not created: %v", err)
	}
	checkOwnerOnly(t, dir, true)
	if again, err := UserDir(); err != nil || again != dir {
		t.Errorf("second UserDir() = %q, %v", again, err)
	}
}

func TestRegistry(t *testing.T) {
	home := isolate(t)
	base := t.TempDir()
	rootA, rootB, rootC := mkdir(t, base, "a"), mkdir(t, base, "b"), mkdir(t, base, "c")

	wantA := firstFree(t)
	a, err := Register(rootA)
	if err != nil {
		t.Fatal(err)
	}
	if a.Path != rootA || a.Port != wantA || !validToken(a.Token) {
		t.Fatalf("Register(a) = %+v, want port %d", a, wantA)
	}

	// B skips A's port (used by an entry, though free) and a bound port.
	held := firstFree(t, a.Port)
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(held))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	wantB := firstFree(t, a.Port)
	b, err := Register(rootB)
	if err != nil {
		t.Fatal(err)
	}
	if b.Port != wantB || b.Port == held || b.Port == a.Port || b.Token == a.Token || !validToken(b.Token) {
		t.Fatalf("Register(b) = %+v; a %+v, held %d, want port %d", b, a, held, wantB)
	}

	if again, err := Register(rootA); err != nil || again != a {
		t.Errorf("Register(a) again = %+v, %v; want %+v", again, err, a)
	}
	if got, ok, err := Lookup(filepath.Join(rootA, "x", "..")); err != nil || !ok || got != a {
		t.Errorf("Lookup(a) = %+v, %v, %v", got, ok, err)
	}
	if isWindows {
		if got, ok, err := Lookup(strings.ToLower(rootA)); err != nil || !ok || got != a {
			t.Errorf("Lookup(lower-case a) = %+v, %v, %v", got, ok, err)
		}
		if got, err := Register(strings.ToUpper(rootB)); err != nil || got != b {
			t.Errorf("Register(upper-case b) = %+v, %v; want %+v", got, err, b)
		}
	}
	if _, ok, err := Lookup(rootC); err != nil || ok {
		t.Errorf("Lookup(unregistered) = %v, %v", ok, err)
	}

	reg := readRegistryFile(t, home)
	if len(reg.Workspaces) != 2 || reg.Workspaces[0] != a || reg.Workspaces[1] != b {
		t.Errorf("registry = %+v", reg)
	}
	checkOwnerOnly(t, filepath.Join(home, registryFile), false)

	r, err := Reallocate(rootA)
	if err != nil {
		t.Fatal(err)
	}
	if r.Token != a.Token || r.Path != a.Path || r.Port == a.Port || r.Port == b.Port || r.Port == held {
		t.Errorf("Reallocate(a) = %+v; a %+v, b %+v, held %d", r, a, b, held)
	}
	if got, _, _ := Lookup(rootA); got != r {
		t.Errorf("Lookup after Reallocate = %+v, want %+v", got, r)
	}
	if got := readRegistryFile(t, home); len(got.Workspaces) != 2 || got.Workspaces[0] != r {
		t.Errorf("registry after Reallocate = %+v", got)
	}

	c, err := Reallocate(rootC) // not registered yet: registers it
	if err != nil || !validToken(c.Token) || c.Port == r.Port || c.Port == b.Port {
		t.Errorf("Reallocate(unregistered) = %+v, %v", c, err)
	}
}

func TestRegistryRepairs(t *testing.T) {
	home := isolate(t)
	root := t.TempDir()
	p := filepath.Join(home, registryFile)

	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	e, err := Register(root)
	if err != nil || !validToken(e.Token) {
		t.Fatalf("Register over a damaged registry = %+v, %v", e, err)
	}
	if b, err := os.ReadFile(p + ".broken"); err != nil || string(b) != "{not json" {
		t.Errorf("damaged registry not kept: %q, %v", b, err)
	}

	bad := `{"workspaces":[{"path":` + strconv.Quote(root) + `,"port":0,"token":"short"}]}`
	if err := os.WriteFile(p, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	fixed, err := Register(root)
	if err != nil || fixed.Port < BasePort || !validToken(fixed.Token) || fixed.Path != root {
		t.Errorf("Register over an invalid entry = %+v, %v", fixed, err)
	}
	if reg := readRegistryFile(t, home); len(reg.Workspaces) != 1 || reg.Workspaces[0] != fixed {
		t.Errorf("registry = %+v", reg)
	}
}

func TestRegistryConcurrent(t *testing.T) {
	home := isolate(t)
	base := t.TempDir()
	const n = 8
	entries := make([]Entry, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		root := mkdir(t, base, "ws"+strconv.Itoa(i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			entries[i], errs[i] = Register(root)
		}()
	}
	wg.Wait()
	checkDistinct(t, entries, errs)
	if reg := readRegistryFile(t, home); len(reg.Workspaces) != n {
		t.Errorf("registry has %d entries, want %d", len(reg.Workspaces), n)
	}
}

func checkDistinct(t *testing.T, entries []Entry, errs []error) {
	t.Helper()
	ports := map[int]bool{}
	tokens := map[string]bool{}
	for i, e := range entries {
		if errs != nil && errs[i] != nil {
			t.Fatal(errs[i])
		}
		if ports[e.Port] || tokens[e.Token] {
			t.Errorf("duplicate port or token: %+v", e)
		}
		ports[e.Port], tokens[e.Token] = true, true
	}
}

// TestRegistryProcesses registers workspaces from several processes at once;
// the registry lock must not lose any update.
func TestRegistryProcesses(t *testing.T) {
	home := isolate(t)
	base := t.TempDir()
	const n = 4
	cmds := make([]*exec.Cmd, n)
	for i := range n {
		root := mkdir(t, base, "p"+strconv.Itoa(i))
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperRegisterProcess$", "-test.count=1")
		cmd.Env = append(os.Environ(), "TSUMIKI_TEST_HOME="+home, "TSUMIKI_TEST_ROOT="+root)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds[i] = cmd
	}
	for _, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("helper process: %v", err)
		}
	}
	reg := readRegistryFile(t, home)
	if len(reg.Workspaces) != n {
		t.Fatalf("registry has %d entries, want %d: %+v", len(reg.Workspaces), n, reg)
	}
	checkDistinct(t, reg.Workspaces, nil)
}

// TestHelperRegisterProcess is run as a child process by TestRegistryProcesses.
func TestHelperRegisterProcess(t *testing.T) {
	home, root := os.Getenv("TSUMIKI_TEST_HOME"), os.Getenv("TSUMIKI_TEST_ROOT")
	if home == "" || root == "" {
		t.Skip("helper for TestRegistryProcesses")
	}
	t.Setenv(envHome, home) // the parent's temporary user folder
	for range 5 {
		if _, err := Register(root); err != nil {
			t.Fatal(err)
		}
	}
}
