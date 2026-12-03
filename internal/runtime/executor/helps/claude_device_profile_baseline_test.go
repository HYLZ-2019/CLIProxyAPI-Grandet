package helps

import (
	"net/http"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v7/internal/config"
)

func TestClaude280DefaultFingerprint(t *testing.T) {
	// Verified against upstream v7.3.17, including PR #6096.
	profile := defaultClaudeDeviceProfile(nil)
	if profile.UserAgent != "claude-cli/2.1.280 (external, cli)" || profile.PackageVersion != "0.112.1" || profile.RuntimeVersion != "v26.3.0" {
		t.Fatalf("unexpected default software fingerprint: %+v", profile)
	}
	if got := DefaultClaudeVersion(nil); got != "2.1.280" {
		t.Fatalf("default billing version = %q, want 2.1.280", got)
	}
	cfg := &config.Config{ClaudeHeaderDefaults: config.ClaudeHeaderDefaults{UserAgent: "custom-client"}}
	if got := DefaultClaudeVersion(cfg); got != "2.1.280" {
		t.Fatalf("fallback billing version = %q, want 2.1.280", got)
	}
}

func TestClaude280ExplicitFingerprintOverrides(t *testing.T) {
	cfg := &config.Config{ClaudeHeaderDefaults: config.ClaudeHeaderDefaults{
		UserAgent: " claude-cli/2.1.63 (external, cli) ", PackageVersion: " 0.74.0 ", RuntimeVersion: " v24.3.0 ", OS: " Linux ", Arch: " x64 ",
	}}
	profile := defaultClaudeDeviceProfile(cfg)
	if profile.UserAgent != "claude-cli/2.1.63 (external, cli)" || profile.PackageVersion != "0.74.0" || profile.RuntimeVersion != "v24.3.0" || profile.OS != "Linux" || profile.Arch != "x64" {
		t.Fatalf("explicit fingerprint was changed: %+v", profile)
	}
	if got := DefaultClaudeVersion(cfg); got != "2.1.63" {
		t.Fatalf("configured billing version = %q, want 2.1.63", got)
	}
}

func TestClaude280LegacyHeaderCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ua      string
		pkg     string
		runtime string
	}{
		{"defaults", "", "", ""},
		{"old native client", "claude-cli/2.1.63 (external, cli)", "0.74.0", "v24.3.0"},
		{"new native client", "claude-cli/2.1.300 (external, cli)", "0.120.0", "v26.4.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &http.Request{Header: make(http.Header)}
			incoming := make(http.Header)
			incoming.Set("User-Agent", tc.ua)
			incoming.Set("X-Stainless-Package-Version", tc.pkg)
			incoming.Set("X-Stainless-Runtime-Version", tc.runtime)
			ApplyClaudeLegacyDeviceHeaders(r, incoming, nil)
			wantUA, wantPkg, wantRuntime := tc.ua, tc.pkg, tc.runtime
			if wantUA == "" {
				wantUA, wantPkg, wantRuntime = "claude-cli/2.1.280 (external, cli)", "0.112.1", "v26.3.0"
			}
			if r.Header.Get("User-Agent") != wantUA || r.Header.Get("X-Stainless-Package-Version") != wantPkg || r.Header.Get("X-Stainless-Runtime-Version") != wantRuntime {
				t.Fatalf("unexpected legacy software fingerprint: %v", r.Header)
			}
		})
	}
}

func TestClaude280LegacyExplicitHeadersRemainAuthoritative(t *testing.T) {
	incoming := make(http.Header)
	incoming.Set("User-Agent", "claude-cli/2.1.300 (external, cli)")
	r := &http.Request{Header: make(http.Header)}
	r.Header.Set("User-Agent", "custom-gateway")
	r.Header.Set("X-Stainless-Package-Version", "custom-sdk")
	r.Header.Set("X-Stainless-Runtime-Version", "custom-runtime")
	ApplyClaudeLegacyDeviceHeaders(r, incoming, nil)
	if r.Header.Get("User-Agent") != "custom-gateway" || r.Header.Get("X-Stainless-Package-Version") != "custom-sdk" || r.Header.Get("X-Stainless-Runtime-Version") != "custom-runtime" {
		t.Fatalf("explicit outgoing headers were overwritten: %v", r.Header)
	}
}

func TestClaude280StabilizedProfileFloor(t *testing.T) {
	ResetClaudeDeviceProfileCache()
	t.Cleanup(ResetClaudeDeviceProfileCache)
	incoming := make(http.Header)
	incoming.Set("User-Agent", "claude-cli/2.1.63 (external, cli)")
	incoming.Set("X-Stainless-Package-Version", "0.74.0")
	incoming.Set("X-Stainless-Runtime-Version", "v24.3.0")
	profile := ResolveClaudeDeviceProfile(nil, "baseline-test", incoming, nil)
	if profile.UserAgent != "claude-cli/2.1.280 (external, cli)" || profile.PackageVersion != "0.112.1" || profile.RuntimeVersion != "v26.3.0" {
		t.Fatalf("old client downgraded the default profile: %+v", profile)
	}
}
