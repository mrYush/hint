package shell

import (
	"context"
	"fmt"
	"strings"

	"github.com/mrYush/hint/internal/rpc"
)

// Sandbox executes an operator command. The rest of an exact script is kept verbatim.
func Sandbox(ctx context.Context, cl *rpc.Client, session, line, token string) (rpc.SandboxStatus, error) {
	raw := strings.TrimSpace(strings.TrimPrefix(line, "/sandbox"))
	p := rpc.SandboxRequest{SessionID: session, Action: raw}
	switch {
	case raw == "":
		p.Action = "status"
	case raw == "host" || raw == "on" || raw == "status":
	case raw == "confirm" && token != "":
		p.Token = token
	case strings.HasPrefix(raw, "once "):
		p.Action = "preview"
		p.Command = strings.TrimPrefix(raw, "once ")
	default:
		return rpc.SandboxStatus{}, fmt.Errorf("usage: /sandbox [status|host|on|once <exact command>|confirm]")
	}
	s, err := cl.Sandbox(ctx, p)
	if s.Token != "" {
		s.Text += "\nType /sandbox confirm to authorize this command."
	}
	return s, err
}
