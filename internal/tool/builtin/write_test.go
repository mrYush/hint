package builtin_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mrYush/hint/internal/tool"
	"github.com/mrYush/hint/internal/tool/builtin"
	"github.com/mrYush/hint/pkg/agentapi"
)

func TestWriteFile_CreatesWithParents(t *testing.T) {
	t.Parallel()
	root := newRoot(t, nil)
	tl := builtin.NewWriteFile(root)
	if tl.Class() != agentapi.ClassWrite {
		t.Fatalf("class = %s", tl.Class())
	}

	got := ok(t, run(t, tl, `{"path":"a/b/c.txt","content":"hello\n"}`))
	if got != "Created a/b/c.txt (6 bytes)" {
		t.Fatalf("result: %q", got)
	}
	if readBack(t, root, "a/b/c.txt") != "hello\n" {
		t.Fatal("content not written")
	}

	got = ok(t, run(t, tl, `{"path":"a/b/c.txt","content":"bye"}`))
	if got != "Overwrote a/b/c.txt (3 bytes, was 6)" {
		t.Fatalf("result: %q", got)
	}
	if readBack(t, root, "a/b/c.txt") != "bye" {
		t.Fatal("content not overwritten")
	}

	// Empty content is a legitimate file.
	ok(t, run(t, tl, `{"path":"empty","content":""}`))
	if readBack(t, root, "empty") != "" {
		t.Fatal("empty file not written")
	}
}

func TestWriteFile_PreservesModeAndLeavesNoTemp(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("no POSIX modes on Windows")
	}
	root := newRoot(t, map[string]string{"run.sh": "#!/bin/sh\n"})
	if err := os.Chmod(filepath.Join(root.Dir(), "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	tl := builtin.NewWriteFile(root)
	ok(t, run(t, tl, `{"path":"run.sh","content":"#!/bin/sh\necho hi\n"}`))

	info, err := os.Stat(filepath.Join(root.Dir(), "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %o, want 755", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(root.Dir())
	for _, e := range entries {
		if e.Name() != "run.sh" {
			t.Fatalf("stray file left behind: %s", e.Name())
		}
	}
}

func TestWriteFile_WritesThroughSymlinkInsideRoot(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	root := newRoot(t, map[string]string{"real/config.yaml": "old\n"})
	link := filepath.Join(root.Dir(), "config.yaml")
	if err := os.Symlink(filepath.Join(root.Dir(), "real", "config.yaml"), link); err != nil {
		t.Fatal(err)
	}
	ok(t, run(t, builtin.NewWriteFile(root), `{"path":"config.yaml","content":"new\n"}`))

	if readBack(t, root, "real/config.yaml") != "new\n" {
		t.Fatal("target of the symlink not updated")
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink replaced by a regular file: %v %v", info, err)
	}
}

func TestAppliedEditReportsCheckpointFailure(t *testing.T) {
	for _, tc := range []struct {
		name, args, want string
		makeTool         func(tool.Root, ...builtin.Option) agentapi.Tool
	}{
		{"write", `{"path":"file","content":"new"}`, "new", builtin.NewWriteFile},
		{"append", `{"path":"file","old_str":"","new_str":"once"}`, "old\nonce", builtin.NewEditFile},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newRoot(t, map[string]string{"file": "old"})
			writer := builtin.WithFileWriter(func(_ tool.Root, abs string, data []byte, _ *string, _ bool) error {
				if err := os.WriteFile(abs, data, 0600); err != nil {
					return err
				}
				return &tool.AppliedError{Err: errors.New("private journal path")}
			})
			res := run(t, tc.makeTool(root, writer), tc.args)
			if got := ok(t, res); got != res.Notice || !strings.Contains(got, "Do not repeat") || strings.Contains(got, "private") {
				t.Fatalf("result = %+v", res)
			}
			if got := readBack(t, root, "file"); got != tc.want {
				t.Fatalf("file = %q", got)
			}
		})
	}
}

func TestWriteFile_Errors(t *testing.T) {
	t.Parallel()
	root := newRoot(t, map[string]string{"dir/x": ""})
	tl := builtin.NewWriteFile(root)
	tests := []struct{ name, args, want string }{
		{"missing path", `{"content":"x"}`, "path is required"},
		{"directory", `{"path":"dir","content":"x"}`, "is a directory"},
		{"outside", `{"path":"../x","content":"x"}`, "outside the working directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { failed(t, run(t, tl, tt.args), tt.want) })
	}
}
