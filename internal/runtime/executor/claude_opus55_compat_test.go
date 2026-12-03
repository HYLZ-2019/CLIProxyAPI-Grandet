package executor

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v7/internal/config"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v7/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v7/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v7/sdk/translator"
	"github.com/tidwall/gjson"
)

// TestClaude280WireCompatibility checks the final request, not just defaults:
// all three request paths must emit a consistent software and billing version.
func TestClaude280WireCompatibility(t *testing.T) {
	for _, model := range []string{"claude-opus-5-5", "claude-sonnet-5-5"} {
		for _, mode := range []string{"execute", "stream", "count"} {
			for _, version := range []string{"2.1.280", "2.1.281"} {
				t.Run(model+"/"+mode+"/"+version, func(t *testing.T) {
					type capturedRequest struct {
						headers http.Header
						body    []byte
						path    string
						err     error
					}
					captured := make(chan capturedRequest, 1)
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						body, errRead := io.ReadAll(r.Body)
						captured <- capturedRequest{headers: r.Header.Clone(), body: body, path: r.URL.Path, err: errRead}
						if mode == "stream" {
							w.Header().Set("Content-Type", "text/event-stream")
							_, _ = io.WriteString(w, "data: {\"type\":\"message_stop\"}\n\n")
						} else if mode == "count" {
							w.Header().Set("Content-Type", "application/json")
							_, _ = io.WriteString(w, `{"input_tokens":42}`)
						} else {
							w.Header().Set("Content-Type", "application/json")
							_, _ = fmt.Fprintf(w, `{"id":"msg_1","type":"message","model":%q,"role":"assistant","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1,"output_tokens":1}}`, model)
						}
					}))
					defer server.Close()

					cfg := &config.Config{}
					if version != "2.1.280" {
						cfg.ClaudeHeaderDefaults.UserAgent = "claude-cli/" + version + " (external, cli)"
					}
					executor := NewClaudeExecutor(cfg)
					auth := &cliproxyauth.Auth{Attributes: map[string]string{"api_key": "sk-ant-oat-test", "base_url": server.URL}}
					req := cliproxyexecutor.Request{Model: model, Payload: []byte(`{"max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`)}
					opts := cliproxyexecutor.Options{SourceFormat: sdktranslator.FromString("claude")}
					ctx := context.Background()
					switch mode {
					case "execute":
						if _, err := executor.Execute(ctx, auth, req, opts); err != nil {
							t.Fatalf("Execute: %v", err)
						}
					case "stream":
						result, err := executor.ExecuteStream(ctx, auth, req, opts)
						if err != nil {
							t.Fatalf("ExecuteStream: %v", err)
						}
						for chunk := range result.Chunks {
							if chunk.Err != nil {
								t.Fatalf("stream chunk: %v", chunk.Err)
							}
						}
					case "count":
						if _, err := executor.CountTokens(ctx, auth, req, opts); err != nil {
							t.Fatalf("CountTokens: %v", err)
						}
					}

					var got capturedRequest
					select {
					case got = <-captured:
					default:
						t.Fatal("no outgoing request captured")
					}
					if got.err != nil {
						t.Fatalf("read outgoing body: %v", got.err)
					}
					wantPath := "/v1/messages"
					if mode == "count" {
						wantPath += "/count_tokens"
					}
					if got.path != wantPath {
						t.Errorf("path = %q, want %q", got.path, wantPath)
					}
					if ua := got.headers.Get("User-Agent"); ua != "claude-cli/"+version+" (external, cli)" {
						t.Errorf("User-Agent = %q", ua)
					}
					if pkg := got.headers.Get("X-Stainless-Package-Version"); pkg != "0.112.1" {
						t.Errorf("SDK version = %q, want 0.112.1", pkg)
					}
					if runtime := got.headers.Get("X-Stainless-Runtime-Version"); runtime != "v26.3.0" {
						t.Errorf("runtime = %q, want v26.3.0", runtime)
					}
					billing := gjson.GetBytes(got.body, "system.0.text").String()
					if !strings.HasPrefix(billing, "x-anthropic-billing-header:") || !strings.Contains(billing, "cc_version="+version+".") {
						t.Errorf("billing version disagrees with UA: %q", billing)
					}
					if bodyModel := gjson.GetBytes(got.body, "model").String(); bodyModel != model {
						t.Errorf("body model = %q, want %q", bodyModel, model)
					}
					betas := "," + got.headers.Get("Anthropic-Beta") + ","
					for _, beta := range []string{"mid-conversation-system-2026-04-07", "mid-conversation-tool-changes-2026-07-01"} {
						present := strings.Contains(betas, ","+beta+",")
						if present != (beta == "mid-conversation-system-2026-04-07" || model == "claude-opus-5-5") {
							t.Errorf("%s present = %v for %s", beta, present, model)
						}
					}
					perTurn := strings.Contains(betas, ",per-turn-control-2026-07-01,")
					if perTurn != (model == "claude-opus-5-5") {
						t.Errorf("per-turn-control = %v for %s", perTurn, model)
					}
				})
			}
		}
	}
}
