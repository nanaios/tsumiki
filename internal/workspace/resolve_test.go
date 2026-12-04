package workspace

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nanaios/tsumiki/internal/model"
)

// linkDir makes link point to the folder target: a symlink, or on Windows a
// junction when symlinks are not allowed.
func linkDir(target, link string) error {
	err := os.Symlink(target, link)
	if err == nil || !isWindows {
		return err
	}
	return junction(target, link)
}

// junction makes a Windows junction (no privilege needed).
func junction(target, link string) error {
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		return fmt.Errorf("mklink /J: %v: %s", err, out)
	}
	return nil
}

func TestResolve(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	w := &Workspace{Root: root, Config: DefaultConfig()}
	mkdir(t, root, "models")

	ok := map[string]string{
		"":                     root,
		".":                    root,
		"models/a.bbmodel":     filepath.Join(root, "models", "a.bbmodel"),
		`models\sub\b.bbmodel`: filepath.Join(root, "models", "sub", "b.bbmodel"),
		"./x/../y.png":         filepath.Join(root, "y.png"),
		"new/deep/":            filepath.Join(root, "new", "deep"),
		"a..b/.c":              filepath.Join(root, "a..b", ".c"),
	}
	for rel, want := range ok {
		if got, err := w.Resolve(rel); err != nil || got != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", rel, got, err, want)
		}
	}

	bad := []string{
		"/etc/passwd", `\Windows\win.ini`, `C:\x`, "C:x", "c:/x", `\\server\share\x`, "//server/share/x",
		`\\?\C:\x`, "..", "../x", "a/../../x", `a\..\..\x`, "a/b:stream", "...", "a/. /b", "a/.. /b", "x\x00y",
		filepath.Join(root, "models"),
	}
	if isWindows {
		bad = append(bad, "NUL", "a/CON", "models/COM1", "LPT1 ")
	}
	for _, rel := range bad {
		_, err := w.Resolve(rel)
		wantCode(t, err, model.CodeOutOfWorkspace, fmt.Sprintf("Resolve(%q)", rel))
		if w.Exists(rel) {
			t.Errorf("Exists(%q) = true", rel)
		}
	}
}

func TestResolveLinks(t *testing.T) {
	isolate(t)
	base := t.TempDir()
	root := mkdir(t, base, "ws")
	outside := mkdir(t, base, "outside")
	writeFile(t, outside, "secret.txt", "secret")
	inner := mkdir(t, root, "inner")
	w := &Workspace{Root: root, Config: DefaultConfig()}

	if err := linkDir(outside, filepath.Join(root, "out")); err != nil {
		t.Skipf("cannot create a folder link: %v", err)
	}
	for _, rel := range []string{"out", "out/secret.txt", "out/new/file.png", "./out/../out/x"} {
		_, err := w.Resolve(rel)
		wantCode(t, err, model.CodeOutOfWorkspace, fmt.Sprintf("Resolve(%q) through a link to outside", rel))
	}
	if w.Exists("out/secret.txt") {
		t.Error("Exists through a link to outside = true")
	}

	if err := linkDir(inner, filepath.Join(root, "in")); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Resolve("in/x.png"); err != nil || got != filepath.Join(root, "in", "x.png") {
		t.Errorf("Resolve through a link inside = %q, %v", got, err)
	}

	if err := linkDir(filepath.Join(base, "missing"), filepath.Join(root, "dangling")); err != nil {
		t.Fatal(err)
	}
	_, err := w.Resolve("dangling/x.png")
	wantCode(t, err, model.CodeOutOfWorkspace, "Resolve through a dangling link")

	// The root itself may be reached through a link.
	alias := filepath.Join(base, "alias")
	if err := linkDir(root, alias); err != nil {
		t.Fatal(err)
	}
	wa := &Workspace{Root: alias, Config: DefaultConfig()}
	if got, err := wa.Resolve("inner/x.png"); err != nil || got != filepath.Join(alias, "inner", "x.png") {
		t.Errorf("Resolve in a linked root = %q, %v", got, err)
	}
	_, err = wa.Resolve("out/secret.txt")
	wantCode(t, err, model.CodeOutOfWorkspace, "Resolve(out/secret.txt) in a linked root")
	if rel, err := w.Rel(filepath.Join(alias, "inner", "x.png")); err != nil || rel != "inner/x.png" {
		t.Errorf("Rel through an alias of the root = %q, %v", rel, err)
	}
}

func TestResolveFileSymlink(t *testing.T) {
	isolate(t)
	base := t.TempDir()
	root := mkdir(t, base, "ws")
	secret := writeFile(t, base, "secret.png", "x")
	w := &Workspace{Root: root, Config: DefaultConfig()}
	if err := os.Symlink(secret, filepath.Join(root, "tex.png")); err != nil {
		t.Skipf("cannot create a file symlink: %v", err)
	}
	_, err := w.Resolve("tex.png")
	wantCode(t, err, model.CodeOutOfWorkspace, "Resolve of a file symlink to outside")
}

func TestRel(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	w := &Workspace{Root: root, Config: DefaultConfig()}
	ok := map[string]string{
		root:                                   ".",
		filepath.Join(root, "models", "a.png"): "models/a.png",
		filepath.Join(root, "x", "..", "y"):    "y",
	}
	if isWindows {
		ok[strings.ToUpper(root)+`\MODELS\A.png`] = "MODELS/A.png"
		ok[strings.ReplaceAll(root, `\`, "/")+"/models/b.png"] = "models/b.png"
	}
	for abs, want := range ok {
		if got, err := w.Rel(abs); err != nil || got != want {
			t.Errorf("Rel(%q) = %q, %v; want %q", abs, got, err, want)
		}
	}
	for _, abs := range []string{filepath.Dir(root), root + "2", filepath.Join(root, ".."), "models/a.png", ""} {
		_, err := w.Rel(abs)
		wantCode(t, err, model.CodeOutOfWorkspace, fmt.Sprintf("Rel(%q)", abs))
	}
	if p, err := w.Resolve("models/a.png"); err != nil {
		t.Error(err)
	} else if rel, err := w.Rel(p); err != nil || rel != "models/a.png" {
		t.Errorf("Rel(Resolve(x)) = %q, %v", rel, err)
	}
}

func TestExists(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	writeFile(t, root, "models/a.bbmodel", "{}")
	w := &Workspace{Root: root, Config: DefaultConfig()}
	for rel, want := range map[string]bool{
		"models/a.bbmodel": true, "models": true, "": true,
		"models/none.bbmodel": false, "../" + filepath.Base(root): false,
	} {
		if got := w.Exists(rel); got != want {
			t.Errorf("Exists(%q) = %v, want %v", rel, got, want)
		}
	}
}
