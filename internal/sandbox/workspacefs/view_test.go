//go:build linux || darwin || windows

package workspacefs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/mrYush/hint/internal/tool"
)

func newFixture(t *testing.T, decorate func(tool.Root) tool.Root) (string, *View) {
	t.Helper()
	root, err := tool.NewRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	v, err := New(t.Context(), decorate(root))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := v.Close(); err != nil {
			t.Error(err)
		}
	})
	return root.Dir(), v
}

func call(t *testing.T, v *View, q Request, want string) Reply {
	t.Helper()
	var r Reply
	if err := v.Call(q, &r); err != nil || r.Error != want {
		t.Fatalf("%s %q: %+v, %v; want %q", q.Op, q.Path, r, err, want)
	}
	return r
}

func TestViewServesLiveFilesAndRechecksOpenHandles(t *testing.T) {
	granted := true
	dir, v := newFixture(t, func(r tool.Root) tool.Root {
		return r.WithAccessCheck(func(string) error {
			if !granted {
				return fs.ErrPermission
			}
			return nil
		})
	})
	h := call(t, v, Request{Op: "create", Path: "/report", Mode: 0600, Write: true, Read: true}, "").ID
	call(t, v, Request{Op: "write", ID: h, Data: []byte("one")}, "")
	data, err := os.ReadFile(filepath.Join(dir, "report"))
	if err != nil || string(data) != "one" {
		t.Fatal(string(data), err)
	}
	if err = os.WriteFile(filepath.Join(dir, "report"), []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	if reply := call(t, v, Request{Op: "read", ID: h, Size: 16}, ""); string(reply.Data) != "two" {
		t.Fatal(reply.Data)
	}
	granted = false
	call(t, v, Request{Op: "write", ID: h, Data: []byte("bad")}, "denied")
	call(t, v, Request{Op: "release", ID: h}, "")
}

func TestViewFiltersNamesBeforeDataOrMutation(t *testing.T) {
	dir, v := newFixture(t, func(r tool.Root) tool.Root { return r.Deny(filepath.Join(r.Dir(), "private")) })
	for _, p := range []string{"private", ".hidden", "allow"} {
		if err := os.WriteFile(filepath.Join(dir, p), []byte("unchanged"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"/private", "/PRIVATE", "/.hidden", "/../file", "/other:stream", "/private ", "/a/../../p"} {
		for _, op := range []string{"stat", "open", "create", "truncate", "remove", "mkdir"} {
			call(t, v, Request{Op: op, Path: p, Write: true}, "denied")
		}
	}
	call(t, v, Request{Op: "rename", Path: "/allow", Target: "/private"}, "denied")
	entries := call(t, v, Request{Op: "list", Path: "/"}, "").Entries
	if len(entries) != 1 || entries[0].Name != "allow" {
		t.Fatal(entries)
	}
	call(t, v, Request{Op: "rename", Path: "/allow", Target: "/new"}, "")
	data, err := os.ReadFile(filepath.Join(dir, "private"))
	if err != nil || string(data) != "unchanged" {
		t.Fatal(string(data), err)
	}
}

func TestViewRejectsLinkedFiles(t *testing.T) {
	dir, v := newFixture(t, func(r tool.Root) tool.Root { return r })
	original := filepath.Join(dir, "original")
	if err := os.WriteFile(original, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(original, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"/original", "/link"} {
		call(t, v, Request{Op: "truncate", Path: name}, "denied")
	}
	if err := os.Symlink(original, filepath.Join(dir, "symlink")); err == nil {
		call(t, v, Request{Op: "open", Path: "/symlink"}, "denied")
	} else if !errors.Is(err, fs.ErrPermission) && os.PathSeparator != '\\' {
		t.Fatal(err)
	}
}

func TestViewAppendAndConstrainedWrite(t *testing.T) {
	_, v := newFixture(t, func(r tool.Root) tool.Root { return r })
	h := call(t, v, Request{Op: "create", Path: "/bytes", Mode: 0600, Write: true, Read: true}, "").ID
	for _, data := range []string{"abc", "def"} {
		call(t, v, Request{Op: "append", ID: h, Data: []byte(data)}, "")
	}
	if n := call(t, v, Request{Op: "write-in-file", ID: h, Offset: 5, Data: []byte("XX")}, "").N; n != 1 {
		t.Fatal(n)
	}
	if n := call(t, v, Request{Op: "write-in-file", ID: h, Offset: 8, Data: []byte("Y")}, "").N; n != 0 {
		t.Fatal(n)
	}
	if data := call(t, v, Request{Op: "read", ID: h, Size: 12}, "").Data; string(data) != "abcdeX" {
		t.Fatal(string(data))
	}
}
