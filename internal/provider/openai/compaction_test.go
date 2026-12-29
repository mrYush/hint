package openai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mrYush/hint/internal/agent"
	"github.com/mrYush/hint/internal/provider/router"
	"github.com/mrYush/hint/pkg/agentapi"
)

func TestOverflowRequiresConfirmedSummaryAndSmallerRetry(t *testing.T) {
	const text = `data: {"choices":[{"delta":{"content":"keep invoice 712"}}]}` + "\n\n"
	const stop = `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\n"
	const done = "data: [DONE]\n\n"
	for _, tc := range []struct {
		name, summary string
		complete      bool
	}{
		{"EOF after text", text, false},
		{"EOF after finish", text + stop, false},
		{"missing finish", text + done, false},
		{"malformed frame", text + "data: {\n\n" + stop + done, false},
		{"unknown finish", text + strings.Replace(stop, "stop", "unknown", 1) + done, false},
		{"confirmed", text + stop + done, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			var originalBytes atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				var req wireRequest
				if err := json.Unmarshal(body, &req); err != nil {
					t.Error(err)
					return
				}
				if bytes.Contains(body, []byte("require_complete")) || bytes.Contains(body, []byte("private trace")) {
					t.Error("local request policy or optional thinking reached the wire")
				}
				switch calls.Add(1) {
				case 1:
					originalBytes.Store(int64(len(body)))
					http.Error(w, `{"error":{"message":"maximum context length exceeded"}}`, http.StatusBadRequest)
				case 2:
					if len(req.Messages) == 0 || req.Messages[0].Role != "system" {
						t.Error("expected a summary call before the single retry")
					}
					fmt.Fprint(w, tc.summary)
				case 3:
					if !tc.complete || int64(len(body)) >= originalBytes.Load() || len(req.Messages) != 2 ||
						req.Messages[0].Content == nil || *req.Messages[0].Content != "keep invoice 712" ||
						req.Messages[1].Content == nil || *req.Messages[1].Content != "verify" {
						t.Error("retry must retain the task and reduce the provider-visible history")
					}
					// Ordinary chat still tolerates a text response ending at EOF.
					fmt.Fprint(w, text)
				default:
					t.Error("unexpected extra request")
				}
			}))
			defer srv.Close()
			client := New(testProfile(srv.URL), WithHTTPClient(srv.Client()))
			a := agent.New(router.New(client))
			history := []agentapi.Message{agentapi.UserMessage(strings.Repeat("invoice 712 ", 100)),
				agentapi.AssistantMessage("saved"), agentapi.UserMessage("verify")}
			history[1].Content = append(history[1].Content, agentapi.Thinking("private trace"))
			var checkpoints int
			var finish agentapi.FinishReason
			for ev := range a.RunTurn(t.Context(), history) {
				if ev.Kind == agentapi.EventCompaction {
					checkpoints++
				}
				if ev.Kind == agentapi.EventTurnEnd {
					finish = ev.FinishReason
				}
			}
			if tc.complete {
				if checkpoints != 1 || calls.Load() != 3 || finish != agentapi.FinishStop {
					t.Fatalf("confirmed summary: checkpoints=%d calls=%d finish=%s", checkpoints, calls.Load(), finish)
				}
			} else if checkpoints != 0 || calls.Load() != 2 || finish != agentapi.FinishError {
				t.Fatalf("unconfirmed summary: checkpoints=%d calls=%d finish=%s", checkpoints, calls.Load(), finish)
			}
		})
	}
}

func TestSummaryOutputLimitFallsBackToLocalTruncation(t *testing.T) {
	const done = "data: [DONE]\n\n"
	for _, tc := range []struct {
		name, reason, ending string
		recoverable          bool
	}{
		{"length", "length", done, true},
		{"max tokens", "max_tokens", done, true},
		{"missing terminator", "length", "", false},
		{"malformed", "length", "data: {\n\n" + done, false},
		{"filtered", "content_filter", done, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req wireRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				switch calls.Add(1) {
				case 1:
					http.Error(w, `{"error":{"message":"maximum context length exceeded"}}`, http.StatusBadRequest)
				case 2:
					if len(req.Tools) != 0 || len(req.Messages) == 0 || req.Messages[0].Role != "system" {
						t.Error("expected a summary request")
					}
					fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":"partial"},"finish_reason":%q}]}`+"\n\n%s", tc.reason, tc.ending)
				case 3:
					if len(req.Messages) != 5 || req.Messages[2].Content == nil ||
						!strings.Contains(*req.Messages[2].Content, "output truncated") {
						t.Error("retry lost the original exchange or failed to clip the old result")
					}
					fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`+"\n\n"+done)
				default:
					t.Error("unexpected extra request")
				}
			}))
			defer srv.Close()
			a := agent.New(router.New(New(testProfile(srv.URL))), agent.WithTools(probeTool{}))
			history := []agentapi.Message{agentapi.UserMessage("help"),
				{Role: agentapi.RoleAssistant, ToolCalls: []agentapi.ToolCall{{ID: "a", Name: "probe", Arguments: json.RawMessage("{}")}}},
				agentapi.TextResult("a", "probe", strings.Repeat("x", 8192)).Message(),
				agentapi.AssistantMessage("saved"), agentapi.UserMessage("follow up")}
			var finish agentapi.FinishReason
			var checkpoints int
			for ev := range a.RunTurn(t.Context(), history) {
				if ev.Kind == agentapi.EventCompaction {
					checkpoints++
					if ev.Compaction.Summary != "" || ev.Compaction.MessagesReplaced != 0 {
						t.Error("accepted a partial summary")
					}
				}
				if ev.Kind == agentapi.EventTurnEnd {
					finish = ev.FinishReason
				}
			}
			if tc.recoverable {
				if calls.Load() != 3 || checkpoints != 1 || finish != agentapi.FinishStop {
					t.Fatalf("local recovery: calls=%d checkpoints=%d finish=%s", calls.Load(), checkpoints, finish)
				}
			} else if calls.Load() != 2 || checkpoints != 0 || finish != agentapi.FinishError {
				t.Fatalf("unsafe recovery: calls=%d checkpoints=%d finish=%s", calls.Load(), checkpoints, finish)
			}
		})
	}
}

func TestCompactionCountsReasoningOnRespondingRoute(t *testing.T) {
	for _, tc := range []struct {
		name      string
		replay    bool
		plainOnly bool
		input     int
		trace     string
	}{
		{"plain primary with hidden reasoning", false, false, 3000, ""},
		{"plain primary with optional trace", false, false, 3000, strings.Repeat("trace ", 300)},
		{"replay primary with measured output", true, false, 3000, "trace"},
		{"plain route already above reserve", false, true, 3250, strings.Repeat("trace ", 300)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					if tc.trace != "" {
						fmt.Fprintf(w, `data: {"choices":[{"delta":{"reasoning_content":%q}}]}`+"\n\n", tc.trace)
					}
					fmt.Fprintf(w, probeFrame+"\n\n", 1)
					fmt.Fprintf(w, `data: {"choices":[],"usage":{"prompt_tokens":%d,"completion_tokens":600,"completion_tokens_details":{"reasoning_tokens":575}}}`+"\n\ndata: [DONE]\n\n", tc.input)
					return
				}
				var req wireRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				if len(req.Messages) != 3 || req.Messages[1].ReasoningContent != nil || req.Messages[2].ToolCallID != "call_1" {
					t.Error("expected a plain continuation with only the visible call and result")
				}
				fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
			}))
			defer srv.Close()
			primary, fallback := testProfile("https://gateway.example"), testProfile("https://alternate.example")
			primary.DeepSeekReplay = tc.replay
			fallback.Name, fallback.DeepSeekReplay = "alternate", !tc.replay
			p, f := New(primary), New(fallback)
			p.url, f.url = srv.URL, srv.URL
			l := agent.DefaultLimits()
			l.PreserveToolReasoning, l.MaxContextTokens = !tc.plainOnly, 4000
			r := router.New(p)
			if !tc.plainOnly {
				r = router.New(p, router.WithFallback(f))
			}
			a := agent.New(r, agent.WithLimits(l), agent.WithTools(probeTool{}))
			var finish agentapi.FinishReason
			var usage agentapi.Usage
			var failure *agentapi.Error
			for ev := range a.RunTurn(t.Context(), []agentapi.Message{agentapi.UserMessage(strings.Repeat("data ", 2100))}) {
				if ev.Kind == agentapi.EventUsage {
					usage = *ev.Usage
				}
				if ev.Kind == agentapi.EventError {
					failure = ev.Err
				}
				if ev.Kind == agentapi.EventTurnEnd {
					finish = ev.FinishReason
				}
			}
			if usage.Total() != int64(tc.input+600) || usage.ReasoningTokens != 575 {
				t.Fatalf("lost billed tokens: %+v", usage)
			}
			if tc.replay || tc.input > 3200 {
				if calls.Load() != 1 || finish != agentapi.FinishError || failure == nil || failure.Kind != agentapi.ErrContextOverflow {
					t.Fatalf("missed replay cost: calls=%d finish=%s error=%v", calls.Load(), finish, failure)
				}
			} else if calls.Load() != 2 || finish != agentapi.FinishStop || failure != nil {
				t.Fatalf("charged optional reasoning: calls=%d finish=%s error=%v", calls.Load(), finish, failure)
			}
		})
	}
}

func TestResumedToolRouteSizesOptionalReasoning(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req wireRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if len(req.Messages) != 3 || req.Messages[1].ReasoningContent != nil {
			t.Error("expected a plain continuation")
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	primary := New(testProfile(srv.URL))
	fp := testProfile(srv.URL)
	fp.Name, fp.DeepSeekReplay = "alternate", true
	fallback := New(fp)
	l := agent.DefaultLimits()
	l.MaxContextTokens, l.PreserveToolReasoning = 4000, true
	a := agent.New(router.New(primary, router.WithFallback(fallback)), agent.WithLimits(l), agent.WithTools(probeTool{}))
	for _, tc := range []struct {
		name, origin string
		want         agentapi.FinishReason
		requests     int32
	}{
		{"primary", reasoningOrigin(primary.profile), agentapi.FinishStop, 1},
		{"fallback", fallback.ReplayOrigin(), agentapi.FinishError, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := calls.Load()
			msg := agentapi.AssistantMessage("ok")
			msg.ReplayProfile, msg.ReasoningOrigin = primary.Name(), tc.origin
			msg.Content = append(msg.Content, agentapi.Thinking(strings.Repeat("trace ", 2300)))
			history := []agentapi.Message{agentapi.UserMessage("first"), msg, agentapi.UserMessage("continue")}
			var finish agentapi.FinishReason
			for ev := range a.RunTurn(t.Context(), history) {
				if ev.Kind == agentapi.EventCompaction {
					t.Error("unexpected checkpoint")
				}
				if ev.Kind == agentapi.EventError && ev.Err.Kind != agentapi.ErrContextOverflow {
					t.Error(ev.Err)
				}
				if ev.Kind == agentapi.EventTurnEnd {
					finish = ev.FinishReason
				}
			}
			if finish != tc.want || calls.Load()-before != tc.requests {
				t.Fatalf("finish=%s total requests=%d", finish, calls.Load())
			}
		})
	}
}
