package openai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mrYush/hint/internal/config"
	"github.com/mrYush/hint/pkg/agentapi"
)

var providerToolName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func TestToolNames(t *testing.T) {
	req := agentapi.ChatRequest{Tools: []agentapi.ToolSchema{{Name: "a.b_c"}, {Name: "a_b.c"}, {Name: strings.Repeat("a", 128)}, {Name: "read_file"}}, Messages: []agentapi.Message{{ToolCalls: []agentapi.ToolCall{{Name: "old.tool"}}}}}
	names, err := makeToolNames(req)
	if err != nil {
		t.Fatal(err)
	}
	again, err := makeToolNames(req)
	if err != nil {
		t.Fatal(err)
	}
	for original, wire := range names.forward {
		if !providerToolName.MatchString(wire) || names.reverse[wire] != original || again.forward[original] != wire {
			t.Fatalf("invalid mapping %q -> %q", original, wire)
		}
	}
	if names.forward["a.b_c"] == names.forward["a_b.c"] {
		t.Fatal("names collide")
	}
	if names.forward["read_file"] != "read_file" {
		t.Fatal("valid name changed")
	}
	req.Tools = append(req.Tools, agentapi.ToolSchema{Name: names.forward["a.b_c"]})
	if _, err := makeToolNames(req); err == nil {
		t.Fatal("expected collision error")
	}
}

func TestToolNamesLengthBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name      string
		unchanged bool
	}{
		{"A_z-09", true},
		{strings.Repeat("a", 64), true},
		{strings.Repeat("a", 65), false},
		{"a.b", false},
		{"a b", false},
		{"a.B", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := agentapi.ChatRequest{Tools: []agentapi.ToolSchema{{Name: tt.name}}}
			names, err := makeToolNames(req)
			if err != nil {
				t.Fatal(err)
			}
			got := names.forward[tt.name]
			if (got == tt.name) != tt.unchanged || !providerToolName.MatchString(got) || names.reverse[got] != tt.name {
				t.Fatalf("mapping %q -> %q", tt.name, got)
			}
		})
	}
	names, err := makeToolNames(agentapi.ChatRequest{Tools: []agentapi.ToolSchema{{Name: "a.b"}, {Name: "a.B"}}})
	if err != nil {
		t.Fatal(err)
	}
	if names.forward["a.b"] == names.forward["a.B"] {
		t.Fatal("case-distinct names collide")
	}
}

func TestHistoricalToolNameCollisionFails(t *testing.T) {
	original := agentapi.ChatRequest{Tools: []agentapi.ToolSchema{{Name: "server.tool"}}}
	names, err := makeToolNames(original)
	if err != nil {
		t.Fatal(err)
	}
	original.Messages = []agentapi.Message{{ToolCalls: []agentapi.ToolCall{{Name: names.forward["server.tool"]}}}}
	if _, err := makeToolNames(original); err == nil || !strings.Contains(err.Error(), "same provider name") {
		t.Fatalf("historical collision: %v", err)
	}
}

func TestToolNameCollisionFailsBeforeSending(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer server.Close()
	req := agentapi.ChatRequest{Messages: []agentapi.Message{{Role: agentapi.RoleUser, Content: []agentapi.ContentPart{agentapi.Text("hi")}}}, Tools: []agentapi.ToolSchema{{Name: "demo.tool", InputSchema: json.RawMessage(`{}`)}}}
	names, err := makeToolNames(req)
	if err != nil {
		t.Fatal(err)
	}
	req.Tools = append(req.Tools, agentapi.ToolSchema{Name: names.forward["demo.tool"], InputSchema: json.RawMessage(`{}`)})
	client := New(config.Profile{Name: "test", BaseURL: server.URL, Model: "test"})
	_, err = client.Stream(context.Background(), req)
	if err == nil || agentapi.KindOf(err) != agentapi.ErrInvalidRequest || !strings.Contains(err.Error(), "same provider name") {
		t.Fatalf("collision error: %v", err)
	}
	if requests.Load() != 0 {
		t.Fatal("collision reached provider")
	}
}
