package agent_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/mrYush/hint/internal/agent"
	"github.com/mrYush/hint/pkg/agentapi"
)

func oldResult(text string) []agentapi.Message {
	return []agentapi.Message{
		agentapi.SystemMessage("Protect /data"),
		agentapi.UserMessage("Complete the migration"),
		{Role: agentapi.RoleAssistant, Content: []agentapi.ContentPart{agentapi.Thinking("remember")},
			ToolCalls: []agentapi.ToolCall{{ID: "old", Name: "count", Arguments: json.RawMessage(`{}`)}}},
		agentapi.TextResult("old", "count", text).Message(),
		agentapi.AssistantMessage("migration completed"),
		agentapi.UserMessage("Verify /data without repeating the migration"),
	}
}

func TestCompactionFoldsLogsBeforeSummarizing(t *testing.T) {
	log := strings.Repeat("running\n", 2000) + "result id 712\n" + strings.Repeat("waiting\n", 2000)
	history := oldResult(log)
	p := &fakeProvider{scripts: []script{{events: []agentapi.ChatEvent{done(agentapi.FinishStop)}}}}
	c := &stubCompactor{}
	l := agent.DefaultLimits()
	l.MaxContextTokens = 2048
	a := agent.New(p, agent.WithCompactor(c), agent.WithLimits(l))
	events := collect(t, a.RunTurn(t.Context(), history))
	if c.calls != 0 || len(p.calls) != 1 || countEvents(events, agentapi.EventCompaction) != 1 {
		t.Fatalf("summaries=%d requests=%d events=%v", c.calls, len(p.calls), events)
	}
	got := p.calls[0].Messages
	if got[2].Thinking() != "remember" || strings.Count(got[3].Text(), "1999 more times") != 2 ||
		!strings.Contains(got[3].Text(), "result id 712") || history[3].Text() != log {
		t.Fatal("folding logs lost facts, changed reasoning or mutated the caller's history")
	}
}

func TestReplayCompactionUsesMeasuredOutput(t *testing.T) {
	// The cold estimate fits easily. Counting the measured replayed output
	// crosses the reserve even though prompt usage alone stays below it.
	history := oldResult(strings.Repeat("x", 6000))
	usage := &agentapi.Usage{InputTokens: 3000, OutputTokens: 600, ReasoningTokens: 500, CachedInputTokens: 1200}
	p := &fakeProvider{scripts: []script{
		{events: []agentapi.ChatEvent{toolCallEvent("new", "count", "{}"), {Kind: agentapi.ChatUsage, Usage: usage}, done(agentapi.FinishToolCalls)}},
		{events: []agentapi.ChatEvent{done(agentapi.FinishStop)}},
	}}
	calls := 0
	l := agent.DefaultLimits()
	l.PreserveToolReasoning, l.MaxContextTokens, l.CompactThreshold = true, 4000, 1
	a := agent.New(p, agent.WithTools(countingTool{&calls}), agent.WithLimits(l))
	events := collect(t, a.RunTurn(t.Context(), history))
	ev := lastEvent(events, agentapi.EventCompaction)
	if ev == nil || ev.Compaction.TokensBefore != 3600 || ev.Compaction.TokensAfter > 3200 ||
		len(p.calls) != 2 || calls != 1 || !reflect.DeepEqual(ev.Compaction.History, p.calls[1].Messages) {
		t.Fatalf("unexpected accounting or retry: calls=%d requests=%d checkpoint=%v", calls, len(p.calls), ev)
	}
	if !strings.Contains(p.calls[1].Messages[3].Text(), "output truncated") ||
		p.calls[1].Messages[7].ToolCallID != "new" || p.calls[1].Messages[7].Text() != "ok" {
		t.Fatal("reduction must mark omissions and preserve the current result")
	}
}

func TestReplayOverflowNeverRepeatsCompletedTool(t *testing.T) {
	for _, exhausted := range []bool{false, true} {
		t.Run(map[bool]string{true: "exhausted", false: "recovered"}[exhausted], func(t *testing.T) {
			last := done(agentapi.FinishStop)
			if exhausted {
				last = failure(agentapi.ErrContextOverflow)
			}
			p := &fakeProvider{scripts: []script{
				{events: []agentapi.ChatEvent{toolCallEvent("new", "write", "{}"), usageEvent(20), done(agentapi.FinishToolCalls)}},
				{events: []agentapi.ChatEvent{usageEvent(5), failure(agentapi.ErrContextOverflow)}},
				{events: []agentapi.ChatEvent{last}},
			}}
			calls := 0
			a := agent.New(p, agent.WithTools(writeTool{&calls}),
				agent.WithLimits(agent.Limits{MaxIterations: 2, PreserveToolReasoning: true}))
			events := collect(t, a.RunTurn(t.Context(), oldResult(strings.Repeat("x", 8192))))
			if calls != 1 || len(p.calls) != 3 || countEvents(events, agentapi.EventCompaction) != 1 ||
				!reflect.DeepEqual(p.calls[1].Messages[4:], p.calls[2].Messages[4:]) {
				t.Fatalf("tool calls=%d requests=%d", calls, len(p.calls))
			}
			if ev := lastEvent(events, agentapi.EventUsage); ev == nil || ev.Usage.InputTokens != 25 {
				t.Fatalf("lost confirmed usage: %v", ev)
			}
			ev := lastEvent(events, agentapi.EventError)
			if exhausted {
				if ev == nil || ev.Err.Kind != agentapi.ErrContextOverflow || !strings.Contains(ev.Err.Message, "larger context") {
					t.Fatalf("missing actionable failure: %v", ev)
				}
			} else if ev != nil || lastEvent(events, agentapi.EventTurnEnd).FinishReason != agentapi.FinishStop {
				t.Fatalf("unexpected failure: %v", ev)
			}
		})
	}
}

func TestCompactionRejectsBadSummaryAndPreservesCurrentRequest(t *testing.T) {
	for _, tc := range []struct {
		name   string
		script script
	}{
		{"empty", script{[]agentapi.ChatEvent{delta("   "), done(agentapi.FinishStop)}}},
		{"larger", script{[]agentapi.ChatEvent{delta(strings.Repeat("x", 100)), done(agentapi.FinishStop)}}},
		{"truncated", script{[]agentapi.ChatEvent{delta("partial"), done(agentapi.FinishLength)}}},
		{"interrupted", script{[]agentapi.ChatEvent{delta("partial")}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &fakeProvider{scripts: []script{{events: []agentapi.ChatEvent{failure(agentapi.ErrContextOverflow)}}, tc.script}}
			a := agent.New(p, agent.WithLimits(agent.Limits{MaxIterations: 1}))
			events := collect(t, a.RunTurn(t.Context(), history4()))
			if len(p.calls) != 2 || lastEvent(events, agentapi.EventCompaction) != nil || lastEvent(events, agentapi.EventError) == nil {
				t.Fatalf("bad summary checkpointed or retried: %v", events)
			}
		})
	}
}

func TestReplayRefusesUnsafeReduction(t *testing.T) {
	l := agent.DefaultLimits()
	l.MaxContextTokens, l.PreserveToolReasoning = 4096, true
	p := &fakeProvider{}
	a := agent.New(p, agent.WithLimits(l), agent.WithTools(echoTool{}))
	history := oldResult(strings.Repeat("latest result ", 4096))[:4]
	events := collect(t, a.RunTurn(t.Context(), history))
	ev := lastEvent(events, agentapi.EventError)
	if ev == nil || ev.Err.Kind != agentapi.ErrContextOverflow || len(p.calls) != 0 || lastEvent(events, agentapi.EventCompaction) != nil {
		t.Fatal("must not clip the latest batch or send an oversized request")
	}
}
