package syncer

import (
	"strings"
	"testing"
)

func TestPatchCodexTomlPreservesExistingConfig(t *testing.T) {
	orig := `model_provider = "custom"
model = "gpt-5-codex"

[model_providers.custom]
name = "My Custom Relay"
base_url = "https://my-relay.example.com/v1"
wire_api = "responses"
experimental_bearer_token = "sk-my-key"

[mcp_servers.node_repl]
command = "node"

[projects.'d:\project\demo']
trust_level = "trusted"
`
	out := patchCodexToml(orig, "shande", "Shande Switch (default)", "http://127.0.0.1:18765/p/default/openai/v1", "sk-shande-default")

	if !strings.Contains(out, `model_provider = "shande"`) {
		t.Fatalf("expected model_provider switched to shande:\n%s", out)
	}
	if !strings.Contains(out, `[model_providers.custom]`) || !strings.Contains(out, `https://my-relay.example.com/v1`) {
		t.Fatalf("original [model_providers.custom] was lost:\n%s", out)
	}
	if !strings.Contains(out, `[mcp_servers.node_repl]`) || !strings.Contains(out, `[projects.'d:\project\demo']`) {
		t.Fatalf("existing MCP/projects sections were lost:\n%s", out)
	}
	if !strings.Contains(out, `requires_openai_auth = false`) || !strings.Contains(out, `experimental_bearer_token = "sk-shande-default"`) {
		t.Fatalf("missing codex extension auth fields:\n%s", out)
	}

	// Idempotent re-patch should not duplicate [model_providers.shande]
	out2 := patchCodexToml(out, "shande", "Shande Switch (work)", "http://127.0.0.1:18765/p/work/openai/v1", "sk-shande-work")
	if strings.Count(out2, "[model_providers.shande]") != 1 {
		t.Fatalf("expected exactly 1 [model_providers.shande] block, got:\n%s", out2)
	}

	// Verify active provider detection reads [model_providers.shande] (not first [model_providers.custom])
	active, sec := parseCodexActiveProvider(out2)
	if active != "shande" {
		t.Fatalf("expected active provider shande, got %q", active)
	}
	if !strings.Contains(sec, "http://127.0.0.1:18765/p/work/openai/v1") {
		t.Fatalf("expected active section body to contain shande URL, got:\n%s", sec)
	}
}

func TestPatchCodexTomlPreservesSubtableAndEscapes(t *testing.T) {
	orig := `model_provider = 'custom'

[profiles.fast]
model_provider = "keep_me"

[model_providers.custom]
base_url = "https://old.example.com/v1"
`
	out := patchCodexToml(orig, "shande_direct", `Relay "A" \ Test`, "https://new.example.com/v1", "sk-abc")
	if !strings.Contains(out, `[profiles.fast]`+"\n"+`model_provider = "keep_me"`) {
		t.Fatalf("sub-table [profiles.fast] model_provider was clobbered:\n%s", out)
	}
	if !strings.Contains(out, `name = "Relay \"A\" \\ Test"`) {
		t.Fatalf("expected TOML string escaping in name:\n%s", out)
	}
}
