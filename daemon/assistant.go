package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type AssistantTurn struct {
	ID        int64    `json:"id"`
	Prompt    string   `json:"prompt"`
	Response  string   `json:"response"`
	Tools     []string `json:"tools,omitempty"`
	Error     string   `json:"error,omitempty"`
	NeedsAuth bool     `json:"needs_auth,omitempty"`
	Timestamp int64    `json:"ts"`
}

type AssistantManager struct {
	hub *TerminalHub

	mu             sync.Mutex
	running        bool
	activeCmd      *exec.Cmd
	conversationID string
	history        []AssistantTurn
}

func NewAssistantManager(hub *TerminalHub) *AssistantManager {
	return &AssistantManager{
		hub:     hub,
		history: make([]AssistantTurn, 0, 32),
	}
}

func (a *AssistantManager) GetHistory() []AssistantTurn {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := make([]AssistantTurn, len(a.history))
	copy(cp, a.history)
	return cp
}

func (a *AssistantManager) IsRunning() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running
}

func (a *AssistantManager) ResetConversation() {
	a.mu.Lock()
	a.conversationID = ""
	a.history = a.history[:0]
	a.mu.Unlock()
	a.hub.broadcastJSON(map[string]any{
		"type":  "assistant",
		"event": "reset",
	})
}

func (a *AssistantManager) Cancel() {
	a.mu.Lock()
	cmd := a.activeCmd
	a.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (a *AssistantManager) Ask(prompt string, newChat bool) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return fmt.Errorf("empty prompt")
	}
	if a.hub.GetState() != "ready" {
		return fmt.Errorf("Linux-система ещё устанавливается, подождите")
	}

	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return fmt.Errorf("ассистент уже выполняет предыдущий запрос")
	}
	if newChat {
		a.conversationID = ""
	}
	convID := a.conversationID
	a.running = true
	a.mu.Unlock()

	turnID := time.Now().UnixMilli()
	a.hub.broadcastJSON(map[string]any{
		"type":   "assistant",
		"event":  "start",
		"id":     turnID,
		"prompt": prompt,
	})

	go a.runAsk(turnID, prompt, convID)
	return nil
}

func (a *AssistantManager) runAsk(turnID int64, prompt, convID string) {
	defer func() {
		a.mu.Lock()
		a.running = false
		a.activeCmd = nil
		a.mu.Unlock()
	}()

	a.hub.cfg.SyncRootfsNetworkConfig()
	args := []string{"/bin/bash", "/usr/local/bin/tv-ask", prompt}
	if convID != "" {
		args = append(args, convID)
	}
	cmd := a.hub.cfg.BuildPRootCommand("/root/workspace", args...)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		a.emitError(turnID, prompt, err.Error(), false)
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		a.emitError(turnID, prompt, err.Error(), false)
		return
	}

	if err := cmd.Start(); err != nil {
		a.emitError(turnID, prompt, err.Error(), false)
		return
	}

	a.mu.Lock()
	a.activeCmd = cmd
	a.mu.Unlock()

	var stderrBuf strings.Builder
	var stderrWg sync.WaitGroup
	stderrWg.Add(1)
	go func() {
		defer stderrWg.Done()
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64*1024), 512*1024)
		for sc.Scan() {
			line := sc.Text()
			stderrBuf.WriteString(line)
			stderrBuf.WriteByte('\n')
			if m := authURLRe.FindString(line); m != "" {
				kind := "google"
				if strings.Contains(m, "tailscale.com") {
					kind = "tailscale"
				}
				a.hub.SetAuthPrompt(m, kind)
			}
		}
	}()

	var fullResp strings.Builder
	var tools []string
	toolSeen := map[string]bool{}
	var newConvID string
	var streamErr string
	gotStreamJSON := false

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "{") {
			if handled := a.handleStreamJSONLine(turnID, line, &fullResp, &tools, toolSeen, &newConvID, &streamErr); handled {
				gotStreamJSON = true
				continue
			}
		}
		// Plain-text fallback (e.g. non-JSON CLI output)
		if !gotStreamJSON {
			if fullResp.Len() > 0 {
				fullResp.WriteByte('\n')
			}
			fullResp.WriteString(line)
			a.hub.broadcastJSON(map[string]any{
				"type":  "assistant",
				"event": "delta",
				"id":    turnID,
				"text":  line + "\n",
			})
		}
	}

	stderrWg.Wait()
	waitErr := cmd.Wait()

	errStr := strings.TrimSpace(streamErr)
	if errStr == "" && waitErr != nil && fullResp.Len() == 0 {
		errStr = strings.TrimSpace(stderrBuf.String())
		if errStr == "" {
			errStr = waitErr.Error()
		}
	}

	lowerErr := strings.ToLower(errStr + " " + stderrBuf.String())
	needsAuth := strings.Contains(lowerErr, "not signed in") ||
		strings.Contains(lowerErr, "not authenticated") ||
		strings.Contains(lowerErr, "authentication required") ||
		strings.Contains(lowerErr, "please login") ||
		strings.Contains(lowerErr, "agy login")

	if errStr != "" && fullResp.Len() == 0 {
		a.emitError(turnID, prompt, errStr, needsAuth)
		return
	}

	respText := strings.TrimSpace(fullResp.String())
	if respText == "" {
		respText = "Готово."
	}

	a.mu.Lock()
	if newConvID != "" {
		a.conversationID = newConvID
	}
	turn := AssistantTurn{
		ID:        turnID,
		Prompt:    prompt,
		Response:  respText,
		Tools:     tools,
		Timestamp: time.Now().Unix(),
	}
	a.history = append(a.history, turn)
	if len(a.history) > 30 {
		a.history = a.history[len(a.history)-30:]
	}
	a.mu.Unlock()

	a.hub.broadcastJSON(map[string]any{
		"type":            "assistant",
		"event":           "done",
		"id":              turnID,
		"response":        respText,
		"tools":           tools,
		"conversation_id": newConvID,
	})
}

func (a *AssistantManager) handleStreamJSONLine(
	turnID int64,
	line string,
	fullResp *strings.Builder,
	tools *[]string,
	toolSeen map[string]bool,
	newConvID *string,
	streamErr *string,
) bool {
	var raw map[string]any
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return false
	}

	// Format 1: Official Google Antigravity CLI (agy --output-format stream-json)
	if ev, ok := raw["event"].(string); ok {
		if cid, ok := raw["conversation_id"].(string); ok && cid != "" {
			*newConvID = cid
		}
		switch ev {
		case "init":
			return true
		case "step_update":
			if su, ok := raw["step_update"].(map[string]any); ok {
				if cid, ok := su["conversation_id"].(string); ok && cid != "" {
					*newConvID = cid
				}
				st, _ := su["step_type"].(string)
				switch st {
				case "tool":
					tname, _ := su["tool_name"].(string)
					if tname != "" {
						detail := tname
						if ti, ok := su["tool_info"].(map[string]any); ok {
							if params, ok := ti["parameters"].(map[string]any); ok {
								if cmdLine, ok := params["CommandLine"].(string); ok && cmdLine != "" {
									if len(cmdLine) > 80 {
										cmdLine = cmdLine[:80] + "..."
									}
									detail = tname + ": " + cmdLine
								}
							}
						}
						if !toolSeen[detail] {
							toolSeen[detail] = true
							*tools = append(*tools, detail)
							a.hub.broadcastJSON(map[string]any{
								"type":   "assistant",
								"event":  "tool",
								"id":     turnID,
								"tool":   tname,
								"detail": detail,
							})
						}
					}
				case "agent_response":
					if delta, ok := su["text_delta"].(string); ok && delta != "" {
						fullResp.WriteString(delta)
						a.hub.broadcastJSON(map[string]any{
							"type":  "assistant",
							"event": "delta",
							"id":    turnID,
							"text":  delta,
						})
					}
				}
			}
			return true
		case "result":
			if res, ok := raw["result"].(map[string]any); ok {
				if cid, ok := res["conversation_id"].(string); ok && cid != "" {
					*newConvID = cid
				}
				if st, _ := res["status"].(string); st == "ERROR" {
					if e, ok := res["error"].(string); ok && e != "" {
						*streamErr = e
					}
				}
				if r, ok := res["response"].(string); ok && strings.TrimSpace(r) != "" {
					fullResp.Reset()
					fullResp.WriteString(r)
				}
			}
			return true
		}
	}

	// Format 2: Gemini CLI (--output-format stream-json)
	if typ, ok := raw["type"].(string); ok {
		switch typ {
		case "init":
			return true
		case "message":
			role, _ := raw["role"].(string)
			if role == "assistant" {
				if content, ok := raw["content"].(string); ok && content != "" {
					fullResp.WriteString(content)
					a.hub.broadcastJSON(map[string]any{
						"type":  "assistant",
						"event": "delta",
						"id":    turnID,
						"text":  content,
					})
				}
			}
			return true
		case "tool_use":
			name, _ := raw["tool_name"].(string)
			if name == "" {
				name, _ = raw["name"].(string)
			}
			if name != "" && !toolSeen[name] {
				toolSeen[name] = true
				*tools = append(*tools, name)
				a.hub.broadcastJSON(map[string]any{
					"type":   "assistant",
					"event":  "tool",
					"id":     turnID,
					"tool":   name,
					"detail": name,
				})
			}
			return true
		case "tool_result":
			return true
		case "result":
			if r, ok := raw["response"].(string); ok && strings.TrimSpace(r) != "" {
				fullResp.Reset()
				fullResp.WriteString(r)
			}
			return true
		case "error":
			if m, ok := raw["message"].(string); ok {
				*streamErr = m
			}
			return true
		}
	}

	return false
}

func (a *AssistantManager) emitError(turnID int64, prompt, errMsg string, needsAuth bool) {
	a.mu.Lock()
	a.history = append(a.history, AssistantTurn{
		ID:        turnID,
		Prompt:    prompt,
		Error:     errMsg,
		NeedsAuth: needsAuth,
		Timestamp: time.Now().Unix(),
	})
	a.mu.Unlock()

	a.hub.broadcastJSON(map[string]any{
		"type":       "assistant",
		"event":      "error",
		"id":         turnID,
		"error":      errMsg,
		"needs_auth": needsAuth,
	})
}

// Brain config: empty = local TV Linux, or e.g. "root@100.82.56.122" for remote 64-bit DietPi/server
func (c *Config) brainConfigPath() string {
	return filepath.Join(c.RootfsDir(), "root", ".config", "tvlinux", "brain.conf")
}

func (c *Config) GetBrainHost() string {
	data, err := os.ReadFile(c.brainConfigPath())
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "AGY_SSH_HOST=") {
			return strings.Trim(strings.TrimPrefix(line, "AGY_SSH_HOST="), `"' `)
		}
	}
	return ""
}

func (c *Config) SetBrainHost(host string) error {
	host = strings.TrimSpace(host)
	p := c.brainConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if host == "" {
		_ = os.Remove(p)
		return nil
	}
	return os.WriteFile(p, []byte("AGY_SSH_HOST="+host+"\n"), 0o644)
}

// MCP server config management (kept in sync for both Antigravity CLI and Gemini CLI)
func (c *Config) agySettingsPath() string {
	return filepath.Join(c.RootfsDir(), "root", ".gemini", "antigravity-cli", "settings.json")
}

func (c *Config) geminiSettingsPath() string {
	return filepath.Join(c.RootfsDir(), "root", ".gemini", "settings.json")
}

func (c *Config) GetMCPServers() map[string]any {
	for _, p := range []string{c.agySettingsPath(), c.geminiSettingsPath()} {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(data, &doc) == nil {
			if mcp, ok := doc["mcpServers"].(map[string]any); ok {
				return mcp
			}
		}
	}
	return map[string]any{}
}

func (c *Config) SaveMCPServers(servers map[string]any) error {
	for _, p := range []string{c.agySettingsPath(), c.geminiSettingsPath()} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		doc := map[string]any{}
		if data, err := os.ReadFile(p); err == nil {
			_ = json.Unmarshal(data, &doc)
		}
		doc["mcpServers"] = servers
		out, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(p, out, 0o644); err != nil {
			return err
		}
	}
	return nil
}
