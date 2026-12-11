package sandbox

import (
	"testing"

	"github.com/mrYush/hint/internal/tool"
)

func TestMacFUSEWorkspaceMount(t *testing.T) {
	requireDesktopMount(t)
	job := newDesktopTestJob(t)
	root, err := tool.NewRoot(newMountTestProject(t))
	if err != nil {
		t.Fatal(err)
	}
	mountTestRoot(t, job, root, mountMarkerFile)
}
