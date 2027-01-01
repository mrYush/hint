package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mrYush/hint/pkg/agentapi"
)

func TestManagerStatusRunning(t *testing.T) {
	t.Parallel()
	m, _ := testManager(t, []fakeTool{echoTool()}, ServerConfig{Permission: agentapi.ClassRead}, Options{})
	statuses, err := m.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(statuses) != 1 {
		t.Fatalf("statuses = %+v", statuses)
	}
	st := statuses[0]
	if st.State != StateRunning || st.Protocol == "" || st.ServerName == "" {
		t.Errorf("status = %+v; want a running server with protocol and name", st)
	}
	if st.Tools != 1 || st.Bytes <= 0 {
		t.Errorf("tools/bytes = %d/%d", st.Tools, st.Bytes)
	}
	if st.Health == "" || strings.HasPrefix(st.Health, "error:") {
		t.Errorf("health = %q; want a successful check", st.Health)
	}
}

func TestManagerStatusDisabled(t *testing.T) {
	t.Parallel()
	m, err := NewManager([]ServerConfig{{
		Name: "proj", Transport: TransportStdio, Command: "unused", Project: true,
	}}, Options{})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	statuses, err := m.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(statuses) != 1 || statuses[0].State != StateDisabled || statuses[0].Reason == "" {
		t.Errorf("statuses = %+v; want disabled with a reason", statuses)
	}
}

func TestManagerStatusFailed(t *testing.T) {
	t.Parallel()
	m, err := NewManager([]ServerConfig{{
		Name: "down", Transport: TransportStdio, Command: "unused",
	}}, Options{
		Dial: func(context.Context, ServerConfig) (*sdk.ClientSession, error) {
			return nil, errors.New("no server")
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	statuses, err := m.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(statuses) != 1 || statuses[0].State != StateFailed || !strings.Contains(statuses[0].Reason, "no server") {
		t.Errorf("statuses = %+v; want failed with the dial error", statuses)
	}
}

func TestManagerStatusHidden(t *testing.T) {
	t.Parallel()
	m, _ := testManager(t, []fakeTool{echoTool()}, ServerConfig{}, Options{
		Budget: Budget{Total: 1 << 20, PerServer: 1},
	})
	statuses, err := m.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(statuses) != 1 || statuses[0].State != StateHidden || !strings.Contains(statuses[0].Reason, "per-server budget") {
		t.Errorf("statuses = %+v; want hidden with the budget reason", statuses)
	}
}

func statusTestManager(t *testing.T, conn *hangingConn) *Manager {
	t.Helper()
	m, err := NewManager([]ServerConfig{{Name: "fixture", Transport: TransportStdio, Command: "unused"}}, Options{
		Dial: func(ctx context.Context, _ ServerConfig) (*sdk.ClientSession, error) {
			client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v0"},
				&sdk.ClientOptions{Capabilities: &sdk.ClientCapabilities{}})
			return client.Connect(ctx, hangingTransport{conn: conn}, nil)
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func TestManagerStatusNegotiatedHealth(t *testing.T) {
	t.Parallel()
	rejectedPing := &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "params._meta must be an object carrying the required 'io.modelcontextprotocol/protocolVersion' and 'io.modelcontextprotocol/clientCapabilities' envelope keys"}
	for _, tc := range []struct {
		name       string
		modern     bool
		pingErr    *jsonrpc.Error
		listErr    *jsonrpc.Error
		wantState  State
		wantHealth string
		wantPings  int32
	}{
		{name: "legacy ping", wantState: StateRunning, wantHealth: "ping", wantPings: 1},
		{name: "legacy ping fails", pingErr: rejectedPing, wantState: StateRunning, wantHealth: `error: calling "ping": ` + rejectedPing.Message, wantPings: 1},
		{name: "modern discovery", modern: true, pingErr: rejectedPing, wantState: StateRunning, wantHealth: "discovered (not a live check)"},
		{name: "modern listing fails", modern: true, listErr: &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: "listing failed"}, wantState: StateFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := newHangingConn()
			conn.modern, conn.toolsReply = tc.modern, true
			conn.listErr, conn.pingErr = tc.listErr, tc.pingErr
			m := statusTestManager(t, conn)
			statuses, err := m.Status(t.Context())
			if err != nil || len(statuses) != 1 {
				t.Fatalf("Status = %+v, %v; want one server", statuses, err)
			}
			st := statuses[0]
			protocol := "2025-11-25"
			if tc.modern {
				protocol = "2026-07-28"
			}
			if st.State != tc.wantState || st.Protocol != protocol || st.Health != tc.wantHealth {
				t.Errorf("status = %+v; want %s, protocol %s, health %q", st, tc.wantState, protocol, tc.wantHealth)
			}
			if tc.listErr != nil && !strings.Contains(st.Reason, tc.listErr.Message) {
				t.Errorf("reason = %q; want the listing failure", st.Reason)
			}
			if got := conn.pings.Load(); got != tc.wantPings {
				t.Errorf("ping calls = %d, want %d", got, tc.wantPings)
			}
		})
	}
}

func TestManagerStatusModernAfterDisconnect(t *testing.T) {
	t.Parallel()
	conn := newHangingConn()
	conn.modern = true
	conn.toolsReply = true
	m := statusTestManager(t, conn)
	if _, err := m.Status(context.Background()); err != nil {
		t.Fatalf("first Status: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("close connection: %v", err)
	}
	statuses, err := m.Status(context.Background())
	if err != nil {
		t.Fatalf("second Status: %v", err)
	}
	if len(statuses) != 1 || statuses[0].Health != "discovered (not a live check)" {
		t.Fatalf("statuses = %+v; want historical discovery, not a live check", statuses)
	}
}
