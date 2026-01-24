package netipc

import (
	"bufio"
	"encoding/json"
	"log"
	"net"
	"os"
	"sync"
	"time"
)

// EventHandler is called for each event received from the extension.
type EventHandler func(ExtensionEvent)

// Listener listens for events from the Network Extension via Unix socket.
type Listener struct {
	socketPath string
	handler    EventHandler
	logger     *log.Logger
	listener   net.Listener
	stopCh     chan struct{}
	wg         sync.WaitGroup
}

// NewListener creates a new event listener on the App Group Unix socket.
func NewListener(handler EventHandler, logger *log.Logger) (*Listener, error) {
	path := EventsSocketPath()
	if path == "" {
		return nil, os.ErrNotExist
	}

	// Remove existing socket file
	os.Remove(path)

	return &Listener{
		socketPath: path,
		handler:    handler,
		logger:     logger,
		stopCh:     make(chan struct{}),
	}, nil
}

// Start begins listening for extension events.
func (l *Listener) Start() error {
	listener, err := net.Listen("unix", l.socketPath)
	if err != nil {
		return err
	}
	l.listener = listener

	// Set socket permissions so extension can connect
	if err := os.Chmod(l.socketPath, 0666); err != nil {
		l.logger.Printf("Warning: could not set socket permissions: %v", err)
	}

	l.wg.Add(1)
	go l.acceptLoop()

	l.logger.Printf("Listening for extension events on %s", l.socketPath)
	return nil
}

// Stop halts the listener.
func (l *Listener) Stop() {
	close(l.stopCh)
	if l.listener != nil {
		l.listener.Close()
	}
	l.wg.Wait()
	os.Remove(l.socketPath)
}

func (l *Listener) acceptLoop() {
	defer l.wg.Done()

	for {
		select {
		case <-l.stopCh:
			return
		default:
		}

		// Set accept deadline so we can check stopCh
		if ul, ok := l.listener.(*net.UnixListener); ok {
			ul.SetDeadline(time.Now().Add(1 * time.Second))
		}

		conn, err := l.listener.Accept()
		if err != nil {
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				continue
			}
			select {
			case <-l.stopCh:
				return
			default:
				l.logger.Printf("Accept error: %v", err)
				time.Sleep(100 * time.Millisecond)
				continue
			}
		}

		l.wg.Add(1)
		go l.handleConnection(conn)
	}
}

func (l *Listener) handleConnection(conn net.Conn) {
	defer l.wg.Done()
	defer conn.Close()

	l.logger.Printf("Extension connected")

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 64*1024), 64*1024)

	for scanner.Scan() {
		select {
		case <-l.stopCh:
			return
		default:
		}

		var event ExtensionEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			l.logger.Printf("Failed to parse extension event: %v", err)
			continue
		}

		l.handler(event)
	}

	if err := scanner.Err(); err != nil {
		select {
		case <-l.stopCh:
		default:
			l.logger.Printf("Extension connection error: %v", err)
		}
	}
	l.logger.Printf("Extension disconnected")
}
