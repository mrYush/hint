package rpc

import (
	"context"
	"time"
)

func (c *Client) callOperation(ctx context.Context, method, operationID string, req, result any) error {
	err := c.call(ctx, method, req, result)
	if ctx.Err() != nil {
		cancelCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer stop()
		var ignored any
		_ = c.call(cancelCtx, method+".cancel", struct {
			OperationID string `json:"operation_id"`
		}{operationID}, &ignored)
	}
	return err
}

// runOperation keeps the connection reader available for cancellation.
func (c *conn) runOperation(req request, operationID string, run func(context.Context) (any, error)) {
	ctx, cancel := context.WithCancel(c.ctx)
	c.operationsMu.Lock()
	if c.operations == nil {
		c.operations = make(map[string]context.CancelFunc)
	}
	if len(c.operations) >= 16 || c.operations[operationID] != nil {
		c.operationsMu.Unlock()
		cancel()
		_ = c.writeError(req.ID, errCode(CodeBusy, "operation already active or connection operation limit reached"))
		return
	}
	c.operations[operationID] = cancel
	c.operationsMu.Unlock()
	go func() {
		defer cancel()
		defer func() { c.operationsMu.Lock(); delete(c.operations, operationID); c.operationsMu.Unlock() }()
		result, err := run(ctx)
		if err != nil {
			_ = c.writeError(req.ID, engineError(err))
			return
		}
		_ = c.writeResult(req.ID, result)
	}()
}

func (c *conn) cancelOperation(req request) {
	var p struct {
		OperationID string `json:"operation_id"`
	}
	if err := unmarshalParams(req.Params, &p); err != nil || p.OperationID == "" {
		_ = c.writeError(req.ID, errCode(CodeInvalidParams, "operation_id is required"))
		return
	}
	c.operationsMu.Lock()
	cancel := c.operations[p.OperationID]
	c.operationsMu.Unlock()
	if cancel != nil {
		cancel()
	}
	_ = c.writeResult(req.ID, struct{}{})
}
