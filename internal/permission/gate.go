package permission

import (
	"context"
	"fmt"

	"github.com/mrYush/hint/internal/tool"
	"github.com/mrYush/hint/pkg/agentapi"
)

// Gate is the permission decision for one run: a [Mode], the grants the
// user has made so far, and the [Prompter] that asks for new ones. It
// satisfies the agent loop's Authorizer interface.
type Gate struct {
	mode     Mode
	prompter Prompter
	grants   allowList
}

// New returns a Gate in mode that asks through p. A nil p is allowed and
// means every prompt is denied — the fail-closed answer for a run with
// nobody to ask.
func New(mode Mode, p Prompter) *Gate {
	return &Gate{mode: mode, prompter: p}
}

// Mode returns the gate's run mode.
func (g *Gate) Mode() Mode { return g.mode }

// Review decides whether call needs the user's confirmation and, when it
// does, builds the request to show. Calls the mode or an earlier "always"
// covers come back with ask == false and a
// minimal request; the preview — a diff, a command — is only built when
// the mode says the class asks. The allow-list is consulted after the
// preview because it needs the command text the preview carries; only
// execute-class calls can be granted, and their preview is the command
// itself, so nothing expensive is ever built for a call that a grant
// then silences.
func (g *Gate) Review(ctx context.Context, call agentapi.ToolCall, t agentapi.Tool) (agentapi.PermissionRequest, bool) {
	if !g.mode.Asks(t.Class()) {
		return agentapi.PermissionRequest{CallID: call.ID, Tool: call.Name, Class: t.Class(), Summary: call.Name}, false
	}
	req := tool.Describe(ctx, call, t)
	if g.mode != ModeStrict && g.grants.allows(req) {
		return req, false
	}
	// The label is decided here, where the allow-list rules live, and
	// travels with the request: an RPC client renders it, it does not
	// recompute it.
	req.Always = g.alwaysLabel(req)
	return req, true
}

// Authorize asks the prompter about req and records an "always" answer.
// It returns whether the call may run. If prompting fails, it returns an
// error without allowing the call or recording a grant; an ended context
// takes priority over the prompter's error.
func (g *Gate) Authorize(ctx context.Context, req agentapi.PermissionRequest) (bool, error) {
	if g.prompter == nil {
		return false, nil
	}
	if req.Always == "" {
		// Review labels every request it asks about; a caller that built
		// the request itself gets the same policy applied here.
		req.Always = g.alwaysLabel(req)
	}
	decision, err := g.prompter.Prompt(ctx, Ask{Request: req})
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, fmt.Errorf("permission prompt: %w", err)
	}
	switch decision {
	case Allow:
		return true, nil
	case AllowAlways:
		if g.mode != ModeStrict {
			g.grants.grant(req)
		}
		return true, nil
	case Deny:
		return false, nil
	default:
		return false, nil
	}
}

// alwaysLabel describes what "always" would remember for req, or "" when
// the option is not offered — every write, and a command without a
// scope (see [CommandScope]).
func (g *Gate) alwaysLabel(req agentapi.PermissionRequest) string {
	if g.mode == ModeStrict || req.Class != agentapi.ClassExecute {
		return ""
	}
	scope := CommandScope(req.Detail)
	if scope == "" {
		return ""
	}
	return fmt.Sprintf("commands starting with %q", scope)
}
