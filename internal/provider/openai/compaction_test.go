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
