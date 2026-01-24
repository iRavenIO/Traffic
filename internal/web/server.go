package web

import (
	"context"
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/iRavenIO/Traffic/internal/rules"
	"github.com/iRavenIO/Traffic/internal/store"
)

//go:embed static
var staticFiles embed.FS

// Server is the HTTP + WebSocket server.
type Server struct {
	store       *store.Store
	addr        string
	logger      *log.Logger
	rulesEngine *rules.Engine
	upgrader    websocket.Upgrader

	clientsMu sync.RWMutex
	clients   map[*wsClient]bool

	httpServer *http.Server

	// Daemon metadata for /status endpoint
	startedAt        time.Time
	captureInterface string
}

type wsClient struct {
	conn *websocket.Conn
	send chan []byte
}

// wsMessage is a WebSocket message sent to clients.
type wsMessage struct {
	Type    string      `json:"type"`
	Payload interface{} `json:"payload"`
}

// NewServer creates a new web server.
func NewServer(s *store.Store, addr string, logger *log.Logger, rulesEngine ...*rules.Engine) *Server {
	srv := &Server{
		store:  s,
		addr:   addr,
		logger: logger,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				origin := r.Header.Get("Origin")
				if origin == "" {
					return true // non-browser client
				}
				u, err := url.Parse(origin)
				if err != nil {
					return false
				}
				host := u.Hostname()
				return host == "127.0.0.1" || host == "localhost" || host == "::1"
			},
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
		},
		clients: make(map[*wsClient]bool),
	}
	if len(rulesEngine) > 0 && rulesEngine[0] != nil {
		srv.rulesEngine = rulesEngine[0]
	}
	return srv
}

// Start starts the HTTP server and event broadcasting.
func (s *Server) Start() error {
	mux := http.NewServeMux()

	// Serve static files
	staticFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return err
	}
	mux.Handle("/", http.FileServer(http.FS(staticFS)))

	// Health/status endpoints
	mux.HandleFunc("/healthz", s.handleHealthz)
	mux.HandleFunc("/status", s.handleStatus)

	// API endpoints
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.HandleFunc("/api/stats", s.handleStats)
	mux.HandleFunc("/api/markers", s.handleMarkers)
	mux.HandleFunc("/api/apps", s.handleApps)
	mux.HandleFunc("/api/rules", s.handleRules)
	mux.HandleFunc("/api/rules/", s.handleRuleByID)
	mux.HandleFunc("/api/enforcement", s.handleEnforcement)
	mux.HandleFunc("/api/enforcement/enable", s.handleEnforcementEnable)
	mux.HandleFunc("/api/enforcement/disable", s.handleEnforcementDisable)
	mux.HandleFunc("/ws", s.handleWebSocket)

	s.httpServer = &http.Server{
		Addr:    s.addr,
		Handler: mux,
	}

	// Start event broadcaster
	go s.broadcastEvents()

	s.logger.Printf("Dashboard available at http://%s", s.addr)
	return s.httpServer.ListenAndServe()
}

// SetStartedAt sets the daemon start time for the /status endpoint.
func (s *Server) SetStartedAt(t time.Time) {
	s.startedAt = t
}

// SetCaptureInterface sets the capture interface name for the /status endpoint.
func (s *Server) SetCaptureInterface(iface string) {
	s.captureInterface = iface
}

// StartWithListener starts the server using an existing net.Listener.
func (s *Server) StartWithListener(ln net.Listener) error {
	mux := http.NewServeMux()

	// Serve static files
	staticFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return err
	}
	mux.Handle("/", http.FileServer(http.FS(staticFS)))

	// Health/status endpoints
	mux.HandleFunc("/healthz", s.handleHealthz)
	mux.HandleFunc("/status", s.handleStatus)

	// API endpoints
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.HandleFunc("/api/stats", s.handleStats)
	mux.HandleFunc("/api/markers", s.handleMarkers)
	mux.HandleFunc("/api/apps", s.handleApps)
	mux.HandleFunc("/api/rules", s.handleRules)
	mux.HandleFunc("/api/rules/", s.handleRuleByID)
	mux.HandleFunc("/api/enforcement", s.handleEnforcement)
	mux.HandleFunc("/api/enforcement/enable", s.handleEnforcementEnable)
	mux.HandleFunc("/api/enforcement/disable", s.handleEnforcementDisable)
	mux.HandleFunc("/ws", s.handleWebSocket)

	s.httpServer = &http.Server{
		Handler: mux,
	}

	// Start event broadcaster
	go s.broadcastEvents()

	s.logger.Printf("Dashboard available at http://%s", s.addr)
	return s.httpServer.Serve(ln)
}

// Stop gracefully shuts down the server.
func (s *Server) Stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Close all WebSocket connections
	s.clientsMu.Lock()
	for client := range s.clients {
		client.conn.Close()
		close(client.send)
		delete(s.clients, client)
	}
	s.clientsMu.Unlock()

	return s.httpServer.Shutdown(ctx)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	events := s.store.ActiveEvents()
	json.NewEncoder(w).Encode(events)
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	stats := s.store.Stats()
	json.NewEncoder(w).Encode(stats)
}

func (s *Server) handleMarkers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	markers := s.store.AggregatedMarkers()
	json.NewEncoder(w).Encode(markers)
}

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	apps := s.store.AppStats()
	json.NewEncoder(w).Encode(apps)
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// statusResponse is the JSON structure for the /status endpoint.
type statusResponse struct {
	Status             string  `json:"status"`
	UptimeSeconds      float64 `json:"uptime_seconds"`
	StartedAt          string  `json:"started_at"`
	Port               int     `json:"port"`
	BindAddress        string  `json:"bind_address"`
	EnforcementEnabled bool    `json:"enforcement_enabled"`
	CaptureInterface   string  `json:"capture_interface"`
	ActiveEvents       int     `json:"active_events"`
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	enforcement := false
	if s.rulesEngine != nil {
		enforcement = s.rulesEngine.GetEnforcement()
	}

	// Parse port from addr
	port := 0
	if _, portStr, err := net.SplitHostPort(s.addr); err == nil {
		if p, err := net.LookupPort("tcp", portStr); err == nil {
			port = p
		}
	}

	uptime := float64(0)
	startedAtStr := ""
	if !s.startedAt.IsZero() {
		uptime = time.Since(s.startedAt).Seconds()
		startedAtStr = s.startedAt.UTC().Format(time.RFC3339)
	}

	resp := statusResponse{
		Status:             "ok",
		UptimeSeconds:      uptime,
		StartedAt:          startedAtStr,
		Port:               port,
		BindAddress:        s.addr,
		EnforcementEnabled: enforcement,
		CaptureInterface:   s.captureInterface,
		ActiveEvents:       len(s.store.ActiveEvents()),
	}

	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) {
	if s.rulesEngine == nil {
		http.Error(w, `{"error":"rules engine not configured"}`, http.StatusServiceUnavailable)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	switch r.Method {
	case http.MethodGet:
		rulesList := s.rulesEngine.Rules()
		json.NewEncoder(w).Encode(rulesList)

	case http.MethodPost:
		var rule rules.Rule
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"failed to read body"}`, http.StatusBadRequest)
			return
		}
		if err := json.Unmarshal(body, &rule); err != nil {
			http.Error(w, `{"error":"invalid JSON"}`, http.StatusBadRequest)
			return
		}
		rule.Enabled = true
		if err := s.rulesEngine.CreateRule(&rule); err != nil {
			http.Error(w, `{"error":"failed to create rule"}`, http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(rule)

	default:
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleRuleByID(w http.ResponseWriter, r *http.Request) {
	if s.rulesEngine == nil {
		http.Error(w, `{"error":"rules engine not configured"}`, http.StatusServiceUnavailable)
		return
	}

	// Extract ID from path: /api/rules/{id}
	id := strings.TrimPrefix(r.URL.Path, "/api/rules/")
	if id == "" {
		http.Error(w, `{"error":"missing rule ID"}`, http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	switch r.Method {
	case http.MethodPut:
		var rule rules.Rule
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"failed to read body"}`, http.StatusBadRequest)
			return
		}
		if err := json.Unmarshal(body, &rule); err != nil {
			http.Error(w, `{"error":"invalid JSON"}`, http.StatusBadRequest)
			return
		}
		rule.ID = id
		if err := s.rulesEngine.UpdateRule(&rule); err != nil {
			http.Error(w, `{"error":"failed to update rule"}`, http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(rule)

	case http.MethodDelete:
		if err := s.rulesEngine.DeleteRule(id); err != nil {
			http.Error(w, `{"error":"failed to delete rule"}`, http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleEnforcement(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	enabled := false
	if s.rulesEngine != nil {
		enabled = s.rulesEngine.GetEnforcement()
	}
	json.NewEncoder(w).Encode(map[string]bool{"enabled": enabled})
}

func (s *Server) handleEnforcementEnable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	if s.rulesEngine == nil {
		http.Error(w, `{"error":"rules engine not configured"}`, http.StatusServiceUnavailable)
		return
	}
	s.rulesEngine.SetEnforcement(true)
	s.store.SetEnforcement(true)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"enabled": true})
}

func (s *Server) handleEnforcementDisable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	if s.rulesEngine == nil {
		http.Error(w, `{"error":"rules engine not configured"}`, http.StatusServiceUnavailable)
		return
	}
	s.rulesEngine.SetEnforcement(false)
	s.store.SetEnforcement(false)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"enabled": false})
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.logger.Printf("WebSocket upgrade error: %v", err)
		return
	}

	client := &wsClient{
		conn: conn,
		send: make(chan []byte, 256),
	}

	s.clientsMu.Lock()
	s.clients[client] = true
	s.clientsMu.Unlock()

	// Send initial state
	s.sendInitialState(client)

	// Writer goroutine
	go s.clientWriter(client)

	// Reader goroutine (just for keeping connection alive / detecting close)
	go s.clientReader(client)
}

func (s *Server) clientWriter(client *wsClient) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	defer func() {
		s.clientsMu.Lock()
		delete(s.clients, client)
		s.clientsMu.Unlock()
		client.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-client.send:
			if !ok {
				client.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			client.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := client.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			client.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := client.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (s *Server) clientReader(client *wsClient) {
	defer func() {
		s.clientsMu.Lock()
		if _, ok := s.clients[client]; ok {
			delete(s.clients, client)
			close(client.send)
		}
		s.clientsMu.Unlock()
		client.conn.Close()
	}()

	client.conn.SetReadLimit(512)
	client.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	client.conn.SetPongHandler(func(string) error {
		client.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	for {
		if _, _, err := client.conn.ReadMessage(); err != nil {
			break
		}
	}
}

func (s *Server) sendInitialState(client *wsClient) {
	// Send current markers
	markers := s.store.AggregatedMarkers()
	msg := wsMessage{Type: "init", Payload: markers}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	select {
	case client.send <- data:
	default:
	}

	// Send current stats
	stats := s.store.Stats()
	statsMsg := wsMessage{Type: "stats", Payload: stats}
	statsData, err := json.Marshal(statsMsg)
	if err != nil {
		return
	}
	select {
	case client.send <- statsData:
	default:
	}
}

func (s *Server) broadcastEvents() {
	sub := s.store.Subscribe()
	statsTicker := time.NewTicker(2 * time.Second)
	defer statsTicker.Stop()

	for {
		select {
		case event, ok := <-sub:
			if !ok {
				return
			}
			msg := wsMessage{Type: "event", Payload: event}
			data, err := json.Marshal(msg)
			if err != nil {
				continue
			}
			s.broadcast(data)

		case <-statsTicker.C:
			stats := s.store.Stats()
			msg := wsMessage{Type: "stats", Payload: stats}
			data, err := json.Marshal(msg)
			if err != nil {
				continue
			}
			s.broadcast(data)
		}
	}
}

func (s *Server) broadcast(data []byte) {
	s.clientsMu.RLock()
	defer s.clientsMu.RUnlock()

	for client := range s.clients {
		select {
		case client.send <- data:
		default:
			// slow client, skip
		}
	}
}
