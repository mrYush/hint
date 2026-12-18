// Package sandbox starts native shells with a core-owned filesystem view.
package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os/exec"

	"github.com/mrYush/hint/internal/tool"
)

// ErrIncompleteSync marks commands whose workspace changes were only partially published.
var ErrIncompleteSync = errors.New("sandbox synchronization incomplete, check the project before retrying")

// Command prepares the offline native backend. The caller must release it after Wait.
func Command(ctx context.Context, root tool.Root, script string) (*exec.Cmd, func() error, error) {
	return command(ctx, root, script)
}

func unavailable(reason string) error {
	return fmt.Errorf("sandbox unavailable; command did not start: %s", reason)
}
