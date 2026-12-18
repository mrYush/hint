package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"
)

func TestUndoConfirmationCancellation(t *testing.T) {
	for _, tt := range []struct {
		name   string
		silent bool
	}{
		{name: "returns the original partial report before cancel acknowledgment"},
		{name: "returns cancellation when the peer stops reading", silent: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wire, peer := net.Pipe()
			defer func() { _ = peer.Close() }()
			if err := peer.SetDeadline(time.Now().Add(undoCancelGrace + 5*time.Second)); err != nil {
				t.Fatal(err)
			}
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			type outcome struct {
				result UndoResult
				err    error
			}
			done := make(chan outcome, 1)
			next := make(chan error, 1)
			go func() {
				cl, err := Dial(t.Context(), wire, "")
				if err != nil {
					done <- outcome{err: err}
					return
				}
				defer func() { _ = cl.Close() }()
				result, err := cl.Undo(ctx, UndoRequest{SessionID: "one", Confirm: "preview"})
				done <- outcome{result, err}
				_, err = cl.ListSessions(t.Context())
				next <- err
			}()
			dec, enc := json.NewDecoder(peer), json.NewEncoder(peer)
			receive := func(method string) map[string]any {
				t.Helper()
				req := mustRecv(t, dec)
				if req["method"] != method {
					t.Fatalf("got %v, want %s", req, method)
				}
				return req
			}
			reply := func(req map[string]any, result any) {
				t.Helper()
				mustSend(t, enc, map[string]any{"jsonrpc": jsonRPC, "id": req["id"], "result": result})
			}
			reply(receive("hello"), helloResult{ProtocolVersion: ProtocolVersion})
			original := receive("session.undo")
			stop()
			if tt.silent {
				select {
				case got := <-done:
					if !errors.Is(got.err, context.Canceled) {
						t.Fatalf("silent server: %+v", got)
					}
				case <-time.After(undoCancelGrace + 2*time.Second):
					t.Fatal("canceled confirmation blocked on the silent peer")
				}
			}
			cancel := receive("session.undo.cancel")
			op, _ := original["params"].(map[string]any)
			cancelOp, _ := cancel["params"].(map[string]any)
			if id, _ := op["operation_id"].(string); id == "" || cancelOp["operation_id"] != id {
				t.Fatalf("expected cancellation for the original operation: %v, %v", op, cancelOp)
			}
			report := UndoResult{Incomplete: true, Text: "restored a.txt; b.txt pending"}
			reply(original, report)
			if !tt.silent {
				select {
				case got := <-done:
					if got.err != nil || !got.result.Incomplete || got.result.Text != report.Text {
						t.Fatalf("partial report: %+v", got)
					}
				case <-time.After(time.Second):
					t.Fatal("original reply waited for the cancel acknowledgment")
				}
			}
			reply(cancel, struct{}{})
			reply(receive("session.list"), listResult{})
			if err := <-next; err != nil {
				t.Fatalf("next request: %v", err)
			}
		})
	}
}
