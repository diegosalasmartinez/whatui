package ipc

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"sync"
)

// Client connects to the daemon over the Unix socket.
type Client struct {
	conn     net.Conn
	mu       sync.Mutex
	eventsCh chan Event
}

// Dial connects to the daemon. Returns an error immediately if daemon is not running.
func Dial() (*Client, error) {
	conn, err := net.Dial("unix", SocketPath)
	if err != nil {
		return nil, fmt.Errorf("daemon not running: %w", err)
	}
	c := &Client{
		conn:     conn,
		eventsCh: make(chan Event, 64),
	}
	go c.readLoop()
	return c, nil
}

// Events returns the channel of events streamed from the daemon.
func (c *Client) Events() <-chan Event {
	return c.eventsCh
}

// SendCommand sends a command to the daemon.
func (c *Client) SendCommand(cmd Command) error {
	data, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.conn.Write(data)
	return err
}

// Close closes the connection to the daemon.
func (c *Client) Close() {
	c.conn.Close()
}

func (c *Client) readLoop() {
	defer close(c.eventsCh)
	scanner := bufio.NewScanner(c.conn)
	scanner.Buffer(make([]byte, 4*1024*1024), 4*1024*1024)
	for scanner.Scan() {
		var evt Event
		if err := json.Unmarshal(scanner.Bytes(), &evt); err != nil {
			log.Printf("ipc: unmarshal event: %v", err)
			continue
		}
		select {
		case c.eventsCh <- evt:
		default:
		}
	}
}
