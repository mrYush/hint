package sandbox

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mrYush/hint/internal/processtree"
	"golang.org/x/sys/windows"
)

// TestWinFspAppContainerControl uses the same package SID and cmd.exe image for every comparison.
func TestWinFspAppContainerControl(t *testing.T) {
	requireDesktopMount(t)
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(filepath.Join(system, "cmd.exe"))
	if err != nil {
		t.Fatal(err)
	}
	job, jobCtx := mountTestFile(t, "control.exe", image)
	drive := job.mount + `\`
	mounted := filepath.Join(drive, "control.exe")
	for _, c := range []struct{ name, dir, script, want string }{
		{"ntfs-cwd-read-ntfs", system, `type "%ComSpec%" >nul && echo read-ok`, "read-ok"},
		{"ntfs-cwd-read-winfsp", system, `type "` + mounted + `" >nul && echo read-ok`, "read-ok"},
		{"winfsp-cwd-read-relative", drive, `type .\control.exe >nul && echo read-ok`, "read-ok"},
		{"ntfs-cwd-start-native-child", system, `"%ComSpec%" /D /C echo child-ok`, "child-ok"},
		{"ntfs-cwd-start-workspace-child", system, `"` + mounted + `" /D /C echo child-ok`, "child-ok"},
		{"winfsp-cwd-start-native-child", drive, `"%ComSpec%" /D /C echo child-ok`, "child-ok"},
		{"winfsp-cwd-start-workspace-child", drive, `.\control.exe /D /C echo child-ok`, "child-ok"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(jobCtx, 10*time.Second)
			defer cancel()
			cmd, finish, err := job.shell(ctx, c.script)
			if err != nil {
				t.Fatal(err)
			}
			cleanupDesktop(t, finish)
			// The helper takes "run", the package SID, the child working directory and the script.
			if len(cmd.Args) != 5 || cmd.Args[3] != drive {
				t.Fatal("unexpected AppContainer launcher arguments")
			}
			cmd.Args[3] = c.dir
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			cmd.WaitDelay = 2 * time.Second
			if err := processtree.Run(cmd); err != nil || strings.TrimSpace(stdout.String()) != c.want {
				t.Fatalf("AppContainer cmd in %s: %v, stdout %q, stderr %q", c.dir, err, stdout.String(), stderr.String())
			}
		})
	}
}
