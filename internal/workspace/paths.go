package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nanaios/tsumiki/internal/model"
)

const (
	defaultModelsDir = "models"
	defaultAssetsDir = "src/main/resources/assets"
	modelExt         = ".bbmodel"
	// envHome overrides the location of the user folder (~/.tsumiki).
	envHome = "TSUMIKI_HOME"
)

// isWindows selects the Windows path rules (case-insensitive names).
const isWindows = runtime.GOOS == "windows"

// root returns the absolute, cleaned workspace root.
func (w *Workspace) root() string {
	r := w.Root
	if a, err := filepath.Abs(r); err == nil {
		r = a
	}
	return upperDrive(r)
}

// modelsDir returns the configured models folder (workspace-relative).
func (w *Workspace) modelsDir() string {
	if d := slashes(w.Config.ModelsDir); d != "" {
		return d
	}
	return defaultModelsDir
}

// slashes turns backslashes into forward slashes.
func slashes(p string) string { return strings.ReplaceAll(p, `\`, "/") }

// absClean returns p as an absolute, cleaned path.
func absClean(p string) (string, error) {
	a, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("making %q absolute: %w", p, err)
	}
	return upperDrive(a), nil
}

// upperDrive upper-cases a Windows drive letter ("c:\x" -> "C:\x") so that a
// folder is spelled the same whichever shell produced the path.
func upperDrive(p string) string {
	if isWindows && len(p) >= 2 && p[1] == ':' && 'a' <= p[0] && p[0] <= 'z' {
		return string(p[0]-'a'+'A') + p[1:]
	}
	return p
}

// cleanRel validates a workspace-relative path and returns it cleaned, with
// OS separators ("." for the root itself). It is purely lexical.
func cleanRel(rel string) (string, error) {
	bad := func(why string) error {
		return model.Errf(model.CodeOutOfWorkspace, "path %q is not inside the workspace: %s", rel, why)
	}
	if rel == "" {
		return ".", nil
	}
	if strings.ContainsRune(rel, 0) {
		return "", bad("it contains a NUL character")
	}
	s := slashes(rel)
	if strings.HasPrefix(s, "/") {
		return "", bad("absolute paths are not allowed")
	}
	// Colons mark volume names ("C:", "C:x") and, on Windows, alternate data
	// streams; neither is allowed (also not on other systems, so that a
	// workspace behaves the same everywhere).
	if strings.Contains(s, ":") || filepath.VolumeName(filepath.FromSlash(s)) != "" {
		return "", bad("volume names are not allowed")
	}
	for _, seg := range strings.Split(s, "/") {
		// "...", ". " and the like: Windows trims trailing dots and spaces,
		// which could turn them into "..".
		if seg != "" && seg != "." && seg != ".." && strings.Trim(seg, ". ") == "" {
			return "", bad(fmt.Sprintf("invalid path element %q", seg))
		}
	}
	clean := filepath.Clean(filepath.FromSlash(s))
	if clean == "." {
		return clean, nil
	}
	if !filepath.IsLocal(clean) {
		return "", bad(`it leaves the workspace with ".." or uses a reserved name`)
	}
	return clean, nil
}

// checkLinks rejects abs (lexically inside root) when its longest existing
// prefix resolves, through symbolic links or junctions, to a place outside
// root. rel is the caller's path, for messages.
func checkLinks(root, abs, rel string) error {
	p := abs
	for p != root {
		if _, err := os.Lstat(p); err == nil {
			break
		}
		parent := filepath.Dir(p)
		if parent == p {
			break
		}
		p = parent
	}
	if p == root {
		return nil // nothing below the root exists yet
	}
	realRoot, realP, err := realPair(root, p)
	if err != nil {
		return model.Errf(model.CodeOutOfWorkspace, "path %q cannot be checked (%v)", rel, err)
	}
	if _, ok := cutRoot(realP, realRoot); !ok {
		return model.Errf(model.CodeOutOfWorkspace, "path %q leads outside the workspace through a link (to %s)", rel, realP)
	}
	return nil
}

// realPair returns the real locations of root and of p (both existing).
func realPair(root, p string) (string, string, error) {
	realRoot, err := realPath(root)
	if err != nil {
		// The volume may not support the native resolution: fall back to
		// EvalSymlinks for both paths so that they stay comparable.
		if realRoot, err = filepath.EvalSymlinks(root); err != nil {
			return "", "", err
		}
		realP, err := filepath.EvalSymlinks(p)
		return upperDrive(realRoot), upperDrive(realP), err
	}
	realP, err := realPath(p)
	return realRoot, realP, err
}

// cutRealRoot is cutRoot on the real locations of p (through its longest
// existing prefix) and root.
func cutRealRoot(p, root string) (string, bool) {
	q := p
	for {
		if _, err := os.Lstat(q); err == nil {
			break
		}
		parent := filepath.Dir(q)
		if parent == q {
			return "", false
		}
		q = parent
	}
	realRoot, realQ, err := realPair(root, q)
	if err != nil {
		return "", false
	}
	full := realQ
	if tail := strings.TrimLeft(p[len(q):], `\/`); tail != "" {
		full = filepath.Join(realQ, tail)
	}
	return cutRoot(full, realRoot)
}

// cutRoot reports whether p is root or inside it, and returns the rest of p
// after root ("" for root itself). Both must be absolute and clean. On
// Windows the comparison ignores case, rune by rune with simple upper-casing
// like NTFS does.
func cutRoot(p, root string) (string, bool) {
	i := 0
	for _, rr := range root {
		if i >= len(p) {
			return "", false
		}
		pr, size := utf8.DecodeRuneInString(p[i:])
		if !runeEqual(pr, rr) {
			return "", false
		}
		i += size
	}
	switch {
	case i == len(p):
		return "", true
	case os.IsPathSeparator(p[i]):
		return p[i+1:], true
	case root != "" && os.IsPathSeparator(root[len(root)-1]): // a volume root such as `C:\` or "/"
		return p[i:], true
	}
	return "", false
}

func runeEqual(a, b rune) bool {
	return a == b || isWindows && unicode.ToUpper(a) == unicode.ToUpper(b)
}

// pathEqual compares two absolute, clean paths (case-insensitively on Windows).
func pathEqual(a, b string) bool {
	rest, ok := cutRoot(a, b)
	return ok && rest == ""
}

// relResult turns the rest of a path after the root into Rel's result.
func relResult(rest string) string {
	if rest == "" {
		return "."
	}
	return filepath.ToSlash(rest)
}

// SamePath reports whether a and b name the same file or folder: equal after
// making them absolute and clean (case-insensitively on Windows), or the same
// file on disk (which also catches links and 8.3 short names).
func SamePath(a, b string) bool {
	aa, errA := absClean(a)
	bb, errB := absClean(b)
	if errA == nil && errB == nil && pathEqual(aa, bb) {
		return true
	}
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(fa, fb)
}

// userDirPath returns the location of the user folder without creating it.
func userDirPath() (string, error) {
	dir := os.Getenv(envHome)
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("finding the home folder for the Tsumiki user folder: %w", err)
		}
		dir = filepath.Join(home, DirName)
	}
	return absClean(dir)
}

// isUserDirPath reports whether p is the Tsumiki user folder ($TSUMIKI_HOME or
// ~/.tsumiki), which shares its name with workspace settings folders but
// never marks a workspace.
func isUserDirPath(p string) bool {
	if h := os.Getenv(envHome); h != "" && SamePath(p, h) {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && SamePath(p, filepath.Join(home, DirName)) {
		return true
	}
	return false
}

// hasModelExt reports whether a file name ends in ".bbmodel" (ignoring case
// on Windows) and has something before it.
func hasModelExt(name string) bool {
	if len(name) <= len(modelExt) {
		return false
	}
	ext := name[len(name)-len(modelExt):]
	if isWindows {
		return strings.EqualFold(ext, modelExt)
	}
	return ext == modelExt
}
