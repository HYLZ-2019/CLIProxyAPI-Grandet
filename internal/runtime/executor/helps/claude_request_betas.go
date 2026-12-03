package helps

import (
	"strings"

	"github.com/tidwall/gjson"
)

// ClaudeRequestBetas adds the request-gated Claude Code 2.1.280 betas from
// upstream 779bf317, bd584a75 and the fingerprint corrections in PR #6096.
// existing contains the caller/default betas after body betas have been merged.
// Explicit betas are preserved, deduplicated and ordered; unknown extensions
// keep their relative order. A nonempty string thinking.display takes precedence
// over redact-thinking, matching the upstream mutually exclusive visibility modes.
// The body must be the final Anthropic wire payload.
// This is an additive backport, not a replacement for the executor's baseline.
func ClaudeRequestBetas(body []byte, existing string, oauth bool) string {
	order := []string{
		"claude-code-20250219", "oauth-2025-04-20", "context-1m-2025-08-07",
		"interleaved-thinking-2025-05-14", "redact-thinking-2026-02-12",
		"thinking-token-count-2026-05-13", "context-management-2025-06-27", "prompt-caching-scope-2026-01-05",
		"mid-conversation-system-2026-04-07", "per-turn-control-2026-07-01", "timing-2026-09-09",
		"mid-conversation-tool-changes-2026-07-01", "inline-tools-2026-09-15",
		"advisor-tool-2026-03-01", "advanced-tool-use-2025-11-20",
		"mid-conversation-system-clear-at-2026-08-21", "dangerous-tool-use-2026-09-03", "effort-2025-11-24",
		"server-side-fallback-2026-06-01", "fallback-credit-2026-06-01", "structured-outputs-2025-12-15",
		"thinking-binding-controls-2026-08-01", "thinking-display-updates-2026-08-18", "thinking-resumption-2026-07-17",
		"fast-mode-2026-02-01", "afk-mode-2026-01-31", "extended-cache-ttl-2025-04-11",
		"prompt-caching-evict-2026-05-12", "cache-diagnosis-2026-04-07",
	}
	selected := make(map[string]bool)
	var original []string
	for _, beta := range strings.Split(existing, ",") {
		beta = strings.TrimSpace(beta)
		if beta != "" && !selected[beta] {
			selected[beta] = true
			original = append(original, beta)
		}
	}
	if oauth {
		selected["oauth-2025-04-20"] = true
	}
	if gjson.ValidBytes(body) {
		model := strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, "model").String()))
		if slash := strings.LastIndexByte(model, '/'); slash >= 0 {
			model = model[slash+1:]
		}
		// Use measured families, not an optimistic unknown-model fallback.
		// Sonnet 5 deliberately omits tool-changes in the 2.1.280 captures.
		opus55 := claudeBetaModelVariant(model, "claude-opus-5-5")
		opus5 := model == "claude-opus-5" || strings.HasPrefix(model, "claude-opus-5-") || strings.HasPrefix(model, "claude-opus-5[")
		sonnet5 := model == "claude-sonnet-5" || strings.HasPrefix(model, "claude-sonnet-5-") || strings.HasPrefix(model, "claude-sonnet-5[")
		fable51 := claudeBetaModelVariant(model, "claude-fable-5-1")
		mythos51 := claudeBetaModelVariant(model, "claude-mythos-5-1")
		modern := opus5 || sonnet5 || model == "claude-fable-5" || fable51 || mythos51
		progressDisplay := opus55 || sonnet5 || fable51 || mythos51
		perTurn := opus55 || fable51
		messages := gjson.GetBytes(body, "messages")
		timing := gjson.GetBytes(body, "output_config.timing").Exists()
		clearAt, inlineTools := false, false
		messages.ForEach(func(_, message gjson.Result) bool {
			timing = timing || message.Get("output_config.timing").Exists()
			clearAt = clearAt || message.Get("clear_at").Exists()
			message.Get("content").ForEach(func(_, block gjson.Result) bool {
				if strings.EqualFold(strings.TrimSpace(block.Get("type").String()), "tool_addition") && block.Get("tool.definition").Exists() {
					inlineTools = true
				}
				return true
			})
			return true
		})
		if modern {
			selected["mid-conversation-system-2026-04-07"] = true
			if !sonnet5 {
				selected["mid-conversation-tool-changes-2026-07-01"] = true
			}
			if inlineTools {
				selected["inline-tools-2026-09-15"] = true
			}
			if clearAt || progressDisplay {
				selected["mid-conversation-system-clear-at-2026-08-21"] = true
			}
		}
		if perTurn {
			selected["per-turn-control-2026-07-01"] = true
		}
		if timing && (perTurn || mythos51) {
			selected["timing-2026-09-09"] = true
		}
		if gjson.GetBytes(body, "safeguards").Exists() {
			selected["dangerous-tool-use-2026-09-03"] = true
		}
		display := gjson.GetBytes(body, "thinking.display")
		// PR #6096's claudeThinkingDisplaySet accepts every nonempty string,
		// not only updates: summarized and omitted also disable redaction.
		if display.Type == gjson.String && strings.TrimSpace(display.String()) != "" {
			delete(selected, "redact-thinking-2026-02-12")
		}
		thinkingType := strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, "thinking.type").String()))
		if gjson.GetBytes(body, "thinking.block_binding").Exists() || (progressDisplay && thinkingType == "adaptive") {
			selected["thinking-binding-controls-2026-08-01"] = true
		}
		if thinkingType != "disabled" && strings.EqualFold(strings.TrimSpace(gjson.GetBytes(body, "thinking.display").String()), "updates") {
			selected["thinking-display-updates-2026-08-18"] = true
		}
		// Resumption is requested-only in 2.1.280; no body field enables it.
		if claudeBetaHasEvict(gjson.ParseBytes(body)) {
			selected["prompt-caching-evict-2026-05-12"] = true
		}
	}
	out := make([]string, 0, len(selected))
	for _, beta := range append(order, original...) {
		if selected[beta] {
			out = append(out, beta)
			delete(selected, beta)
		}
	}
	return strings.Join(out, ",")
}

func claudeBetaModelVariant(model, base string) bool {
	return model == base || strings.HasPrefix(model, base+"[")
}

// Inspect JSON keys rather than matching a quoted word in user message text.
func claudeBetaHasEvict(value gjson.Result) bool {
	if !value.IsObject() && !value.IsArray() {
		return false
	}
	found := false
	value.ForEach(func(key, child gjson.Result) bool {
		if (value.IsObject() && key.String() == "evict_on_complete") || claudeBetaHasEvict(child) {
			found = true
		}
		return !found
	})
	return found
}
