package workspace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nanaios/tsumiki/internal/model"
)

// TestMain points TSUMIKI_HOME at a temporary folder for the whole run as a
// safety net; every test also sets its own with isolate.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "tsumiki-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv(envHome, dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// isolate gives the test its own user folder and returns it.
func isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv(envHome, home)
	return home
}

// writeFile writes content to root/rel (forward slashes), creating folders.
func writeFile(t *testing.T, root, rel, content string) string {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func mkdir(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func wantCode(t *testing.T, err error, code, what string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: no error, want %s", what, code)
		return
	}
	if got := model.CodeOf(err); got != code {
		t.Errorf("%s: error %v has code %s, want %s", what, err, got, code)
	}
}

func TestDefaultConfig(t *testing.T) {
	isolate(t)
	want := Config{
		Version: 1, ModelsDir: "models", AssetsDir: "src/main/resources/assets",
		Lock: LockConfig{ClaudeSeconds: 60, HumanSeconds: 60}, UnloadMinutes: 10, IdleShutdownMinutes: 60,
	}
	if got := DefaultConfig(); got != want {
		t.Errorf("DefaultConfig() = %+v, want %+v", got, want)
	}
}

func TestFind(t *testing.T) {
	isolate(t)
	root := mkdir(t, t.TempDir(), "mod")
	mkdir(t, root, DirName)
	file := writeFile(t, root, "src/main/java/A.java", "class A {}")
	inner := mkdir(t, root, "sub", "inner")
	mkdir(t, inner, DirName)
	writeFile(t, root, "weird/"+DirName, "a file, not a folder")
	mkdir(t, root, "weird", "a")

	cases := map[string]string{
		root:                                    root,
		filepath.Join(root, "src", "main"):      root,
		file:                                    root,
		filepath.Join(root, "no", "such", "x"):  root,
		filepath.Join(inner, "deeper"):          inner,
		filepath.Join(root, "sub"):              root,
		filepath.Join(root, "weird", "a"):       root,
		filepath.Join(root, "src", "..", "src"): root,
	}
	for start, want := range cases {
		got, err := Find(start)
		if err != nil || got != want {
			t.Errorf("Find(%s) = %q, %v; want %q", start, got, err, want)
		}
	}

	t.Chdir(filepath.Join(root, "src"))
	if got, err := Find("main"); err != nil || got != root {
		t.Errorf("Find(relative) = %q, %v; want %q", got, err, root)
	}
}

func TestFindNoWorkspace(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	// A .tsumiki folder above the temp folder (other than the user folder)
	// would legitimately be found.
	for d := filepath.Dir(dir); ; d = filepath.Dir(d) {
		m := filepath.Join(d, DirName)
		if fi, err := os.Stat(m); err == nil && fi.IsDir() && !isUserDirPath(m) {
			t.Skipf("%s exists above the temp folder", m)
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	_, err := Find(filepath.Join(dir, "a", "b"))
	wantCode(t, err, model.CodeNoWorkspace, "Find without workspace")
	if err != nil && !strings.Contains(err.Error(), "no .tsumiki folder found above "+filepath.Join(dir, "a", "b")) {
		t.Errorf("message %q", err)
	}
}

func TestFindSkipsUserDir(t *testing.T) {
	base := t.TempDir()
	home := mkdir(t, base, "home")
	userDir := filepath.Join(home, DirName)
	t.Setenv(envHome, userDir)
	if got, err := UserDir(); err != nil || got != userDir {
		t.Fatalf("UserDir() = %q, %v", got, err)
	}
	mkdir(t, base, DirName) // base is a workspace
	proj := mkdir(t, home, "proj")
	if got, err := Find(proj); err != nil || got != base {
		t.Errorf("Find(%s) = %q, %v; want %q (the user folder is no marker)", proj, got, err, base)
	}
	_, err := Init(home, InitOptions{})
	wantCode(t, err, model.CodeInvalidOp, "Init in the folder holding the user folder")
}

func TestOpen(t *testing.T) {
	isolate(t)
	root := t.TempDir()

	w, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if w.Root != root || w.Config != DefaultConfig() {
		t.Errorf("Open without config = %+v", w)
	}

	writeFile(t, root, ".tsumiki/workspace.json", string(utf8BOM)+`{"modid":"mymod","models_dir":"art/models",
		"idle_shutdown_minutes":-1,"lock":{"claude_seconds":30},"unload_minutes":-4}`)
	w, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultConfig()
	want.ModID, want.ModelsDir, want.IdleShutdownMinutes, want.Lock.ClaudeSeconds = "mymod", "art/models", -1, 30
	if w.Config != want {
		t.Errorf("Open partial config = %+v, want %+v", w.Config, want)
	}

	writeFile(t, root, ".tsumiki/workspace.json", `{"modid":`)
	if _, err := Open(root); err == nil {
		t.Error("Open with broken JSON: no error")
	}

	_, err = Open(filepath.Join(root, "missing"))
	wantCode(t, err, model.CodeNoWorkspace, "Open(missing folder)")

	t.Chdir(filepath.Dir(root))
	w, err = Open(filepath.Base(root))
	if err == nil || w != nil {
		// broken JSON again, but the error must name the absolute path
		t.Fatalf("Open(relative) = %v, %v", w, err)
	}
	if !strings.Contains(err.Error(), root) {
		t.Errorf("error %q does not name %s", err, root)
	}
}

func TestSaveConfig(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	w, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	w.Config.ModID, w.Config.Package, w.Config.UnloadMinutes = "saved", "com.example.saved", 3
	if err := w.SaveConfig(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, DirName, ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "\n  \"modid\": \"saved\",\n") {
		t.Errorf("workspace.json is not pretty JSON:\n%s", data)
	}
	w2, err := Open(root)
	if err != nil || w2.Config != w.Config {
		t.Errorf("reopened config = %+v, %v; want %+v", w2.Config, err, w.Config)
	}
	entries, _ := os.ReadDir(filepath.Join(root, DirName))
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}
}

const neoforgeTOML = `modLoader="javafml" #mandatory
loaderVersion="${loader_version_range}"
license="MIT"

[[dependencies.examplemod]]
    modId="neoforge"
    type="required"

[[mods]] #mandatory
modId="examplemod" #mandatory
version="1.0.0"
displayName="Example Mod"
`

func TestInitNeoForge(t *testing.T) {
	home := isolate(t)
	root := t.TempDir()
	writeFile(t, root, "src/main/resources/META-INF/neoforge.mods.toml", neoforgeTOML)
	writeFile(t, root, "gradle.properties", "# Mod properties\r\nmod_id=othermod\r\nmod_group_id=com.example.examplemod\r\nmaven_group=com.example\r\n")

	w, err := Init(root, InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultConfig()
	want.ModID, want.Package = "examplemod", "com.example.examplemod"
	if w.Root != root || w.Config != want {
		t.Fatalf("Init = %+v, want root %s config %+v", w, root, want)
	}
	data, err := os.ReadFile(filepath.Join(root, DirName, ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk Config
	if err := json.Unmarshal(data, &onDisk); err != nil || onDisk != want {
		t.Errorf("workspace.json = %s (%v)", data, err)
	}
	if !strings.Contains(string(data), "\n  \"modid\": \"examplemod\",\n") {
		t.Errorf("workspace.json is not pretty JSON:\n%s", data)
	}
	if gi, _ := os.ReadFile(filepath.Join(root, DirName, ".gitignore")); string(gi) != "logs/\n" {
		t.Errorf(".gitignore = %q", gi)
	}
	if found, err := Find(filepath.Join(root, "src", "main")); err != nil || found != root {
		t.Errorf("Find after Init = %q, %v", found, err)
	}
	entry, ok, err := Lookup(root)
	if err != nil || !ok || entry.Port < BasePort || !validToken(entry.Token) || entry.Path != root {
		t.Fatalf("Lookup after Init = %+v, %v, %v", entry, ok, err)
	}
	if _, err := os.Stat(filepath.Join(home, registryFile)); err != nil {
		t.Errorf("registry not in TSUMIKI_HOME: %v", err)
	}

	// Running Init again keeps the existing config and registry entry.
	w.Config.UnloadMinutes, w.Config.ModID = 5, "renamed"
	if err := w.SaveConfig(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, ".tsumiki/.gitignore", "cache/")
	w2, err := Init(root, InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if w2.Config != w.Config {
		t.Errorf("re-Init config = %+v, want %+v", w2.Config, w.Config)
	}
	if again, _, _ := Lookup(root); again != entry {
		t.Errorf("re-Init entry = %+v, want %+v", again, entry)
	}
	if _, err := Init(root, InitOptions{}); err != nil {
		t.Fatal(err)
	}
	if gi, _ := os.ReadFile(filepath.Join(root, DirName, ".gitignore")); string(gi) != "cache/\nlogs/\n" {
		t.Errorf(".gitignore after re-Init = %q", gi)
	}
}

func TestInitFabric(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	writeFile(t, root, "src/main/resources/fabric.mod.json", `{
  "schemaVersion": 1,
  "id": "fabricmod",
  "version": "${version}",
  "entrypoints": {
    "main": [{"adapter": "kotlin", "value": "net.fab.mod.FabricMod::init"}],
    "client": ["net.fab.mod.client.FabricModClient"]
  }
}`)
	writeFile(t, root, "gradle.properties", "maven_group=org.other\narchives_base_name=fabric-mod\n")
	w, err := Init(root, InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if w.Config.ModID != "fabricmod" || w.Config.Package != "net.fab.mod" {
		t.Errorf("Fabric detection = %q, %q", w.Config.ModID, w.Config.Package)
	}
	o, err := Open(root)
	if err != nil || o.Config != w.Config {
		t.Errorf("Open after Init = %+v, %v", o, err)
	}
}

func TestInitGradleProperties(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	writeFile(t, root, "gradle.properties",
		"org.gradle.jvmargs=-Xmx1G\n! another comment\nmod_id = gradlemod\nmaven_group: io.github.someone\\\n    .gradlemod\n")
	w, err := Init(root, InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if w.Config.ModID != "gradlemod" || w.Config.Package != "io.github.someone.gradlemod" {
		t.Errorf("gradle.properties detection = %q, %q", w.Config.ModID, w.Config.Package)
	}
}

func TestDetectProject(t *testing.T) {
	isolate(t)
	cases := []struct {
		name  string
		files map[string]string
		want  detected
	}{
		{"empty", nil, detected{}},
		{"templates placeholder", map[string]string{
			"src/main/templates/META-INF/neoforge.mods.toml": "[[mods]]\nmodId=\"${mod_id}\"\n",
			"gradle.properties": "mod_id=tmplmod\nmod_group_id=com.example.tmpl\n",
		}, detected{"tmplmod", "com.example.tmpl"}},
		{"forge mods.toml, single quotes", map[string]string{
			"src/main/resources/META-INF/mods.toml": "[[mods]]\n  modId = 'forgemod' # id\n",
		}, detected{ModID: "forgemod"}},
		{"unresolved placeholder falls back", map[string]string{
			"src/main/resources/META-INF/mods.toml": "[[mods]]\nmodId=\"${mod_id}\"\n",
			"gradle.properties":                     "archives_base_name=My Cool-Mod\nmaven_group=com.cool\n",
		}, detected{"my_cool-mod", "com.cool"}},
		{"invalid values skipped", map[string]string{
			"src/main/resources/fabric.mod.json": `{"id": "Bad Id", "entrypoints": {"main": ["NoPackage"]}}`,
			"gradle.properties":                  "mod_id=ok_mod\nmod_group_id=1bad\nmaven_group=good.pkg\n",
		}, detected{"ok_mod", "good.pkg"}},
		{"broken fabric json", map[string]string{
			"src/main/resources/fabric.mod.json": `{"id": "x",`,
		}, detected{}},
	}
	for _, c := range cases {
		root := t.TempDir()
		for rel, content := range c.files {
			writeFile(t, root, rel, content)
		}
		if got := detectProject(root); got != c.want {
			t.Errorf("%s: detectProject = %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestInitOptions(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	writeFile(t, root, "src/main/resources/META-INF/neoforge.mods.toml", neoforgeTOML)
	w, err := Init(root, InitOptions{ModID: "given", Package: "org.given", ModelsDir: `art\models\`, AssetsDir: "res/assets"})
	if err != nil {
		t.Fatal(err)
	}
	c := w.Config
	if c.ModID != "given" || c.Package != "org.given" || c.ModelsDir != "art/models" || c.AssetsDir != "res/assets" {
		t.Errorf("Init with options = %+v", c)
	}

	fresh := t.TempDir()
	bad := map[string]struct {
		opts InitOptions
		code string
	}{
		"modid":      {InitOptions{ModID: "Bad Id"}, model.CodeInvalidOp},
		"package":    {InitOptions{Package: "1abc"}, model.CodeInvalidOp},
		"models dir": {InitOptions{ModelsDir: "../models"}, model.CodeOutOfWorkspace},
		"assets dir": {InitOptions{AssetsDir: "/abs/assets"}, model.CodeOutOfWorkspace},
	}
	for name, b := range bad {
		_, err := Init(fresh, b.opts)
		wantCode(t, err, b.code, "Init with bad "+name)
	}
	if _, err := os.Stat(filepath.Join(fresh, DirName)); err == nil {
		t.Error("Init with bad options created .tsumiki")
	}
	if _, err := Init(filepath.Join(fresh, "missing"), InitOptions{}); err == nil {
		t.Error("Init of a missing folder: no error")
	}
}

func TestPaths(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	w := &Workspace{Root: root, Config: DefaultConfig()}

	if p, err := w.ModelPath("entity/wolf"); err != nil || p != filepath.Join(root, "models", "entity", "wolf.bbmodel") {
		t.Errorf("ModelPath = %q, %v", p, err)
	}
	if p, err := w.SidePath("entity/wolf"); err != nil || p != filepath.Join(root, DirName, "models", "entity", "wolf.json") {
		t.Errorf("SidePath = %q, %v", p, err)
	}
	for _, id := range []string{"", "../x", `a\b`, "a//b", "a/./b", "c:x"} {
		_, err := w.ModelPath(id)
		wantCode(t, err, model.CodeInvalidOp, fmt.Sprintf("ModelPath(%q)", id))
		_, err = w.SidePath(id)
		wantCode(t, err, model.CodeInvalidOp, fmt.Sprintf("SidePath(%q)", id))
	}
	w.Config.ModelsDir = "../elsewhere"
	_, err := w.ModelPath("a")
	wantCode(t, err, model.CodeOutOfWorkspace, "ModelPath with models_dir outside")
	w.Config.ModelsDir = ""
	if p, err := w.ModelPath("a"); err != nil || p != filepath.Join(root, "models", "a.bbmodel") {
		t.Errorf("ModelPath with empty models_dir = %q, %v", p, err)
	}

	if got := w.TexturePath(model.KindBlock, "stone"); got != "src/main/resources/assets/unknown_mod/textures/block/stone.png" {
		t.Errorf("TexturePath without modid = %q", got)
	}
	w.Config.ModID, w.Config.AssetsDir = "mymod", `res\assets`
	if got := w.TexturePath(model.KindEntity, "wolf.png"); got != "res/assets/mymod/textures/entity/wolf.png" {
		t.Errorf("TexturePath = %q", got)
	}
	if got := w.LogDir(); got != filepath.Join(root, DirName, "logs") {
		t.Errorf("LogDir = %q", got)
	}
}

func TestListModels(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	w := &Workspace{Root: root, Config: DefaultConfig()}

	if ids, err := w.ListModels(); err != nil || ids == nil || len(ids) != 0 {
		t.Errorf("ListModels without models folder = %#v, %v", ids, err)
	}

	for _, rel := range []string{
		"models/a.bbmodel", "models/entity/wolf.bbmodel", "models/entity/deep/x.bbmodel",
		"models/notes.txt", "models/bad .bbmodel", "models/.hidden/h.bbmodel", "models/.bbmodel",
		"models/a.bbmodel.bak", "other/outside.bbmodel",
	} {
		writeFile(t, root, rel, "{}")
	}
	mkdir(t, root, "models", "empty")
	want := []string{"a", "entity/deep/x", "entity/wolf"}
	if isWindows {
		writeFile(t, root, "models/Upper.BBMODEL", "{}")
		want = append([]string{"Upper"}, want...)
	}
	outside := writeFile(t, t.TempDir(), "evil.bbmodel", "{}")
	if err := os.Symlink(outside, filepath.Join(root, "models", "evil.bbmodel")); err != nil {
		t.Logf("no file symlink (%v): not checking that links to outside are skipped", err)
	}
	ids, err := w.ListModels()
	if err != nil || !reflect.DeepEqual(ids, want) {
		t.Errorf("ListModels = %q, %v; want %q", ids, err, want)
	}

	w.Config.ModelsDir = "../x"
	_, err = w.ListModels()
	wantCode(t, err, model.CodeOutOfWorkspace, "ListModels with models_dir outside")

	// A models folder that is a link to a folder inside the workspace works.
	linked := t.TempDir()
	writeFile(t, linked, "real/m/a.bbmodel", "{}")
	if err := linkDir(filepath.Join(linked, "real"), filepath.Join(linked, "models")); err != nil {
		t.Logf("no folder link (%v)", err)
		return
	}
	wl := &Workspace{Root: linked, Config: DefaultConfig()}
	if ids, err := wl.ListModels(); err != nil || !reflect.DeepEqual(ids, []string{"m/a"}) {
		t.Errorf("ListModels through a linked models folder = %q, %v", ids, err)
	}
}

func TestSamePath(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	if !SamePath(root, filepath.Join(root, "x", "..")) {
		t.Error("SamePath(root, root/x/..) = false")
	}
	if isWindows && !SamePath(root, strings.ToLower(root)) {
		t.Error("SamePath ignores case on Windows: false")
	}
	if SamePath(root, filepath.Dir(root)) {
		t.Error("SamePath(root, parent) = true")
	}
}
