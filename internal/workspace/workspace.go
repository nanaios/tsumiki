// Package workspace finds and configures a Tsumiki workspace (a mod's source
// folder with a .tsumiki/ settings folder), confines file access to it, and
// keeps the per-user registry of ports and tokens in ~/.tsumiki/.
package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// DirName is the name of the workspace settings folder.
const DirName = ".tsumiki"

// ConfigFile is the workspace config file name inside DirName.
const ConfigFile = "workspace.json"

// BasePort is the first port tried when allocating a port for a workspace.
const BasePort = 47300

// Config is .tsumiki/workspace.json. Zero values are replaced by defaults
// when the file is read (see DefaultConfig).
type Config struct {
	Version int `json:"version"` // 1
	// ModID is the mod id (namespace of assets), e.g. "mymod".
	ModID string `json:"modid"`
	// Package is the Java package of the mod (for the later Java export).
	Package string `json:"package"`
	// ModelsDir is where .bbmodel files live, relative to the workspace root
	// (default "models"). Model IDs are paths relative to this folder.
	ModelsDir string `json:"models_dir"`
	// AssetsDir is the assets folder relative to the workspace root
	// (default "src/main/resources/assets"). Textures and exported JSON go
	// to <AssetsDir>/<ModID>/...
	AssetsDir string     `json:"assets_dir"`
	Lock      LockConfig `json:"lock"`
	// UnloadMinutes: a model nobody has looked at for this long is saved
	// and unloaded (default 10).
	UnloadMinutes int `json:"unload_minutes"`
	// IdleShutdownMinutes: the resident process exits after this long with
	// no editor connected and no MCP activity (default 60; -1 = never).
	IdleShutdownMinutes int `json:"idle_shutdown_minutes"`
}

// LockConfig holds the lock timeouts in seconds (default 60 each).
type LockConfig struct {
	ClaudeSeconds int `json:"claude_seconds"`
	HumanSeconds  int `json:"human_seconds"`
}

// DefaultConfig returns the default configuration (ModID and Package empty).
func DefaultConfig() Config {
	return Config{
		Version:             1,
		ModelsDir:           defaultModelsDir,
		AssetsDir:           defaultAssetsDir,
		Lock:                LockConfig{ClaudeSeconds: 60, HumanSeconds: 60},
		UnloadMinutes:       10,
		IdleShutdownMinutes: 60,
	}
}

// Workspace is an opened workspace.
type Workspace struct {
	// Root is the absolute, cleaned path of the workspace folder (the folder
	// that contains .tsumiki/).
	Root   string
	Config Config
}

// Find walks up from start (a file or folder) to the first folder that
// contains a .tsumiki/ directory and returns that folder. It returns a
// *model.Error with code model.CodeNoWorkspace when there is none.
func Find(start string) (string, error) {
	abs, err := absClean(start)
	if err != nil {
		return "", err
	}
	dir := abs
	if fi, err := os.Stat(abs); err == nil && !fi.IsDir() {
		dir = filepath.Dir(abs)
	}
	for {
		marker := filepath.Join(dir, DirName)
		// The user folder ~/.tsumiki has the same name but is not a
		// workspace marker.
		if fi, err := os.Stat(marker); err == nil && fi.IsDir() && !isUserDirPath(marker) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", model.Errf(model.CodeNoWorkspace, "no %s folder found above %s", DirName, abs)
		}
		dir = parent
	}
}

// Open reads root/.tsumiki/workspace.json (a missing file means defaults)
// and returns the workspace. Missing fields get default values.
func Open(root string) (*Workspace, error) {
	abs, err := absClean(root)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(abs)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, model.Errf(model.CodeNoWorkspace, "workspace folder %s does not exist", abs)
	case err != nil:
		return nil, fmt.Errorf("opening workspace %s: %w", abs, err)
	case !fi.IsDir():
		return nil, model.Errf(model.CodeNoWorkspace, "workspace %s is not a folder", abs)
	}
	cfg, _, err := readConfig(abs)
	if err != nil {
		return nil, err
	}
	applyDefaults(&cfg)
	return &Workspace{Root: abs, Config: cfg}, nil
}

// InitOptions are the options of Init. Empty fields are detected or defaulted.
type InitOptions struct {
	ModID     string
	Package   string
	ModelsDir string
	AssetsDir string
}

// Init creates dir/.tsumiki/ with workspace.json and a .gitignore (ignoring
// logs/), detects modid and package from the mod project when not given
// (src/main/resources/META-INF/neoforge.mods.toml, mods.toml,
// src/main/resources/fabric.mod.json, gradle.properties: mod_id,
// mod_group_id, maven_group, archives_base_name), and registers the
// workspace in the user registry (port and token). Running it again on an
// existing workspace keeps the existing config and fills in only what is
// missing.
func Init(dir string, opts InitOptions) (*Workspace, error) {
	return initWorkspace(dir, opts)
}

// SaveConfig writes the config back to .tsumiki/workspace.json.
func (w *Workspace) SaveConfig() error {
	c := w.Config
	if c.Version == 0 {
		c.Version = 1
	}
	return writeConfig(w.root(), c)
}

// Resolve turns a workspace-relative path (forward or OS slashes) into an
// absolute path inside the workspace. Absolute paths, volume names, ".."
// escapes and symlinks that lead outside the workspace are rejected with a
// *model.Error of code model.CodeOutOfWorkspace. The path need not exist.
func (w *Workspace) Resolve(rel string) (string, error) {
	clean, err := cleanRel(rel)
	if err != nil {
		return "", err
	}
	root := w.root()
	abs := root
	if clean != "." {
		abs = filepath.Join(root, clean)
	}
	if err := checkLinks(root, abs, rel); err != nil {
		return "", err
	}
	return abs, nil
}

// Rel turns an absolute path inside the workspace into a workspace-relative
// path with forward slashes (CodeOutOfWorkspace when outside).
func (w *Workspace) Rel(abs string) (string, error) {
	if !filepath.IsAbs(abs) {
		return "", model.Errf(model.CodeOutOfWorkspace, "%q is not an absolute path", abs)
	}
	root := w.root()
	p := upperDrive(filepath.Clean(abs))
	if rest, ok := cutRoot(p, root); ok {
		return relResult(rest), nil
	}
	// The path may name the workspace through another spelling (a link, an
	// 8.3 short name): compare the real locations.
	if rest, ok := cutRealRoot(p, root); ok {
		return relResult(rest), nil
	}
	return "", model.Errf(model.CodeOutOfWorkspace, "%s is outside the workspace %s", abs, root)
}

// Exists reports whether a workspace-relative path exists (false when it is
// outside the workspace).
func (w *Workspace) Exists(rel string) bool {
	p, err := w.Resolve(rel)
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// ModelPath returns the absolute path of a model's .bbmodel file:
// <root>/<models_dir>/<id>.bbmodel. The ID is validated with
// model.ValidModelID and the result is confined to the workspace.
func (w *Workspace) ModelPath(id string) (string, error) {
	if err := model.ValidModelID(id); err != nil {
		return "", err
	}
	return w.Resolve(path.Join(w.modelsDir(), id+modelExt))
}

// SidePath returns the absolute path of a model's side file, which holds the
// short-ID table and palettes: <root>/.tsumiki/models/<id>.json.
func (w *Workspace) SidePath(id string) (string, error) {
	if err := model.ValidModelID(id); err != nil {
		return "", err
	}
	return w.Resolve(path.Join(DirName, "models", id+".json"))
}

// ListModels returns the IDs of all .bbmodel files under models_dir, sorted.
// Files whose ID is not valid are skipped.
func (w *Workspace) ListModels() ([]string, error) {
	dir, err := w.Resolve(w.modelsDir())
	if err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(dir); err == nil && !fi.IsDir() {
		// models_dir is a link (Resolve checked that it stays inside the
		// workspace): walk its target, as WalkDir does not follow links.
		if real, err := realPath(dir); err == nil {
			dir = real
		}
	}
	ids := []string{}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir {
				if errors.Is(err, fs.ErrNotExist) {
					return fs.SkipAll
				}
				return fmt.Errorf("listing models in %s: %w", dir, err)
			}
			if d != nil && d.IsDir() {
				return fs.SkipDir // unreadable subfolder
			}
			return nil
		}
		if d.IsDir() {
			if p != dir && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if !hasModelExt(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil
		}
		id := filepath.ToSlash(rel[:len(rel)-len(modelExt)])
		if model.ValidModelID(id) != nil {
			return nil
		}
		if !d.Type().IsRegular() {
			// A link: list it only when it stays inside the workspace and
			// leads to a regular file.
			mp, err := w.ModelPath(id)
			if err != nil {
				return nil
			}
			if fi, err := os.Stat(mp); err != nil || !fi.Mode().IsRegular() {
				return nil
			}
		}
		ids = append(ids, id)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(ids)
	return ids, nil
}

// TexturePath returns the default workspace-relative PNG path for a new
// texture of a model kind: <assets_dir>/<modid>/textures/<kind>/<name>.png.
// When ModID is empty "minecraft" is NOT used; the folder "unknown_mod" is.
func (w *Workspace) TexturePath(kind model.Kind, name string) string {
	modid := w.Config.ModID
	if modid == "" {
		modid = "unknown_mod"
	}
	assets := slashes(w.Config.AssetsDir)
	if assets == "" {
		assets = defaultAssetsDir
	}
	name = strings.TrimSuffix(name, ".png")
	return path.Join(assets, modid, "textures", string(kind), name+".png")
}

// LogDir returns <root>/.tsumiki/logs (not created).
func (w *Workspace) LogDir() string {
	return filepath.Join(w.root(), DirName, "logs")
}

// Entry is a workspace's record in the user registry ~/.tsumiki/workspaces.json.
type Entry struct {
	Path  string `json:"path"`  // absolute workspace root
	Port  int    `json:"port"`  // 127.0.0.1 port of the resident process
	Token string `json:"token"` // bearer token for /mcp and /api (64 hex chars)
}

// UserDir returns ~/.tsumiki, creating it if needed with owner-only access
// (0700 on Unix; on Windows an ACL that grants access to the current user only).
// The environment variable TSUMIKI_HOME overrides the location (tests use it
// so that they never touch the real home folder).
func UserDir() (string, error) {
	dir, err := userDirPath()
	if err != nil {
		return "", err
	}
	_, statErr := os.Stat(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("creating the Tsumiki user folder %s: %w", dir, err)
	}
	if err := secureUserDir(dir, statErr != nil); err != nil {
		return "", err
	}
	return dir, nil
}

// Register returns the registry entry of a workspace root, creating it if
// missing: the first port from BasePort that is neither used by another
// entry nor currently bound on 127.0.0.1, and a random 32-byte hex token.
// The registry file is written atomically with owner-only permissions.
func Register(root string) (Entry, error) {
	return register(root, false)
}

// Lookup returns the registry entry of a workspace root, if any.
func Lookup(root string) (Entry, bool, error) {
	return lookup(root)
}

// Reallocate gives the workspace a new free port (keeping its token), for
// when its port is taken by an unrelated program.
func Reallocate(root string) (Entry, error) {
	return register(root, true)
}
