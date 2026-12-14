package main

import (
	"os"
	"strings"
	"testing"
)

func TestScanForAuthURLWrappedGoogle(t *testing.T) {
	hub := NewTerminalHub(&Config{}, nil)

	sample := "\x1b[36mOpen this URL in your browser:\x1b[0m\r\n" +
		"https://accounts.google.com/o/oauth2/v2/auth?client_id=1234567890-abcdefg\r\n" +
		"hijklmnop.apps.googleusercontent.com&redirect_uri=urn:ietf:wg:oauth:2.0:oob\r\n" +
		"&response_type=code&scope=openid%20email\r\n" +
		"\r\nEnter authorization code: "

	hub.scanForAuthURL([]byte(sample))

	if hub.authPrompt == nil {
		t.Fatal("expected authPrompt to be detected")
	}
	if hub.authPrompt.Kind != "google" {
		t.Fatalf("expected kind=google, got %q", hub.authPrompt.Kind)
	}
	want := "https://accounts.google.com/o/oauth2/v2/auth?client_id=1234567890-abcdefghijklmnop.apps.googleusercontent.com&redirect_uri=urn:ietf:wg:oauth:2.0:oob&response_type=code&scope=openid%20email"
	if hub.authPrompt.URL != want {
		t.Fatalf("URL mismatch:\n got: %s\nwant: %s", hub.authPrompt.URL, want)
	}
}

func TestScanForAuthURLTailscale(t *testing.T) {
	hub := NewTerminalHub(&Config{}, nil)
	sample := "To authenticate, visit:\r\n\thttps://login.tailscale.com/a/0123456789abcdef\r\n"
	hub.scanForAuthURL([]byte(sample))

	if hub.authPrompt == nil {
		t.Fatal("expected Tailscale authPrompt to be detected")
	}
	if hub.authPrompt.Kind != "tailscale" {
		t.Fatalf("expected kind=tailscale, got %q", hub.authPrompt.Kind)
	}
	want := "https://login.tailscale.com/a/0123456789abcdef"
	if hub.authPrompt.URL != want {
		t.Fatalf("URL mismatch: got %q want %q", hub.authPrompt.URL, want)
	}
}

func TestAssistantStreamJSONAntigravity(t *testing.T) {
	hub := NewTerminalHub(&Config{}, nil)
	am := NewAssistantManager(hub)

	var resp strings.Builder
	var tools []string
	seen := map[string]bool{}
	var convID, streamErr string

	lines := []string{
		`{"event":"init","conversation_id":"conv-123","init":{"cwd":"/root/workspace"}}`,
		`{"event":"step_update","step_update":{"step_type":"tool","tool_name":"run_command","state":"ACTIVE","tool_info":{"parameters":{"CommandLine":"adb shell input keyevent KEYCODE_HOME"}}}}`,
		`{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"Открыл "}}`,
		`{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"главный экран."}}`,
		`{"event":"result","result":{"conversation_id":"conv-123","status":"SUCCESS","response":"Открыл главный экран."}}`,
	}

	for _, l := range lines {
		if !am.handleStreamJSONLine(1, l, &resp, &tools, seen, &convID, &streamErr) {
			t.Fatalf("expected line to be handled as stream-json: %s", l)
		}
	}

	if convID != "conv-123" {
		t.Fatalf("expected convID=conv-123, got %q", convID)
	}
	if len(tools) != 1 || !strings.Contains(tools[0], "KEYCODE_HOME") {
		t.Fatalf("unexpected tools: %#v", tools)
	}
	if resp.String() != "Открыл главный экран." {
		t.Fatalf("unexpected response: %q", resp.String())
	}
	if streamErr != "" {
		t.Fatalf("unexpected streamErr: %q", streamErr)
	}
}

func TestMCPAndBrainConfigPersistence(t *testing.T) {
	tmp, err := os.MkdirTemp("", "tvlinux-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmp)

	cfg := &Config{DataDir: tmp}
	if err := cfg.SetBrainHost("root@100.82.56.122"); err != nil {
		t.Fatal(err)
	}
	if got := cfg.GetBrainHost(); got != "root@100.82.56.122" {
		t.Fatalf("brain host mismatch: %q", got)
	}

	servers := map[string]any{
		"home-assistant": map[string]any{"command": "npx", "args": []any{"-y", "@ha/mcp"}},
	}
	if err := cfg.SaveMCPServers(servers); err != nil {
		t.Fatal(err)
	}
	got := cfg.GetMCPServers()
	if _, ok := got["home-assistant"]; !ok {
		t.Fatalf("expected home-assistant MCP server, got %#v", got)
	}
}
