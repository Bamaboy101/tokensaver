package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"sync"
	"time"
)

const (
	defaultInitTimeout = 15 * time.Second
	defaultCallTimeout = 45 * time.Second
	maxResponseSize    = 32 * 1024 * 1024 // 32 MiB
)

var (
	ErrNotInitialized = errors.New("client not initialized")
	ErrNoTools        = errors.New("no tools available")
)

type Client interface {
	Initialize(ctx context.Context) (ServerInfo, error)
	ListTools(ctx context.Context) ([]Tool, error)
	CallTool(ctx context.Context, name string, args map[string]any) (ToolResult, error)
	Close() error
}

type ServerInfo struct {
	Name         string
	Version      string
	ProtocolVer  string
	Capabilities map[string]any
}

type Tool struct {
	Name        string
	Description string
	InputSchema map[string]any
}

type ToolResult struct {
	Content []ToolContent
	IsError bool
	Error   *ToolError
}

type ToolContent struct {
	Type string
	Text string
	Data any
}

type ToolError struct {
	Code    string
	Message string
	Data    any
}

type stdioClient struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    *bufio.Reader
	stderr    io.ReadCloser
	tools     []Tool
	toolsMu   sync.RWMutex
	initialized bool
	mu        sync.Mutex
	reqID     int64
	pending   map[int64]chan *JSONRPCResponse
	pendingMu sync.Mutex
}

func NewStdio(ctx context.Context, command string, args ...string) (*stdioClient, error) {
	c := &stdioClient{
		pending: make(map[int64]chan *JSONRPCResponse),
	}

	c.cmd = exec.CommandContext(ctx, command, args...)
	c.cmd.Env = append(os.Environ(),
		"TOKENTSAVER_DISABLE_EXEC=1",
		"TOKENTSAVER_LOG_LEVEL=info",
	)

	stdin, err := c.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	c.stdin = stdin

	stdout, err := c.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	c.stdout = bufio.NewReaderSize(stdout, maxResponseSize)

	stderr, err := c.cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	c.stderr = stderr

	// Start reading stderr in background
	go c.readStderr()

	if err := c.cmd.Start(); err != nil {
		return nil, err
	}

	// Start reading stdout
	go c.readLoop()

	return c, nil
}

func (c *stdioClient) Initialize(ctx context.Context) (ServerInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, defaultInitTimeout)
	defer cancel()

	result, err := c.sendRequest(ctx, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"clientId":        "tokensaver-client",
		"capabilities":    map[string]any{},
	})
	if err != nil {
		return ServerInfo{}, err
	}

	var initResult InitializeResult
	if err := json.Unmarshal(result, &initResult); err != nil {
		return ServerInfo{}, err
	}

	// Send initialized notification
	c.sendNotification("notifications/initialized", nil)

	c.initialized = true

	return ServerInfo{
		Name:         initResult.ServerInfo.Name,
		Version:      initResult.ServerInfo.Version,
		ProtocolVer:  initResult.ProtocolVersion,
		Capabilities: initResult.Capabilities,
	}, nil
}

func (c *stdioClient) ListTools(ctx context.Context) ([]Tool, error) {
	c.toolsMu.RLock()
	if len(c.tools) > 0 {
		tools := make([]Tool, len(c.tools))
		copy(tools, c.tools)
		c.toolsMu.RUnlock()
		return tools, nil
	}
	c.toolsMu.RUnlock()

	result, err := c.sendRequest(ctx, "tools/list", nil)
	if err != nil {
		return nil, err
	}

	var listResult ToolsListResult
	if err := json.Unmarshal(result, &listResult); err != nil {
		return nil, err
	}

	tools := make([]Tool, len(listResult.Tools))
	for i, t := range listResult.Tools {
		tools[i] = Tool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
		}
	}

	c.toolsMu.Lock()
	c.tools = tools
	c.toolsMu.Unlock()

	return tools, nil
}

func (c *stdioClient) CallTool(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
	if !c.initialized {
		return ToolResult{}, ErrNotInitialized
	}

	ctx, cancel := context.WithTimeout(ctx, defaultCallTimeout)
	defer cancel()

	result, err := c.sendRequest(ctx, "tools/call", ToolCallParams{
		Name:      name,
		Arguments: mustMarshal(args),
	})
	if err != nil {
		return ToolResult{}, err
	}

	var callResult ToolCallResult
	if err := json.Unmarshal(result, &callResult); err != nil {
		return ToolResult{}, err
	}

	if callResult.IsError {
		return ToolResult{
			IsError: true,
			Error:   callResult.Error,
		}, nil
	}

	// Convert content
	content := make([]ToolContent, len(callResult.Content))
	for i, c := range callResult.Content {
		content[i] = ToolContent{
			Type: c.Type,
			Text: c.Text,
			Data: c.Data,
		}
	}

	return ToolResult{
		Content: content,
		IsError: false,
	}, nil
}

func (c *stdioClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.cmd != nil && c.cmd.Process != nil {
		c.cmd.Process.Signal(os.Interrupt)
		c.cmd.Wait()
	}
	return nil
}

func (c *stdioClient) sendRequest(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	c.reqID++
	id := c.reqID
	respChan := make(chan *JSONRPCResponse, 1)
	c.pending[id] = respChan
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	req := JSONRPCRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  mustMarshal(params),
	}

	data, _ := json.Marshal(req)
	data = append(data, '\n')

	_, err := c.stdin.Write(data)
	if err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case resp := <-respChan:
		if resp.Error != nil {
			return nil, fmt.Errorf("RPC error %d: %s", resp.Error.Code, resp.Error.Message)
		}
		return resp.Result, nil
	}
}

func (c *stdioClient) sendNotification(method string, params any) {
	req := JSONRPCRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  mustMarshal(params),
	}
	data, _ := json.Marshal(req)
	data = append(data, '\n')
	c.stdin.Write(data)
}

func (c *stdioClient) readLoop() {
	for {
		line, err := c.stdout.ReadBytes('\n')
		if err != nil {
			// Notify all pending requests
			c.mu.Lock()
			for _, ch := range c.pending {
				ch <- &JSONRPCResponse{Error: &RPCError{Code: -32603, Message: "connection closed"}}
			}
			c.mu.Unlock()
			return
		}

		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}

		var resp JSONRPCResponse
		if err := json.Unmarshal(line, &resp); err != nil {
			continue
		}

		c.mu.Lock()
		var id int64
		switch v := resp.ID.(type) {
		case float64:
			id = int64(v)
		case int64:
			id = v
		case int:
			id = int64(v)
		}
		if ch, ok := c.pending[id]; ok {
			ch <- &resp
		}
		c.mu.Unlock()
	}
}

func (c *stdioClient) readStderr() {
	buf := make([]byte, 4096)
	for {
		n, err := c.stderr.Read(buf)
		if err != nil {
			return
		}
		if n > 0 {
			log.Printf("[server stderr] %s", string(buf[:n]))
		}
	}
}

// --- JSON-RPC Types ---

type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type JSONRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type RPCError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    any         `json:"data,omitempty"`
}

type InitializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    map[string]any     `json:"capabilities"`
	ServerInfo      Implementation     `json:"serverInfo"`
}

type Implementation struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type ToolsListResult struct {
	Tools      []Tool          `json:"tools"`
	NextCursor string          `json:"nextCursor,omitempty"`
}

type ToolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type ToolCallResult struct {
	Content []ToolContent `json:"content"`
	IsError bool          `json:"isError"`
	Error   *ToolError    `json:"error,omitempty"`
}

func mustMarshal(v any) json.RawMessage {
	data, _ := json.Marshal(v)
	return data
}