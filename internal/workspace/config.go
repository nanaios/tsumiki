package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

var utf8BOM = []byte("\xef\xbb\xbf")

func configPath(root string) string { return filepath.Join(root, DirName, ConfigFile) }

// readConfig reads root/.tsumiki/workspace.json without applying defaults. A
// missing or empty file gives a zero Config and found == false.
func readConfig(root string) (cfg Config, found bool, err error) {
	p := configPath(root)
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, false, nil
	}
	if err != nil {
		return Config{}, false, fmt.Errorf("reading %s: %w", p, err)
	}
	data = bytes.TrimPrefix(data, utf8BOM)
	if len(bytes.TrimSpace(data)) == 0 {
		return Config{}, false, nil
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, true, fmt.Errorf("parsing %s: %w", p, err)
	}
	return cfg, true, nil
}

// applyDefaults replaces zero (and invalid negative) values by the defaults.
// A negative IdleShutdownMinutes means never and is normalised to -1.
func applyDefaults(c *Config) {
	d := DefaultConfig()
	if c.Version == 0 {
		c.Version = d.Version
	}
	if c.ModelsDir == "" {
		c.ModelsDir = d.ModelsDir
	}
	if c.AssetsDir == "" {
		c.AssetsDir = d.AssetsDir
	}
	if c.Lock.ClaudeSeconds <= 0 {
		c.Lock.ClaudeSeconds = d.Lock.ClaudeSeconds
	}
	if c.Lock.HumanSeconds <= 0 {
		c.Lock.HumanSeconds = d.Lock.HumanSeconds
	}
	if c.UnloadMinutes <= 0 {
		c.UnloadMinutes = d.UnloadMinutes
	}
	switch {
	case c.IdleShutdownMinutes == 0:
		c.IdleShutdownMinutes = d.IdleShutdownMinutes
	case c.IdleShutdownMinutes < 0:
		c.IdleShutdownMinutes = -1
	}
}

// writeConfig writes c to root/.tsumiki/workspace.json (pretty JSON).
func writeConfig(root string, c Config) error {
	dir := filepath.Join(root, DirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding the workspace config: %w", err)
	}
	return writeFileAtomic(configPath(root), append(data, '\n'), false)
}

// ensureGitignore makes sure dir/.gitignore ignores logs/.
func ensureGitignore(dir string) error {
	p := filepath.Join(dir, ".gitignore")
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return writeFileAtomic(p, []byte("logs/\n"), false)
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w", p, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		switch strings.TrimSpace(line) {
		case "logs/", "logs", "/logs/", "/logs":
			return nil
		}
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	return writeFileAtomic(p, append(data, "logs/\n"...), false)
}

// normalise validates the options and returns them with folders cleaned to
// forward slashes.
func (o InitOptions) normalise() (InitOptions, error) {
	if o.ModID != "" && !validModID(o.ModID) {
		return o, model.Errf(model.CodeInvalidOp,
			"invalid mod id %q: use lowercase letters, digits, '_', '-' and '.' (at most 64)", o.ModID)
	}
	if o.Package != "" && !validPackage(o.Package) {
		return o, model.Errf(model.CodeInvalidOp, "invalid Java package %q", o.Package)
	}
	for _, d := range []*string{&o.ModelsDir, &o.AssetsDir} {
		if *d == "" {
			continue
		}
		clean, err := cleanRel(*d)
		if err != nil {
			return o, err
		}
		*d = filepath.ToSlash(clean)
	}
	return o, nil
}

// initWorkspace implements Init.
func initWorkspace(dir string, opts InitOptions) (*Workspace, error) {
	root, err := absClean(dir)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("folder %s does not exist", root)
	case err != nil:
		return nil, fmt.Errorf("checking %s: %w", root, err)
	case !fi.IsDir():
		return nil, fmt.Errorf("%s is not a folder", root)
	}
	settings := filepath.Join(root, DirName)
	if isUserDirPath(settings) {
		return nil, model.Errf(model.CodeInvalidOp,
			"%s is the Tsumiki user folder, not a workspace; run init in the mod's own folder", settings)
	}
	if fi, err := os.Stat(settings); err == nil && !fi.IsDir() {
		return nil, fmt.Errorf("%s exists but is not a folder", settings)
	}
	opts, err = opts.normalise()
	if err != nil {
		return nil, err
	}
	old, found, err := readConfig(root)
	if err != nil {
		return nil, err
	}
	// Explicit options win; detection and defaults fill only what is missing.
	cfg := old
	if opts.ModID != "" {
		cfg.ModID = opts.ModID
	}
	if opts.Package != "" {
		cfg.Package = opts.Package
	}
	if opts.ModelsDir != "" {
		cfg.ModelsDir = opts.ModelsDir
	}
	if opts.AssetsDir != "" {
		cfg.AssetsDir = opts.AssetsDir
	}
	if cfg.ModID == "" || cfg.Package == "" {
		det := detectProject(root)
		if cfg.ModID == "" {
			cfg.ModID = det.ModID
		}
		if cfg.Package == "" {
			cfg.Package = det.Package
		}
	}
	applyDefaults(&cfg)
	if !found || cfg != old {
		if err := writeConfig(root, cfg); err != nil {
			return nil, err
		}
	}
	if err := ensureGitignore(settings); err != nil {
		return nil, err
	}
	if _, err := Register(root); err != nil {
		return nil, fmt.Errorf("registering workspace %s: %w", root, err)
	}
	return &Workspace{Root: root, Config: cfg}, nil
}
