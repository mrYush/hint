package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mrYush/hint/internal/agent"
	"github.com/mrYush/hint/internal/provider/router"
	"github.com/mrYush/hint/internal/session"
	"github.com/mrYush/hint/pkg/agentapi"
)

type probeTool struct{}

func (probeTool) Name() string                 { return "probe" }
func (probeTool) Description() string          { return "Return ok." }
func (probeTool) InputSchema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (probeTool) Class() agentapi.ActionClass  { return agentapi.ClassRead }
func (probeTool) Run(_ context.Context, id string, _ json.RawMessage) (agentapi.ToolResult, error) {
	return agentapi.TextResult(id, "probe", "ok"), nil
}

const probeFrame = `data: {"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_%d","type":"function","function":{"name":"probe","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`
const usageFrame = `data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":4,"total_tokens":14,"completion_tokens_details":{"reasoning_tokens":%s}}}`

func TestDeepSeekToolReplay(t *testing.T) {
	for _, tc := range []struct {
		name  string
		prior int
		field string
	}{
		{"first", 0, ""},
		{"explicit empty", 0, `"reasoning_content":""`},
		{"later", 2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := int(requests.Add(1)) - 1
				var req wireRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				if req.Thinking == nil || req.Thinking.Type != "enabled" || len(req.Tools) != 1 || len(req.Messages) != 1+2*n {
					t.Errorf("request %d lost thinking, tools or history", n)
					return
				}
				for i := 0; i < n; i++ {
					m, result := req.Messages[1+2*i], req.Messages[2+2*i]
					want := ""
					if i < tc.prior {
						want = "private-trace"
					}
					if m.Role != "assistant" || m.ReasoningContent == nil || *m.ReasoningContent != want || len(m.ToolCalls) != 1 {
						t.Errorf("request %d lost assistant history at turn %d", n, i)
						continue
					}
					if result.Role != "tool" || result.ToolCallID != m.ToolCalls[0].ID || result.Content == nil || *result.Content != "ok" {
						t.Errorf("request %d corrupted tool turn %d", n, i)
					}
				}
				if n > tc.prior {
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"finished\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
					return
				}
				count := "0"
				if n < tc.prior {
					fmt.Fprint(w, `data: {"choices":[{"delta":{"reasoning":"private-"}}]}`+"\n\n"+`data: {"choices":[{"delta":{"reasoning_content":"trace"}}]}`+"\n\n")
					count = "2"
				} else if tc.field != "" {
					fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{%s}}]}\n\n", tc.field)
				}
				fmt.Fprintf(w, probeFrame+"\n\n"+usageFrame+"\n\ndata: [DONE]\n\n", n+1, count)
			}))
			defer srv.Close()
			var log strings.Builder
			logger := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
			profile := testProfile("https://gateway.example")
			profile.DeepSeekReplay = true
			client := New(profile, WithHTTPClient(srv.Client()), WithSlogLogger(logger))
			client.url = srv.URL
			a := agent.New(client, agent.WithTools(probeTool{}))
			var answer string
			for ev := range a.RunTurn(t.Context(), []agentapi.Message{agentapi.UserMessage("probe")}) {
				if ev.Kind == agentapi.EventError {
					t.Errorf("agent failed after %d requests: %v", requests.Load(), ev.Err)
				}
				if ev.Kind == agentapi.EventTextDelta {
					answer += ev.Text
				}
			}
			if int(requests.Load()) != tc.prior+2 || answer != "finished" {
				t.Errorf("got %d requests, completed=%v", requests.Load(), answer == "finished")
			}
			if strings.Contains(log.String(), "private-trace") {
				t.Error("reasoning reached debug log")
			}
		})
	}
}

func TestToolReplayEvidence(t *testing.T) {
	call := fmt.Sprintf(probeFrame, 1)
	zero := fmt.Sprintf(usageFrame, "0")
	positive := fmt.Sprintf(usageFrame, "3")
	const done = "data: [DONE]"
	for _, tc := range []struct {
		name, fields, usage string
		reject              bool
		want                string
	}{
		{"missing", "", "", true, ""},
		{"missing details", "", `data: {"usage":{}}`, true, ""},
		{"null count", "", fmt.Sprintf(usageFrame, "null"), true, ""},
		{"explicit zero", "", zero, false, ""},
		{"null content", `"reasoning_content":null`, zero, false, ""},
		{"null alias", `"reasoning":null`, zero, false, ""},
		{"empty content", `"reasoning_content":""`, zero, false, ""},
		{"empty alias", `"reasoning":""`, zero, false, ""},
		{"provider empty without usage", `"reasoning_content":""`, "", false, ""},
		{"alias placeholder without usage", `"reasoning":""`, "", true, ""},
		{"null content without usage", `"reasoning_content":null`, "", true, ""},
		{"lost trace", "", positive, true, ""},
		{"lost content", `"reasoning_content":""`, positive, true, ""},
		{"lost alias", `"reasoning":""`, positive, true, ""},
		{"content", `"reasoning_content":"kept"`, positive, false, "kept"},
		{"alias", `"reasoning":"kept"`, positive, false, "kept"},
		{"both", `"reasoning_content":"kept","reasoning":"ignored"`, zero, false, "kept"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &decoder{preserveReasoning: true}
			events := feedAll(d, `data: {"choices":[{"delta":{`+tc.fields+`}}]}`, "", call, "", tc.usage, "", done, "")
			tail, err := d.finalize(len(events) > 0)
			if tc.reject {
				if err == nil || len(tail) != 0 {
					t.Fatal("unreplayable tool call accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			events = append(events, tail...)
			if len(events) < 3 || events[0].Kind != agentapi.ChatThinkingDelta || events[0].Text != tc.want || events[1].Kind != agentapi.ChatToolCall || events[len(events)-1].Kind != agentapi.ChatDone {
				t.Fatal("expected one replay trace before the tool call")
			}
		})
	}
	for name, frames := range map[string][]string{
		"EOF":               {call, zero},
		"missing finish":    {strings.Replace(call, `"finish_reason":"tool_calls"`, `"finish_reason":null`, 1), zero, done},
		"length":            {strings.Replace(call, `"finish_reason":"tool_calls"`, `"finish_reason":"length"`, 1), zero, done},
		"partial arguments": {strings.Replace(call, `"{}"`, `"{"`, 1), zero, done},
		"malformed frame":   {call, "data: {", zero, done},
		"conflicting usage": {call, positive, zero, done},
	} {
		t.Run(name, func(t *testing.T) {
			d := &decoder{preserveReasoning: true}
			for _, frame := range frames {
				feedAll(d, frame, "")
			}
			if tail, err := d.finalize(false); err == nil || len(tail) > 0 {
				t.Fatal("incomplete or contradictory turn released a tool call")
			}
		})
	}
	d := &decoder{}
	feedAll(d, call, "", zero, "", done, "")
	if tail, err := d.finalize(false); err != nil || len(tail) != 3 || tail[0].Kind != agentapi.ChatToolCall {
		t.Fatal("zero usage changed a non-replay stream")
	}
}

func TestDeepSeekToolUsageOrder(t *testing.T) {
	zero := fmt.Sprintf(usageFrame, "0")
	call := fmt.Sprintf(probeFrame, 1)
	together := strings.TrimSuffix(call, "}") + "," + strings.TrimPrefix(zero, `data: {"choices":[],`)
	for _, tc := range []struct {
		name   string
		frames []string
		allow  bool
	}{
		{"before", []string{zero, call}, false},
		{"together", []string{together}, true},
		{"after", []string{call, zero}, true},
		{"before_and_after", []string{zero, call, zero}, true},
		{"contradiction", []string{fmt.Sprintf(usageFrame, "3"), call, zero}, false},
		{"null_final", []string{zero, call, fmt.Sprintf(usageFrame, "null")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &decoder{preserveReasoning: true}
			for _, f := range tc.frames {
				feedAll(d, f, "")
			}
			feedAll(d, "data: [DONE]", "")
			tail, err := d.finalize(false)
			if tc.allow {
				if err != nil || len(tail) != 4 || tail[0].Kind != agentapi.ChatThinkingDelta || tail[1].Kind != agentapi.ChatToolCall {
					t.Errorf("valid replay rejected: %v", err)
				}
			} else if err == nil || len(tail) != 0 {
				t.Error("unsafe tool turn accepted")
			}
		})
	}
}

func TestDeepSeekTextReplayAcrossTurns(t *testing.T) {
	zero := fmt.Sprintf(usageFrame, "0")
	pos := fmt.Sprintf(usageFrame, "3")
	for _, tc := range []struct {
		name, field, before, after, finish string
		allow                              bool
	}{
		{"zero", "", "", zero, "stop", true},
		{"positive_empty", `,"reasoning_content":""`, "", pos, "stop", false},
		{"alias_null", `,"reasoning":null`, "", zero, "stop", true},
		{"unknown", "", "", "", "stop", false},
		{"interim", "", zero, "", "stop", false},
		{"explicit", `,"reasoning_content":""`, "", "", "stop", true},
		{"length", "", "", zero, "length", false},
		{"end_turn", "", "", zero, "end_turn", true},
		{"positive_then_zero", `,"reasoning_content":""`, pos, zero, "stop", false},
		{"unknown_finish", "", "", zero, "unrecognized", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var n atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if n.Add(1) == 1 {
					fmt.Fprintf(w, "%s\n\n"+`data: {"choices":[{"delta":{"content":"first"%s},"finish_reason":"%s"}]}`+"\n\n%s\n\ndata: [DONE]\n\n", tc.before, tc.field, tc.finish, tc.after)
					return
				}
				var req wireRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				if len(req.Messages) != 3 || req.Thinking == nil || req.Thinking.Type != "enabled" || len(req.Tools) != 1 {
					t.Error("lost history, thinking or tools")
					return
				}
				prior := req.Messages[1]
				if prior.Role != "assistant" || prior.Content == nil || *prior.Content != "first" ||
					prior.ReasoningContent == nil || *prior.ReasoningContent != "" {
					t.Error("incorrect replay body")
				}
				fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"second","reasoning_content":""},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
			}))
			defer srv.Close()
			c := New(testProfile("https://api.deepseek.com"), WithHTTPClient(srv.Client()))
			c.url = srv.URL
			a := agent.New(c, agent.WithTools(probeTool{}))
			var history []agentapi.Message
			for i, q := range []string{"one", "two"} {
				history = append(history, agentapi.UserMessage(q))
				var failure error
				for ev := range a.RunTurn(t.Context(), history) {
					if ev.Kind == agentapi.EventMessage {
						history = append(history, *ev.Message)
					}
					if ev.Kind == agentapi.EventError {
						failure = ev.Err
					}
				}
				if i == 0 {
					if failure != nil || len(history) != 2 || history[1].Text() != "first" {
						t.Fatalf("first answer lost: %v", failure)
					}
					continue
				}
				if tc.allow {
					if failure != nil || n.Load() != 2 || len(history) != 4 || history[3].Text() != "second" {
						t.Errorf("follow-up failed: requests=%d error=%v", n.Load(), failure)
					}
				} else if agentapi.KindOf(failure) != agentapi.ErrInvalidRequest || n.Load() != 1 {
					t.Errorf("expected local rejection: requests=%d error=%v", n.Load(), failure)
				}
			}
		})
	}
}

func TestDeepSeekPartialReasoningAcrossTurns(t *testing.T) {
	const (
		trace = `data: {"choices":[{"delta":{"reasoning_content":"fragment"}}]}` + "\n\n"
		stop  = `data: {"choices":[{"delta":{"content":"answer"},"finish_reason":"stop"}]}` + "\n\n"
		done  = "data: [DONE]\n\n"
	)
	for _, tc := range []struct {
		name, tail string
		valid      bool
	}{
		{"EOF during reasoning", "", false},
		{"malformed frame before stop", "data: {\n\n" + stop + done, false},
		{"missing sentinel", stop, false},
		{"missing finish", done, false},
		{"complete", stop + done, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if requests.Add(1) == 1 {
					fmt.Fprint(w, trace+tc.tail)
					return
				}
				var req wireRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				var assistants int
				for _, m := range req.Messages {
					if m.Role == "assistant" {
						assistants++
						if !tc.valid || m.ReasoningContent == nil || *m.ReasoningContent != "fragment" {
							t.Error("unexpected reasoning in follow-up")
						}
					}
				}
				if (tc.valid && assistants != 1) || (!tc.valid && assistants != 0) {
					t.Error("incorrect assistant history in follow-up")
				}
				fmt.Fprint(w, trace+stop+done)
			}))
			defer srv.Close()
			c := New(testProfile("https://api.deepseek.com"), WithHTTPClient(srv.Client()))
			c.url = srv.URL
			a := agent.New(c, agent.WithTools(probeTool{}))
			history := []agentapi.Message{agentapi.UserMessage("one")}
			var failed, streamed bool
			var finish agentapi.FinishReason
			for ev := range a.RunTurn(t.Context(), history) {
				switch ev.Kind {
				case agentapi.EventThinkingDelta:
					streamed = true
				case agentapi.EventMessage:
					history = append(history, *ev.Message)
				case agentapi.EventError:
					failed = true
				case agentapi.EventTurnEnd:
					finish = ev.FinishReason
				}
			}
			if !streamed {
				t.Fatal("fixture did not deliver reasoning")
			}
			if tc.valid {
				if failed || finish != agentapi.FinishStop || len(history) != 2 {
					t.Error("complete answer lost")
				}
			} else if !failed || finish != agentapi.FinishError || len(history) != 1 {
				t.Error("incomplete reasoning committed as a successful answer")
			}
			history = append(history, agentapi.UserMessage("two"))
			var answered bool
			for ev := range a.RunTurn(t.Context(), history) {
				if ev.Kind == agentapi.EventError {
					t.Error(ev.Err)
				}
				if ev.Kind == agentapi.EventMessage {
					answered = ev.Message.Text() == "answer"
				}
			}
			if !answered || requests.Load() != 2 {
				t.Error("follow-up did not complete")
			}
		})
	}
}

func TestDeepSeekExplicitTextTermination(t *testing.T) {
	for _, tc := range []struct {
		reason string
		want   agentapi.FinishReason
	}{
		{"length", agentapi.FinishLength},
		{"max_tokens", agentapi.FinishLength},
		{"content_filter", agentapi.FinishContentFilter},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			d := &decoder{preserveReasoning: true}
			events := feedAll(d, `data: {"choices":[{"delta":{"reasoning":"trace"}}]}`, "",
				fmt.Sprintf(`data: {"choices":[{"delta":{},"finish_reason":%q}]}`, tc.reason), "",
				fmt.Sprintf(usageFrame, "1"), "", "data: [DONE]", "")
			tail, err := d.finalize(len(events) > 0)
			if err != nil || len(tail) != 2 || tail[0].Kind != agentapi.ChatUsage || tail[1].Kind != agentapi.ChatDone || tail[1].FinishReason != tc.want {
				t.Errorf("expected usage and %s, got %v events and error %v", tc.want, len(tail), err)
			}
		})
	}
}

func TestGatewayTwoToolReasoningReplay(t *testing.T) {
	for _, field := range []string{"reasoning", "reasoning_content"} {
		t.Run(field, func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := int(requests.Add(1)) - 1
				var req struct {
					Thinking *wireThinking     `json:"thinking"`
					Messages []json.RawMessage `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				if req.Thinking == nil || req.Thinking.Type != "enabled" || len(req.Messages) != 1+2*n {
					t.Errorf("request %d lost thinking or history", n)
					return
				}
				for i := 0; i < n; i++ {
					raw := string(req.Messages[1+2*i])
					var msg wireMessage
					if err := json.Unmarshal([]byte(raw), &msg); err != nil {
						t.Error(err)
						return
					}
					want := fmt.Sprintf("marker-%d-end", i)
					if msg.ReasoningContent == nil || *msg.ReasoningContent != want || strings.Count(raw, `"reasoning_content"`) != 1 || strings.Contains(raw, `"reasoning":`) {
						t.Errorf("request %d has invalid trace at %d", n, i)
					}
				}
				if n == 2 {
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
					return
				}
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"%s\":\"marker-%d-\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"%s\":\"end\"}}]}\n\n", field, n, field)
				fmt.Fprintf(w, probeFrame+"\n\n"+usageFrame+"\n\ndata: [DONE]\n\n", n+1, "2")
			}))
			defer srv.Close()
			var logs strings.Builder
			profile := testProfile(srv.URL)
			profile.DeepSeekReplay = true
			client := New(profile, WithHTTPClient(srv.Client()), WithSlogLogger(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))))
			a := agent.New(client, agent.WithTools(probeTool{}))
			var answer string
			for ev := range a.RunTurn(t.Context(), []agentapi.Message{agentapi.UserMessage("probe")}) {
				if ev.Kind == agentapi.EventError {
					t.Errorf("agent: %v", ev.Err)
				}
				if ev.Kind == agentapi.EventTextDelta {
					answer += ev.Text
				}
			}
			if requests.Load() != 3 || answer != "done" {
				t.Errorf("requests=%d answer=%q", requests.Load(), answer)
			}
			if strings.Contains(logs.String(), "marker-") {
				t.Error("reasoning leaked into debug logs")
			}
		})
	}
}

func TestReplayOriginIsolation(t *testing.T) {
	var received atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		received.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer other.Close()
	var calls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning\":\"private\"}}]}\n\n")
			fmt.Fprintf(w, probeFrame+"\n\ndata: [DONE]\n\n", 1)
		case 2:
			w.WriteHeader(http.StatusUnauthorized)
		default:
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		}
	}))
	defer primary.Close()
	p := testProfile(primary.URL)
	p.DeepSeekReplay = true
	q := p
	q.BaseURL = other.URL
	a := agent.New(router.New(New(p), router.WithFallback(New(q))), agent.WithTools(probeTool{}))
	var rejected bool
	for ev := range a.RunTurn(t.Context(), []agentapi.Message{agentapi.UserMessage("probe")}) {
		if ev.Kind == agentapi.EventError {
			rejected = agentapi.KindOf(ev.Err) == agentapi.ErrInvalidRequest && strings.Contains(ev.Err.Error(), "reasoning origin")
		}
	}
	if !rejected || calls.Load() != 2 || received.Load() != 0 {
		t.Fatalf("failover rejected=%v primary=%d fallback=%d", rejected, calls.Load(), received.Load())
	}
	msg := agentapi.AssistantMessage("answer")
	msg.Content = append(msg.Content, agentapi.Thinking("private"))
	req := agentapi.ChatRequest{Tools: []agentapi.ToolSchema{{Name: "probe", InputSchema: probeTool{}.InputSchema()}}}
	for _, origin := range []string{"", reasoningOrigin(q), reasoningOrigin(p)} {
		msg.ReasoningOrigin = origin
		req.Messages = []agentapi.Message{agentapi.UserMessage("probe"), msg, agentapi.UserMessage("continue")}
		dest := p
		if origin == reasoningOrigin(p) {
			dest.Name = "another"
		}
		if _, err := New(dest).Stream(t.Context(), req); err == nil || agentapi.KindOf(err) != agentapi.ErrInvalidRequest || !strings.Contains(err.Error(), "reasoning origin") {
			t.Fatalf("expected origin rejection, got %v", err)
		}
	}
	if _, err := New(p).Stream(t.Context(), req); err == nil || calls.Load() != 3 || received.Load() != 0 {
		t.Fatal("expected redirect to stop at the original endpoint")
	}
}

func TestFallbackContinuesToolReplay(t *testing.T) {
	for _, marker := range []string{"private", ""} {
		t.Run(fmt.Sprintf("length_%d", len(marker)), func(t *testing.T) {
			var attempts, calls atomic.Int32
			primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if attempts.Add(1) == 1 {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"fresh\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer primary.Close()
			fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if n == 1 {
					if marker != "" {
						fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning\":%q}}]}\n\n", marker)
					}
					fmt.Fprintf(w, probeFrame+"\n\n", 1)
					if marker == "" {
						fmt.Fprintf(w, usageFrame+"\n\n", "0")
					}
					fmt.Fprint(w, "data: [DONE]\n\n")
					return
				}
				var req wireRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) != map[int32]int{2: 3, 3: 5}[n] || req.Messages[1].ReasoningContent == nil || *req.Messages[1].ReasoningContent != marker || req.Messages[2].ToolCallID != "call_1" {
					t.Error("fallback lost replay or tool result")
					return
				}
				if n == 3 && (req.Messages[3].ReasoningContent == nil || *req.Messages[3].ReasoningContent != "answer-trace" || req.Messages[4].Role != "user") {
					t.Error("lost previous answer or next question")
				}
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning\":\"answer-trace\",\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer fallback.Close()
			p, q := testProfile(primary.URL), testProfile(fallback.URL)
			q.Name = "fallback"
			p.DeepSeekReplay, q.DeepSeekReplay = true, true
			a := agent.New(router.New(New(p), router.WithFallback(New(q))), agent.WithTools(probeTool{}))
			var history []agentapi.Message
			for turn, want := range []string{"done", "done", "fresh"} {
				if turn == 2 {
					history = nil
				}
				history = append(history, agentapi.UserMessage("probe"))
				var answer string
				for ev := range a.RunTurn(t.Context(), history) {
					if ev.Kind == agentapi.EventMessage {
						history = append(history, *ev.Message)
					}
					if ev.Kind == agentapi.EventError {
						t.Fatal(ev.Err)
					}
					if ev.Kind == agentapi.EventTextDelta {
						answer += ev.Text
					}
				}
				if answer != want {
					t.Fatalf("expected %q, got %q", want, answer)
				}
			}
			if attempts.Load() != 2 || calls.Load() != 3 {
				t.Fatalf("primary=%d fallback=%d", attempts.Load(), calls.Load())
			}
		})
	}
}

func TestReplayErrorPrivacy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		kind   agentapi.ErrorKind
	}{
		{"http", 400, agentapi.ErrInvalidRequest}, {"rate limit", 429, agentapi.ErrRateLimited}, {"stream", 200, agentapi.ErrAuth},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const marker = "synthetic-marker"
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req wireRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) != 3 || req.Messages[1].ReasoningContent == nil || *req.Messages[1].ReasoningContent != marker {
					t.Error("missing replay")
					return
				}
				w.Header().Set("Retry-After", "7")
				w.WriteHeader(tc.status)
				if tc.status == 200 {
					fmt.Fprintf(w, "data: {\"error\":{\"code\":401,\"message\":\"invalid %s\"}}\n\n", marker)
					return
				}
				fmt.Fprintf(w, "{\"detail\":\"invalid %s\"}", marker)
			}))
			defer srv.Close()
			p := testProfile(srv.URL)
			p.DeepSeekReplay = true
			msg := agentapi.AssistantMessage("answer")
			msg.Content = append(msg.Content, agentapi.Thinking(marker))
			msg.ReasoningOrigin = reasoningOrigin(p)
			req := agentapi.ChatRequest{Messages: []agentapi.Message{agentapi.UserMessage("probe"), msg, agentapi.UserMessage("continue")}, Tools: []agentapi.ToolSchema{{Name: "probe", InputSchema: probeTool{}.InputSchema()}}}
			var logs strings.Builder
			c := New(p, WithSlogLogger(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))))
			events, err := c.Stream(t.Context(), req)
			if err == nil {
				for _, ev := range collect(t, events) {
					if ev.Kind == agentapi.ChatError {
						err = ev.Err
					}
				}
			}
			var e *agentapi.Error
			if !asAgentError(err, &e) || e.Kind != tc.kind || e.Provider != p.Name {
				t.Fatal("lost provider error classification")
			}
			if tc.status != 200 && e.StatusCode != tc.status || tc.status == 429 && e.RetryAfterSeconds != 7 {
				t.Fatal("lost HTTP error metadata")
			}
			if strings.Contains(err.Error(), marker) || strings.Contains(logs.String(), marker) {
				t.Error("echoed reasoning reached error or debug log")
			}
		})
	}
}

func TestProfileSwitchDoesNotRouteNewTurnToOldFallback(t *testing.T) {
	var cloudCalls, localCalls atomic.Int32
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		cloudCalls.Add(1)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"cloud\",\"reasoning\":\"private-marker\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer cloud.Close()
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req wireRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		for _, m := range req.Messages {
			if m.ReasoningContent != nil {
				t.Error("private reasoning reached the local profile")
			}
		}
		if localCalls.Add(1)%2 == 1 {
			fmt.Fprintf(w, probeFrame+"\n\ndata: [DONE]\n\n", 1)
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"local\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer local.Close()
	p, q := testProfile(cloud.URL), testProfile(local.URL)
	p.Name, p.DeepSeekReplay = "cloud", true
	q.Name = "local"
	run := func(provider agentapi.ChatProvider, history []agentapi.Message, want string) []agentapi.Message {
		t.Helper()
		var answer string
		for ev := range agent.New(provider, agent.WithTools(probeTool{})).RunTurn(t.Context(), history) {
			switch ev.Kind {
			case agentapi.EventError:
				t.Fatal(ev.Err)
			case agentapi.EventMessage:
				history = append(history, *ev.Message)
			case agentapi.EventTextDelta:
				answer += ev.Text
			}
		}
		if answer != want {
			t.Fatalf("answer from %q, want %q", answer, want)
		}
		return history
	}
	history := run(New(p), []agentapi.Message{agentapi.UserMessage("first")}, "cloud")
	store := session.NewStore(t.TempDir())
	journal, err := store.Create(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range history {
		if err := journal.AppendMessage(m); err != nil {
			t.Fatal(err)
		}
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	restored, err := store.Open(journal.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := restored.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, prior := range [][]agentapi.Message{history, restored.Messages()} {
		if prior[1].ReasoningOrigin != reasoningOrigin(p) {
			t.Fatal("missing original provider")
		}
		run(router.New(New(q), router.WithFallback(New(p))), append(prior, agentapi.UserMessage("after switch")), "local")
	}
	if cloudCalls.Load() != 1 || localCalls.Load() != 4 {
		t.Fatalf("cloud=%d local=%d", cloudCalls.Load(), localCalls.Load())
	}
}

func TestReplayCompactionSurvivesResume(t *testing.T) {
	for _, reactive := range []bool{false, true} {
		t.Run(map[bool]string{true: "HTTP overflow", false: "proactive"}[reactive], func(t *testing.T) {
			profile := testProfile("https://gateway.example")
			profile.DeepSeekReplay = true
			store := session.NewStore(t.TempDir())
			journal, err := store.Create(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			rec := session.NewRecorder(journal, 1)
			history := []agentapi.Message{agentapi.SystemMessage("Protect /data"),
				agentapi.UserMessage("Verify invoice 712 without changing /data")}
			const rounds = 12
			for i := range rounds {
				m := agentapi.Message{Role: agentapi.RoleAssistant, ReplayProfile: profile.Name,
					ReasoningOrigin: reasoningOrigin(profile), Content: []agentapi.ContentPart{agentapi.Thinking(fmt.Sprint("trace ", i))}}
				var results []agentapi.Message
				for j := range 2 {
					id := fmt.Sprintf("probe_%d_%d", i, j)
					m.ToolCalls = append(m.ToolCalls, agentapi.ToolCall{ID: id, Name: "probe", Arguments: json.RawMessage(`{}`)})
					results = append(results, agentapi.TextResult(id, "probe", "invoice 712 "+strings.Repeat("x", 4096)+" status=paid").Message())
				}
				history = append(history, m)
				history = append(history, results...)
			}
			for _, m := range history[1:] {
				if err := rec.Append(m); err != nil {
					t.Fatal(err)
				}
			}

			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req wireRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				n := requests.Add(1)
				if reactive && n == 1 {
					http.Error(w, `{"error":{"code":"context_length_exceeded","message":"maximum context length"}}`, http.StatusBadRequest)
					return
				}
				if req.Thinking == nil || req.Thinking.Type != "enabled" || len(req.Tools) != 1 || len(req.Messages) != len(history) {
					t.Error("lost thinking, tools or history")
					return
				}
				for i, m := range req.Messages {
					orig := history[i]
					switch orig.Role {
					case agentapi.RoleAssistant:
						if m.ReasoningContent == nil || *m.ReasoningContent != orig.Thinking() || len(m.ToolCalls) != 2 ||
							m.ToolCalls[0].ID != orig.ToolCalls[0].ID || m.ToolCalls[1].ID != orig.ToolCalls[1].ID {
							t.Errorf("changed assistant replay at %d", i)
						}
					case agentapi.RoleTool:
						if m.ToolCallID != orig.ToolCallID || m.Content == nil || !strings.HasPrefix(*m.Content, "invoice 712") ||
							!strings.HasSuffix(*m.Content, "status=paid") || (i >= len(history)-2 && *m.Content != orig.Text()) {
							t.Errorf("lost facts or changed the current tool batch at %d", i)
						}
					default:
						if m.Content == nil || *m.Content != orig.Text() {
							t.Errorf("changed instructions at %d", i)
						}
					}
				}
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"verified\",\"content\":\"paid\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer srv.Close()
			client := New(profile, WithHTTPClient(srv.Client()))
			client.url = srv.URL
			l := agent.DefaultLimits()
			l.PreserveToolReasoning, l.MaxContextTokens = true, 16000
			wantRequests := int32(1)
			if reactive {
				l.MaxContextTokens = 0
				wantRequests++
			}
			a := agent.New(client, agent.WithTools(probeTool{}), agent.WithLimits(l))
			var checkpoint *agentapi.Compaction
			for ev := range a.RunTurn(t.Context(), history) {
				if ev.Kind == agentapi.EventError {
					t.Error(ev.Err)
				}
				if ev.Kind == agentapi.EventCompaction {
					checkpoint = ev.Compaction
				}
				rec.Observe(ev)
			}
			if err := rec.Err(); err != nil {
				t.Fatal(err)
			}
			if err := journal.Close(); err != nil {
				t.Fatal(err)
			}
			if requests.Load() != wantRequests || checkpoint == nil || checkpoint.Summary != "" ||
				checkpoint.TokensAfter >= checkpoint.TokensBefore || checkpoint.TokensAfter > 12800 {
				t.Fatalf("unexpected recovery with %d requests", requests.Load())
			}
			resumed, err := store.Open(journal.Path())
			if err != nil {
				t.Fatal(err)
			}
			msgs := resumed.Messages()
			if err := resumed.Close(); err != nil {
				t.Fatal(err)
			}
			if len(msgs) != len(history) || !reflect.DeepEqual(msgs[:len(msgs)-1], checkpoint.History[1:]) ||
				msgs[len(msgs)-1].Text() != "paid" || !strings.Contains(msgs[2].Text(), "output truncated") {
				t.Fatal("resumed history differs from the reduced request plus the answer")
			}
			if _, err := convertRequest(profile.Model, profile, agentapi.ChatRequest{Messages: msgs,
				Tools: []agentapi.ToolSchema{agentapi.SchemaOf(probeTool{})}}); err != nil {
				t.Fatalf("resumed history cannot be replayed: %v", err)
			}
		})
	}
}
