package rpc

import (
	"context"
	"crypto/rand"
	"errors"
	"time"
)

// UndoRequest selects a turn to preview or supplies the token from its preview.
type UndoRequest struct {
	OperationID string `json:"operation_id,omitempty"`
	SessionID   string `json:"session_id"`
	Turn        int    `json:"turn,omitempty"`
	BeforeTurn  int    `json:"before_turn,omitempty"`
	Files       []int  `json:"files,omitempty"`
	Confirm     string `json:"confirm,omitempty"`
}

// UndoFile is a selectable path with its aggregate restore diff.
type UndoFile struct {
	ID     int    `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// UndoResult describes per-file outcomes and optionally offers a confirmation token.
type UndoResult struct {
	// Incomplete means the operation stopped before processing the entire selection.
	Incomplete   bool       `json:"incomplete,omitempty"`
	Files        []UndoFile `json:"files,omitempty"`
	Text         string     `json:"text"`
	Confirmation string     `json:"confirmation,omitempty"`
}

// A canceled confirmation may still have per-file outcomes in flight.
const undoCancelGrace = 2 * time.Second

// Undo asks the core to preview or confirm file restoration.
func (c *Client) Undo(ctx context.Context, req UndoRequest) (UndoResult, error) {
	var result UndoResult
	req.OperationID = rand.Text()
	const method = "session.undo"
	if req.Confirm == "" {
		err := c.callOperation(ctx, method, req.OperationID, req, &result)
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	cl, err := c.send(method, req, nil)
	if err != nil {
		return result, err
	}
	err = c.wait(ctx, cl, method, &result)
	if ctx.Err() == nil || !errors.Is(err, ctx.Err()) {
		return result, err
	}

	// Keep the original reply registered while the server stops at a file boundary.
	grace, stop := context.WithTimeout(context.WithoutCancel(ctx), undoCancelGrace)
	defer stop()
	defer c.forget(cl)
	go func() {
		_ = c.call(grace, method+".cancel", struct {
			OperationID string `json:"operation_id"`
		}{req.OperationID}, nil)
	}()
	if err := c.wait(grace, cl, method, &result); !errors.Is(err, context.DeadlineExceeded) {
		return result, err
	}
	return result, ctx.Err()
}

func (c *conn) sessionUndo(req request) {
	var p UndoRequest
	if err := unmarshalParams(req.Params, &p); err != nil || p.SessionID == "" || p.Turn < 0 || p.BeforeTurn < 0 || (p.BeforeTurn > 0 && p.Turn != 0) || (p.Confirm != "" && (p.Turn != 0 || p.BeforeTurn != 0)) || (p.Confirm == "" && len(p.Files) != 0) {
		_ = c.writeError(req.ID, errCode(CodeInvalidParams, "expected a session and either a turn or confirmation token"))
		return
	}
	s := c.srv.lookup(p.SessionID)
	if s == nil {
		_ = c.writeError(req.ID, errCode(CodeNotFound, "attach the session first"))
		return
	}
	u, ok := s.(interface {
		Undo(context.Context, UndoRequest) (UndoResult, error)
	})
	if !ok {
		_ = c.writeError(req.ID, errCode(CodeMethodNotFound, "file undo unavailable"))
		return
	}
	if p.OperationID == "" {
		p.OperationID = rand.Text()
	}
	c.runOperation(req, p.OperationID, func(ctx context.Context) (any, error) { return u.Undo(ctx, p) })
}
