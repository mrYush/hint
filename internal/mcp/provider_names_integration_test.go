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
	var firstName string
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
		for _, message := range req.Messages {
			for _, call := range message.ToolCalls {
				if !valid.MatchString(call.Function.Name) {
					t.Errorf("invalid historical call %q", call.Function.Name)
					w.WriteHeader(400)
					return
				}
				if call.ID == "old" && call.Function.Name != name {
					t.Errorf("history name %q differs from schema %q", call.Function.Name, name)
				}
			}
		}
		n := requests.Add(1)
		if n == 1 {
			firstName = name
			fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"new\",\"function\":{\"name\":%q,\"arguments\":\"{}\"}}]}}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", name)
			return
		}
		if name != firstName {
			t.Errorf("name changed across requests: %q, %q", firstName, name)
		}
		found := false
		for _, message := range req.Messages {
			if message.Role == "tool" && message.ToolCallID == "new" {
				found = true
			}
		}
		if !found {
			t.Error("new tool result absent from replay")
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "missing model", http.StatusNotFound) }))
	defer primary.Close()
	p := openai.New(config.Profile{Name: "primary", BaseURL: primary.URL, Model: "test"})
	fallback := openai.New(config.Profile{Name: "fallback", BaseURL: server.URL, Model: "test"})
	auth := &recordingAuthorizer{}
	a := agent.New(router.New(p, router.WithFallback(fallback)), agent.WithTools(tools...), agent.WithAuthorizer(auth))
	history := []agentapi.Message{
		{Role: agentapi.RoleUser, Content: []agentapi.ContentPart{agentapi.Text("old question")}},
		{Role: agentapi.RoleAssistant, ToolCalls: []agentapi.ToolCall{{ID: "old", Name: "fake.jira.search", Arguments: json.RawMessage(`{}`)}}},
		{Role: agentapi.RoleTool, ToolCallID: "old", Content: []agentapi.ContentPart{agentapi.Text("old result")}},
		{Role: agentapi.RoleUser, Content: []agentapi.ContentPart{agentapi.Text("new question")}},
	}
	var ended bool
	for event := range a.RunTurn(context.Background(), history) {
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
	if !ended || requests.Load() != 2 || called.Load() != 1 || auth.seen.Load() != 1 {
		t.Errorf("ended=%v requests=%d calls=%d authorization=%d", ended, requests.Load(), called.Load(), auth.seen.Load())
	}
}
