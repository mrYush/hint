package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mrYush/hint/internal/toolname"
	"github.com/mrYush/hint/pkg/agentapi"
)

func echoTool() fakeTool {
	return fakeTool{
		name:        "echo",
		description: "Return the text it was given.",
		schema:      objectSchema(),
		handler: func(_ context.Context, args json.RawMessage) (*sdk.CallToolResult, error) {
			return textResult(string(args)), nil
		},
	}
}

func TestManagerListsAndCallsTools(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fail := fakeTool{
		name:        "fail",
		description: "Always fails.",
		schema:      objectSchema(),
		handler: func(context.Context, json.RawMessage) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{
				Content: []sdk.Content{&sdk.TextContent{Text: "boom"}},
				IsError: true,
			}, nil
		},
	}
	m, _ := testManager(t, []fakeTool{echoTool(), fail}, ServerConfig{Permission: agentapi.ClassRead}, Options{})
	tools, err := m.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}
	if len(tools) != 2 {
		t.Fatalf("tools = %d, want 2", len(tools))
	}
	if tools[0].Name() != "fake.echo" || tools[1].Name() != "fake.fail" {
		t.Errorf("names = %q, %q", tools[0].Name(), tools[1].Name())
	}
	if tools[0].Class() != agentapi.ClassRead {
		t.Errorf("class = %q, want read", tools[0].Class())
	}
	if err := agentapi.SchemaOf(tools[0]).Validate(); err != nil {
		t.Errorf("schema: %v", err)
	}
	res, err := tools[0].Run(ctx, "call-1", json.RawMessage(`{"text":"hi"}`))
	if err != nil {
		t.Fatalf("Run echo: %v", err)
	}
	if res.IsError || res.Text() != `{"text":"hi"}` {
		t.Errorf("echo result = %+v", res)
	}
	res, err = tools[1].Run(ctx, "call-2", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("Run fail: %v", err)
	}
	if !res.IsError || res.Text() != "boom" {
		t.Errorf("fail result = %+v", res)
	}
}

func TestManagerAllowAndDeny(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tools := []fakeTool{echoTool(), {name: "other", description: "Other.", schema: objectSchema(), handler: func(context.Context, json.RawMessage) (*sdk.CallToolResult, error) { return textResult("other"), nil }}}

	t.Run("allow", func(t *testing.T) {
		m, _ := testManager(t, tools, ServerConfig{Tools: ToolFilter{Allow: []string{"other"}}}, Options{})
		got, err := m.Tools(ctx)
		if err != nil {
			t.Fatalf("Tools: %v", err)
		}
		if len(got) != 1 || got[0].Name() != "fake.other" {
			t.Errorf("tools = %v", toolNames(got))
		}
	})
	t.Run("deny", func(t *testing.T) {
		m, _ := testManager(t, tools, ServerConfig{Tools: ToolFilter{Deny: []string{"other"}}}, Options{})
		got, err := m.Tools(ctx)
		if err != nil {
			t.Fatalf("Tools: %v", err)
		}
		if len(got) != 1 || got[0].Name() != "fake.echo" {
			t.Errorf("tools = %v", toolNames(got))
		}
	})
}

func TestManagerBudgetHidesWholeServers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	long := strings.Repeat("d", 300)
	tool := fakeTool{
		name: "one", description: long, schema: objectSchema(),
		handler: func(context.Context, json.RawMessage) (*sdk.CallToolResult, error) { return textResult("one"), nil },
	}
	server := newFakeServer(t, tool)
	cfgs := []ServerConfig{
		{Name: "a", Transport: TransportStdio, Command: "unused"},
		{Name: "b", Transport: TransportStdio, Command: "unused"},
	}
	m, err := NewManager(cfgs, Options{
		Dial:   newMemoryDial(server).dial,
		Budget: Budget{Total: 1 << 20, PerServer: 1 << 20},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	all, err := m.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("tools = %v; want both servers", toolNames(all))
	}
	oneSize := schemaSize(all[0])

	// A total that fits exactly one server hides the second.
	total, err := NewManager(cfgs, Options{
		Dial:   newMemoryDial(server).dial,
		Budget: Budget{Total: oneSize, PerServer: 1 << 20},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = total.Close() })
	got, err := total.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("tools = %v; want only the first server", toolNames(got))
	}
	if !hasWarning(total, "over the "+strconv.Itoa(oneSize)+"-byte budget") {
		t.Errorf("warnings = %v; want the total-budget warning", total.Warnings())
	}

	// A per-server cap smaller than one server hides both.
	capped, err := NewManager(cfgs, Options{
		Dial:   newMemoryDial(server).dial,
		Budget: Budget{Total: 1 << 20, PerServer: oneSize - 1},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = capped.Close() })
	got, err = capped.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("tools = %v; want none", toolNames(got))
	}
	if !hasWarning(capped, "per-server budget") {
		t.Errorf("warnings = %v; want the per-server warning", capped.Warnings())
	}
}

func TestManagerSchemaFidelity(t *testing.T) {
	t.Parallel()
	schemaWith := func(number any) map[string]any {
		return map[string]any{
			"type": "object",
			"properties": map[string]any{
				"value": map[string]any{"type": "number", "default": number},
			},
		}
	}
	tests := []struct {
		name   string
		number any
		ok     bool
	}{
		{"safe integer", int64(9007199254740991), true},
		{"fraction", 0.5, true},
		{"exact 2^53", int64(9007199254740992), false},
		{"above 2^53", int64(9007199254740993), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := testManager(t, []fakeTool{{
				name: "number", description: "A number.", schema: schemaWith(tt.number),
				handler: func(context.Context, json.RawMessage) (*sdk.CallToolResult, error) { return textResult("ok"), nil },
			}}, ServerConfig{}, Options{})
			got, err := m.Tools(context.Background())
			if err != nil {
				t.Fatalf("Tools: %v", err)
			}
			if tt.ok {
				if len(got) != 1 {
					t.Fatalf("tools = %v; want one", toolNames(got))
				}
			} else {
				if len(got) != 0 {
					t.Fatalf("tools = %v; want the unsafe tool hidden", toolNames(got))
				}
				if !hasWarning(m, "unsupported numeric precision") {
					t.Errorf("warnings = %v; want the precision rejection", m.Warnings())
				}
			}
		})
	}
}

func TestManagerDescriptionCap(t *testing.T) {
	t.Parallel()
	m, _ := testManager(t, []fakeTool{{
		name: "long", description: strings.Repeat("x", 100), schema: objectSchema(),
		handler: func(context.Context, json.RawMessage) (*sdk.CallToolResult, error) { return textResult("ok"), nil },
	}}, ServerConfig{DescriptionMax: 20}, Options{})
	got, err := m.Tools(context.Background())
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("tools = %v", toolNames(got))
	}
	desc := got[0].Description()
	if len(desc) > 20 {
		t.Errorf("description length = %d, want <= 20", len(desc))
	}
	if !strings.HasSuffix(desc, "…") {
		t.Errorf("description = %q; want a truncated marker", desc)
	}
}

func TestManagerRestartRetriesReadsOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tt := range []struct {
		name    string
		class   agentapi.ActionClass
		wantErr bool
	}{
		{"read retries", agentapi.ClassRead, false},
		{"execute does not retry", agentapi.ClassExecute, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, d := testManager(t, []fakeTool{echoTool()}, ServerConfig{Permission: tt.class}, Options{})
			tools, err := m.Tools(ctx)
			if err != nil {
				t.Fatalf("Tools: %v", err)
			}
			d.kill()
			res, err := tools[0].Run(ctx, "call-1", json.RawMessage(`{}`))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if tt.wantErr {
				if !res.IsError || !strings.Contains(res.Text(), "may have reached the server") {
					t.Errorf("result = %+v; want the ambiguity error", res)
				}
				return
			}
			if res.IsError {
				t.Errorf("result = %+v; want a retried success", res)
			}
			if d.count() != 2 {
				t.Errorf("dials = %d, want a reconnect", d.count())
			}
		})
	}
}

// callWriteFailure returns a transport error before the SDK observes read EOF.
// This makes the closed-pipe path independent of goroutine scheduling.
type callWriteFailure struct {
	sdk.Transport
	err error
}

func (t callWriteFailure) Connect(ctx context.Context) (sdk.Connection, error) {
	conn, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return callWriteFailureConn{Connection: conn, err: t.err}, nil
}

type callWriteFailureConn struct {
	sdk.Connection
	err error
}

func (c callWriteFailureConn) Write(ctx context.Context, msg jsonrpc.Message) error {
	if req, ok := msg.(*jsonrpc.Request); ok && req.Method == "tools/call" {
		return c.err
	}
	return c.Connection.Write(ctx, msg)
}

func TestManagerClosedPipeRetriesReadsOnly(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name      string
		class     agentapi.ActionClass
		failAgain bool
		wantDials int
	}{
		{"read retries", agentapi.ClassRead, false, 2},
		{"read retries only once", agentapi.ClassRead, true, 2},
		{"write does not retry", agentapi.ClassWrite, false, 1},
		{"execute does not retry", agentapi.ClassExecute, false, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, d := testManager(t, []fakeTool{echoTool()}, ServerConfig{Permission: tt.class}, Options{})
			d.wrapClient = func(transport sdk.Transport) sdk.Transport {
				if d.count() == 1 || tt.failAgain {
					return callWriteFailure{Transport: transport, err: io.ErrClosedPipe}
				}
				return transport
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			tools, err := m.Tools(ctx)
			if err != nil || len(tools) != 1 {
				t.Fatalf("Tools = %v, %v", toolNames(tools), err)
			}
			res, err := tools[0].Run(ctx, "call-1", json.RawMessage(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			wantErr := tt.class != agentapi.ClassRead || tt.failAgain
			if res.IsError != wantErr {
				t.Errorf("result = %+v; want error=%v", res, wantErr)
			}
			if tt.class != agentapi.ClassRead && !strings.Contains(res.Text(), "may have reached the server") {
				t.Errorf("result = %+v; want the ambiguity error", res)
			}
			if d.count() != tt.wantDials {
				t.Errorf("dials = %d, want %d", d.count(), tt.wantDials)
			}
		})
	}
}

func TestIsConnectionClosedPipe(t *testing.T) {
	t.Parallel()
	for _, err := range []error{io.ErrClosedPipe, fmt.Errorf("calling tools/call: %w", io.ErrClosedPipe)} {
		if !isConnectionClosed(err) {
			t.Errorf("closed pipe not recognized: %v", err)
		}
	}
	if isConnectionClosed(errors.New("invalid tool arguments")) {
		t.Fatal("application error classified as a closed connection")
	}
}

func TestManagerConnectBackoff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dials := 0
	now := time.Unix(0, 0)
	m, err := NewManager([]ServerConfig{{Name: "s", Transport: TransportStdio, Command: "unused"}}, Options{
		Dial: func(context.Context, ServerConfig) (*sdk.ClientSession, error) {
			dials++
			return nil, errors.New("no server")
		},
		Now:     func() time.Time { return now },
		Backoff: func(int) time.Duration { return time.Minute },
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	if _, err := m.Tools(ctx); err != nil {
		t.Fatalf("Tools: %v", err)
	}
	if _, err := m.Tools(ctx); err != nil {
		t.Fatalf("Tools: %v", err)
	}
	if dials != 1 {
		t.Errorf("dials = %d; want the second attempt held by backoff", dials)
	}
	if !hasWarning(m, "restart backoff") {
		t.Errorf("warnings = %v; want a backoff warning", m.Warnings())
	}
}

func TestManagerNoServers(t *testing.T) {
	t.Parallel()
	m, err := NewManager(nil, Options{})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	got, err := m.Tools(context.Background())
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("tools = %v", toolNames(got))
	}
}

func toolNames(tools []agentapi.Tool) []string {
	out := make([]string, len(tools))
	for i, t := range tools {
		out[i] = t.Name()
	}
	return out
}

func hasWarning(m *Manager, substr string) bool {
	for _, w := range m.Warnings() {
		if strings.Contains(w, substr) {
			return true
		}
	}
	return false
}

func TestManagerWarnsOnSchemaReferences(t *testing.T) {
	t.Parallel()
	schema := map[string]any{
		"type":       "object",
		"properties": map[string]any{"value": map[string]any{"$ref": "#/$defs/value"}},
		"$defs":      map[string]any{"value": map[string]any{"type": "string"}},
	}
	m, _ := testManager(t, []fakeTool{{
		name: "ref", description: "Uses a reference.", schema: schema,
		handler: func(context.Context, json.RawMessage) (*sdk.CallToolResult, error) { return textResult("ok"), nil },
	}}, ServerConfig{}, Options{})
	got, err := m.Tools(context.Background())
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("tools = %v; want the schema passed through", toolNames(got))
	}
	if !hasWarning(m, "$ref or $defs") {
		t.Errorf("warnings = %v; want the reference warning", m.Warnings())
	}
}

func TestManagerConnectTimeout(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, err := NewManager([]ServerConfig{{Name: "slow", Transport: TransportStdio, Command: "unused"}}, Options{
		ConnectTimeout: 20 * time.Millisecond,
		Dial: func(ctx context.Context, _ ServerConfig) (*sdk.ClientSession, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	start := time.Now()
	got, err := m.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("tools = %v; want none from a hung server", toolNames(got))
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("Tools took %s; want the connect timeout to bound it", elapsed)
	}
	if !hasWarning(m, "unavailable") {
		t.Errorf("warnings = %v; want the unavailable warning", m.Warnings())
	}
}

func TestManagerLegacyServer(t *testing.T) {
	t.Parallel()
	// A server that speaks only the 2024-11-05 revision exercises the
	// SDK's initialize fallback; hint must not implement that handshake
	// itself, but it must still list and call the server's tools.
	ctx := context.Background()
	legacy := sdk.NewServer(
		&sdk.Implementation{Name: "legacy", Version: "v0"},
		&sdk.ServerOptions{SupportedProtocolVersions: []string{"2024-11-05"}},
	)
	tool := echoTool()
	legacy.AddTool(&sdk.Tool{Name: tool.name, Description: tool.description, InputSchema: tool.schema},
		func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return tool.handler(ctx, req.Params.Arguments)
		})
	d := newMemoryDial(legacy)
	m, err := NewManager([]ServerConfig{{Name: "old", Transport: TransportStdio, Command: "unused"}}, Options{Dial: d.dial})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	tools, err := m.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}
	if len(tools) != 1 || tools[0].Name() != "old.echo" {
		t.Fatalf("tools = %v", toolNames(tools))
	}
	res, err := tools[0].Run(ctx, "call-1", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.IsError || res.Text() != `{}` {
		t.Errorf("result = %+v", res)
	}
}

func TestSchemaBudgetReservesProviderAlias(t *testing.T) {
	for _, name := range []string{"echo", strings.Repeat("x", 75)} {
		t.Run(name, func(t *testing.T) {
			remote := echoTool()
			remote.name = name
			m, _ := testManager(t, []fakeTool{remote}, ServerConfig{}, Options{})
			tools, err := m.Tools(context.Background())
			if err != nil || len(tools) != 1 {
				t.Fatalf("tools = %v, error = %v", tools, err)
			}
			schema := agentapi.SchemaOf(tools[0])
			original, err := json.Marshal(schema)
			if err != nil {
				t.Fatal(err)
			}
			schema.Name = toolname.ProviderAlias(schema.Name)
			provider, err := json.Marshal(schema)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := schemaSize(tools[0]), max(len(original), len(provider)); got != want {
				t.Errorf("budget = %d, want larger wire schema size %d", got, want)
			}
		})
	}
}

func TestManagerBudgetAtDefaultAliasBoundary(t *testing.T) {
	ctx := context.Background()
	remote := echoTool()
	m, _ := testManager(t, []fakeTool{remote}, ServerConfig{}, Options{})
	tools, err := m.Tools(ctx)
	if err != nil || len(tools) != 1 {
		t.Fatalf("tools = %v, error = %v", tools, err)
	}
	schema := agentapi.SchemaOf(tools[0])
	schema.Name = toolname.ProviderAlias(schema.Name)
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	// The description contains plain ASCII, so each byte increases the JSON size by one.
	descriptionSize := len(remote.description) + DefaultPerServerBudget - len(raw)
	for _, tt := range []struct {
		name  string
		extra int
		want  int
	}{
		{name: "fits exactly", want: 1},
		{name: "one byte over", extra: 1, want: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			candidate := remote
			candidate.description = strings.Repeat("d", descriptionSize+tt.extra)
			manager, _ := testManager(t, []fakeTool{candidate}, ServerConfig{}, Options{})
			got, err := manager.Tools(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != tt.want {
				t.Fatalf("tools = %d, want %d; warnings: %v", len(got), tt.want, manager.Warnings())
			}
		})
	}
}
