package helps

import (
	"strings"
	"testing"
)

func TestClaudeRequestBetasModelGating(t *testing.T) {
	for _, tc := range []struct {
		model string
		want  string
	}{
		{"claude-opus-5-5", "mid-conversation-system-2026-04-07,per-turn-control-2026-07-01,mid-conversation-tool-changes-2026-07-01,mid-conversation-system-clear-at-2026-08-21"},
		{"provider/claude-opus-5-5[1m]", "mid-conversation-system-2026-04-07,per-turn-control-2026-07-01,mid-conversation-tool-changes-2026-07-01,mid-conversation-system-clear-at-2026-08-21"},
		{"claude-sonnet-5-5", "mid-conversation-system-2026-04-07,mid-conversation-system-clear-at-2026-08-21"},
		{"claude-opus-5", "mid-conversation-system-2026-04-07,mid-conversation-tool-changes-2026-07-01"},
		{"claude-fable-5-1", "mid-conversation-system-2026-04-07,per-turn-control-2026-07-01,mid-conversation-tool-changes-2026-07-01,mid-conversation-system-clear-at-2026-08-21"},
		{"claude-opus-4-6", ""},
		{"claude-opus-4-7", ""},
		{"claude-sonnet-4-6", ""},
		{"claude-haiku-4-5", ""},
		{"custom-model", ""},
	} {
		t.Run(tc.model, func(t *testing.T) {
			got := ClaudeRequestBetas([]byte(`{"model":"`+tc.model+`"}`), "", false)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestClaudeRequestBetasFeatureOrder(t *testing.T) {
	body := []byte(`{"model":"claude-opus-5-5","safeguards":[],"thinking":{"type":"adaptive","display":"updates","block_binding":{}},"messages":[{"role":"system","clear_at":"next_user_message","content":[{"type":"tool_addition","tool":{"definition":{"name":"bash"}}}]},{"role":"user","output_config":{"timing":{}},"content":"x"}],"cache_control":{"evict_on_complete":true}}`)
	existing := "thinking-resumption-2026-07-17,effort-2025-11-24,claude-code-20250219"
	want := "claude-code-20250219,oauth-2025-04-20,mid-conversation-system-2026-04-07,per-turn-control-2026-07-01,timing-2026-09-09,mid-conversation-tool-changes-2026-07-01,inline-tools-2026-09-15,mid-conversation-system-clear-at-2026-08-21,dangerous-tool-use-2026-09-03,effort-2025-11-24,thinking-binding-controls-2026-08-01,thinking-display-updates-2026-08-18,thinking-resumption-2026-07-17,prompt-caching-evict-2026-05-12"
	if got := ClaudeRequestBetas(body, existing, true); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestClaudeRequestBetasPreservesExplicitAndDeduplicates(t *testing.T) {
	existing := " custom-one, per-turn-control-2026-07-01,custom-one,custom-two,oauth-2025-04-20,,per-turn-control-2026-07-01 "
	want := "oauth-2025-04-20,per-turn-control-2026-07-01,custom-one,custom-two"
	for _, body := range [][]byte{nil, []byte(`invalid`), []byte(`{"model":"claude-opus-4-6"}`)} {
		if got := ClaudeRequestBetas(body, existing, false); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}

func TestClaudeRequestBetasDisplayDisablesRedaction(t *testing.T) {
	const redact = "redact-thinking-2026-02-12"
	for _, tc := range []struct {
		name, body string
		keepRedact bool
	}{
		{"updates", `{"thinking":{"type":"adaptive","display":"updates"}}`, false},
		{"summarized", `{"thinking":{"display":"summarized"}}`, false},
		{"omitted", `{"thinking":{"display":"omitted"}}`, false},
		{"disabled still explicit", `{"thinking":{"type":"disabled","display":"updates"}}`, false},
		{"nonempty future value", `{"thinking":{"display":" future-mode "}}`, false},
		{"empty", `{"thinking":{"display":""}}`, true},
		{"whitespace", `{"thinking":{"display":"  "}}`, true},
		{"null", `{"thinking":{"display":null}}`, true},
		{"boolean", `{"thinking":{"display":true}}`, true},
		{"number", `{"thinking":{"display":1}}`, true},
		{"absent", `{"thinking":{"type":"adaptive"}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(tc.body)
			got := ClaudeRequestBetas(body, redact+",custom-beta,"+redact, false)
			if strings.Contains(got, redact) != tc.keepRedact {
				t.Fatalf("redact present = %v, want %v: %s", strings.Contains(got, redact), tc.keepRedact, got)
			}
			if !strings.Contains(got, "custom-beta") {
				t.Fatalf("caller extension lost: %s", got)
			}
			if string(body) != tc.body {
				t.Fatal("request body was modified")
			}
		})
	}
}

func TestClaudeRequestBetasFeatureGates(t *testing.T) {
	for _, tc := range []struct {
		name, body, present, absent string
	}{
		{"adaptive binding", `{"model":"claude-opus-5-5","thinking":{"type":"adaptive"}}`, "thinking-binding-controls-2026-08-01", "thinking-resumption-2026-07-17"},
		{"enabled no implicit binding", `{"model":"claude-opus-5-5","thinking":{"type":"enabled"}}`, "per-turn-control-2026-07-01", "thinking-binding-controls-2026-08-01"},
		{"disabled display", `{"model":"claude-opus-5-5","thinking":{"type":"disabled","display":"updates"}}`, "per-turn-control-2026-07-01", "thinking-display-updates-2026-08-18"},
		{"top-level timing", `{"model":"claude-opus-5-5","output_config":{"timing":{}}}`, "timing-2026-09-09", "inline-tools-2026-09-15"},
		{"sonnet timing withheld", `{"model":"claude-sonnet-5","output_config":{"timing":{}}}`, "mid-conversation-system-2026-04-07", "timing-2026-09-09"},
		{"old model inline withheld", `{"model":"claude-opus-4-6","messages":[{"clear_at":"x","content":[{"type":"tool_addition","tool":{"definition":{}}}]}]}`, "", "inline-tools-2026-09-15"},
		{"literal evict text", `{"messages":[{"content":"evict_on_complete"}]}`, "", "prompt-caching-evict-2026-05-12"},
		{"explicit binding", `{"thinking":{"block_binding":{}}}`, "thinking-binding-controls-2026-08-01", "thinking-resumption-2026-07-17"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ClaudeRequestBetas([]byte(tc.body), "", false)
			if tc.present != "" && !strings.Contains(got, tc.present) {
				t.Fatalf("%q missing from %q", tc.present, got)
			}
			if strings.Contains(got, tc.absent) {
				t.Fatalf("%q unexpectedly in %q", tc.absent, got)
			}
			if again := ClaudeRequestBetas([]byte(tc.body), got, false); again != got {
				t.Fatalf("not idempotent: %q -> %q", got, again)
			}
		})
	}
}
