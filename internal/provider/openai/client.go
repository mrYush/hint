// Package openai implements agentapi.ChatProvider over the OpenAI Chat
// Completions dialect: streaming SSE responses and tool calls, spoken by
// OpenAI itself, Azure's /openai/v1 surface, OpenRouter, vLLM, LM Studio,
// aggregator gateways, and Ollama's /v1 endpoint.
//
// The client is hand-rolled over net/http rather than an SDK on purpose:
// fixture tests replay recorded byte streams, error mapping is explicit, and
// the dialect quirks (tool-call fragments, usage chunks, gateway error
// events) stay visible in this package instead of inside a dependency.
package openai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/mrYush/hint/internal/config"
	"github.com/mrYush/hint/pkg/agentapi"
)

const (
	// completionsPath is appended to the profile's base URL.
	completionsPath = "/chat/completions"
	// responseHeaderTimeout bounds the wait for the first response byte
	// (time-to-first-token on a cold model can be tens of seconds) unless
	// the profile sets header_timeout. The overall request deliberately
	// has no deadline: a healthy stream may run for minutes.
	responseHeaderTimeout = 60 * time.Second
)

// Client is an agentapi.ChatProvider speaking the Chat Completions dialect.
// It holds no per-request state, so one instance is safe for concurrent use.
type Client struct {
	profile     config.Profile
	url         string
	http        *http.Client
	log         *slog.Logger
	idleTimeout time.Duration
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient replaces the default HTTP client; tests inject an
// httptest-backed one.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) {
		if h != nil {
			c.http = h
		}
	}
}

// WithSlogLogger installs a structured logger; nil keeps the discard logger.
func WithSlogLogger(logger *slog.Logger) Option {
	return func(c *Client) {
		if logger != nil {
			c.log = logger
		}
	}
}

// WithIdleTimeout overrides how long the stream may stay silent between
// chunks before it is treated as stalled. Zero keeps the default.
func WithIdleTimeout(d time.Duration) Option {
	return func(c *Client) { c.idleTimeout = d }
}

// New returns a Client for the given profile.
func New(profile config.Profile, opts ...Option) *Client {
	c := &Client{
		profile: profile,
		url:     completionsURL(profile.BaseURL),
		http:    defaultHTTPClient(profile.HeaderTimeout),
		log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// reasoningOrigin keeps endpoint credentials out of journal metadata.
func reasoningOrigin(p config.Profile) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(p.Name+"\x00"+completionsURL(p.BaseURL))))
}

// completionsURL joins the base URL with the completions path, tolerating a
// base that already names it (gateways and copy-pasted configs).
func completionsURL(base string) string {
	base = strings.TrimRight(base, "/")
	if strings.HasSuffix(base, completionsPath) {
		return base
	}
	return base + completionsPath
}

// defaultHTTPClient builds the client used when the caller injects none. The
// zero http.Client would work but has no header timeout, so a provider that
// accepts the connection and never answers would hang the run forever.
// headerTimeout is the profile's override; zero keeps the default.
func defaultHTTPClient(headerTimeout time.Duration) *http.Client {
	if headerTimeout <= 0 {
		headerTimeout = responseHeaderTimeout
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = headerTimeout
	return &http.Client{Transport: transport}
}

// Name implements agentapi.ChatProvider.
func (c *Client) Name() string { return c.profile.Name }

// ContextWindow returns this profile's configured token window.
func (c *Client) ContextWindow() int { return c.profile.ContextWindow }

// OmitsReasoning reports whether this request excludes reasoning from the wire.
func (c *Client) OmitsReasoning(req agentapi.ChatRequest) bool {
	return !replaysToolReasoning(c.profile.DeepSeekThinking(), req)
}

// ReplayOrigin identifies the history this profile can continue with tools.
func (c *Client) ReplayOrigin() string {
	if c.profile.DeepSeekThinking() != config.ThinkingEnabled {
		return ""
	}
	return reasoningOrigin(c.profile)
}

// Stream implements agentapi.ChatProvider. It validates and sends the
// request; a non-nil error means the stream never started (bad request,
// transport failure, HTTP error status). Once a channel is returned, all
// further failures arrive on it as a terminal ChatError.
func (c *Client) Stream(ctx context.Context, req agentapi.ChatRequest) (<-chan agentapi.ChatEvent, error) {
	if err := req.Validate(); err != nil {
		return nil, c.attributed(agentapi.WrapError(agentapi.ErrInvalidRequest, err, "invalid chat request"))
	}
	model := req.Model
	if model == "" {
		model = c.profile.Model
	}
	wire, err := convertRequest(model, c.profile, req)
	if err != nil {
		return nil, c.attributed(err)
	}
	names, err := wire.mapToolNames()
	if err != nil {
		return nil, c.attributed(agentapi.WrapError(agentapi.ErrInvalidRequest, err, "map tool names"))
	}
	if c.profile.MaxTokensField == config.FieldMaxCompletionTokens {
		wire.MaxCompletionTokens, wire.MaxTokens = wire.MaxTokens, 0
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return nil, c.attributed(agentapi.WrapError(agentapi.ErrInvalidRequest, err, "encode request"))
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return nil, c.attributed(agentapi.WrapError(agentapi.ErrInvalidRequest, err, "build request"))
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if c.profile.APIKey != "" {
		// A keyless profile (local Ollama, LM Studio) must not send an empty
		// Bearer header — some servers reject it.
		httpReq.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
	}
	// Gateways can echo even fragments of a rejected request. Classify their
	// errors as usual, then suppress untrusted detail before logging or RPC.
	privateReplay := false
	for _, m := range wire.Messages {
		if m.ReasoningContent != nil && *m.ReasoningContent != "" {
			privateReplay = true
			break
		}
	}
	if c.log.Enabled(ctx, slog.LevelDebug) {
		// The HTTP body is already encoded. Omit private traces from the log
		// without changing the request or the caller's replay history.
		for i := range wire.Messages {
			wire.Messages[i].ReasoningContent = nil
		}
		if safe, err := json.Marshal(wire); err != nil {
			c.debugf("cannot encode debug request: %v", err)
		} else {
			c.debugf("POST %s model=%s key=%s body=%s", c.url, model, config.Mask(c.profile.APIKey), safe)
		}
	}

	client := c.http
	if wire.Thinking != nil && wire.Thinking.Type == config.ThinkingEnabled && len(req.Tools) > 0 {
		// A 307 or 308 could forward the entire replay body to another endpoint.
		local := *client
		local.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &local
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, c.attributed(transportError(err))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer func() { _ = resp.Body.Close() }()
		e := c.attributed(statusError(resp))
		if privateReplay {
			e.Message = fmt.Sprintf("HTTP %d: provider error details withheld during reasoning replay", e.StatusCode)
		}
		c.debugf("response %d from %s: %s", resp.StatusCode, c.profile.Name, e.Message)
		return nil, e
	}
	c.debugf("response %d", resp.StatusCode)

	events := make(chan agentapi.ChatEvent)
	go c.readStream(ctx, resp, events, names, privateReplay, req.RequireComplete)
	return events, nil
}

// attributed stamps the profile name onto an error, whatever shape it
// arrived in.
func (c *Client) attributed(err error) *agentapi.Error {
	var e *agentapi.Error
	if !asAgentError(err, &e) {
		e = agentapi.WrapError(agentapi.KindOf(err), err, "provider failure")
	}
	return e.WithProvider(c.profile.Name)
}

func (c *Client) debugf(format string, args ...any) {
	if c.log.Enabled(context.Background(), slog.LevelDebug) {
		c.log.Debug(fmt.Sprintf(format, args...))
	}
}
