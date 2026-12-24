package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync/atomic"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mrYush/hint/internal/agent"
	"github.com/mrYush/hint/internal/config"
	"github.com/mrYush/hint/internal/provider/openai"
	"github.com/mrYush/hint/internal/provider/router"
	"github.com/mrYush/hint/internal/session"
	"github.com/mrYush/hint/internal/toolname"
	"github.com/mrYush/hint/pkg/agentapi"
)

type recordingAuthorizer struct{ seen atomic.Int32 }

func (a *recordingAuthorizer) Review(_ context.Context, call agentapi.ToolCall, tool agentapi.Tool) (agentapi.PermissionRequest, bool) {
	if call.Name == "fake.jira.search" && tool.Class() == agentapi.ClassWrite {
		a.seen.Add(1)
	}
	return agentapi.PermissionRequest{}, false
}

func (*recordingAuthorizer) Authorize(context.Context, agentapi.PermissionRequest) (bool, error) {
	return false, nil
}

func TestStrictProviderMCPRoundTripAndResumedHistory(t *testing.T) {
	var called atomic.Int32
	target := fakeTool{name: "jira.search", schema: objectSchema(), handler: func(_ context.Context, args json.RawMessage) (*sdk.CallToolResult, error) {
		if string(args) != `{}` {
			t.Errorf("arguments = %s", args)
		}
		called.Add(1)
		return textResult("found"), nil
	}}
	ignored := fakeTool{name: "ignored", schema: objectSchema(), handler: func(context.Context, json.RawMessage) (*sdk.CallToolResult, error) {
		t.Error("filtered tool called")
		return textResult("unexpected"), nil
	}}
	manager, _ := testManager(t, []fakeTool{target, ignored}, ServerConfig{Permission: agentapi.ClassWrite, Tools: ToolFilter{Allow: []string{"jira.search"}}}, Options{})
	tools, err := manager.Tools(context.Background())
	if err != nil || len(tools) != 1 {
		t.Fatalf("tools: %v, %v", tools, err)
	}

	valid := regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	var requests atomic.Int32
	expected := toolname.ProviderAlias("fake.jira.search")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
			Messages []struct {
				Role       string `json:"role"`
				ToolCallID string `json:"tool_call_id"`
				ToolCalls  []struct {
					ID       string `json:"id"`
					Function struct {
						Name string `json:"name"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode: %v", err)
			w.WriteHeader(400)
			return
		}
		if len(req.Tools) != 1 || !valid.MatchString(req.Tools[0].Function.Name) {
			t.Errorf("invalid tool names: %+v", req.Tools)
			w.WriteHeader(400)
			return
		}
		name := req.Tools[0].Function.Name
		if name != expected {
			t.Errorf("unstable alias %q", name)
		}
		n := requests.Add(1)
		calls, results := map[string]int{}, map[string]int{}
		for _, message := range req.Messages {
			for _, call := range message.ToolCalls {
				if call.Function.Name != name {
					t.Errorf("history name %q differs from schema %q", call.Function.Name, name)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				calls[call.ID]++
			}
			if message.Role == "tool" {
				results[message.ToolCallID]++
			}
		}
		if calls["old"] != 1 || results["old"] != 1 {
			t.Error("lost original tool call or result")
		}
		if n == 1 {
			// Split the alias across SSE frames to exercise name assembly before lookup.
			mid := len(name) / 2
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"new","function":{"name":%q}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":%q,"arguments":"{}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]

`, name[:mid], name[mid:])
			return
		}
		if calls["new"] != 1 || results["new"] != 1 {
			t.Error("lost new tool call or result")
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	var attempts atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		http.Error(w, "missing model", http.StatusNotFound)
	}))
	defer primary.Close()
	p := openai.New(config.Profile{Name: "primary", BaseURL: primary.URL, Model: "test"})
	fallback := openai.New(config.Profile{Name: "fallback", BaseURL: server.URL, Model: "test"})
	auth := &recordingAuthorizer{}
	a := agent.New(router.New(p, router.WithFallback(fallback)), agent.WithTools(tools...), agent.WithAuthorizer(auth))
	store := session.NewStore(t.TempDir())
	journal, err := store.Create(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range []agentapi.Message{
		{Role: agentapi.RoleUser, Content: []agentapi.ContentPart{agentapi.Text("old question")}},
		{Role: agentapi.RoleAssistant, ToolCalls: []agentapi.ToolCall{{ID: "old", Name: "fake.jira.search", Arguments: json.RawMessage(`{}`)}}},
		{Role: agentapi.RoleTool, ToolCallID: "old", Content: []agentapi.ContentPart{agentapi.Text("old result")}},
		{Role: agentapi.RoleAssistant, Content: []agentapi.ContentPart{agentapi.Text("old answer")}},
	} {
		if err := journal.AppendMessage(message); err != nil {
			t.Fatal(err)
		}
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	resumed, err := store.Open(journal.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := resumed.Close(); err != nil {
			t.Error(err)
		}
	}()
	recorder := session.NewRecorder(resumed, 0)
	if err := recorder.Append(agentapi.UserMessage("new question")); err != nil {
		t.Fatal(err)
	}
	var ended bool
	for event := range a.RunTurn(t.Context(), recorder.Messages()) {
		recorder.Observe(event)
		if event.Err != nil {
			t.Errorf("agent error: %v", event.Err)
		}
		if event.Kind == agentapi.EventTurnEnd {
			ended = event.FinishReason == agentapi.FinishStop
		}
		if event.Call != nil && event.Call.Name != "fake.jira.search" {
			t.Errorf("displayed call = %q", event.Call.Name)
		}
	}
	if err := recorder.Err(); err != nil {
		t.Fatal(err)
	}
	if attempts.Load() == 0 {
		t.Error("primary provider was not attempted")
	}
	var recorded int
	for _, m := range resumed.Messages() {
		for _, call := range m.ToolCalls {
			recorded++
			if call.Name != "fake.jira.search" {
				t.Errorf("alias leaked into journal: %q", call.Name)
			}
		}
	}
	if recorded != 2 {
		t.Errorf("recorded %d calls, want 2", recorded)
	}
	if !ended || requests.Load() != 2 || called.Load() != 1 || auth.seen.Load() != 1 {
		t.Errorf("ended=%v requests=%d calls=%d authorization=%d", ended, requests.Load(), called.Load(), auth.seen.Load())
	}
}
