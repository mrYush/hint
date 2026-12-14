//go:build darwin && !ios

package sandbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIdentityFollowsOpenFileRename(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "original")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	path, device, single, err := identity(f)
	if err != nil || path != name || !single {
		t.Fatalf("initial identity: path=%q single=%t error=%v", path, single, err)
	}
	renamed := filepath.Join(dir, "renamed")
	if err := os.Rename(name, renamed); err != nil {
		t.Fatal(err)
	}
	path, renamedDevice, single, err := identity(f)
	if err != nil || path != renamed || renamedDevice != device || !single {
		t.Fatalf("renamed identity: path=%q device=%d want_device=%d single=%t error=%v", path, renamedDevice, device, single, err)
	}
}
