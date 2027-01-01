package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mrYush/hint/internal/agent"
	"github.com/mrYush/hint/internal/provider/router"
	"github.com/mrYush/hint/pkg/agentapi"
)

const completedReply = "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"

func TestSummaryChecksFallbackBudget(t *testing.T) {
	for _, tc := range []struct {
		name         string
		window       int
		wantFallback int32
		wantFinish   agentapi.FinishReason
	}{
		{"smaller fallback requires local clipping", 4000, 1, agentapi.FinishStop},
		{"larger fallback accepts the summary", 16000, 2, agentapi.FinishStop},
	} {
		t.Run(tc.name, func(t *testing.T) {
			primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "model unavailable", http.StatusNotFound)
			}))
			defer primary.Close()
			var calls atomic.Int32
			fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var req wireRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				if tc.window == 4000 && (len(req.Messages) < 3 || req.Messages[2].Content == nil || !strings.Contains(*req.Messages[2].Content, "output truncated")) {
					t.Error("small fallback received history before local clipping")
				}
				fmt.Fprint(w, completedReply)
			}))
			defer fallback.Close()
			fp := testProfile(fallback.URL)
			fp.Name, fp.ContextWindow = "secondary", tc.window
			l := agent.DefaultLimits()
			l.MaxContextTokens = 16000
			a := agent.New(router.New(New(testProfile(primary.URL)), router.WithFallback(New(fp))), agent.WithLimits(l))
			msg := agentapi.Message{Role: agentapi.RoleAssistant, ToolCalls: []agentapi.ToolCall{{ID: "old", Name: "probe", Arguments: json.RawMessage("{}")}}}
			history := []agentapi.Message{agentapi.UserMessage("first"), msg, agentapi.TextResult("old", "probe", strings.Repeat("x", 46000)).Message(), agentapi.UserMessage(strings.Repeat("y", 6000))}
			var finish agentapi.FinishReason
			for ev := range a.RunTurn(t.Context(), history) {
				if ev.Kind == agentapi.EventTurnEnd {
					finish = ev.FinishReason
				}
				if ev.Kind == agentapi.EventError {
					t.Error(ev.Err)
				}
			}
			if calls.Load() != tc.wantFallback || finish != tc.wantFinish {
				t.Fatalf("calls=%d finish=%s", calls.Load(), finish)
			}
		})
	}
}

type sizedProbe struct {
	probeTool
	bytes int
}

func (p sizedProbe) Run(_ context.Context, id string, _ json.RawMessage) (agentapi.ToolResult, error) {
	return agentapi.TextResult(id, "probe", strings.Repeat("x", p.bytes)), nil
}

func TestPrimaryDiscardsPlainFallbackUsageAfterToolCall(t *testing.T) {
	for _, tc := range []struct {
		name                             string
		inputBytes, receipt, outputBytes int
		primaryCalls                     int32
		finish                           agentapi.FinishReason
	}{
		{"high fallback receipt", 9000, 3500, 2, 2, agentapi.FinishStop},
		{"low fallback receipt", 11200, 1800, 3200, 1, agentapi.FinishError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if calls.Add(1) == 1 {
					http.Error(w, "model unavailable", http.StatusNotFound)
					return
				}
				fmt.Fprint(w, completedReply)
			}))
			defer primary.Close()
			fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprintf(w, probeFrame+"\n\n", 1)
				fmt.Fprintf(w, `data: {"choices":[],"usage":{"prompt_tokens":%d,"completion_tokens":10}}`+"\n\ndata: [DONE]\n\n", tc.receipt)
			}))
			defer fallback.Close()
			fp := testProfile(fallback.URL)
			fp.Name, fp.ContextWindow = "secondary", 16000
			l := agent.DefaultLimits()
			l.MaxContextTokens = 4000
			a := agent.New(router.New(New(testProfile(primary.URL)), router.WithFallback(New(fp))), agent.WithLimits(l), agent.WithTools(sizedProbe{bytes: tc.outputBytes}))
			var finish agentapi.FinishReason
			var input int64
			for ev := range a.RunTurn(t.Context(), []agentapi.Message{agentapi.UserMessage(strings.Repeat("x", tc.inputBytes))}) {
				switch ev.Kind {
				case agentapi.EventUsage:
					input = ev.Usage.InputTokens
				case agentapi.EventTurnEnd:
					finish = ev.FinishReason
				case agentapi.EventError:
					if tc.finish != agentapi.FinishError || ev.Err.Kind != agentapi.ErrContextOverflow {
						t.Error(ev.Err)
					}
				}
			}
			if calls.Load() != tc.primaryCalls || finish != tc.finish || input != int64(tc.receipt) {
				t.Fatalf("primary calls=%d finish=%s billed input=%d", calls.Load(), finish, input)
			}
		})
	}
}

func TestRepeatFailoverUsesFallbackPromptReceipt(t *testing.T) {
	const repeatedOutput = "repeat line\n"
	for _, tc := range []struct {
		name                                string
		primaryWindow, promptBytes, receipt int
		oldOutput                           string
		primaryCalls, fallbackCalls         int32
		wantFinish                          agentapi.FinishReason
	}{
		{"measured prefix exceeds reserve with new result", 16000, 7200, 3100, "", 2, 1, agentapi.FinishError},
		{"measured prefix fits with new result", 16000, 11600, 1800, "", 2, 2, agentapi.FinishStop},
		{"retry after reducing measured prefix", 16000, 2800, 3100, strings.Repeat(repeatedOutput, 500), 3, 2, agentapi.FinishStop},
		{"primary reduces prefix before failover", 3300, 2800, 3100, strings.Repeat(repeatedOutput, 500), 2, 2, agentapi.FinishStop},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var primaryCalls atomic.Int32
			primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				primaryCalls.Add(1)
				http.Error(w, "unavailable", http.StatusNotFound)
			}))
			defer primary.Close()
			var calls atomic.Int32
			fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					fmt.Fprintf(w, probeFrame+"\n\n", 1)
					fmt.Fprintf(w, `data: {"choices":[],"usage":{"prompt_tokens":%d,"completion_tokens":10}}`+"\n\ndata: [DONE]\n\n", tc.receipt)
					return
				}
				if tc.oldOutput != "" {
					var req wireRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Error(err)
					} else if len(req.Messages) < 3 || req.Messages[2].Content == nil || !strings.Contains(*req.Messages[2].Content, "previous line repeated") {
						t.Error("fallback retry did not fold old tool output")
					}
				}
				fmt.Fprint(w, completedReply)
			}))
			defer fallback.Close()
			fp := testProfile(fallback.URL)
			fp.Name, fp.ContextWindow = "secondary", 4000
			l := agent.DefaultLimits()
			l.MaxContextTokens = tc.primaryWindow
			a := agent.New(router.New(New(testProfile(primary.URL)), router.WithFallback(New(fp))), agent.WithLimits(l), agent.WithTools(sizedProbe{bytes: 2000}))
			var history []agentapi.Message
			if tc.oldOutput != "" {
				call := agentapi.Message{Role: agentapi.RoleAssistant, ToolCalls: []agentapi.ToolCall{{ID: "old", Name: "probe", Arguments: json.RawMessage("{}")}}}
				history = append(history, agentapi.UserMessage("first"), call, agentapi.TextResult("old", "probe", tc.oldOutput).Message())
			}
			history = append(history, agentapi.UserMessage(strings.Repeat("x", tc.promptBytes)))
			var finish agentapi.FinishReason
			var checkpoints int
			for ev := range a.RunTurn(t.Context(), history) {
				switch ev.Kind {
				case agentapi.EventCompaction:
					checkpoints++
				case agentapi.EventTurnEnd:
					finish = ev.FinishReason
				case agentapi.EventError:
					if tc.wantFinish != agentapi.FinishError || ev.Err.Kind != agentapi.ErrContextOverflow {
						t.Error(ev.Err)
					}
				}
			}
			if primaryCalls.Load() != tc.primaryCalls || calls.Load() != tc.fallbackCalls || finish != tc.wantFinish || (checkpoints > 0) != (tc.oldOutput != "") {
				t.Fatalf("primary calls=%d fallback calls=%d finish=%s checkpoints=%d", primaryCalls.Load(), calls.Load(), finish, checkpoints)
			}
		})
	}
}
