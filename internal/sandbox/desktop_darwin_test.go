package sandbox

import "testing"

func TestMacFUSEWorkspaceMount(t *testing.T) {
	requireDesktopMount(t)
	mountTestFile(t, "mount-check.txt", []byte("workspace mount ready"))
}
