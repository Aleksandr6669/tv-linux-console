package main

import (
	"testing"
)

func TestScanForAuthURLWrappedGoogle(t *testing.T) {
	hub := NewTerminalHub(&Config{}, nil)

	// Simulate an 80-col wrapped Google OAuth URL with ANSI escapes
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
