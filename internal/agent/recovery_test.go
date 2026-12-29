package agent_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/mrYush/hint/internal/agent"
	"github.com/mrYush/hint/internal/session"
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

func TestCompactionJournalsReasoningOnlyTurn(t *testing.T) {
	for _, mode := range []string{"proactive", "reactive"} {
		t.Run(mode, func(t *testing.T) {
			history := oldResult("ok")
			l := agent.DefaultLimits()
			l.MaxContextTokens = 1000
			p := &fakeProvider{}
			if mode == "reactive" {
				l.MaxContextTokens = 0
				history[3] = agentapi.TextResult("old", "count", strings.Repeat("processing\n", 500)).Message()
				p.scripts = append(p.scripts, script{events: []agentapi.ChatEvent{failure(agentapi.ErrContextOverflow)}})
			}
			history[4].Content = []agentapi.ContentPart{agentapi.Thinking(strings.Repeat("trace ", 700))}
			p.scripts = append(p.scripts, script{events: []agentapi.ChatEvent{delta("verified"), done(agentapi.FinishStop)}})
			store := session.NewStore(t.TempDir())
			journal, err := store.Create(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			rec := session.NewRecorder(journal, 1)
			for _, m := range history[1:] {
				if err := rec.Append(m); err != nil {
					t.Fatal(err)
				}
			}
			a := agent.New(p, agent.WithLimits(l))
			events := collect(t, a.RunTurn(t.Context(), history))
			for _, ev := range events {
				rec.Observe(ev)
			}
			if err := journal.Close(); err != nil {
				t.Fatal(err)
			}
			if rec.Err() != nil || countEvents(events, agentapi.EventCompaction) != 1 || len(p.calls) != len(p.scripts) {
				t.Fatalf("journal error=%v calls=%d events=%v", rec.Err(), len(p.calls), events)
			}
			restored, err := store.Open(journal.Path())
			if err != nil {
				t.Fatal(err)
			}
			got := restored.Messages()
			if err := restored.Close(); err != nil {
				t.Fatal(err)
			}
			if len(got) != 6 || len(got[1].ToolCalls) != 1 || got[1].ToolCalls[0].ID != got[2].ToolCallID ||
				!reflect.DeepEqual(got[3], agentapi.AssistantMessage("")) || got[5].Text() != "verified" ||
				history[4].Thinking() == "" {
				t.Fatal("resumed history lost the tool pair, interrupted turn or subsequent answer")
			}
		})
	}
}

func TestReplayCompactionUsesMeasuredOutput(t *testing.T) {
	// The cold estimate fits easily. Counting the measured replayed output
	// crosses the reserve even though prompt usage alone stays below it.
	history := oldResult(strings.Repeat("x", 6000))
	usage := &agentapi.Usage{InputTokens: 3000, OutputTokens: 600, ReasoningTokens: 500, CachedInputTokens: 1200}
	p := &fakeProvider{scripts: []script{
		{events: []agentapi.ChatEvent{toolCallEvent("new", "count", "{}"), {Kind: agentapi.ChatUsage, Usage: usage},
			{Kind: agentapi.ChatDone, FinishReason: agentapi.FinishToolCalls, ReplayReasoning: true}}},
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

func TestOverflowCannotRetryByDroppingOnlyThinking(t *testing.T) {
	p := &fakeProvider{scripts: []script{{events: []agentapi.ChatEvent{failure(agentapi.ErrContextOverflow)}}}}
	history := oldResult("current result")[1:4]
	a := agent.New(p, agent.WithTools(countingTool{}))
	events := collect(t, a.RunTurn(t.Context(), history))
	ev := lastEvent(events, agentapi.EventError)
	if len(p.calls) != 1 || lastEvent(events, agentapi.EventCompaction) != nil ||
		ev == nil || ev.Err.Kind != agentapi.ErrContextOverflow {
		t.Fatal("removing optional thinking cannot reduce the provider request")
	}
}

func TestSummaryReleasesCorrectionForReplacedHistory(t *testing.T) {
	l := agent.DefaultLimits()
	l.MaxContextTokens = 4000
	history := history4()
	history[1] = agentapi.UserMessage(strings.Repeat("a?8!", 1000))
	// The first prompt cost 3,100 tokens despite a much smaller estimate.
	// The current call and its echoed result are new and unmeasured.
	value := strings.Repeat("x", 2800)
	c := &stubCompactor{summary: "keep invoice 712"}
	p := &fakeProvider{scripts: []script{
		{events: []agentapi.ChatEvent{toolCallEvent("new", "echo", `{"text":"`+value+`"}`), usageEvent(3100), done(agentapi.FinishToolCalls)}},
		{events: []agentapi.ChatEvent{done(agentapi.FinishStop)}},
	}}
	a := agent.New(p, agent.WithLimits(l), agent.WithTools(echoTool{}), agent.WithCompactor(c))
	events := collect(t, a.RunTurn(t.Context(), history))
	ev := lastEvent(events, agentapi.EventCompaction)
	if len(p.calls) != 2 || c.calls != 1 || ev == nil || ev.Compaction.TokensBefore <= l.MaxContextTokens ||
		ev.Compaction.TokensAfter > 3200 || lastEvent(events, agentapi.EventTurnEnd).FinishReason != agentapi.FinishStop {
		t.Fatalf("requests=%d summaries=%d checkpoint=%v", len(p.calls), c.calls, ev)
	}
	got := p.calls[1].Messages
	if len(got) != 5 || got[1].Text() != c.summary || got[4].Text() != value || got[4].ToolCallID != "new" {
		t.Fatal("lost the summary or the current tool batch")
	}
}

func TestReplayOverflowPrioritizesLargeOldResults(t *testing.T) {
	for _, small := range []string{strings.Repeat("x", 1025), strings.Repeat("running\n", 12)} {
		history := oldResult(small)[:4]
		for _, id := range []string{"large", "latest"} {
			output := "current result"
			if id == "large" {
				output = strings.Repeat("y", 30000)
			}
			history = append(history, agentapi.Message{Role: agentapi.RoleAssistant,
				Content:   []agentapi.ContentPart{agentapi.Thinking("trace " + id)},
				ToolCalls: []agentapi.ToolCall{{ID: id, Name: "count", Arguments: json.RawMessage(`{}`)}}},
				agentapi.TextResult(id, "count", output).Message())
		}
		l := agent.DefaultLimits()
		l.MaxContextTokens, l.PreserveToolReasoning = 12000, true
		p := &fakeProvider{scripts: []script{
			{events: []agentapi.ChatEvent{failure(agentapi.ErrContextOverflow)}},
			{events: []agentapi.ChatEvent{done(agentapi.FinishStop)}},
		}}
		a := agent.New(p, agent.WithLimits(l), agent.WithTools(countingTool{}))
		events := collect(t, a.RunTurn(t.Context(), history))
		if len(p.calls) != 2 || countEvents(events, agentapi.EventCompaction) != 1 ||
			!reflect.DeepEqual(p.calls[0].Messages, history) {
			t.Fatal("expected a single reactive reduction after the initial underestimate")
		}
		got := p.calls[1].Messages
		if len(got) != len(history) || len(got[5].Text()) > 1024 || !strings.Contains(got[5].Text(), "output truncated") ||
			!reflect.DeepEqual(got[6:], history[6:]) || strings.Contains(got[3].Text(), "output truncated") {
			t.Fatal("retry should shorten the large result and preserve the current batch")
		}
	}
}

func TestVerboseSummaryLeavesToolResultsAvailableForTruncation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		length      int
		wantSummary bool
		reactive    bool
	}{
		{"fits", 4000, true, false},
		{"exceeds reserve", 7200, false, false},
		{"small saving after refusal", 7200, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := oldResult(strings.Repeat("x", 8000))
			h[len(h)-1] = agentapi.UserMessage(strings.Repeat("data ", 1280))
			p := &fakeProvider{scripts: []script{{events: []agentapi.ChatEvent{delta("ok"), done(agentapi.FinishStop)}}}}
			c := &stubCompactor{summary: strings.Repeat("s", tc.length)}
			l := agent.DefaultLimits()
			l.MaxContextTokens = 4000
			if tc.reactive {
				l.MaxContextTokens = 0
				p.scripts = append([]script{{events: []agentapi.ChatEvent{failure(agentapi.ErrContextOverflow)}}}, p.scripts...)
			}
			a := agent.New(p, agent.WithLimits(l), agent.WithCompactor(c))
			events := collect(t, a.RunTurn(t.Context(), h))
			if c.calls != 1 || len(p.calls) != len(p.scripts) || countEvents(events, agentapi.EventCompaction) != 1 {
				t.Fatal("expected one summary, checkpoint and continuation")
			}
			cp := lastEvent(events, agentapi.EventCompaction).Compaction
			if cp.TokensAfter > 3200 || (cp.Summary != "") != tc.wantSummary || !reflect.DeepEqual(cp.History, p.calls[len(p.calls)-1].Messages) {
				t.Fatal("incorrect checkpoint")
			}
			if !tc.wantSummary && (cp.MessagesReplaced != 0 || len(cp.History) != len(h) || !strings.Contains(cp.History[3].Text(), "output truncated") || cp.History[3].ToolCallID != h[3].ToolCallID) {
				t.Fatal("original tool pair was lost")
			}
		})
	}
}

func TestCompactionCannotDiscountRetainedReplayOutput(t *testing.T) {
	for _, input := range []int64{500, 0} {
		usage := agentapi.Usage{InputTokens: input, OutputTokens: 3300, ReasoningTokens: 3290}
		p := &fakeProvider{scripts: []script{{events: []agentapi.ChatEvent{
			{Kind: agentapi.ChatThinkingDelta, Text: strings.Repeat("a~^/", 1250)},
			toolCallEvent("new", "count", "{}"), {Kind: agentapi.ChatUsage, Usage: &usage},
			{Kind: agentapi.ChatDone, FinishReason: agentapi.FinishToolCalls, ReplayReasoning: true},
		}}, {events: []agentapi.ChatEvent{done(agentapi.FinishStop)}}}}
		l := agent.DefaultLimits()
		l.MaxContextTokens, l.PreserveToolReasoning = 4000, true
		calls := 0
		a := agent.New(p, agent.WithTools(countingTool{&calls}), agent.WithLimits(l))
		events := collect(t, a.RunTurn(t.Context(), oldResult(strings.Repeat("x", 7000))))
		failure := lastEvent(events, agentapi.EventError)
		if len(p.calls) != 1 || calls != 1 || lastEvent(events, agentapi.EventCompaction) != nil || failure == nil || failure.Err.Kind != agentapi.ErrContextOverflow {
			t.Fatalf("requests=%d tool calls=%d error=%v", len(p.calls), calls, failure)
		}
		billed := lastEvent(events, agentapi.EventUsage)
		if billed == nil || *billed.Usage != usage {
			t.Fatalf("lost confirmed usage: %v", billed)
		}
	}
}

// A rule activated by a tool may replace or extend the system prefix.
type replayPreamble struct{ grow bool }

func (p replayPreamble) Prefix(_ context.Context, h []agentapi.Message) ([]agentapi.Message, error) {
	prefix := []agentapi.Message{agentapi.SystemMessage("first")}
	if h[len(h)-1].Role == agentapi.RoleTool {
		prefix[0] = agentapi.SystemMessage("changed")
		if p.grow {
			prefix = append(prefix, agentapi.SystemMessage("new rule"))
		}
	}
	return prefix, nil
}

func TestReplayChargesSurviveLaterRoundsAndRuleActivation(t *testing.T) {
	for _, tc := range []struct {
		name            string
		preamble        agent.Preamble
		first, second   int64
		fits            bool
		checkpointAfter int
	}{
		{"prefix replaced", replayPreamble{}, 3300, 0, false, 0},
		{"prefix extended", replayPreamble{grow: true}, 3300, 0, false, 0},
		{"both outputs protected", nil, 2400, 1000, false, 0},
		{"both outputs fit after clipping", nil, 1900, 900, true, 2},
		{"extended prefix and two outputs", replayPreamble{grow: true}, 2400, 1000, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &fakeProvider{}
			var billed agentapi.Usage
			addRound := func(id string, input, output int64, traceBytes int) {
				usage := agentapi.Usage{InputTokens: input, OutputTokens: output, ReasoningTokens: output - 10}
				billed = billed.Add(usage)
				p.scripts = append(p.scripts, script{events: []agentapi.ChatEvent{
					{Kind: agentapi.ChatThinkingDelta, Text: strings.Repeat("x", traceBytes)},
					toolCallEvent(id, "count", "{}"), {Kind: agentapi.ChatUsage, Usage: &usage},
					{Kind: agentapi.ChatDone, FinishReason: agentapi.FinishToolCalls, ReplayReasoning: true},
				}})
			}
			addRound("first", 500, tc.first, 3200)
			if tc.second > 0 {
				addRound("second", 2950, tc.second, 1400)
			}
			rounds := len(p.scripts)
			p.scripts = append(p.scripts, script{events: []agentapi.ChatEvent{delta("done"), done(agentapi.FinishStop)}})
			l := agent.DefaultLimits()
			l.MaxContextTokens, l.PreserveToolReasoning = 4000, true
			calls := 0
			a := agent.New(p, agent.WithLimits(l), agent.WithTools(countingTool{&calls}), agent.WithPreamble(tc.preamble))
			events := collect(t, a.RunTurn(t.Context(), oldResult(strings.Repeat("x", 7000))))
			usage := lastEvent(events, agentapi.EventUsage)
			if calls != rounds || usage == nil || *usage.Usage != billed {
				t.Fatalf("calls=%d usage=%v", calls, usage)
			}
			checkpoint := lastEvent(events, agentapi.EventCompaction)
			failure := lastEvent(events, agentapi.EventError)
			if tc.checkpointAfter == 0 {
				if checkpoint != nil {
					t.Fatal("unexpected checkpoint")
				}
			} else {
				minimum := tc.first
				if tc.checkpointAfter == 2 {
					minimum += tc.second
				}
				if countEvents(events, agentapi.EventCompaction) != 1 || len(p.calls) <= tc.checkpointAfter ||
					checkpoint.Compaction.TokensAfter < int(minimum) || checkpoint.Compaction.TokensAfter > 3200 ||
					!reflect.DeepEqual(checkpoint.Compaction.History, p.calls[tc.checkpointAfter].Messages) {
					t.Fatalf("requests=%d checkpoint=%v", len(p.calls), checkpoint)
				}
			}
			if tc.fits {
				if failure != nil || len(p.calls) != rounds+1 {
					t.Fatalf("requests=%d failure=%v", len(p.calls), failure)
				}
			} else if len(p.calls) != rounds || failure == nil || failure.Err.Kind != agentapi.ErrContextOverflow {
				t.Fatalf("requests=%d failure=%v", len(p.calls), failure)
			}
		})
	}
}
