package web

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/iRavenIO/Traffic/internal/store"
)

//go:embed static
var staticFiles embed.FS

// Server is the HTTP + WebSocket server.
type Server struct {
	store    *store.Store
	addr     string
	logger   *log.Logger
	upgrader websocket.Upgrader

	clientsMu sync.RWMutex
	clients   map[*wsClient]bool

	httpServer *http.Server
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
func NewServer(s *store.Store, addr string, logger *log.Logger) *Server {
	srv := &Server{
		store:  s,
		addr:   addr,
		logger: logger,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				return true // local only, allow all origins
			},
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
		},
		clients: make(map[*wsClient]bool),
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

	// API endpoints
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.HandleFunc("/api/stats", s.handleStats)
	mux.HandleFunc("/api/markers", s.handleMarkers)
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
