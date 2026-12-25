package openai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mrYush/hint/internal/config"
	"github.com/mrYush/hint/internal/toolname"
	"github.com/mrYush/hint/pkg/agentapi"
)

var providerToolName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func TestToolNames(t *testing.T) {
	originals := []string{"a.b_c", "a_b.c", "a.B", "a.b", "read_file", strings.Repeat("x", 128)}
	req := agentapi.ChatRequest{}
	for _, name := range originals {
		req.Tools = append(req.Tools, agentapi.ToolSchema{Name: name})
	}
	req.Messages = []agentapi.Message{{Role: agentapi.RoleAssistant, ToolCalls: []agentapi.ToolCall{
		{ID: "old", Name: "removed.tool", Arguments: json.RawMessage(`{}`)},
		{ID: "again", Name: originals[0], Arguments: json.RawMessage(`{}`)},
	}}}
	wire, err := convertRequest("test", testProfile("https://gateway.example"), req)
	if err != nil {
		t.Fatal(err)
	}
	reverse, err := wire.mapToolNames()
	if err != nil {
		t.Fatal(err)
	}
	for i, original := range originals {
		alias := wire.Tools[i].Function.Name
		if !providerToolName.MatchString(alias) || reverse[alias] != original || req.Tools[i].Name != original {
			t.Fatalf("invalid mapping for %q: %q", original, alias)
		}
	}
	calls := wire.Messages[0].ToolCalls
	if calls[0].Function.Name != toolname.ProviderAlias("removed.tool") || calls[1].Function.Name != wire.Tools[0].Function.Name {
		t.Fatal("historical calls did not follow the provider naming contract")
	}
	if req.Messages[0].ToolCalls[0].Name != "removed.tool" || req.Messages[0].ToolCalls[1].Name != originals[0] {
		t.Fatal("conversion modified the caller's history")
	}
}

func TestToolNameCollisionFailsBeforeSending(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer server.Close()
	req := agentapi.ChatRequest{
		Messages: []agentapi.Message{agentapi.UserMessage("hi")},
		Tools:    []agentapi.ToolSchema{{Name: "demo.tool", InputSchema: json.RawMessage(`{}`)}},
	}
	alias := toolname.ProviderAlias("demo.tool")
	client := New(config.Profile{Name: "test", BaseURL: server.URL, Model: "test"})
	for _, history := range []bool{false, true} {
		candidate := req
		if history {
			candidate.Messages = append(candidate.Messages, agentapi.Message{
				Role:      agentapi.RoleAssistant,
				ToolCalls: []agentapi.ToolCall{{ID: "old", Name: alias, Arguments: json.RawMessage(`{}`)}},
			})
		} else {
			candidate.Tools = append(candidate.Tools, agentapi.ToolSchema{Name: alias, InputSchema: json.RawMessage(`{}`)})
		}
		_, err := client.Stream(t.Context(), candidate)
		if err == nil || agentapi.KindOf(err) != agentapi.ErrInvalidRequest || !strings.Contains(err.Error(), "same provider name") || !strings.Contains(err.Error(), "demo.tool") {
			t.Fatalf("history=%v collision error: %v", history, err)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("collision reached provider")
	}
}
