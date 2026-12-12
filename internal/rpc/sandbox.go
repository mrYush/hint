package rpc

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

// SandboxRequest operates on the calling connection's shell privileges.
type SandboxRequest struct {
	SessionID string `json:"session_id"`
	Action    string `json:"action"`
	Repo      string `json:"repo,omitempty"`
	Command   string `json:"command,omitempty"`
	Token     string `json:"token,omitempty"`
}

// SandboxStatus reports execution policy on the core host.
type SandboxStatus struct {
	Host  bool   `json:"host"`
	Text  string `json:"text"`
	Token string `json:"token,omitempty"`
}

// SandboxSession resolves the root against live workspace membership.
type SandboxSession interface {
	ShellRoot(repo string) (id, path string, verify func() error, err error)
	ShellBackend() string
}

type shellGrant struct {
	session, root, path, command, token string
	expires                             time.Time
	verify                              func() error
	used                                atomic.Bool
}

type shellKey struct{}
type turnShell struct {
	host  bool
	once  *shellGrant
	owner string
}

// HostScope returns the confirmation scope for a host command approved on this connection.
// Consuming a one-use grant is atomic even when a tool batch contains identical commands.
func HostScope(ctx context.Context, root, command string, timeoutSeconds int, consume bool) (owner string, once bool) {
	policy, _ := ctx.Value(shellKey{}).(turnShell)
	if policy.host {
		return policy.owner, false
	}
	g := policy.once
	if g == nil || timeoutSeconds < 0 || timeoutSeconds > 60 || root != g.root || command != g.command || time.Now().After(g.expires) || g.used.Load() || g.verify() != nil {
		return "", false
	}
	if consume && !g.used.CompareAndSwap(false, true) {
		return "", false
	}
	return policy.owner, true
}

// Sandbox inspects or changes the current connection's authorities for a session.
func (c *Client) Sandbox(ctx context.Context, p SandboxRequest) (SandboxStatus, error) {
	var s SandboxStatus
	err := c.call(ctx, "session.sandbox", p, &s)
	var remote *Error
	if errors.As(err, &remote) && remote.Code == CodeMethodNotFound {
		return s, fmt.Errorf("this core does not support shell isolation: %w", err)
	}
	return s, err
}

func (c *conn) resetShell() {
	c.shellOwner = ""
	c.hostSession = ""
	c.shellPreview = nil
	c.shellOnce = nil
}

func (c *conn) sessionSandbox(req request) {
	var p SandboxRequest
	if err := unmarshalParams(req.Params, &p); err != nil || p.SessionID == "" {
		_ = c.writeError(req.ID, errCode(CodeInvalidParams, "a session is required"))
		return
	}
	sess, ok := c.srv.lookup(p.SessionID).(SandboxSession)
	if !ok {
		_ = c.writeError(req.ID, errCode(CodeNotFound, "sandbox session unavailable"))
		return
	}
	if p.Action != "status" && c.srv.busy(p.SessionID) {
		_ = c.writeError(req.ID, errCode(CodeBusy, "change shell policy between turns"))
		return
	}
	var out SandboxStatus
	switch p.Action {
	case "status":
		if g := c.shellPreview; g != nil && g.session == p.SessionID && time.Now().Before(g.expires) && g.verify() == nil {
			out.Token = g.token
			out.Text = hostPreviewText(g.path, g.command)
		}
		if g := c.shellOnce; g != nil && g.session == p.SessionID && time.Now().Before(g.expires) && g.verify() == nil {
			out.Text = hostAuthorizedText(g)
		}
	case "on":
		c.resetShell()
	case "host", "preview", "confirm":
		if !c.srv.AllowHostShell {
			_ = c.writeError(req.ID, errCode(CodeUnauthorized, "host execution disabled by the core owner"))
			return
		}
		switch p.Action {
		case "host":
			c.resetShell()
			c.hostSession = p.SessionID
		case "preview":
			// Switching to a one-command grant revokes the broader session grant.
			c.resetShell()
			if strings.TrimSpace(p.Command) == "" {
				_ = c.writeError(req.ID, errCode(CodeInvalidParams, "supply the exact shell command"))
				return
			}
			id, path, verify, err := sess.ShellRoot(p.Repo)
			if err != nil {
				_ = c.writeError(req.ID, engineError(err))
				return
			}
			g := &shellGrant{session: p.SessionID, root: id, path: path, command: p.Command, verify: verify, token: rand.Text(), expires: time.Now().Add(2 * time.Minute)}
			c.shellPreview = g
			out.Token = g.token
			out.Text = hostPreviewText(path, p.Command)
		case "confirm":
			g := c.shellPreview
			c.shellPreview = nil
			if g == nil || p.Token != g.token || g.session != p.SessionID || time.Now().After(g.expires) || g.verify() != nil {
				_ = c.writeError(req.ID, errCode(CodeInvalidParams, "host preview expired or changed"))
				return
			}
			c.shellOnce = g
			out.Text = hostAuthorizedText(g)
		}
	default:
		_ = c.writeError(req.ID, errCode(CodeInvalidParams, "unknown sandbox action"))
		return
	}
	out.Host = c.hostSession == p.SessionID
	if out.Text == "" {
		if out.Host {
			out.Text = "HOST: shell commands run with your OS permissions on the core host. They can access your files, credentials and network. Use /sandbox on to restore isolation."
		} else {
			out.Text = sess.ShellBackend()
		}
	}
	_ = c.writeResult(req.ID, out)
}

func hostAuthorizedText(g *shellGrant) string {
	return fmt.Sprintf("One exact HOST command is authorized for the next turn on this connection in %q until %s. Use /sandbox on to revoke it.\n%s", g.path, g.expires.UTC().Format(time.RFC3339), g.command)
}

func hostPreviewText(path, command string) string {
	return fmt.Sprintf("Run once on the CORE HOST in %q with your OS permissions. The foreground shell has a 60-second timeout. Host services or detached work can outlive it.\n%s", path, command)
}

// CoreSandbox returns backend status without opening a session or running a command.
func (c *Client) CoreSandbox(ctx context.Context) (SandboxStatus, error) {
	var s SandboxStatus
	err := c.call(ctx, "core.sandbox", nil, &s)
	return s, err
}
