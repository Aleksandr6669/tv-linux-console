package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
)

const scrollbackLimit = 64 * 1024

var (
	ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]`)
	authURLRe    = regexp.MustCompile(`https://(?:accounts\.google\.com|login\.tailscale\.com|oauth2\.googleapis\.com|antigravity\.google)[^\s"'<>)\]]+`)
)

type wsClient struct {
	conn *websocket.Conn
	mode string // "tv" or "web"
	mu   sync.Mutex
}

func (c *wsClient) sendText(msg []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.conn.WriteMessage(websocket.TextMessage, msg)
}

func (c *wsClient) sendBinary(data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.conn.WriteMessage(websocket.BinaryMessage, data)
}

type AuthPrompt struct {
	URL  string `json:"url"`
	Kind string `json:"kind"` // "google" | "tailscale"
	At   int64  `json:"at"`
}

type TerminalHub struct {
	cfg    *Config
	client *http.Client

	mu             sync.Mutex
	clients        map[*wsClient]bool
	scrollback     []byte
	ptmx           *os.File
	activeCmd      *exec.Cmd
	cols           uint16
	rows           uint16
	state          string // "starting", "bootstrapping", "ready", "error"
	stateDetail    string
	authPrompt     *AuthPrompt
	recentCleanBuf string
	daemonsStarted bool
}

func NewTerminalHub(cfg *Config, client *http.Client) *TerminalHub {
	return &TerminalHub{
		cfg:     cfg,
		client:  client,
		clients: make(map[*wsClient]bool),
		cols:    120,
		rows:    34,
		state:   "starting",
	}
}

func (h *TerminalHub) SetState(state, detail string) {
	h.mu.Lock()
	h.state = state
	h.stateDetail = detail
	h.mu.Unlock()
	h.broadcastJSON(map[string]any{
		"type":   "state",
		"state":  state,
		"detail": detail,
	})
}

func (h *TerminalHub) SetAuthPrompt(url, kind string) {
	url = strings.TrimRight(url, ".,;:!?")
	h.mu.Lock()
	if h.authPrompt != nil && h.authPrompt.URL == url {
		h.mu.Unlock()
		return
	}
	h.authPrompt = &AuthPrompt{
		URL:  url,
		Kind: kind,
		At:   time.Now().Unix(),
	}
	h.mu.Unlock()
	h.broadcastJSON(map[string]any{
		"type": "auth_url",
		"url":  url,
		"kind": kind,
	})
}

func (h *TerminalHub) ClearAuthPrompt() {
	h.mu.Lock()
	h.authPrompt = nil
	h.mu.Unlock()
	h.broadcastJSON(map[string]any{
		"type": "auth_clear",
	})
}

func (h *TerminalHub) Register(c *wsClient) {
	h.mu.Lock()
	h.clients[c] = true
	snap := make([]byte, len(h.scrollback))
	copy(snap, h.scrollback)
	state := h.state
	detail := h.stateDetail
	var ap *AuthPrompt
	if h.authPrompt != nil {
		cp := *h.authPrompt
		ap = &cp
	}
	h.mu.Unlock()

	if len(snap) > 0 {
		_ = c.sendBinary(snap)
	}
	if msg, err := json.Marshal(map[string]any{"type": "state", "state": state, "detail": detail}); err == nil {
		_ = c.sendText(msg)
	}
	if ap != nil {
		if msg, err := json.Marshal(map[string]any{"type": "auth_url", "url": ap.URL, "kind": ap.Kind}); err == nil {
			_ = c.sendText(msg)
		}
	}
}

func (h *TerminalHub) Unregister(c *wsClient) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
	_ = c.conn.Close()
}

func (h *TerminalHub) broadcastJSON(v any) {
	msg, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	list := make([]*wsClient, 0, len(h.clients))
	for c := range h.clients {
		list = append(list, c)
	}
	h.mu.Unlock()
	for _, c := range list {
		if err := c.sendText(msg); err != nil {
			h.Unregister(c)
		}
	}
}

func (h *TerminalHub) EmitOutput(data []byte) {
	if len(data) == 0 {
		return
	}
	h.mu.Lock()
	h.scrollback = append(h.scrollback, data...)
	if len(h.scrollback) > scrollbackLimit {
		h.scrollback = h.scrollback[len(h.scrollback)-scrollbackLimit:]
	}
	list := make([]*wsClient, 0, len(h.clients))
	for c := range h.clients {
		list = append(list, c)
	}
	h.mu.Unlock()

	for _, c := range list {
		if err := c.sendBinary(data); err != nil {
			h.Unregister(c)
		}
	}

	h.scanForAuthURL(data)
}

func (h *TerminalHub) EmitString(s string) {
	h.EmitOutput([]byte(s))
}

func (h *TerminalHub) scanForAuthURL(raw []byte) {
	clean := ansiEscapeRe.ReplaceAllString(string(raw), "")
	// Replace CRLF with LF
	clean = strings.ReplaceAll(clean, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "")

	h.mu.Lock()
	h.recentCleanBuf += clean
	if len(h.recentCleanBuf) > 8192 {
		h.recentCleanBuf = h.recentCleanBuf[len(h.recentCleanBuf)-8192:]
	}
	buf := h.recentCleanBuf
	h.mu.Unlock()

	// Unwrap hard-wrapped URLs where a line ends with URL chars and next line immediately continues with URL chars
	unwrapped := unwrapTerminalURLs(buf)
	matches := authURLRe.FindAllString(unwrapped, -1)
	if len(matches) == 0 {
		return
	}
	latest := matches[len(matches)-1]
	kind := "google"
	if strings.Contains(latest, "tailscale.com") {
		kind = "tailscale"
	}
	h.SetAuthPrompt(latest, kind)
}

func unwrapTerminalURLs(s string) string {
	lines := strings.Split(s, "\n")
	var out strings.Builder
	inURL := false
	for i, line := range lines {
		trimmed := strings.TrimRight(line, " \t")
		if inURL {
			// Continuation of wrapped URL if line has no leading spaces and starts with valid URL token
			if len(trimmed) > 0 && trimmed[0] != ' ' && trimmed[0] != '\t' && !strings.HasPrefix(trimmed, "http") {
				// Stop at first space on continuation line
				if sp := strings.IndexByte(trimmed, ' '); sp >= 0 {
					out.WriteString(trimmed[:sp])
					out.WriteByte('\n')
					out.WriteString(trimmed[sp:])
					inURL = false
				} else {
					out.WriteString(trimmed)
					if len(trimmed) < 40 {
						out.WriteByte('\n')
						inURL = false
					}
				}
				continue
			}
			out.WriteByte('\n')
			inURL = false
		}
		if idx := strings.Index(trimmed, "https://"); idx >= 0 {
			after := trimmed[idx:]
			if !strings.ContainsAny(after, " \t") && len(trimmed) >= 50 {
				out.WriteString(trimmed)
				inURL = true
				continue
			}
		}
		out.WriteString(trimmed)
		if i < len(lines)-1 {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func (h *TerminalHub) WriteInput(data []byte) error {
	h.mu.Lock()
	f := h.ptmx
	h.mu.Unlock()
	if f == nil {
		return fmt.Errorf("terminal not active")
	}
	_, err := f.Write(data)
	return err
}

func (h *TerminalHub) Resize(cols, rows uint16) {
	if cols < 20 || rows < 8 || cols > 400 || rows > 120 {
		return
	}
	h.mu.Lock()
	h.cols = cols
	h.rows = rows
	f := h.ptmx
	h.mu.Unlock()
	if f != nil {
		_ = pty.Setsize(f, &pty.Winsize{Cols: cols, Rows: rows})
	}
}

func (h *TerminalHub) runPTYCommand(cmd *exec.Cmd) error {
	h.mu.Lock()
	cols, rows := h.cols, h.rows
	h.mu.Unlock()

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return err
	}

	h.mu.Lock()
	h.ptmx = ptmx
	h.activeCmd = cmd
	h.mu.Unlock()

	buf := make([]byte, 4096)
	for {
		n, rerr := ptmx.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			h.EmitOutput(chunk)
		}
		if rerr != nil {
			break
		}
	}

	_ = ptmx.Close()
	waitErr := cmd.Wait()

	h.mu.Lock()
	if h.ptmx == ptmx {
		h.ptmx = nil
		h.activeCmd = nil
	}
	h.mu.Unlock()
	return waitErr
}

func (h *TerminalHub) KillActiveSession() {
	h.mu.Lock()
	cmd := h.activeCmd
	ptmx := h.ptmx
	h.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if ptmx != nil {
		_ = ptmx.Close()
	}
}

func (h *TerminalHub) StartLifecycle() {
	go func() {
		if err := h.cfg.PrepareHostDirs(); err != nil {
			h.SetState("error", err.Error())
			h.EmitString("\x1b[31mFatal host init error: " + err.Error() + "\x1b[0m\r\n")
			return
		}

		if err := h.bootstrapIfNeeded(); err != nil {
			h.SetState("error", err.Error())
			h.EmitString("\r\n\x1b[31mBootstrap failed: " + err.Error() + "\x1b[0m\r\n")
			h.EmitString("Press Menu -> Retry Setup or check internet connection.\r\n")
			return
		}

		// Sync latest helper scripts and DNS on every boot
		_ = h.cfg.InstallBundledScripts()
		h.cfg.SyncRootfsNetworkConfig()

		h.StartBackgroundDaemons()
		h.SetState("ready", "running")

		// Interactive loop: launch entrypoint (which starts agy, then bash on exit)
		for {
			h.cfg.SyncRootfsNetworkConfig()
			cmd := h.cfg.BuildPRootCommand("/root/workspace", "/bin/bash", "/usr/local/bin/tv-entrypoint.sh")
			_ = h.runPTYCommand(cmd)
			time.Sleep(500 * time.Millisecond)
		}
	}()
}

func (h *TerminalHub) RestartWithMode(mode string) {
	// Write a one-shot mode file read by tv-entrypoint.sh
	modeFile := filepath.Join(h.cfg.RunDir(), "next_mode")
	_ = os.WriteFile(modeFile, []byte(mode), 0o644)
	h.ClearAuthPrompt()
	h.KillActiveSession()
}

func (h *TerminalHub) GetState() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state
}

func (h *TerminalHub) bootstrapIfNeeded() error {
	if _, err := os.Stat(h.cfg.ReadyMarker()); err == nil {
		return nil
	}

	h.SetState("bootstrapping", "Initializing "+archDisplayName())
	h.EmitString("\x1b[2J\x1b[H")
	h.EmitString("\x1b[1;36m[TV OS]\x1b[0m First-time setup (" + archDisplayName() + " + MCP + ADB + SSH + Tailscale + Antigravity)\r\n\r\n")

	// 1. Download & extract Debian 13 (Trixie) minimal rootfs (~34-35 MB) if /bin/bash isn't present yet
	if _, err := os.Stat(filepath.Join(h.cfg.RootfsDir(), "bin", "bash")); os.IsNotExist(err) {
		h.SetState("bootstrapping", "Downloading "+archDisplayName()+" (~35 MB)")
		h.EmitString("[1/4] Downloading " + archDisplayName() + " minimal rootfs (~35 MB)...\r\n")
		tarball := filepath.Join(h.cfg.TmpDir(), "debian-rootfs.tar.xz")
		if err := downloadWithProgress(h.client, debianRootfsURL(), tarball, h.EmitString); err != nil {
			return fmt.Errorf("download debian rootfs: %w", err)
		}
		h.SetState("bootstrapping", "Extracting Debian rootfs")
		h.EmitString("[2/4] Extracting Debian Linux filesystem...\r\n")
		if err := extractTarXZRootfs(tarball, h.cfg.RootfsDir(), h.EmitString); err != nil {
			return fmt.Errorf("extract debian rootfs: %w", err)
		}
		_ = os.Remove(tarball)
	} else {
		h.EmitString("[1-2/4] Debian rootfs already extracted.\r\n")
	}

	// 2. Download Tailscale static binaries matching TV arch (arm or arm64)
	if _, err := os.Stat(filepath.Join(h.cfg.RootfsDir(), "usr", "local", "bin", "tailscaled")); os.IsNotExist(err) {
		h.SetState("bootstrapping", "Downloading Tailscale")
		h.EmitString("[3/4] Installing Tailscale VPN (userspace mode)...\r\n")
		if err := installTailscaleBinaries(h.client, h.cfg.RootfsDir(), h.cfg.TmpDir(), h.EmitString); err != nil {
			h.EmitString("\x1b[33m  Warning: Tailscale download failed (" + err.Error() + "), continuing...\x1b[0m\r\n")
		}
	} else {
		h.EmitString("[3/4] Tailscale already installed.\r\n")
	}

	// 3. Copy bundled scripts and sync DNS
	h.cfg.SyncRootfsNetworkConfig()
	if err := h.cfg.InstallBundledScripts(); err != nil {
		return fmt.Errorf("install bundled scripts: %w", err)
	}

	// 4. Run in-Linux Debian provisioning script
	h.SetState("bootstrapping", "Installing OpenSSH, ADB, Node/Python, and Antigravity")
	h.EmitString("[4/4] Installing OpenSSH, ADB, MCP runtimes, and Google AI CLI...\r\n\r\n")
	cmd := h.cfg.BuildPRootCommand("/root", "/bin/bash", "/usr/local/bin/tv-setup-linux.sh")
	if err := h.runPTYCommand(cmd); err != nil {
		return fmt.Errorf("linux setup script exited with error: %w", err)
	}

	if err := os.WriteFile(h.cfg.ReadyMarker(), []byte("ok\n"), 0o644); err != nil {
		return err
	}
	h.EmitString("\x1b[2J\x1b[H")
	return nil
}

func (h *TerminalHub) StartBackgroundDaemons() {
	h.mu.Lock()
	if h.daemonsStarted {
		h.mu.Unlock()
		return
	}
	h.daemonsStarted = true
	h.mu.Unlock()

	// Supervised tailscaled (userspace networking, SOCKS5 + HTTP proxy + incoming localhost forwarding)
	go func() {
		logPath := filepath.Join(h.cfg.RootfsDir(), "var", "log", "tailscaled.log")
		_ = os.MkdirAll(filepath.Dir(logPath), 0o755)
		for {
			if _, err := os.Stat(filepath.Join(h.cfg.RootfsDir(), "usr", "local", "bin", "tailscaled")); err == nil {
				_ = os.MkdirAll(filepath.Join(h.cfg.RootfsDir(), "var", "lib", "tailscale"), 0o755)
				_ = os.MkdirAll(filepath.Join(h.cfg.RunDir(), "tailscale"), 0o755)
				cmd := h.cfg.BuildPRootCommand("/root",
					"/usr/local/bin/tailscaled",
					"--tun=userspace-networking",
					"--statedir=/var/lib/tailscale",
					"--socket=/run/tailscale/tailscaled.sock",
					"--socks5-server=127.0.0.1:1055",
					"--outbound-http-proxy-listen=127.0.0.1:1055",
				)
				lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
				if err == nil {
					cmd.Stdout = lf
					cmd.Stderr = lf
				}
				_ = cmd.Run()
				if lf != nil {
					lf.Close()
				}
			}
			time.Sleep(4 * time.Second)
		}
	}()

	// Supervised sshd on port 8022
	go func() {
		logPath := filepath.Join(h.cfg.RootfsDir(), "var", "log", "sshd.log")
		_ = os.MkdirAll(filepath.Dir(logPath), 0o755)
		for {
			if _, err := os.Stat(filepath.Join(h.cfg.RootfsDir(), "usr", "sbin", "sshd")); err == nil {
				_ = os.MkdirAll(filepath.Join(h.cfg.RunDir(), "sshd"), 0o755)
				cmd := h.cfg.BuildPRootCommand("/root", "/usr/sbin/sshd", "-D", "-e", "-p", "8022")
				lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
				if err == nil {
					cmd.Stdout = lf
					cmd.Stderr = lf
				}
				_ = cmd.Run()
				if lf != nil {
					lf.Close()
				}
			}
			time.Sleep(4 * time.Second)
		}
	}()
}

func (h *TerminalHub) RunQuickLinuxCmd(timeout time.Duration, argv ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := h.cfg.BuildPRootCommand("/root/workspace", argv...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		return out.String(), ctx.Err()
	case err := <-done:
		return out.String(), err
	}
}

func (h *TerminalHub) GetStatusInfo() map[string]any {
	h.mu.Lock()
	state := h.state
	detail := h.stateDetail
	var ap *AuthPrompt
	if h.authPrompt != nil {
		cp := *h.authPrompt
		ap = &cp
	}
	h.mu.Unlock()

	info := map[string]any{
		"state":       state,
		"detail":      detail,
		"arch":        archDisplayName(),
		"brain_host":  h.cfg.GetBrainHost(),
		"mcp_count":   len(h.cfg.GetMCPServers()),
		"lan_ips":     getLocalIPv4s(),
		"web_port":    7681,
		"ssh_port":    8022,
		"auth_prompt": ap,
		"tailscale":   map[string]any{"backend_state": "Unavailable"},
		"adb_devices": "",
	}

	if state == "ready" {
		if tsOut, err := h.RunQuickLinuxCmd(2*time.Second, "/usr/local/bin/tailscale", "--socket=/run/tailscale/tailscaled.sock", "status", "--json"); err == nil {
			var ts struct {
				BackendState string `json:"BackendState"`
				AuthURL      string `json:"AuthURL"`
				Self         struct {
					HostName     string   `json:"HostName"`
					TailscaleIPs []string `json:"TailscaleIPs"`
				} `json:"Self"`
				Peer map[string]struct {
					HostName     string   `json:"HostName"`
					TailscaleIPs []string `json:"TailscaleIPs"`
					Online       bool     `json:"Online"`
				} `json:"Peer"`
			}
			if json.Unmarshal([]byte(tsOut), &ts) == nil {
				peers := []map[string]any{}
				for _, p := range ts.Peer {
					ip := ""
					if len(p.TailscaleIPs) > 0 {
						ip = p.TailscaleIPs[0]
					}
					peers = append(peers, map[string]any{
						"hostname": p.HostName,
						"ip":       ip,
						"online":   p.Online,
					})
				}
				selfIP := ""
				if len(ts.Self.TailscaleIPs) > 0 {
					selfIP = ts.Self.TailscaleIPs[0]
				}
				info["tailscale"] = map[string]any{
					"backend_state": ts.BackendState,
					"hostname":      ts.Self.HostName,
					"ip":            selfIP,
					"auth_url":      ts.AuthURL,
					"peers":         peers,
				}
			}
		}

		if adbOut, err := h.RunQuickLinuxCmd(2*time.Second, "/usr/bin/adb", "devices"); err == nil {
			info["adb_devices"] = strings.TrimSpace(adbOut)
		}
	}
	return info
}
