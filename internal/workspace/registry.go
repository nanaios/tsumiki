package workspace

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const (
	registryFile = "workspaces.json"
	// lockTimeout bounds the wait for another process holding the registry.
	lockTimeout = 10 * time.Second
)

// registryData is the content of ~/.tsumiki/workspaces.json.
type registryData struct {
	Workspaces []Entry `json:"workspaces"`
}

var (
	// registryMu serialises registry updates within the process; the lock
	// file serialises them between processes.
	registryMu sync.Mutex
	// securedDirs remembers the user folders this process has already
	// restricted, so that the ACL is not rewritten on every call.
	securedDirs sync.Map
)

// secureUserDir gives the user folder owner-only access: once per process,
// and again whenever the folder was just (re)created.
func secureUserDir(dir string, created bool) error {
	if _, done := securedDirs.Load(dir); done && !created {
		return nil
	}
	if err := restrictToOwner(dir, true); err != nil {
		return fmt.Errorf("protecting the Tsumiki user folder: %w", err)
	}
	securedDirs.Store(dir, struct{}{})
	return nil
}

// updateRegistry runs fn on the registry while holding the registry lock and
// writes the registry back (atomically, owner-only) when fn reports a change.
func updateRegistry(fn func(reg *registryData) (changed bool, err error)) error {
	dir, err := UserDir()
	if err != nil {
		return err
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	unlock, err := lockRegistry(dir)
	if err != nil {
		return err
	}
	defer unlock()
	p := filepath.Join(dir, registryFile)
	reg, err := readRegistry(p)
	if err != nil {
		return err
	}
	changed, err := fn(&reg)
	if err != nil || !changed {
		return err
	}
	if reg.Workspaces == nil {
		reg.Workspaces = []Entry{}
	}
	data, err := json.MarshalIndent(&reg, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding the workspace registry: %w", err)
	}
	return writeFileAtomic(p, append(data, '\n'), true)
}

// lockRegistry takes the inter-process lock of the registry in dir.
func lockRegistry(dir string) (unlock func(), err error) {
	p := filepath.Join(dir, registryFile+".lock")
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("opening the registry lock: %w", err)
	}
	if err := lockFile(f, lockTimeout); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("locking the workspace registry %s: %w", p, err)
	}
	return func() {
		_ = unlockFile(f)
		_ = f.Close()
	}, nil
}

// readRegistry reads the registry file; a missing file is an empty registry.
// A damaged file is moved aside to <file>.broken and replaced by an empty
// registry (the workspaces get new ports and tokens), so that one bad edit
// cannot block every workspace.
func readRegistry(p string) (registryData, error) {
	var reg registryData
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return reg, nil
	}
	if err != nil {
		return reg, fmt.Errorf("reading the workspace registry: %w", err)
	}
	data = bytes.TrimPrefix(data, utf8BOM)
	if len(bytes.TrimSpace(data)) == 0 {
		return reg, nil
	}
	if err := json.Unmarshal(data, &reg); err != nil {
		backup := p + ".broken"
		_ = os.Remove(backup)
		if rerr := renameRetry(p, backup); rerr != nil {
			return registryData{}, fmt.Errorf("the workspace registry %s is damaged (%v) and cannot be moved aside: %w", p, err, rerr)
		}
		return registryData{}, nil
	}
	return reg, nil
}

// register implements Register and (realloc) Reallocate.
func register(root string, realloc bool) (Entry, error) {
	abs, err := absClean(root)
	if err != nil {
		return Entry{}, err
	}
	var out Entry
	err = updateRegistry(func(reg *registryData) (bool, error) {
		i := findEntry(reg.Workspaces, abs)
		e := Entry{Path: abs}
		if i >= 0 {
			e = reg.Workspaces[i]
		}
		needToken := !validToken(e.Token)
		needPort := realloc || !validPort(e.Port) || portUsedByOther(reg.Workspaces, i, e.Port)
		if i >= 0 && !needToken && !needPort {
			out = e
			return false, nil
		}
		if needToken {
			t, err := newToken()
			if err != nil {
				return false, err
			}
			e.Token = t
		}
		if needPort {
			avoid := 0
			if realloc {
				avoid = e.Port // taken by an unrelated program
			}
			port, err := allocatePort(reg.Workspaces, i, avoid)
			if err != nil {
				return false, err
			}
			e.Port = port
		}
		if i >= 0 {
			reg.Workspaces[i] = e
		} else {
			reg.Workspaces = append(reg.Workspaces, e)
		}
		out = e
		return true, nil
	})
	return out, err
}

// lookup implements Lookup.
func lookup(root string) (Entry, bool, error) {
	abs, err := absClean(root)
	if err != nil {
		return Entry{}, false, err
	}
	var out Entry
	var found bool
	err = updateRegistry(func(reg *registryData) (bool, error) {
		if i := findEntry(reg.Workspaces, abs); i >= 0 {
			out, found = reg.Workspaces[i], true
		}
		return false, nil
	})
	return out, found, err
}

// findEntry returns the index of root's entry, or -1. Paths match when equal
// after cleaning (ignoring case on Windows) or when they name the same folder
// on disk.
func findEntry(entries []Entry, root string) int {
	for i, e := range entries {
		if e.Path == "" {
			continue
		}
		if p, err := absClean(e.Path); err == nil && pathEqual(p, root) {
			return i
		}
	}
	fi, err := os.Stat(root)
	if err != nil {
		return -1
	}
	for i, e := range entries {
		if e.Path == "" || !filepath.IsAbs(e.Path) {
			continue
		}
		if fe, err := os.Stat(e.Path); err == nil && os.SameFile(fi, fe) {
			return i
		}
	}
	return -1
}

// allocatePort returns the first port from BasePort that no other entry uses,
// that is not avoid, and that can be bound on 127.0.0.1 right now.
func allocatePort(entries []Entry, self, avoid int) (int, error) {
	used := make(map[int]bool, len(entries))
	for i, e := range entries {
		if i != self {
			used[e.Port] = true
		}
	}
	for port := BasePort; port <= 65535; port++ {
		if used[port] || port == avoid || !portFree(port) {
			continue
		}
		return port, nil
	}
	return 0, fmt.Errorf("no free port from %d upwards on 127.0.0.1", BasePort)
}

// portFree reports whether port can be bound on 127.0.0.1.
func portFree(port int) bool {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = l.Close()
	return true
}

func portUsedByOther(entries []Entry, self, port int) bool {
	for i, e := range entries {
		if i != self && e.Port == port {
			return true
		}
	}
	return false
}

func validPort(p int) bool { return p > 0 && p <= 65535 }

// validToken reports whether t is 32 bytes in lowercase hex.
func validToken(t string) bool {
	if len(t) != 64 {
		return false
	}
	for i := 0; i < len(t); i++ {
		if c := t[i]; !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// newToken returns 32 random bytes in hex.
func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating a token: %w", err)
	}
	return hex.EncodeToString(b), nil
}
