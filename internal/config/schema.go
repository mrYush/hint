package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// KeyType is the kind of value a config key holds; it decides how an
// answer typed by the user is checked and how it is written.
type KeyType int

// The key types.
const (
	// TypeString is free text.
	TypeString KeyType = iota
	// TypeInt is a whole number, at least Key.Min.
	TypeInt
	// TypeBool is true or false.
	TypeBool
	// TypeDuration is a Go duration with units: 90s, 15m.
	TypeDuration
	// TypeEnum is one of Key.Enum.
	TypeEnum
	// TypeSecret is a string that is never echoed: an API key.
	TypeSecret
)

// Key describes one key of the config file. The table of them in [Keys]
// is the one place that says which keys exist: the interactive setup,
// `hint config` and the TUI's /config build on it, and a test checks it
// against the loader's structs and against config.example.yaml.
type Key struct {
	// Path is the key as written on the command line: "overview.depth",
	// "default_provider", or "providers.*.model" for a profile field,
	// where * is the profile name.
	Path string
	Type KeyType
	// Enum are the allowed values of a TypeEnum key.
	Enum []string
	// Min is the smallest allowed value of a TypeInt key.
	Min int
	// Default is the value that applies when no layer sets the key, as
	// the user would write it; empty when there is none.
	Default string
	// Required marks a profile field a profile cannot be used without
	// and that has no default: the setup form refuses to save it empty.
	Required bool
	// Env and Flag are the overlays that beat the files, when there are.
	Env, Flag string
	Help      string
}

// profilePrefix starts the path of every profile field.
const profilePrefix = "providers.*."

// Profile reports whether the key is a field of a provider profile, and
// returns the field name.
func (k Key) Profile() (field string, ok bool) {
	return strings.CutPrefix(k.Path, profilePrefix)
}

// keys is the table. Order is the order of config.example.yaml and of
// the setup form.
var keys = []Key{
	{Path: "providers.*.kind", Type: TypeEnum, Enum: []string{string(KindOpenAI), string(KindOllama)}, Default: string(KindOpenAI),
		Help: "API dialect: openai (Chat Completions) or ollama (no key needed)"},
	{Path: "providers.*.base_url", Type: TypeString, Default: defaultVLLMBaseURL, Env: "HINT_API_URL", Flag: "--api-url",
		Help: "endpoint; hint appends /chat/completions. Default: a vLLM-style server on this machine; for ollama " + defaultOllamaBaseURL},
	{Path: "providers.*.api_key", Type: TypeSecret, Env: "HINT_API_KEY", Flag: "--api-key",
		Help: "the provider's key, or ${VAR} to read it from the environment; required for openai"},
	{Path: "providers.*.model", Type: TypeString, Required: true, Env: "HINT_MODEL", Flag: "--model",
		Help: "model name, required: a server serves what was loaded into it (hint models lists them)"},
	{Path: "providers.*.context_window", Type: TypeInt, Min: 1, Env: "HINT_CONTEXT_WINDOW", Flag: "--context-window",
		Help: "the model's context size in tokens; sizes the compaction"},
	{Path: "providers.*.header_timeout", Type: TypeDuration, Default: "60s",
		Help: "how long to wait for response headers, with units (90s, 15m); raise it for a slow local server"},
	{Path: "providers.*.thinking", Type: TypeEnum, Enum: []string{ThinkingEnabled, ThinkingDisabled}, Help: "DeepSeek thinking mode (enabled by default for compatible profiles)"},
	{Path: "providers.*.deepseek_replay", Type: TypeBool, Default: "false", Help: "opt an OpenAI gateway into DeepSeek thinking and tool-history replay"},
	{Path: "providers.*.max_tokens_field", Type: TypeEnum, Enum: []string{FieldMaxTokens, FieldMaxCompletionTokens}, Default: FieldMaxTokens,
		Help: "the request field for a reply's token limit; OpenAI's reasoning models (o-series, gpt-5) need max_completion_tokens"},
	{Path: "default_provider", Type: TypeString, Env: "HINT_PROVIDER", Flag: "--provider",
		Help: "the profile a run uses; optional with a single profile"},
	{Path: "fallback_provider", Type: TypeString, Env: "HINT_FALLBACK_PROVIDER",
		Help: "the profile tried when the default one is unreachable"},
	{Path: "autonomy", Type: TypeEnum, Enum: []string{AutonomyInteractive, AutonomyDelegated}, Default: AutonomyInteractive, Flag: "--autonomy",
		Help: "task decisions, global config only. Delegation never grants tool permissions"},
	{Path: "instructions.budget", Type: TypeInt, Min: 1, Default: strconv.Itoa(DefaultInstructionBudget), Env: "HINT_INSTRUCTION_BUDGET", Flag: "--instruction-budget",
		Help: "bytes all HINT.md / AGENTS.md / CLAUDE.md files may take together"},
	{Path: "instructions.summarize", Type: TypeBool, Default: "false", Env: "HINT_INSTRUCTIONS_SUMMARIZE", Flag: "--summarize-instructions",
		Help: "let the model summarize instruction files that do not fit even as outlines"},
	{Path: "overview.depth", Type: TypeInt, Min: 0, Default: strconv.Itoa(DefaultOverviewDepth), Env: "HINT_OVERVIEW_DEPTH", Flag: "--overview-depth",
		Help: "directory levels listed in the system prompt; 0 for none"},
	{Path: "overview.max_entries", Type: TypeInt, Min: 1, Default: strconv.Itoa(DefaultOverviewEntries), Env: "HINT_OVERVIEW_ENTRIES", Flag: "--overview-entries",
		Help: "cap on the entries the overview lists"},
	{Path: "completion.mode", Type: TypeEnum, Enum: []string{string(CompletionOff), string(CompletionTab), string(CompletionIdle), string(CompletionBoth)}, Default: string(CompletionOff), Env: "HINT_COMPLETION_MODE", Flag: "--completion",
		Help: "when the TUI asks a model to continue what you type: never, on Tab, after a pause, or both"},
	{Path: "completion.profile", Type: TypeString,
		Help: "the profile that answers completions; empty means the session's own"},
	{Path: "completion.model", Type: TypeString,
		Help: "the model for completions, overriding the profile's; empty keeps the profile's"},
	{Path: "completion.idle_after", Type: TypeDuration, Default: DefaultCompletionIdleAfter.String(),
		Help: "the pause in typing that triggers a request in the idle mode"},
	{Path: "completion.warn_after", Type: TypeDuration, Default: DefaultCompletionWarnAfter.String(),
		Help: "how long a completion may take before the TUI says the model is slow"},
	{Path: "secrets.store", Type: TypeEnum, Enum: []string{string(StoreAuto), string(StoreKeyring), string(StoreFile)}, Default: string(StoreAuto),
		Help: "where setup puts an API key: the OS secret store when it answers, else the 0600 config file (auto); keyring or file insist"},
}

// Keys returns the table of config keys. The slice is a copy.
func Keys() []Key { return slices.Clone(keys) }

// ProfileKeys returns the profile fields, in table order.
func ProfileKeys() []Key {
	var out []Key
	for _, k := range keys {
		if _, ok := k.Profile(); ok {
			out = append(out, k)
		}
	}
	return out
}

// LookupKey resolves a path as typed by the user. A profile field is
// written providers.<name>.<field>; profile is then the name.
func LookupKey(path string) (k Key, profile string, err error) {
	if rest, ok := strings.CutPrefix(path, "providers."); ok {
		name, field, ok := strings.Cut(rest, ".")
		if !ok || name == "" || strings.Contains(field, ".") {
			return Key{}, "", fmt.Errorf("a profile field is providers.<profile>.<field>, not %q", path)
		}
		for _, k := range keys {
			if f, ok := k.Profile(); ok && f == field {
				return k, name, nil
			}
		}
		return Key{}, "", fmt.Errorf("profiles have no field %q (hint config keys lists them)", field)
	}
	for _, k := range keys {
		if k.Path == path {
			return k, "", nil
		}
	}
	return Key{}, "", fmt.Errorf("unknown key %q (hint config keys lists them)", path)
}

// Normalize checks value against the key's type and returns it in the
// form it is written. An empty value is an error; to remove a key, unset
// it.
func (k Key) Normalize(value string) (string, error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return "", fmt.Errorf("%s needs a value", k.Path)
	}
	switch k.Type {
	case TypeInt:
		n, err := strconv.Atoi(v)
		if err != nil {
			return "", fmt.Errorf("%s must be a whole number, not %q", k.Path, v)
		}
		if n < k.Min {
			return "", fmt.Errorf("%s must be at least %d", k.Path, k.Min)
		}
		return strconv.Itoa(n), nil
	case TypeBool:
		b, err := strconv.ParseBool(v)
		if err != nil {
			return "", fmt.Errorf("%s must be true or false, not %q", k.Path, v)
		}
		return strconv.FormatBool(b), nil
	case TypeDuration:
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return "", fmt.Errorf("%s must be a positive duration with units (90s, 15m), not %q", k.Path, v)
		}
		return v, nil
	case TypeEnum:
		if !slices.Contains(k.Enum, v) {
			return "", fmt.Errorf("%s must be one of %s, not %q", k.Path, strings.Join(k.Enum, ", "), v)
		}
		return v, nil
	case TypeString, TypeSecret:
	}
	return v, nil
}
