// Package codexapp implements the Codex app-server JSON-RPC protocol. It never
// starts an agent or writes to a terminal: callers connect to an existing daemon.
package codexapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type Message struct {
	Sequence uint64          `json:"-"`
	ID       json.RawMessage `json:"id,omitempty"`
	Method   string          `json:"method,omitempty"`
	Params   json.RawMessage `json:"params,omitempty"`
	Result   json.RawMessage `json:"result,omitempty"`
	Error    *RPCError       `json:"error,omitempty"`
}

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string { return fmt.Sprintf("Codex (%d): %s", e.Code, e.Message) }

var ErrClosed = errors.New("Codex app-server connection closed; refresh before retrying")

type Client struct {
	conn    *websocket.Conn
	mu      sync.Mutex
	writeMu sync.Mutex
	next    uint64
	pending map[string]chan Message
	events  chan Message
	done    chan struct{}
	once    sync.Once
}

func New(ctx context.Context, conn *websocket.Conn) (*Client, error) {
	c := &Client{conn: conn, pending: make(map[string]chan Message), events: make(chan Message, 512), done: make(chan struct{})}
	conn.SetReadLimit(16 << 20)
	go c.read()
	var result json.RawMessage
	if err := c.Call(ctx, "initialize", map[string]any{"clientInfo": map[string]string{"name": "jeex_terminal", "version": "0.1.0"}}, &result); err != nil {
		c.Close()
		return nil, err
	}
	if err := c.write(ctx, Message{Method: "initialized", Params: json.RawMessage(`{}`)}); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (c *Client) Events() <-chan Message { return c.events }
func (c *Client) Done() <-chan struct{}  { return c.done }
func (c *Client) Close()                 { c.once.Do(func() { close(c.done); _ = c.conn.Close() }) }

func (c *Client) read() {
	defer c.Close()
	var sequence uint64
	for {
		var msg Message
		if err := c.conn.ReadJSON(&msg); err != nil {
			return
		}
		sequence++
		msg.Sequence = sequence
		if len(msg.ID) > 0 && msg.Method == "" {
			c.mu.Lock()
			ch := c.pending[string(msg.ID)]
			c.mu.Unlock()
			if ch != nil {
				select {
				case ch <- msg:
				default:
				}
			}
			continue
		}
		// Losing an event can lose a delta or approval. Close and rehydrate
		// instead of silently dropping events when a consumer cannot keep up.
		select {
		case c.events <- msg:
		case <-c.done:
			return
		default:
			return
		}
	}
}

func (c *Client) write(ctx context.Context, msg Message) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	select {
	case <-c.done:
		return ErrClosed
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline := time.Now().Add(10 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.conn.SetWriteDeadline(deadline)
	if err := c.conn.WriteJSON(msg); err != nil {
		c.Close()
		return err
	}
	return nil
}

func (c *Client) Call(ctx context.Context, method string, params any, result any) error {
	_, err := c.CallAt(ctx, method, params, result)
	return err
}

// CallAt returns the response's position in the ordered event stream. A client
// hydrating history can discard deltas preceding that snapshot's response.
func (c *Client) CallAt(ctx context.Context, method string, params any, result any) (uint64, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return 0, err
	}
	ch := make(chan Message, 1)
	c.mu.Lock()
	c.next++
	id := fmt.Sprintf("%d", c.next)
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, id); c.mu.Unlock() }()
	if err = c.write(ctx, Message{ID: json.RawMessage(id), Method: method, Params: raw}); err != nil {
		return 0, err
	}
	select {
	case msg := <-ch:
		if msg.Error != nil {
			return msg.Sequence, msg.Error
		}
		if result == nil {
			return msg.Sequence, nil
		}
		return msg.Sequence, json.Unmarshal(msg.Result, result)
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-c.done:
		return 0, ErrClosed
	}
}

// Reply is only used for server requests explicitly presented to the user.
func (c *Client) Reply(ctx context.Context, id json.RawMessage, result any) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return c.write(ctx, Message{ID: id, Result: raw})
}
