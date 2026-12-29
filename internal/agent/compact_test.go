package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/mrYush/hint/pkg/agentapi"
)

// This file tests the package's unexported machinery directly (white-box:
// package agent, not agent_test) because the interesting behavior —
// occupancy tracking, the drop-thinking shortcut, the prefix/body/tail
// split — lives in unexported helpers that agent_test.go's public-API tests
// can only exercise indirectly. RunTurn-level coverage of compaction lives
// there too (proactive trigger, reactive retry, the fatal double-overflow
// case) since those need the full scripted-provider loop.

type stubCompactor struct {
	summary string
	err     error
	calls   int
	got     []agentapi.Message
}

func (s *stubCompactor) Compact(_ context.Context, messages []agentapi.Message) (string, error) {
	s.calls++
	s.got = messages
	return s.summary, s.err
}

// thinkingAwareEstimator is deterministic and cheap to reason about in a
// test: it reports a large size while any message still carries a
// PartThinking part, and a small size once none do. That isolates the
// drop-thinking shortcut in [Agent.compact] from the real charEstimator's
// arithmetic, which a test would otherwise have to reverse-engineer.
type thinkingAwareEstimator struct{ big, small int64 }

func (e thinkingAwareEstimator) Estimate(messages []agentapi.Message) int64 {
	for _, m := range messages {
		for _, p := range m.Content {
			if p.Kind == agentapi.PartThinking {
				return e.big
			}
		}
	}
	return e.small
}

func lastAgentEvent(events []agentapi.Event, kind agentapi.EventKind) *agentapi.Event {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind == kind {
			return &events[i]
		}
	}
	return nil
}

func TestCompactRejectsInvalidCheckpoint(t *testing.T) {
	a := &Agent{limits: Limits{MaxContextTokens: 100, CompactThreshold: 0.8},
		estimator: thinkingAwareEstimator{big: 1000, small: 10}}
	history := []agentapi.Message{{Role: agentapi.RoleUser},
		{Role: agentapi.RoleAssistant, Content: []agentapi.ContentPart{agentapi.Thinking("trace")}}}
	out := make(chan agentapi.Event, 1)
	_, err := a.compact(t.Context(), history, compactionBudget{}, out)
	if agentapi.KindOf(err) != agentapi.ErrContextOverflow || len(out) != 0 {
		t.Fatalf("invalid checkpoint escaped: err=%v events=%d", err, len(out))
	}
}

// TestCompact_ThinkingOnlyShortcut checks that dropping PartThinking alone,
// without ever calling the Compactor, is enough when the estimator says so
// — reasoning is optional on this request without tools, and a real
// LLM summary call is wasted work if that alone clears the threshold.
func TestCompact_ThinkingOnlyShortcut(t *testing.T) {
	t.Parallel()
	compactor := &stubCompactor{summary: "should not be used"}
	a := &Agent{
		limits:    Limits{MaxContextTokens: 100, CompactThreshold: 0.8, PreserveToolReasoning: true},
		compactor: compactor,
		estimator: thinkingAwareEstimator{big: 1000, small: 10},
	}

	messages := []agentapi.Message{
		agentapi.SystemMessage("sys"),
		agentapi.UserMessage("q"),
		{Role: agentapi.RoleAssistant, Content: []agentapi.ContentPart{
			agentapi.Thinking("long internal reasoning"),
			agentapi.Text("answer"),
		}},
	}

	out := make(chan agentapi.Event, 10)
	result, err := a.compact(context.Background(), messages, compactionBudget{}, out)
	close(out)
	if err != nil {
		t.Fatalf("compact: %v", err)
	}
	if compactor.calls != 0 {
		t.Errorf("Compactor called %d times, want 0 — dropping thinking should have been enough", compactor.calls)
	}
	for _, m := range result {
		if m.Thinking() != "" {
			t.Errorf("message %+v still carries a thinking part", m)
		}
	}
	if result[2].Text() != "answer" {
		t.Errorf("assistant text = %q, want %q (only thinking must be dropped)", result[2].Text(), "answer")
	}

	events := collectEventChan(t, out)
	comp := lastAgentEvent(events, agentapi.EventCompaction)
	if comp == nil {
		t.Fatal("no EventCompaction emitted")
	}
	if comp.Compaction.Summary != "" || comp.Compaction.MessagesReplaced != 0 {
		t.Errorf("compaction = %+v, want an empty summary and 0 messages replaced", comp.Compaction)
	}
	if !reflect.DeepEqual(comp.Compaction.History, result) {
		t.Errorf("compaction History = %+v, want the stripped history %+v", comp.Compaction.History, result)
	}
}

// collectEventChan drains an already-closed or about-to-close buffered
// channel; used where the channel was pre-buffered rather than consumed
// concurrently.
func collectEventChan(t *testing.T, ch <-chan agentapi.Event) []agentapi.Event {
	t.Helper()
	var events []agentapi.Event
	for ev := range ch {
		events = append(events, ev)
	}
	return events
}

// TestCompact_SummarizesBodyBetweenPrefixAndTail checks the split: a
// leading system message is kept verbatim, the latest user exchange
// (including its tool round) is kept verbatim as the tail, and only the
// middle — the Compactor's input — is replaced by one system-role summary.
func TestCompact_SummarizesBodyBetweenPrefixAndTail(t *testing.T) {
	t.Parallel()
	compactor := &stubCompactor{summary: "SUMMARY"}
	a := &Agent{
		limits:    Limits{MaxContextTokens: 0, CompactThreshold: 0.8},
		compactor: compactor,
		estimator: charEstimator{},
	}

	messages := []agentapi.Message{
		agentapi.SystemMessage("sys"),
		agentapi.UserMessage("first question"),
		agentapi.AssistantMessage("first answer"),
		agentapi.UserMessage("second question"),
		{Role: agentapi.RoleAssistant, ToolCalls: []agentapi.ToolCall{
			{ID: "c1", Name: "echo", Arguments: json.RawMessage(`{}`)},
		}},
		{Role: agentapi.RoleTool, ToolCallID: "c1", Content: []agentapi.ContentPart{agentapi.Text("result")}},
	}

	out := make(chan agentapi.Event, 10)
	result, err := a.compact(context.Background(), messages, compactionBudget{}, out)
	close(out)
	if err != nil {
		t.Fatalf("compact: %v", err)
	}

	if compactor.calls != 1 {
		t.Fatalf("Compactor called %d times, want 1", compactor.calls)
	}
	// The body handed to the Compactor must be exactly the first exchange —
	// never the leading system prompt, never the still-open second exchange.
	if len(compactor.got) != 2 || compactor.got[0].Text() != "first question" || compactor.got[1].Text() != "first answer" {
		t.Fatalf("Compactor got %+v, want [first question, first answer]", compactor.got)
	}

	if len(result) != 5 {
		t.Fatalf("result has %d messages, want 5 (system, summary, user, assistant+tool_calls, tool)", len(result))
	}
	if result[0].Text() != "sys" {
		t.Errorf("result[0] = %+v, want the original system prompt", result[0])
	}
	if result[1].Role != agentapi.RoleSystem || result[1].Text() != "SUMMARY" || !result[1].Summary {
		t.Errorf("result[1] = %+v, want a system message carrying the summary", result[1])
	}
	if result[2].Text() != "second question" {
		t.Errorf("result[2] = %+v, want the tail's anchoring user message", result[2])
	}

	events := collectEventChan(t, out)
	comp := lastAgentEvent(events, agentapi.EventCompaction)
	if comp == nil || comp.Compaction.Summary != "SUMMARY" || comp.Compaction.MessagesReplaced != 2 {
		t.Fatalf("compaction event = %+v, want Summary=SUMMARY, MessagesReplaced=2", comp)
	}
	if !reflect.DeepEqual(comp.Compaction.History, result) {
		t.Errorf("compaction History = %+v, want the returned history %+v", comp.Compaction.History, result)
	}
}

// TestCompact_EmptyBodyIsFatal checks the loop's actual protection against
// an endless compact-and-retry cycle: when there is nothing between the
// system prefix and the still-open tail, compact refuses to pretend it
// helped.
func TestCompact_EmptyBodyIsFatal(t *testing.T) {
	t.Parallel()
	compactor := &stubCompactor{summary: "should not be called"}
	a := &Agent{
		limits:    Limits{MaxContextTokens: 0, CompactThreshold: 0.8},
		compactor: compactor,
		estimator: charEstimator{},
	}
	messages := []agentapi.Message{
		agentapi.SystemMessage("sys"),
		agentapi.UserMessage("only question"),
	}

	out := make(chan agentapi.Event, 10)
	_, err := a.compact(context.Background(), messages, compactionBudget{}, out)
	close(out)

	if err == nil {
		t.Fatal("compact must fail when there is nothing to summarize")
	}
	if agentapi.KindOf(err) != agentapi.ErrContextOverflow {
		t.Errorf("KindOf(err) = %q, want %q", agentapi.KindOf(err), agentapi.ErrContextOverflow)
	}
	if compactor.calls != 0 {
		t.Errorf("Compactor called %d times, want 0", compactor.calls)
	}
}

// TestCompact_PropagatesCompactorError checks that a failing Compactor call
// (e.g. the summarizing provider itself erroring) is reported as-is rather
// than swallowed.
func TestCompact_PropagatesCompactorError(t *testing.T) {
	t.Parallel()
	want := errors.New("summary provider is down")
	compactor := &stubCompactor{err: want}
	a := &Agent{
		limits:    Limits{MaxContextTokens: 0, CompactThreshold: 0.8},
		compactor: compactor,
		estimator: charEstimator{},
	}
	messages := []agentapi.Message{
		agentapi.SystemMessage("sys"),
		agentapi.UserMessage("first"),
		agentapi.AssistantMessage("first answer"),
		agentapi.UserMessage("second"),
	}

	out := make(chan agentapi.Event, 10)
	_, err := a.compact(context.Background(), messages, compactionBudget{}, out)
	close(out)

	if !errors.Is(err, want) {
		t.Errorf("compact error = %v, want it to wrap %v", err, want)
	}
}

func TestCharEstimator(t *testing.T) {
	t.Parallel()
	e := charEstimator{}
	messages := []agentapi.Message{agentapi.UserMessage("12345678")} // 8 chars
	if got, want := e.Estimate(messages), int64(2); got != want {
		t.Errorf("Estimate() = %d, want %d", got, want)
	}
}

// TestCompact_ReplacesPreviousSummary checks that an earlier summary is
// part of the body of the next compaction, not of the prefix: it is folded
// into the new summary instead of accumulating beside it.
func TestCompact_ReplacesPreviousSummary(t *testing.T) {
	t.Parallel()
	compactor := &stubCompactor{summary: "NEW"}
	messages := []agentapi.Message{
		agentapi.SystemMessage("sys"),
		agentapi.SummaryMessage("old"),
		agentapi.UserMessage("first question"),
		agentapi.AssistantMessage("first answer"),
		agentapi.UserMessage("second question"),
	}
	a := &Agent{
		limits:    Limits{MaxContextTokens: 0, CompactThreshold: 0.8},
		compactor: compactor,
		estimator: charEstimator{},
	}

	out := make(chan agentapi.Event, 10)
	result, err := a.compact(context.Background(), messages, compactionBudget{}, out)
	close(out)
	if err != nil {
		t.Fatalf("compact: %v", err)
	}

	if len(compactor.got) != 3 || !compactor.got[0].Summary || compactor.got[0].Text() != "old" {
		t.Fatalf("Compactor got %+v, want the old summary followed by the finished exchange", compactor.got)
	}
	if len(result) != 3 {
		t.Fatalf("result = %+v, want [system, NEW, second question]", result)
	}
	if result[1].Text() != "NEW" || !result[1].Summary {
		t.Errorf("result[1] = %+v, want the new summary", result[1])
	}
	summaries := 0
	for _, m := range result {
		if m.Summary {
			summaries++
		}
	}
	if summaries != 1 {
		t.Errorf("result holds %d summaries, want exactly 1", summaries)
	}
}

// TestCompact_OnlySummariesIsFatal checks the bound on the retry loop: a
// history whose whole body is already a summary cannot be shrunk by
// summarizing it again, so compact refuses instead of letting an
// overflowing provider spin forever.
func TestCompact_OnlySummariesIsFatal(t *testing.T) {
	t.Parallel()
	compactor := &stubCompactor{summary: "should not be called"}
	messages := []agentapi.Message{
		agentapi.SystemMessage("sys"),
		agentapi.SummaryMessage("old"),
		agentapi.UserMessage("only question"),
	}
	a := &Agent{
		limits:    Limits{MaxContextTokens: 0, CompactThreshold: 0.8},
		compactor: compactor,
		estimator: charEstimator{},
	}

	out := make(chan agentapi.Event, 10)
	_, err := a.compact(context.Background(), messages, compactionBudget{}, out)
	close(out)

	if err == nil {
		t.Fatal("compact must fail when the body is nothing but summaries")
	}
	if agentapi.KindOf(err) != agentapi.ErrContextOverflow {
		t.Errorf("KindOf(err) = %q, want %q", agentapi.KindOf(err), agentapi.ErrContextOverflow)
	}
	if compactor.calls != 0 {
		t.Errorf("Compactor called %d times, want 0", compactor.calls)
	}
}

// TestOccupancy_StaleBaselineFallsBackToEstimate pins the guard behind the
// B2 fix: the reset is the invariant, but a baseline left past the end of
// a shortened history must not slice out of range on the way there.
func TestOccupancy_StaleBaselineFallsBackToEstimate(t *testing.T) {
	t.Parallel()
	a := &Agent{estimator: charEstimator{}}
	messages := []agentapi.Message{agentapi.UserMessage("12345678")} // 2 tokens

	if got := a.occupancy(messages, 0, usageBaseline{inputTokens: 100, messages: 5}); got != 2 {
		t.Errorf("occupancy with a baseline past the end = %d, want the whole-history estimate 2", got)
	}
	if got := a.occupancy(messages, 0, usageBaseline{inputTokens: 100, messages: 1}); got != 100 {
		t.Errorf("occupancy with a baseline at the end = %d, want the reported usage 100", got)
	}
}

func TestCompactFallsBackToMarkedOutputAfterSummaryOverflow(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"summary", nil},
		{"summary overflow", agentapi.NewError(agentapi.ErrContextOverflow, "summary too large")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &stubCompactor{summary: "invoice 712 paid", err: tc.err}
			a := &Agent{compactor: c, estimator: charEstimator{}}
			log := "invoice 712 " + strings.Repeat("ø", 4096) + " paid"
			history := []agentapi.Message{
				agentapi.UserMessage("check invoice 712"),
				{Role: agentapi.RoleAssistant, ToolCalls: []agentapi.ToolCall{{ID: "q", Name: "lookup", Arguments: json.RawMessage(`{}`)}}},
				agentapi.TextResult("q", "lookup", log).Message(),
				agentapi.AssistantMessage("invoice 712 paid"),
				agentapi.UserMessage("verify only"),
			}
			out := make(chan agentapi.Event, 1)
			got, err := a.compact(t.Context(), history, compactionBudget{}, out)
			if err != nil || c.calls != 1 || c.got[2].Text() != log || len(out) != 1 {
				t.Fatalf("summary should see the original result first: %v", err)
			}
			if got[len(got)-1].Text() != "verify only" || history[2].Text() != log {
				t.Fatal("changed the task or the caller's history")
			}
			if tc.err == nil {
				if len(got) != 2 || !got[0].Summary || got[0].Text() != c.summary {
					t.Fatal("missing summary")
				}
			} else if len(got) != len(history) || got[2].ToolCallID != "q" || !strings.Contains(got[2].Text(), "output truncated") ||
				!strings.HasPrefix(got[2].Text(), "invoice 712 ") || !strings.HasSuffix(got[2].Text(), " paid") || !utf8.ValidString(got[2].Text()) {
				t.Fatal("missing marked fallback or damaged result")
			}
		})
	}
}
