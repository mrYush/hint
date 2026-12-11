package sandbox

import "testing"

func TestMacFUSEWorkspaceMount(t *testing.T) {
	requireDesktopMount(t)
	mountTestWorkspace(t, newDesktopTestJob(t), newMountTestProject(t), mountMarkerFile)
}
