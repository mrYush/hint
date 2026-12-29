package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Flags carries CLI overrides. Nil numeric/bool pointers mean the flag was
// not provided; explicit zero and false remain distinguishable from absence.
type Flags struct {
	Autonomy              string
	Provider              string
	APIURL                string
	APIKey                string
	Model                 string
	ContextWindow         *int
	InstructionBudget     *int
	OverviewDepth         *int
	OverviewEntries       *int
	SummarizeInstructions *bool
	Completion            string
}

// Options are the external inputs of LoadFrom. Everything the loader touches
// outside its arguments — home directory, working directory, environment —
// is injected here, so tests run against a map and t.TempDir() instead of
// process-global state.
type Options struct {
	HomeDir    string
	WorkingDir string
	LookupEnv  func(string) (string, bool)
	Flags      Flags
	// Keyring resolves api_key: keyring:<account> references. Nil means
	// no secret store in this process: such a reference yields no key.
	Keyring Keyring
	// Draft skips the final validation: the configuration as the files,
	// the environment and the flags say, for setup to show and complete.
	// A draft may name no usable profile; errors reading or parsing a
	// file are still errors.
	Draft bool
}

// Load resolves configuration against the real process environment.
func Load(flags Flags) (*Config, error) {
	opts, err := processOptions(flags)
	if err != nil {
		return nil, err
	}
	return LoadFrom(opts)
}

// LoadDraft is Load without the final validation (Options.Draft): what
// setup and `hint config` show and edit when a profile has no key or no
// model yet — the very cases they exist for.
func LoadDraft(flags Flags) (*Config, error) {
	opts, err := processOptions(flags)
	if err != nil {
		return nil, err
	}
	opts.Draft = true
	return LoadFrom(opts)
}

// processOptions are the Options of the running process.
func processOptions(flags Flags) (Options, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "" // no home directory: global config is simply not read
	}
	wd, err := os.Getwd()
	if err != nil {
		return Options{}, fmt.Errorf("resolving working directory: %w", err)
	}
	return Options{
		HomeDir:    home,
		WorkingDir: wd,
		LookupEnv:  os.LookupEnv,
		Flags:      flags,
		Keyring:    OSKeyring{},
	}, nil
}

// LoadFrom resolves configuration from the given inputs.
//
// Field priority, highest first: CLI flags → HINT_* environment → project
// ./.hint/config.yaml → global ~/.config/hint/config.yaml → built-in
// defaults. The default profile NAME is resolved first (--provider →
// HINT_PROVIDER → files), and only then are the field overlays (HINT_API_*,
// --api-*) applied to that selected profile — so an overlay always lands on
// the profile the run will actually use, and never on the fallback.
func LoadFrom(opts Options) (*Config, error) {
	l := &loader{opts: opts}
	if l.opts.LookupEnv == nil {
		l.opts.LookupEnv = func(string) (string, bool) { return "", false }
	}

	global, err := l.readGlobal()
	if err != nil {
		return nil, err
	}
	project, err := l.readProject()
	if err != nil {
		return nil, err
	}

	// A checkout cannot decide whether the user delegated task decisions.
	if project.Autonomy != "" {
		l.warnf("ignoring project autonomy setting. Use the global config or --autonomy")
	}
	autonomy := global.Autonomy
	if opts.Flags.Autonomy != "" {
		autonomy = opts.Flags.Autonomy
	}
	if autonomy == "" {
		autonomy = AutonomyInteractive
	}
	key, _, err := LookupKey("autonomy")
	if err != nil {
		return nil, err
	}
	autonomy, err = key.Normalize(autonomy)
	if err != nil {
		if !opts.Draft {
			return nil, err
		}
		l.warnf("%v", err)
		autonomy = AutonomyInteractive
	}

	merged := l.mergeFiles(global, project)
	l.expand(&merged)

	cfg := &Config{
		Providers:        make([]Profile, 0, len(merged.Providers)),
		DefaultProvider:  merged.DefaultProvider,
		FallbackProvider: merged.FallbackProvider,
		Autonomy:         autonomy,
	}
	for _, p := range merged.Providers {
		prof := Profile{
			Name:     p.Name,
			Kind:     Kind(p.Kind),
			BaseURL:  p.BaseURL,
			APIKey:   p.APIKey,
			Model:    p.Model,
			KeyFrom:  p.keyFrom,
			KeyRef:   p.keyRef,
			KeyError: p.keyErr,

			MaxTokensField: p.MaxTokensField,
			Thinking:       p.Thinking,
		}
		if p.DeepSeekReplay != nil {
			prof.DeepSeekReplay = *p.DeepSeekReplay
		}
		if p.ContextWindow != nil {
			prof.ContextWindow = *p.ContextWindow
		}
		if p.HeaderTimeout != nil {
			prof.HeaderTimeout = *p.HeaderTimeout
		}
		cfg.Providers = append(cfg.Providers, prof)
	}
	cfg.MCPServers = buildMCPServers(merged.MCPServers)

	l.applyEnvScalars(cfg)
	if opts.Flags.Provider != "" {
		cfg.DefaultProvider = opts.Flags.Provider
	}

	l.synthesizeIfEmpty(cfg)
	if cfg.DefaultProvider == "" && len(cfg.Providers) == 1 {
		cfg.DefaultProvider = cfg.Providers[0].Name
	}

	if err := l.overlaySelected(cfg); err != nil {
		return nil, l.withDiagnostics(err)
	}
	applyKindDefaults(cfg)
	if err := l.resolveLimits(cfg, merged); err != nil {
		return nil, l.withDiagnostics(err)
	}

	// Normalize the effective fallback for both display and execution.
	if cfg.FallbackProvider != "" && cfg.FallbackProvider == cfg.DefaultProvider {
		l.warnf("fallback_provider %q equals default_provider and was ignored", cfg.FallbackProvider)
		cfg.FallbackProvider = ""
	}

	if !opts.Draft {
		if err := l.validate(cfg); err != nil {
			return nil, l.withDiagnostics(err)
		}
	}
	cfg.Warnings = l.warnings
	return cfg, nil
}

// loader threads Options and accumulated warnings through the pipeline.
type loader struct {
	opts       Options
	warnings   []string
	missingEnv []missingEnvReference
	// keyEnv collects the ${VAR} names api_key values referred to.
	keyEnv []string
	// mcpSecrets collects the expanded MCP header and env values, and the
	// values of the ${VAR} references inside them, for Config.Secrets.
	mcpSecrets []string
}

func (l *loader) warnf(format string, args ...any) {
	l.warnings = append(l.warnings, fmt.Sprintf(format, args...))
}

// missingEnvReference keeps diagnostics independent of their display format.
// Only the field and variable name are retained, never expanded values.
type missingEnvReference struct {
	field    string
	variable string
}

func (d missingEnvReference) String() string {
	return fmt.Sprintf("%s: environment variable %s is not set", d.field, d.variable)
}

func (l *loader) warnMissingEnv(field, variable string) {
	d := missingEnvReference{field: field, variable: variable}
	if slices.Contains(l.missingEnv, d) {
		return
	}
	l.missingEnv = append(l.missingEnv, d)
	l.warnings = append(l.warnings, d.String())
}

// withDiagnostics preserves missing references even when loading fails.
func (l *loader) withDiagnostics(err error) error {
	if len(l.missingEnv) == 0 {
		return err
	}
	messages := make([]string, 0, len(l.missingEnv))
	for _, d := range l.missingEnv {
		messages = append(messages, d.String())
	}
	return fmt.Errorf("%w (%s)", err, strings.Join(messages, "; "))
}

// env returns the value of a set, non-empty environment variable. A variable
// set to the empty string is treated as unset.
func (l *loader) env(name string) (string, bool) {
	v, ok := l.opts.LookupEnv(name)
	if !ok || v == "" {
		return "", false
	}
	return v, true
}

// fileConfig mirrors the YAML schema of one config file, including the
// legacy flat keys that migrate() folds into a profile.
type fileConfig struct {
	Autonomy         string        `yaml:"autonomy"`
	Providers        []fileProfile `yaml:"providers"`
	DefaultProvider  string        `yaml:"default_provider"`
	FallbackProvider string        `yaml:"fallback_provider"`

	// Project-context limits. Pointers so that a file can set an explicit
	// 0 (overview: {depth: 0} switches the overview off) and still be told
	// apart from a file that says nothing.
	Instructions fileInstructions `yaml:"instructions"`
	Overview     fileOverview     `yaml:"overview"`
	Completion   fileCompletion   `yaml:"completion"`
	Secrets      fileSecrets      `yaml:"secrets"`
	MCPServers   fileMCPServers   `yaml:"mcp_servers"`

	// Legacy flat schema (pre-WP0.2).
	APIURL string `yaml:"api_url"`
	APIKey string `yaml:"api_key"`
	Model  string `yaml:"model"`
}

type fileProfile struct {
	Name          string `yaml:"name"`
	Kind          string `yaml:"kind"`
	BaseURL       string `yaml:"base_url"`
	APIKey        string `yaml:"api_key"`
	Model         string `yaml:"model"`
	ContextWindow *int   `yaml:"context_window"`
	// HeaderTimeout is a Go duration string ("90s", "15m"); yaml.v3
	// refuses a bare number for a time.Duration, so units are mandatory.
	HeaderTimeout  *time.Duration `yaml:"header_timeout"`
	Thinking       string         `yaml:"thinking"`
	DeepSeekReplay *bool          `yaml:"deepseek_replay"`
	MaxTokensField string         `yaml:"max_tokens_field"`
	// keyFrom, keyRef and keyErr are filled by expand: where APIKey came
	// from, and why a reference yielded nothing.
	keyFrom, keyRef string
	keyErr          error
}

type fileInstructions struct {
	Budget    *int  `yaml:"budget"`
	Summarize *bool `yaml:"summarize"`
}

type fileOverview struct {
	Depth      *int `yaml:"depth"`
	MaxEntries *int `yaml:"max_entries"`
}

type fileSecrets struct {
	Store string `yaml:"store"`
}

type fileCompletion struct {
	Mode      string         `yaml:"mode"`
	Profile   string         `yaml:"profile"`
	Model     string         `yaml:"model"`
	IdleAfter *time.Duration `yaml:"idle_after"`
	WarnAfter *time.Duration `yaml:"warn_after"`
}

// fileMCPServers is the `mcp_servers:` mapping. It is decoded from a
// yaml.Node rather than a map so that its order survives: the schema
// budget hides whole servers in config order, which must not depend on
// Go's map iteration.
type fileMCPServers []fileMCPServer

// fileMCPServer mirrors one mcp_servers entry. Name is the mapping key,
// so the field itself is not decoded.
type fileMCPServer struct {
	Name           string            `yaml:"-"`
	Transport      string            `yaml:"transport"`
	Command        string            `yaml:"command"`
	Args           []string          `yaml:"args"`
	Env            map[string]string `yaml:"env"`
	URL            string            `yaml:"url"`
	Headers        map[string]string `yaml:"headers"`
	Permission     string            `yaml:"permission"`
	Timeout        *time.Duration    `yaml:"timeout"`
	Tools          *fileMCPTools     `yaml:"tools"`
	Resources      []string          `yaml:"resources"`
	DescriptionMax *int              `yaml:"description_max"`
	Project        bool              `yaml:"-"`
}

type fileMCPTools struct {
	Allow []string `yaml:"allow"`
	Deny  []string `yaml:"deny"`
}

// buildMCPServers converts the file shape into the resolved shape, copying
// the maps and slices so that a later edit of the raw file data cannot
// change the loaded configuration.
func buildMCPServers(in []fileMCPServer) []MCPServer {
	out := make([]MCPServer, 0, len(in))
	for _, s := range in {
		srv := MCPServer{
			Name:       s.Name,
			Transport:  s.Transport,
			Command:    s.Command,
			Args:       append([]string(nil), s.Args...),
			Env:        cloneStrings(s.Env),
			URL:        s.URL,
			Headers:    cloneStrings(s.Headers),
			Permission: s.Permission,
			Resources:  append([]string(nil), s.Resources...),
			Project:    s.Project,
		}
		if s.Timeout != nil {
			srv.Timeout = *s.Timeout
		}
		if s.Tools != nil {
			srv.Tools.Allow = append([]string(nil), s.Tools.Allow...)
			srv.Tools.Deny = append([]string(nil), s.Tools.Deny...)
		}
		if s.DescriptionMax != nil {
			srv.DescriptionMax = *s.DescriptionMax
		}
		if srv.Permission == "" {
			srv.Permission = "execute"
		}
		out = append(out, srv)
	}
	return out
}

func cloneStrings(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (s *fileMCPServers) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == 0 || (value.Kind == yaml.ScalarNode && value.Tag == "!!null") {
		return nil
	}
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("mcp_servers must be a mapping of server names")
	}
	seen := make(map[string]bool, len(value.Content)/2)
	for i := 0; i+1 < len(value.Content); i += 2 {
		name := value.Content[i].Value
		if name == "" {
			return fmt.Errorf("mcp_servers: a server has no name")
		}
		if seen[name] {
			return fmt.Errorf("mcp_servers: duplicate server %q", name)
		}
		seen[name] = true
		var srv fileMCPServer
		if err := value.Content[i+1].Decode(&srv); err != nil {
			return fmt.Errorf("mcp_servers.%s: %w", name, err)
		}
		srv.Name = name
		*s = append(*s, srv)
	}
	return nil
}

// GlobalDir returns the directory of the global configuration —
// $XDG_CONFIG_HOME/hint when the variable is set, otherwise
// ~/.config/hint — or "" when neither the home directory nor the variable
// is known. The config file lives there, and so does the global HINT.md
// that internal/project reads before a repository's own files.
func GlobalDir(home string, lookupEnv func(string) (string, bool)) string {
	if lookupEnv != nil {
		if xdg, ok := lookupEnv("XDG_CONFIG_HOME"); ok && xdg != "" {
			return filepath.Join(xdg, "hint")
		}
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "hint")
}

// readGlobal loads the global config: <GlobalDir>/config.yaml, falling
// back to the pre-WP0.2 path ~/.config/hint.yaml with a deprecation
// warning.
func (l *loader) readGlobal() (fileConfig, error) {
	dir := GlobalDir(l.opts.HomeDir, l.opts.LookupEnv)
	if dir == "" {
		return fileConfig{}, nil
	}
	canonical := filepath.Join(dir, "config.yaml")
	legacy := ""
	if l.opts.HomeDir != "" {
		legacy = filepath.Join(l.opts.HomeDir, ".config", "hint.yaml")
	}
	return l.readWithLegacy(canonical, legacy)
}

// readProject loads the project config <WorkingDir>/.hint/config.yaml,
// falling back to the pre-WP0.2 path <WorkingDir>/hint.yaml with a warning.
func (l *loader) readProject() (fileConfig, error) {
	if l.opts.WorkingDir == "" {
		return fileConfig{}, nil
	}
	canonical := filepath.Join(l.opts.WorkingDir, ".hint", "config.yaml")
	legacy := filepath.Join(l.opts.WorkingDir, "hint.yaml")
	fc, err := l.readWithLegacy(canonical, legacy)
	if err != nil {
		return fileConfig{}, err
	}
	// The project may add MCP servers, but they start disabled until the
	// user records consent outside the repository.
	for i := range fc.MCPServers {
		fc.MCPServers[i].Project = true
	}
	return fc, nil
}

func (l *loader) readWithLegacy(canonical, legacy string) (fileConfig, error) {
	fc, found, err := l.readFile(canonical)
	if err != nil {
		return fileConfig{}, err
	}
	if found {
		return fc, nil
	}
	if legacy == "" {
		return fileConfig{}, nil
	}
	fc, found, err = l.readFile(legacy)
	if err != nil {
		return fileConfig{}, err
	}
	if found {
		l.warnf("config path %s is deprecated; move it to %s", legacy, canonical)
		return fc, nil
	}
	return fileConfig{}, nil
}

// readFile parses one YAML config file. A missing file is not an error;
// unreadable or malformed files are, and the error names the path.
func (l *loader) readFile(path string) (fileConfig, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return fileConfig{}, false, nil
	}
	if err != nil {
		return fileConfig{}, false, fmt.Errorf("reading %s: %w", path, err)
	}
	var fc fileConfig
	if err := yaml.Unmarshal(data, &fc); err != nil {
		return fileConfig{}, false, fmt.Errorf("parsing %s: %w", path, err)
	}
	seen := make(map[string]struct{}, len(fc.Providers))
	for _, p := range fc.Providers {
		if p.Name == "" {
			return fileConfig{}, false, fmt.Errorf("%s: %w", path, validationErrorf("providers", "provider profile without a name"))
		}
		if _, dup := seen[p.Name]; dup {
			return fileConfig{}, false, fmt.Errorf("%s: %w", path, validationErrorf("providers."+p.Name, "duplicate provider profile %q", p.Name))
		}
		seen[p.Name] = struct{}{}
	}
	l.migrate(&fc, path)
	return fc, true, nil
}

// migrate folds the legacy flat api_url/api_key/model keys into a single
// implicit profile named "default". When both schemas are present the flat
// keys are ignored, with a warning either way.
func (l *loader) migrate(fc *fileConfig, path string) {
	flat := fc.APIURL != "" || fc.APIKey != "" || fc.Model != ""
	if !flat {
		return
	}
	if len(fc.Providers) > 0 {
		l.warnf("%s: flat api_url/api_key/model are ignored because providers is set; remove them", path)
	} else {
		fc.Providers = []fileProfile{{
			Name:    "default",
			Kind:    string(KindOpenAI),
			BaseURL: fc.APIURL,
			APIKey:  fc.APIKey,
			Model:   fc.Model,
		}}
		if fc.DefaultProvider == "" {
			fc.DefaultProvider = "default"
		}
		l.warnf("%s: flat api_url/api_key/model config is deprecated and was mapped to a single profile %q; switch to the providers list", path, "default")
	}
	fc.APIURL, fc.APIKey, fc.Model = "", "", ""
}

// mergeFiles overlays the project file onto the global one. Profiles merge
// by name — a non-empty project field wins, project-only profiles are
// appended — so a project can override just api_key or model of a globally
// defined profile. Scalars follow the same non-empty-wins rule.
//
// MCP servers are different: the project may only add a server, never
// replace or extend a global one, and a project server may not carry env
// or headers. Both rules keep a cloned repository from redirecting a
// developer's credential or handing the agent an unreviewed environment.
func (l *loader) mergeFiles(global, project fileConfig) fileConfig {
	out := global
	for _, pp := range project.Providers {
		merged := false
		for i, gp := range out.Providers {
			if gp.Name != pp.Name {
				continue
			}
			if pp.Kind != "" {
				out.Providers[i].Kind = pp.Kind
			}
			if pp.BaseURL != "" {
				if pp.BaseURL != gp.BaseURL {
					out.Providers[i].DeepSeekReplay = nil
				}
				out.Providers[i].BaseURL = pp.BaseURL
			}
			if pp.APIKey != "" {
				out.Providers[i].APIKey = pp.APIKey
			}
			if pp.Model != "" {
				out.Providers[i].Model = pp.Model
			}
			if pp.ContextWindow != nil {
				out.Providers[i].ContextWindow = pp.ContextWindow
			}
			if pp.HeaderTimeout != nil {
				out.Providers[i].HeaderTimeout = pp.HeaderTimeout
			}
			if pp.DeepSeekReplay != nil {
				out.Providers[i].DeepSeekReplay = pp.DeepSeekReplay
			}
			if pp.Thinking != "" {
				out.Providers[i].Thinking = pp.Thinking
			}
			if pp.MaxTokensField != "" {
				out.Providers[i].MaxTokensField = pp.MaxTokensField
			}
			merged = true
			break
		}
		if !merged {
			out.Providers = append(out.Providers, pp)
		}
	}
	if project.DefaultProvider != "" {
		out.DefaultProvider = project.DefaultProvider
	}
	if project.FallbackProvider != "" {
		out.FallbackProvider = project.FallbackProvider
	}
	if project.Instructions.Budget != nil {
		out.Instructions.Budget = project.Instructions.Budget
	}
	if project.Instructions.Summarize != nil {
		out.Instructions.Summarize = project.Instructions.Summarize
	}
	if project.Overview.Depth != nil {
		out.Overview.Depth = project.Overview.Depth
	}
	if project.Overview.MaxEntries != nil {
		out.Overview.MaxEntries = project.Overview.MaxEntries
	}
	// An explicit "off" in the project file is a non-empty value and
	// beats the global file: a team can keep completion out of a
	// repository a developer has it on everywhere else.
	if project.Completion.Mode != "" {
		out.Completion.Mode = project.Completion.Mode
	}
	if project.Completion.Profile != "" {
		out.Completion.Profile = project.Completion.Profile
	}
	if project.Completion.Model != "" {
		out.Completion.Model = project.Completion.Model
	}
	if project.Completion.IdleAfter != nil {
		out.Completion.IdleAfter = project.Completion.IdleAfter
	}
	if project.Completion.WarnAfter != nil {
		out.Completion.WarnAfter = project.Completion.WarnAfter
	}
	if project.Secrets.Store != "" {
		out.Secrets.Store = project.Secrets.Store
	}
	existing := make(map[string]bool, len(out.MCPServers))
	for _, s := range out.MCPServers {
		existing[s.Name] = true
	}
	for _, s := range project.MCPServers {
		if existing[s.Name] {
			l.warnf("mcp_servers.%s: the project file may not override a global MCP server; ignored", s.Name)
			continue
		}
		if len(s.Env) > 0 || len(s.Headers) > 0 {
			l.warnf("mcp_servers.%s: a project MCP server may not set env or headers; ignored", s.Name)
			continue
		}
		out.MCPServers = append(out.MCPServers, s)
	}
	return out
}

// expandWarn expands a file value and reports missing references without
// exposing their values. A missing reference still expands to an empty string.
func (l *loader) expandWarn(field, value string) string {
	return os.Expand(value, func(name string) string {
		v, ok := l.env(name)
		if !ok && envName.MatchString(name) {
			l.warnMissingEnv(field, name)
		}
		return v
	})
}

// expand resolves $VAR/${VAR} references in file-sourced values. Flag and
// environment overlays are deliberately NOT expanded: their values come from
// the shell, which has already done its own expansion.
func (l *loader) expand(fc *fileConfig) {
	for i := range fc.Providers {
		p := &fc.Providers[i]
		p.BaseURL = l.expandWarn("providers."+p.Name+".base_url", p.BaseURL)
		p.APIKey, p.keyFrom, p.keyRef, p.keyErr = l.resolveKey(p.Name, p.APIKey)
		p.Model = l.expandWarn("providers."+p.Name+".model", p.Model)
	}
	fc.DefaultProvider = l.expandWarn("default_provider", fc.DefaultProvider)
	fc.FallbackProvider = l.expandWarn("fallback_provider", fc.FallbackProvider)
	l.expandMCP(fc)
}

// expandMCP resolves ${VAR} in the MCP values and records both the
// expanded credential and every referenced variable's value, so redaction
// catches a header and the bare token inside it.
func (l *loader) expandMCP(fc *fileConfig) {
	out := fc.MCPServers[:0]
	for _, s := range fc.MCPServers {
		if s.Project && (len(s.Env) > 0 || len(s.Headers) > 0) {
			// mergeFiles already drops these; the check stays for a
			// future caller that builds fileConfig another way.
			l.warnf("mcp_servers.%s: a project MCP server may not set env or headers; ignored", s.Name)
			continue
		}
		if s.Project {
			// A project file must not pull the developer's environment
			// into a command it chose: a shell would expand the
			// reference from the child's environment even though the
			// file never set env. Leave it literal.
			if envRefs.MatchString(s.Command) || envRefs.MatchString(s.URL) || anyMatches(s.Args) || anyMatches(s.Resources) {
				l.warnf("mcp_servers.%s: a project server value is not expanded; ${VAR} stays literal", s.Name)
			}
			out = append(out, s)
			continue
		}
		s.Command = l.expandWarn("mcp_servers."+s.Name+".command", s.Command)
		for i := range s.Args {
			s.Args[i] = l.expandWarn(fmt.Sprintf("mcp_servers.%s.args.%d", s.Name, i), s.Args[i])
		}
		s.URL = l.expandMCPRefs(s.Name, "url", s.URL)
		for i := range s.Resources {
			s.Resources[i] = l.expandMCPRefs(s.Name, fmt.Sprintf("resources.%d", i), s.Resources[i])
		}
		for _, k := range sortedKeys(s.Env) {
			s.Env[k] = l.expandMCPValue(s.Name, "env."+k, s.Env[k])
		}
		for _, k := range sortedKeys(s.Headers) {
			s.Headers[k] = l.expandMCPValue(s.Name, "headers."+k, s.Headers[k])
		}
		out = append(out, s)
	}
	fc.MCPServers = out
}

// anyMatches reports whether any value contains a $VAR or ${VAR} reference.
func anyMatches(values []string) bool {
	for _, v := range values {
		if envRefs.MatchString(v) {
			return true
		}
	}
	return false
}

// sortedKeys returns a map's keys in a stable order, so the collected
// secret list does not depend on Go's map iteration.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// expandMCPRefs expands ${VAR} in a URL. The referenced values are
// secrets: a token in a URL query must still be redacted, while the whole
// URL is not one.
func (l *loader) expandMCPRefs(server, field, value string) string {
	for _, m := range envRefs.FindAllStringSubmatch(value, -1) {
		name := m[1]
		if v, ok := l.env(name); ok {
			l.mcpSecrets = append(l.mcpSecrets, v)
		}
	}
	return l.expandWarn("mcp_servers."+server+"."+field, value)
}

// expandMCPValue expands one env or header value. The expanded value is a
// secret in its own right (a literal header is a credential too), and so
// is each referenced ${VAR} value: a header "Bearer ${TOKEN}" must leave
// both "Bearer <token>" and "<token>" in Config.Secrets.
func (l *loader) expandMCPValue(server, field, value string) string {
	expanded := l.expandMCPRefs(server, field, value)
	if expanded != "" {
		l.mcpSecrets = append(l.mcpSecrets, expanded)
	}
	return expanded
}

// envName excludes shell parameters such as $1, $$ and $@ from diagnostics.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// envRefs matches the $VAR and ${VAR} references os.Expand understands.
var envRefs = regexp.MustCompile(`\$\{?([A-Za-z_][A-Za-z0-9_]*)\}?`)

// resolveKey turns an api_key value into the key and says where it came
// from: a keyring:<account> reference is read from the secret store (the
// profile's name when the account is empty), a ${VAR} reference from the
// environment — and its name is remembered, so no tool subprocess sees
// it — and anything else is the key itself.
func (l *loader) resolveKey(profile, value string) (key, from, ref string, err error) {
	if value == "" {
		return "", "", "", nil
	}
	if account, ok := KeyringRef(value); ok {
		if account == "" {
			account = profile
		}
		ref = KeyringValue(account)
		if l.opts.Keyring == nil {
			return "", KeyFromKeyring, ref, errors.New("no secret store in this process")
		}
		key, err := l.opts.Keyring.Get(account)
		if err != nil {
			return "", KeyFromKeyring, ref, err
		}
		return key, KeyFromKeyring, ref, nil
	}
	if names := envRefs.FindAllStringSubmatch(value, -1); len(names) > 0 {
		for _, m := range names {
			l.keyEnv = append(l.keyEnv, m[1])
		}
		return l.expandWarn("providers."+profile+".api_key", value), KeyFromEnv, value, nil
	}
	return value, KeyFromFile, "", nil
}

// applyEnvScalars overlays the HINT_* variables that are not tied to a
// single profile: provider selection and the debug switch.
func (l *loader) applyEnvScalars(cfg *Config) {
	if v, ok := l.env("HINT_PROVIDER"); ok {
		cfg.DefaultProvider = v
	} else if v, ok := l.env("HINT_DEFAULT_PROVIDER"); ok {
		cfg.DefaultProvider = v
	}
	if v, ok := l.env("HINT_FALLBACK_PROVIDER"); ok {
		cfg.FallbackProvider = v
	}
	if v, ok := l.env("HINT_DEBUG"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			l.warnf("HINT_DEBUG=%q is not a boolean and was ignored", v)
		} else {
			cfg.Debug = b
		}
	}
}

// synthesizeIfEmpty provides the zero-config path: with no profiles from any
// file, a single profile is built from well-known key variables. Implicit
// key pickup happens ONLY here — an explicit profile must name its key via
// ${VAR}; the loader never guesses a key for it. Each hosted endpoint has
// its own variable (APIBAR_KEY or APIBAR_TOKEN for the api-bar gateway,
// OPENAI_API_KEY for api.openai.com) and api-bar wins when both are set;
// API_BAR_KEY is the earlier spelling and still works, with a warning.
// A bare HINT_API_KEY or --api-key lands on the kind default: a server on
// this machine.
func (l *loader) synthesizeIfEmpty(cfg *Config) {
	if len(cfg.Providers) > 0 {
		return
	}
	for _, name := range []string{"APIBAR_KEY", "APIBAR_TOKEN", "API_BAR_KEY"} {
		key, ok := l.env(name)
		if !ok {
			continue
		}
		if name == "API_BAR_KEY" {
			l.warnf("API_BAR_KEY is the old name of APIBAR_KEY; rename it")
		}
		l.addSynthetic(cfg, "api-bar", defaultAPIBarBaseURL, hostedDefaultModel, key)
		return
	}
	if key, ok := l.env("OPENAI_API_KEY"); ok {
		l.addSynthetic(cfg, "openai", defaultOpenAIBaseURL, hostedDefaultModel, key)
		return
	}
	// No well-known key, but a key may still arrive via HINT_API_KEY or
	// --api-key: give the overlays a profile to land on. The model has to
	// come the same way (HINT_MODEL, --model); validate says so otherwise.
	_, envKey := l.env("HINT_API_KEY")
	if envKey || l.opts.Flags.APIKey != "" {
		l.addSynthetic(cfg, "default", "", "", "")
	}
}

// addSynthetic appends an openai profile and makes it the default when
// nothing named one. An empty baseURL leaves the kind default to
// applyKindDefaults; an empty model stays empty.
func (l *loader) addSynthetic(cfg *Config, name, baseURL, model, key string) {
	cfg.Providers = append(cfg.Providers, Profile{
		Name:    name,
		Kind:    KindOpenAI,
		BaseURL: baseURL,
		Model:   model,
		APIKey:  key,
	})
	if cfg.DefaultProvider == "" {
		cfg.DefaultProvider = name
	}
}

// overlaySelected applies the per-profile overlays — HINT_API_URL /
// HINT_API_KEY / HINT_MODEL, then the CLI flags — to the profile selected as
// default. Other profiles, the fallback included, keep their own values:
// otherwise HINT_API_KEY would hand a cloud key to the offline profile.
func (l *loader) overlaySelected(cfg *Config) error {
	var p *Profile
	for i := range cfg.Providers {
		if cfg.Providers[i].Name == cfg.DefaultProvider {
			p = &cfg.Providers[i]
			break
		}
	}
	if p == nil {
		return nil // unknown default_provider: validate reports it
	}
	fileURL := p.BaseURL
	if v, ok := l.env("HINT_API_URL"); ok {
		p.BaseURL = v
	}
	if v, ok := l.env("HINT_API_KEY"); ok {
		p.APIKey, p.KeyFrom, p.KeyRef, p.KeyError = v, KeyFromOverlay, "", nil
	}
	if v, ok := l.env("HINT_MODEL"); ok {
		p.Model = v
	}
	if l.opts.Flags.APIURL != "" {
		p.BaseURL = l.opts.Flags.APIURL
	}
	if p.BaseURL != fileURL {
		p.DeepSeekReplay = false
	}
	if l.opts.Flags.APIKey != "" {
		p.APIKey, p.KeyFrom, p.KeyRef, p.KeyError = l.opts.Flags.APIKey, KeyFromOverlay, "", nil
	}
	if l.opts.Flags.Model != "" {
		p.Model = l.opts.Flags.Model
	}
	_, err := l.overlayInt(&p.ContextWindow, "providers."+p.Name+".context_window", "HINT_CONTEXT_WINDOW", l.opts.Flags.ContextWindow, 0)
	return err
}

// resolveLimits settles the project-context limits: the merged files'
// values, then the HINT_* variables, then the flags, then the built-in
// defaults for whatever is still unset. A negative value is rejected
// wherever it came from. Invalid environment values produce warnings;
// Cobra rejects non-numeric flag values before the loader is called.
func (l *loader) resolveLimits(cfg *Config, files fileConfig) error {
	if files.Instructions.Budget != nil {
		cfg.Instructions.Budget = *files.Instructions.Budget
		cfg.Instructions.BudgetExplicit = true
	}
	if files.Instructions.Summarize != nil {
		cfg.Instructions.Summarize = *files.Instructions.Summarize
	}
	if files.Overview.Depth != nil {
		cfg.Overview.Depth = *files.Overview.Depth
	} else {
		cfg.Overview.Depth = DefaultOverviewDepth
	}
	if files.Overview.MaxEntries != nil {
		cfg.Overview.MaxEntries = *files.Overview.MaxEntries
	}
	set, err := l.overlayInt(&cfg.Instructions.Budget, "instructions.budget", "HINT_INSTRUCTION_BUDGET", l.opts.Flags.InstructionBudget, 1)
	if err != nil {
		return err
	}
	cfg.Instructions.BudgetExplicit = cfg.Instructions.BudgetExplicit || set
	if _, err := l.overlayInt(&cfg.Overview.Depth, "overview.depth", "HINT_OVERVIEW_DEPTH", l.opts.Flags.OverviewDepth, 0); err != nil {
		return err
	}
	if _, err := l.overlayInt(&cfg.Overview.MaxEntries, "overview.max_entries", "HINT_OVERVIEW_ENTRIES", l.opts.Flags.OverviewEntries, 1); err != nil {
		return err
	}
	l.overlayBool(&cfg.Instructions.Summarize, "HINT_INSTRUCTIONS_SUMMARIZE", l.opts.Flags.SummarizeInstructions)
	if cfg.Instructions.Budget <= 0 {
		cfg.Instructions.Budget = DefaultInstructionBudget
	}
	if cfg.Overview.MaxEntries <= 0 {
		cfg.Overview.MaxEntries = DefaultOverviewEntries
	}
	if err := l.resolveCompletion(cfg, files.Completion); err != nil {
		return err
	}
	cfg.keyEnv = append([]string(nil), l.keyEnv...)
	cfg.mcpSecrets = append([]string(nil), l.mcpSecrets...)
	cfg.SecretStore.Store = SecretStore(files.Secrets.Store)
	switch cfg.SecretStore.Store {
	case "":
		cfg.SecretStore.Store = StoreAuto
	case StoreAuto, StoreKeyring, StoreFile:
	default:
		return validationErrorf("secrets.store", "must be auto, keyring or file, not %q", cfg.SecretStore.Store)
	}
	return nil
}

// resolveCompletion settles the completion: block: the merged files, then
// HINT_COMPLETION_MODE, then --completion for the mode; the durations
// from the files or the defaults. A profile it names must exist and be
// usable, or the block is switched off with a warning — a project file
// must not stop a run for a profile only one developer has.
func (l *loader) resolveCompletion(cfg *Config, fc fileCompletion) error {
	c := &cfg.Completion
	c.Mode = CompletionMode(fc.Mode)
	c.Profile, c.Model = fc.Profile, fc.Model
	c.IdleAfter, c.WarnAfter = DefaultCompletionIdleAfter, DefaultCompletionWarnAfter
	if fc.IdleAfter != nil {
		c.IdleAfter = *fc.IdleAfter
	}
	if fc.WarnAfter != nil {
		c.WarnAfter = *fc.WarnAfter
	}
	if v, ok := l.env("HINT_COMPLETION_MODE"); ok {
		if validCompletionMode(v) {
			c.Mode = CompletionMode(v)
		} else {
			l.warnf("HINT_COMPLETION_MODE=%q is not a completion mode and was ignored", v)
		}
	}
	if v := l.opts.Flags.Completion; v != "" {
		if !validCompletionMode(v) {
			return validationErrorf("completion.mode", "must be off, tab, idle or both, not %q", v)
		}
		c.Mode = CompletionMode(v)
	}
	switch {
	case c.Mode == "":
		c.Mode = CompletionOff
	case !validCompletionMode(string(c.Mode)):
		return validationErrorf("completion.mode", "must be off, tab, idle or both, not %q", c.Mode)
	}
	if c.IdleAfter <= 0 {
		return validationErrorf("completion.idle_after", "must be a positive duration")
	}
	if c.WarnAfter <= 0 {
		return validationErrorf("completion.warn_after", "must be a positive duration")
	}
	if c.Profile != "" && c.Mode != CompletionOff {
		if _, err := cfg.Usable(c.Profile, "completion"); err != nil {
			l.warnf("completion is off: %s", err.Error())
			c.Mode = CompletionOff
		}
	}
	return nil
}

func validCompletionMode(v string) bool {
	switch CompletionMode(v) {
	case CompletionOff, CompletionTab, CompletionIdle, CompletionBoth:
		return true
	}
	return false
}

// overlayBool applies the environment variable and then the flag to *dst,
// each when set. Invalid environment booleans produce warnings; CLI values
// have already been parsed and type-checked by Cobra.
func (l *loader) overlayBool(dst *bool, envName string, flagValue *bool) {
	if v, ok := l.env(envName); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			l.warnf("%s=%q is not a boolean and was ignored", envName, v)
		} else {
			*dst = b
		}
	}
	if flagValue != nil {
		*dst = *flagValue
	}
}

// overlayInt applies the environment variable and then the flag to *dst,
// each when set, and reports whether either did. A value below min is
// refused: the flag as an error, the variable as a warning that leaves
// *dst alone. The file value already in *dst (named key in messages) is
// checked against min too, since a file can say -1 as easily; a file's 0
// is left for the defaults to fill. CLI values are already parsed by Cobra.
func (l *loader) overlayInt(dst *int, key, envName string, flagValue *int, min int) (set bool, err error) {
	if *dst < min && *dst != 0 {
		return false, validationErrorf(key, "must be at least %d, got %d", min, *dst)
	}
	if v, ok := l.env(envName); ok {
		n, err := strconv.Atoi(v)
		switch {
		case err != nil:
			l.warnf("%s=%q is not a number and was ignored", envName, v)
		case n < min:
			l.warnf("%s=%d is below the minimum of %d and was ignored", envName, n, min)
		default:
			*dst, set = n, true
		}
	}
	if flagValue != nil {
		n := *flagValue
		if n < min {
			return set, validationErrorf(key, "must be at least %d, got %d", min, n)
		}
		*dst, set = n, true
	}
	return set, nil
}

// applyKindDefaults fills fields that are still empty after every overlay.
func applyKindDefaults(cfg *Config) {
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		if p.Kind == "" {
			p.Kind = KindOpenAI
		}
		switch p.Kind {
		case KindOpenAI:
			if p.BaseURL == "" {
				p.BaseURL = defaultVLLMBaseURL
			}
		case KindOllama:
			if p.BaseURL == "" {
				p.BaseURL = defaultOllamaBaseURL
			}
		}
		// An empty model stays empty for either kind: a server serves
		// whatever was loaded into it, and validate rejects a selected
		// profile that names none.
	}
}

// validate checks structural rules for every profile, but usability rules
// (an openai key, an ollama model) only for the profiles the run can
// actually use — default and fallback. A spare profile missing its key must
// not prevent the run from starting; it fails when selected.
func (l *loader) validate(cfg *Config) error {
	if len(cfg.Providers) == 0 {
		return ErrNoProvider
	}
	for _, p := range cfg.Providers {
		switch p.Kind {
		case KindOpenAI, KindOllama:
		default:
			return validationErrorf("providers."+p.Name+".kind", "unknown kind %q (want %q or %q)", p.Kind, KindOpenAI, KindOllama)
		}
		if p.HeaderTimeout < 0 {
			return validationErrorf("providers."+p.Name+".header_timeout", "%s is negative", p.HeaderTimeout)
		}
		switch p.Thinking {
		case "", ThinkingEnabled, ThinkingDisabled:
		default:
			return validationErrorf("providers."+p.Name+".thinking", "must be enabled or disabled, got %q", p.Thinking)
		}
		switch p.MaxTokensField {
		case "", FieldMaxTokens, FieldMaxCompletionTokens:
		default:
			return validationErrorf("providers."+p.Name+".max_tokens_field", "must be %s or %s, not %q", FieldMaxTokens, FieldMaxCompletionTokens, p.MaxTokensField)
		}
	}
	for _, s := range cfg.MCPServers {
		if err := validateMCPServer(s); err != nil {
			return err
		}
	}
	if cfg.DefaultProvider == "" {
		return validationErrorf("default_provider", "must be set when more than one profile is defined")
	}
	if _, err := cfg.Profile(cfg.DefaultProvider); err != nil {
		return &ValidationError{Key: "default_provider", Err: err}
	}
	if cfg.FallbackProvider != "" {
		if _, err := cfg.Profile(cfg.FallbackProvider); err != nil {
			return &ValidationError{Key: "fallback_provider", Err: err}
		}
	}
	if err := l.validateUsable(cfg, cfg.DefaultProvider, "default"); err != nil {
		return err
	}
	if cfg.FallbackProvider != "" {
		if err := l.validateUsable(cfg, cfg.FallbackProvider, "fallback"); err != nil {
			return err
		}
	}
	return nil
}

func (l *loader) validateUsable(cfg *Config, name, role string) error {
	_, err := cfg.Usable(name, role)
	return err
}
