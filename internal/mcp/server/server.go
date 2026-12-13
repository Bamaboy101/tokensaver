package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"sync"

	"github.com/tokensaver/tokensaver/internal/core"
	"github.com/tokensaver/tokensaver/internal/engine"
	"github.com/tokensaver/tokensaver/internal/ccr"
)

const (
	maxMessageSize = 16 * 1024 * 1024 // 16 MiB
	protocolVersion = "2024-11-05"
	supportedVersions = "2024-11-05,2025-06-18"
)

type Options struct {
	Version     string
	DisableExec bool
}

type Server struct {
	eng        *engine.Engine
	version    string
	disableExec bool
	tools      []Tool
	mu         sync.Mutex
	sessions   map[string]*Session
}

type Session struct {
	id        string
	initDone  bool
	clientVer string
}

type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func New(eng *engine.Engine, opts Options) *Server {
	s := &Server{
		eng:         eng,
		version:     opts.Version,
		disableExec: opts.DisableExec,
		sessions:    make(map[string]*Session),
	}
	s.initTools()
	return s
}

func (s *Server) initTools() {
	s.tools = []Tool{
		{
			Name:        "tokensaver_compress",
			Description: "Compress a payload; return compressed bytes, handle, ratio, method, basis",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"input": map[string]any{"type": "string", "description": "Payload to compress"},
					"content_type": map[string]any{"type": "string", "description": "Force detector type"},
					"query": map[string]any{"type": "string", "description": "Bias query-aware recovery"},
					"policy": map[string]any{"type": "string", "description": "Named pipeline policy"},
					"force_lossless": map[string]any{"type": "boolean", "description": "Disallow lossy transforms"},
				},
				"required": []string{"input"},
			},
		},
		{
			Name:        "tokensaver_retrieve",
			Description: "Exact original by handle; optional query for narrowed view",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"recovery_handle": map[string]any{"type": "string", "description": "tsr_... / tsr://... / <<tsr:...>> / tsr:..."},
					"query": map[string]any{"type": "string", "description": "Narrow to relevant records"},
					"verify_only": map[string]any{"type": "boolean", "description": "Return handle, byte length, SHA-256 only"},
				},
				"required": []string{"recovery_handle"},
			},
		},
		{
			Name:        "tokensaver_filter",
			Description: "Apply filter pack to captured command/tool output",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"input": map[string]any{"type": "string", "description": "Captured output"},
					"kind": map[string]any{"type": "string", "description": "Filter family (git-status, test-report, log, etc.)"},
					"command": map[string]any{"type": "string", "description": "Original command string"},
					"query": map[string]any{"type": "string", "description": "Bias line selection"},
				},
				"required": []string{"input"},
			},
		},
		{
			Name:        "tokensaver_stats",
			Description: "Session + store counters, basis-explicit",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"scope": map[string]any{"type": "string", "enum": []string{"session", "store"}, "default": "session"},
				},
			},
		},
	}
}

func (s *Server) RunStdio(ctx context.Context) error {
	stdin := bufio.NewReaderSize(os.Stdin, maxMessageSize)
	stdout := os.Stdout
	stderr := os.Stderr

	// Ensure stdout is only used for protocol
	log.SetOutput(stderr)

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		line, err := stdin.ReadBytes('\n')
		if err != nil {
			if err == io.EOF {
				return nil
			}
			log.Printf("stdin read error: %v", err)
			continue
		}

		if len(line) > maxMessageSize {
			log.Printf("message too large: %d bytes", len(line))
			continue
		}

		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}

		var req JSONRPCRequest
		if err := json.Unmarshal(line, &req); err != nil {
			s.writeError(stdout, nil, -32700, "Parse error", err)
			continue
		}

		s.handleRequest(ctx, stdout, &req)
	}
}

func (s *Server) handleRequest(ctx context.Context, w io.Writer, req *JSONRPCRequest) {
	switch req.Method {
	case "initialize":
		s.handleInitialize(w, req)
	case "notifications/initialized":
		s.handleInitialized(req)
	case "tools/list":
		s.handleToolsList(w, req)
	case "tools/call":
		s.handleToolCall(ctx, w, req)
	case "ping":
		s.writeResult(w, req.ID, map[string]any{})
	default:
		s.writeError(w, req.ID, -32601, "Method not found", nil)
	}
}

func (s *Server) handleInitialize(w io.Writer, req *JSONRPCRequest) {
	var params InitializeParams
	if req.Params != nil {
		json.Unmarshal(req.Params, &params)
	}

	result := InitializeResult{
		ProtocolVersion: protocolVersion,
		Capabilities: ServerCapabilities{
			Tools: &ToolsCapability{},
		},
		ServerInfo: Implementation{
			Name:    "tokensaver",
			Version: s.version,
		},
	}

	s.mu.Lock()
	s.sessions[params.ClientID] = &Session{
		id:        params.ClientID,
		initDone:  true,
		clientVer: params.ProtocolVersion,
	}
	s.mu.Unlock()

	s.writeResult(w, req.ID, result)
}

func (s *Server) handleInitialized(req *JSONRPCRequest) {
	// Client finished initialization
}

func (s *Server) handleToolsList(w io.Writer, req *JSONRPCRequest) {
	// Support pagination
	var params ToolsListParams
	if req.Params != nil {
		json.Unmarshal(req.Params, &params)
	}

	result := ToolsListResult{
		Tools: make([]Tool, len(s.tools)),
	}
	copy(result.Tools, s.tools)

	s.writeResult(w, req.ID, result)
}

func (s *Server) handleToolCall(ctx context.Context, w io.Writer, req *JSONRPCRequest) {
	var params ToolCallParams
	if req.Params == nil {
		s.writeError(w, req.ID, -32602, "Missing params", nil)
		return
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		s.writeError(w, req.ID, -32602, "Invalid params", err)
		return
	}

	// Handle cancellation
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var result any
	var toolErr *core.TSR_Error

	switch params.Name {
	case "tokensaver_compress":
		result, toolErr = s.toolCompress(ctx, params.Arguments)
	case "tokensaver_retrieve":
		result, toolErr = s.toolRetrieve(ctx, params.Arguments)
	case "tokensaver_filter":
		result, toolErr = s.toolFilter(ctx, params.Arguments)
	case "tokensaver_stats":
		result, toolErr = s.toolStats(ctx, params.Arguments)
	default:
		s.writeError(w, req.ID, -32601, "Unknown tool: "+params.Name, nil)
		return
	}

	if toolErr != nil {
		s.writeToolError(w, req.ID, toolErr)
		return
	}

	s.writeResult(w, req.ID, result)
}

func (s *Server) toolCompress(ctx context.Context, args json.RawMessage) (any, *core.TSR_Error) {
	var p struct {
		Input          string `json:"input"`
		ContentType    string `json:"content_type"`
		Query          string `json:"query"`
		Policy         string `json:"policy"`
		ForceLossless  bool   `json:"force_lossless"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return nil, core.NewError(core.ErrCompressFailed, "invalid arguments", err)
	}

	result, err := s.eng.Compress(ctx, []byte(p.Input), core.Options{
		ContentType:    core.ContentType(p.ContentType),
		Query:          p.Query,
		Policy:         p.Policy,
		ForceLossless:  p.ForceLossless,
	})
	if err != nil {
		return nil, core.NewError(core.ErrCompressFailed, "compression failed", err)
	}

	return map[string]any{
		"output":             string(result.Output),
		"content_type":       string(result.ContentType),
		"method":             result.Method,
		"ratio":              result.Ratio,
		"tokens_before":      result.TokensBefore,
		"tokens_after":       result.TokensAfter,
		"basis":              result.Basis,
		"token_count_basis":  result.TokenCountBasis,
		"recovery_handle":    result.RecoveryHandle,
		"recovery_required":  result.RecoveryRequired,
	}, nil
}

func (s *Server) toolRetrieve(ctx context.Context, args json.RawMessage) (any, *core.TSR_Error) {
	var p struct {
		RecoveryHandle string `json:"recovery_handle"`
		Query          string `json:"query"`
		VerifyOnly     bool   `json:"verify_only"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return nil, core.NewError(core.ErrCompressFailed, "invalid arguments", err)
	}

	data, byteLen, sha256Hex, narrowed, err := s.eng.Retrieve(ctx, p.RecoveryHandle, p.Query, p.VerifyOnly)
	if err != nil {
		if errors.Is(err, ccr.ErrNotFound) {
			return nil, core.NewError(core.ErrUnknownHandle, "handle not found", err)
		}
		if errors.Is(err, ccr.ErrCorrupt) {
			return nil, core.NewError(core.ErrCorruptRecovery, "stored data corrupt", err)
		}
		return nil, core.NewError(core.ErrCompressFailed, "retrieve failed", err)
	}

	if p.VerifyOnly {
		return map[string]any{
			"recovery_verification": map[string]any{
				"handle":       p.RecoveryHandle,
				"byte_length":  byteLen,
				"sha256":       sha256Hex,
			},
		}, nil
	}

	return map[string]any{
		"content":              string(data),
		"byte_length":          byteLen,
		"sha256":               sha256Hex,
		"narrowed":             narrowed,
	}, nil
}

func (s *Server) toolFilter(ctx context.Context, args json.RawMessage) (any, *core.TSR_Error) {
	var p struct {
		Input    string `json:"input"`
		Kind     string `json:"kind"`
		Command  string `json:"command"`
		Query    string `json:"query"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return nil, core.NewError(core.ErrCompressFailed, "invalid arguments", err)
	}

	result, err := s.eng.Filter(ctx, []byte(p.Input), p.Kind, p.Command, p.Query)
	if err != nil {
		return nil, core.NewError(core.ErrCompressFailed, "filter failed", err)
	}

	return map[string]any{
		"output":            string(result.Output),
		"content_type":      string(result.ContentType),
		"method":            result.Method,
		"ratio":             result.Ratio,
		"tokens_before":     result.TokensBefore,
		"tokens_after":      result.TokensAfter,
		"basis":             result.Basis,
		"token_count_basis": result.TokenCountBasis,
		"recovery_handle":   result.RecoveryHandle,
		"recovery_required": result.RecoveryRequired,
	}, nil
}

func (s *Server) toolStats(ctx context.Context, args json.RawMessage) (any, *core.TSR_Error) {
	var p struct {
		Scope string `json:"scope"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return nil, core.NewError(core.ErrCompressFailed, "invalid arguments", err)
	}

	scope := core.StatsScope(p.Scope)
	if scope == "" {
		scope = core.StatsScopeSession
	}

	stats, err := s.eng.Stats(ctx, scope)
	if err != nil {
		return nil, core.NewError(core.ErrCompressFailed, "stats failed", err)
	}

	return map[string]any{
		"requests":       stats.Requests,
		"compressed":     stats.Compressed,
		"passed_through": stats.PassedThrough,
		"tokens_before":  stats.TokensBefore,
		"tokens_after":   stats.TokensAfter,
		"ratio":          stats.Ratio,
		"basis":          stats.Basis,
		"scope":          stats.Scope,
		"store":          stats.Store,
	}, nil
}

// --- HTTP Transport ---

func (s *Server) RunHTTP(ctx context.Context, addr string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", s.handleHTTP)
	mux.HandleFunc("/mcp/", s.handleHTTP)

	server := &http.Server{
		Addr:    addr,
		Handler: mux,
	}

	go func() {
		<-ctx.Done()
		server.Shutdown(context.Background())
	}()

	log.Printf("MCP HTTP server listening on %s", addr)
	return server.ListenAndServe()
}

func (s *Server) handleHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Read body with limit
	body, err := io.ReadAll(io.LimitReader(r.Body, maxMessageSize))
	if err != nil {
		http.Error(w, "Request too large", http.StatusRequestEntityTooLarge)
		return
	}

	// Process each line (JSON-RPC batch support)
	lines := bytes.Split(body, []byte("\n"))
	var responses []json.RawMessage

	for _, line := range lines {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}

		var req JSONRPCRequest
		if err := json.Unmarshal(line, &req); err != nil {
			resp := JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      nil,
				Error: &RPCError{
					Code:    -32700,
					Message: "Parse error",
				},
			}
			responses = append(responses, mustMarshal(resp))
			continue
		}

		// Handle request synchronously
		resp := s.processRequest(r.Context(), &req)
		responses = append(responses, mustMarshal(resp))
	}

	// Write responses
	w.Header().Set("Content-Type", "application/json")
	for i, resp := range responses {
		if i > 0 {
			w.Write([]byte("\n"))
		}
		w.Write(resp)
	}
}

func (s *Server) processRequest(ctx context.Context, req *JSONRPCRequest) JSONRPCResponse {
	switch req.Method {
	case "initialize":
		var params InitializeParams
		json.Unmarshal(req.Params, &params)
		result := InitializeResult{
			ProtocolVersion: protocolVersion,
			Capabilities: ServerCapabilities{Tools: &ToolsCapability{}},
			ServerInfo: Implementation{Name: "tokensaver", Version: s.version},
		}
		return JSONRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: mustMarshal(result)}

	case "tools/list":
		result := ToolsListResult{Tools: s.tools}
		return JSONRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: mustMarshal(result)}

	case "tools/call":
		var params ToolCallParams
		json.Unmarshal(req.Params, &params)

		var result any
		var toolErr *core.TSR_Error

		switch params.Name {
		case "tokensaver_compress":
			result, toolErr = s.toolCompress(ctx, params.Arguments)
		case "tokensaver_retrieve":
			result, toolErr = s.toolRetrieve(ctx, params.Arguments)
		case "tokensaver_filter":
			result, toolErr = s.toolFilter(ctx, params.Arguments)
		case "tokensaver_stats":
			result, toolErr = s.toolStats(ctx, params.Arguments)
		default:
			return JSONRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: -32601, Message: "Unknown tool"}}
		}

		if toolErr != nil {
			return JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error: &RPCError{
					Code:    -32000,
					Message: toolErr.Message,
					Data:    toolErr,
				},
			}
		}

		return JSONRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: mustMarshal(result)}

	default:
		return JSONRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: -32601, Message: "Method not found"}}
	}
}

// --- JSON-RPC Types ---

type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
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

type InitializeParams struct {
	ProtocolVersion string `json:"protocolVersion"`
	ClientID        string `json:"clientId"`
	Capabilities    any    `json:"capabilities"`
}

type InitializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ServerCapabilities `json:"capabilities"`
	ServerInfo      Implementation     `json:"serverInfo"`
}

type ServerCapabilities struct {
	Tools *ToolsCapability `json:"tools,omitempty"`
}

type ToolsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

type Implementation struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type ToolsListParams struct {
	Cursor string `json:"cursor,omitempty"`
}

type ToolsListResult struct {
	Tools      []Tool          `json:"tools"`
	NextCursor string          `json:"nextCursor,omitempty"`
}

type ToolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func (s *Server) writeResult(w io.Writer, id any, result any) {
	resp := JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  mustMarshal(result),
	}
	data := mustMarshal(resp)
	w.Write(data)
	w.Write([]byte("\n"))
}

func (s *Server) writeError(w io.Writer, id any, code int, msg string, err error) {
	data := map[string]any{"code": code, "message": msg}
	if err != nil {
		data["data"] = err.Error()
	}
	resp := JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &RPCError{Code: code, Message: msg, Data: data},
	}
	w.Write(mustMarshal(resp))
	w.Write([]byte("\n"))
}

func (s *Server) writeToolError(w io.Writer, id any, toolErr *core.TSR_Error) {
	resp := JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error: &RPCError{
			Code:    -32000,
			Message: toolErr.Message,
			Data:    toolErr,
		},
	}
	w.Write(mustMarshal(resp))
	w.Write([]byte("\n"))
}

func mustMarshal(v any) json.RawMessage {
	data, _ := json.Marshal(v)
	return data
}