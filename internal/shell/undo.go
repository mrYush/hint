package shell

import (
	"context"
	"errors"
	"strconv"

	"github.com/mrYush/hint/internal/rpc"
)

// Undo executes the same explicitly confirmed file operation in both shells.
func Undo(ctx context.Context, cl *rpc.Client, sessionID string, args []string, pending string) (rpc.UndoResult, error) {
	req := rpc.UndoRequest{SessionID: sessionID}
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "confirm":
		if pending == "" {
			return rpc.UndoResult{}, errors.New("run /undo to preview file edits first")
		}
		req.Confirm = pending
	case len(args) == 1:
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 1 {
			return rpc.UndoResult{}, errors.New("turn must be a positive number")
		}
		req.Turn = n
	default:
		return rpc.UndoResult{}, errors.New("usage: /undo [turn] or /undo confirm")
	}
	res, err := cl.Undo(ctx, req)
	if err != nil {
		return rpc.UndoResult{}, err
	}
	if res.Confirmation != "" {
		res.Text += "\nEnter /undo confirm to apply this preview."
	}
	return res, nil
}
