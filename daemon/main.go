package main

import (
	"encoding/json"
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

func main() {
	cfg := &Config{}
	flag.StringVar(&cfg.DataDir, "data-dir", "", "App persistent data directory")
	flag.StringVar(&cfg.NativeLibDir, "native-lib-dir", "", "Android nativeLibraryDir containing libproot.so")
	flag.StringVar(&cfg.WebDir, "web-dir", "", "Directory with index.html and xterm assets")
	flag.StringVar(&cfg.ScriptsDir, "scripts-dir", "", "Directory with Linux setup/helper scripts")
	flag.StringVar(&cfg.ListenAddr, "listen", "0.0.0.0:7681", "HTTP/WebSocket listen address")
	flag.Parse()

	if cfg.DataDir == "" || cfg.NativeLibDir == "" {
		log.Fatal("missing required --data-dir or --native-lib-dir")
	}

	httpClient := configureAndroidNetworking()
	hub := NewTerminalHub(cfg, httpClient)
	hub.StartLifecycle()

	mux := http.NewServeMux()

	// WebSocket terminal endpoint
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		mode := r.URL.Query().Get("mode")
		if mode == "" {
			mode = "web"
		}
		c := &wsClient{conn: conn, mode: mode}
		hub.Register(c)
		defer hub.Unregister(c)

		for {
			msgType, payload, err := conn.ReadMessage()
			if err != nil {
				break
			}
			if msgType == websocket.BinaryMessage {
				_ = hub.WriteInput(payload)
				continue
			}
			var ctrl struct {
				Type string `json:"type"`
				Data string `json:"data"`
				Cols uint16 `json:"cols"`
				Rows uint16 `json:"rows"`
			}
			if json.Unmarshal(payload, &ctrl) != nil {
				continue
			}
			switch ctrl.Type {
			case "input":
				_ = hub.WriteInput([]byte(ctrl.Data))
			case "resize":
				// Let TV WebView dictate size if connected, or allow web resize if no TV connected
				hub.Resize(ctrl.Cols, ctrl.Rows)
			}
		}
	})

	// Status & discovery API
	mux.HandleFunc("/api/info", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(hub.GetStatusInfo())
	})

	// Inject text / paste OAuth code straight into active terminal PTY
	mux.HandleFunc("/api/input", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Text  string `json:"text"`
			Enter bool   `json:"enter"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		data := req.Text
		if req.Enter {
			data += "\r"
		}
		if err := hub.WriteInput([]byte(data)); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	// Control actions (restart agy, open bash, tailscale up, adb connect/pair, dismiss QR)
	mux.HandleFunc("/api/action", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Action  string `json:"action"`
			AuthKey string `json:"auth_key"`
			Addr    string `json:"addr"`
			Code    string `json:"code"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")

		switch req.Action {
		case "restart_agy":
			hub.RestartWithMode("agy")
			_, _ = w.Write([]byte(`{"ok":true,"message":"Restarting Antigravity CLI"}`))

		case "open_shell":
			hub.RestartWithMode("shell")
			_, _ = w.Write([]byte(`{"ok":true,"message":"Opening Linux bash shell"}`))

		case "dismiss_auth":
			hub.ClearAuthPrompt()
			_, _ = w.Write([]byte(`{"ok":true}`))

		case "tailscale_up":
			args := []string{"/usr/local/bin/tailscale", "--socket=/run/tailscale/tailscaled.sock", "up", "--hostname=tv-linux"}
			if strings.TrimSpace(req.AuthKey) != "" {
				args = append(args, "--auth-key="+strings.TrimSpace(req.AuthKey))
				out, err := hub.RunQuickLinuxCmd(20*time.Second, args...)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": err == nil, "output": out})
			} else {
				// Interactive Tailscale login: run in background, capture AuthURL and push to QR overlay
				go func() {
					cmd := hub.cfg.BuildPRootCommand("/root", args...)
					out, _ := cmd.CombinedOutput()
					if m := authURLRe.FindString(string(out)); m != "" {
						hub.SetAuthPrompt(m, "tailscale")
					}
				}()
				// Also poll status for AuthURL over next few seconds
				go func() {
					for i := 0; i < 8; i++ {
						time.Sleep(1 * time.Second)
						if tsOut, err := hub.RunQuickLinuxCmd(2*time.Second, "/usr/local/bin/tailscale", "--socket=/run/tailscale/tailscaled.sock", "status", "--json"); err == nil {
							var ts struct {
								AuthURL string `json:"AuthURL"`
							}
							if json.Unmarshal([]byte(tsOut), &ts) == nil && ts.AuthURL != "" {
								hub.SetAuthPrompt(ts.AuthURL, "tailscale")
								return
							}
						}
					}
				}()
				_, _ = w.Write([]byte(`{"ok":true,"message":"Tailscale login started; watch for QR code"}`))
			}

		case "adb_connect":
			addr := strings.TrimSpace(req.Addr)
			if addr == "" {
				addr = "127.0.0.1:5555"
			}
			out, err := hub.RunQuickLinuxCmd(8*time.Second, "/usr/bin/adb", "connect", addr)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": err == nil, "output": strings.TrimSpace(out)})

		case "adb_pair":
			addr := strings.TrimSpace(req.Addr)
			code := strings.TrimSpace(req.Code)
			if addr == "" || code == "" {
				http.Error(w, "addr and code required", http.StatusBadRequest)
				return
			}
			out, err := hub.RunQuickLinuxCmd(10*time.Second, "/usr/bin/adb", "pair", addr, code)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": err == nil, "output": strings.TrimSpace(out)})

		case "retry_setup":
			_ = os.Remove(cfg.ReadyMarker())
			go func() {
				hub.KillActiveSession()
				if err := hub.bootstrapIfNeeded(); err != nil {
					hub.SetState("error", err.Error())
				} else {
					hub.StartBackgroundDaemons()
					hub.SetState("ready", "running")
				}
			}()
			_, _ = w.Write([]byte(`{"ok":true,"message":"Retrying setup"}`))

		default:
			http.Error(w, "unknown action", http.StatusBadRequest)
		}
	})

	// Static web terminal files
	if cfg.WebDir != "" {
		fs := http.FileServer(http.Dir(cfg.WebDir))
		mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				http.ServeFile(w, r, filepath.Join(cfg.WebDir, "index.html"))
				return
			}
			fs.ServeHTTP(w, r)
		}))
	}

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		hub.KillActiveSession()
		_ = srv.Close()
		os.Exit(0)
	}()

	log.Printf("tvlinuxd listening on %s", cfg.ListenAddr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}
