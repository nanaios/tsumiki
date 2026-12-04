//go:build windows

package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/nanaios/tsumiki/internal/model"
)

// checkOwnerOnly verifies that path has a protected DACL whose entries all
// allow the current user only.
func checkOwnerOnly(t *testing.T, path string, isDir bool) {
	t.Helper()
	tok, err := windows.OpenCurrentProcessToken()
	if err != nil {
		t.Fatal(err)
	}
	defer tok.Close()
	user, err := tok.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil {
		t.Fatal(err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		t.Errorf("%s: DACL is not protected from inheritance", path)
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		t.Fatalf("%s: no DACL (%v)", path, err)
	}
	if dacl.AceCount == 0 {
		t.Errorf("%s: empty DACL", path)
	}
	inherits := false
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			t.Fatal(err)
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			t.Errorf("%s: ACE %d has type %d", path, i, ace.Header.AceType)
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !sid.Equals(user.User.Sid) {
			t.Errorf("%s: ACE %d grants %s, not the current user %s", path, i, sid, user.User.Sid)
		}
		inherits = inherits || ace.Header.AceFlags&(windows.OBJECT_INHERIT_ACE|windows.CONTAINER_INHERIT_ACE) != 0
	}
	if isDir && !inherits {
		t.Errorf("%s: the folder's entry is not inherited by new files", path)
	}
}

// TestResolveJunction checks a junction explicitly: since Go 1.23
// filepath.EvalSymlinks no longer follows junctions.
func TestResolveJunction(t *testing.T) {
	isolate(t)
	base := t.TempDir()
	root := mkdir(t, base, "ws")
	outside := mkdir(t, base, "outside")
	writeFile(t, outside, "secret.txt", "secret")
	if err := junction(outside, filepath.Join(root, "j")); err != nil {
		t.Skipf("cannot create a junction: %v", err)
	}
	w := &Workspace{Root: root, Config: DefaultConfig()}
	for _, rel := range []string{"j", "j/secret.txt", `j\new\x.png`} {
		_, err := w.Resolve(rel)
		wantCode(t, err, model.CodeOutOfWorkspace, "Resolve("+rel+") through a junction")
	}
	if err := junction(filepath.Join(base, "gone"), filepath.Join(root, "dangling")); err != nil {
		t.Fatal(err)
	}
	_, err := w.Resolve("dangling/x")
	wantCode(t, err, model.CodeOutOfWorkspace, "Resolve through a dangling junction")
	if _, err := os.Stat(filepath.Join(root, "j", "secret.txt")); err != nil {
		t.Fatalf("junction does not work: %v", err)
	}
}
