package config

import (
	"path/filepath"
	"testing"
)

func TestDeepSeekThinking(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ baseURL, mode, want string }{
		{"https://deepseek.com", "", ThinkingEnabled},
		{"https://API.DeepSeek.COM/v1", "", ThinkingEnabled},
		{"https://api.deepseek.com:8443/v1", ThinkingDisabled, ThinkingDisabled},
		{"https://deepseek.com./v1", ThinkingEnabled, ThinkingEnabled},
		{"https://deepseek.com.example.org", ThinkingEnabled, ""},
		{"https://notdeepseek.com", "", ""},
		{"https://gateway.example/deepseek.com", "", ""},
		{"https://%zz", "", ""},
	} {
		t.Run(tc.baseURL, func(t *testing.T) {
			p := Profile{BaseURL: tc.baseURL, Thinking: tc.mode}
			if got := p.DeepSeekThinking(); got != tc.want {
				t.Errorf("DeepSeekThinking() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGatewayReplayConfigLayers(t *testing.T) {
	for _, tc := range []struct {
		name, project string
		want          bool
	}{
		{"inherited", "", true},
		{"environment", "", false},
		{"flag", "", false},
		{"same endpoint", "    base_url: https://gateway.example/v1\n", true},
		{"different endpoint", "    base_url: https://other.example/v1\n", false},
		{"new opt-in", "    base_url: https://other.example/v1\n    deepseek_replay: true\n", true},
		{"explicit false", "    deepseek_replay: false\n", false},
		{"explicit true", "    deepseek_replay: true\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := dirs(t)
			writeFile(t, filepath.Join(opts.HomeDir, ".config", "hint", "config.yaml"), "providers:\n  - name: p\n    kind: openai\n    base_url: https://gateway.example/v1\n    api_key: dummy\n    model: m\n    deepseek_replay: true\n")
			writeFile(t, filepath.Join(opts.WorkingDir, ".hint", "config.yaml"), "providers:\n  - name: p\n"+tc.project)
			switch tc.name {
			case "environment":
				opts.LookupEnv = lookup(map[string]string{"HINT_API_URL": "https://other.example"})
			case "flag":
				opts.Flags.APIURL = "https://other.example"
			}
			cfg, err := LoadFrom(opts)
			if err != nil {
				t.Fatal(err)
			}
			p := mustDefault(t, cfg)
			if p.DeepSeekReplay != tc.want || (p.DeepSeekThinking() == ThinkingEnabled) != tc.want {
				t.Errorf("profile opt-in=%v mode=%q", p.DeepSeekReplay, p.DeepSeekThinking())
			}
		})
	}
}
