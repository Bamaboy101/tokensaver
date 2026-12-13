package core

import (
	"context"
	"encoding/json"
)

// ContentType represents detected content types
type ContentType string

const (
	ContentTypeJSON         ContentType = "json"
	ContentTypeTestReport   ContentType = "test-report"
	ContentTypeHTML         ContentType = "html"
	ContentTypeTerminal     ContentType = "terminal"
	ContentTypeDiff         ContentType = "diff"
	ContentTypeTabular      ContentType = "tabular"
	ContentTypeCode         ContentType = "code"
	ContentTypeLog          ContentType = "log"
	ContentTypeSearchResult ContentType = "search-result"
	ContentTypeConfig       ContentType = "config"
	ContentTypeText         ContentType = "text"
	ContentTypeUnknown      ContentType = "unknown"
)

// DetectionResult holds the result of content detection
type DetectionResult struct {
	Type        ContentType
	Confidence  float64
	SubType     string
	Metadata    map[string]string
}

// Detector interface for content detection
type Detector interface {
	Detect(ctx context.Context, data []byte) DetectionResult
}

// MethodMetadata describes a compression method's properties
type MethodMetadata struct {
	ID              string
	Name            string
	Lossy           bool
	Recovery        RecoveryKind
	Idempotent      bool
	CacheStable     bool
	Deterministic   bool
	Cost            CostClass
	ContentTypes    []ContentType
	Description     string
}

// RecoveryKind describes how recovery works for a method
type RecoveryKind string

const (
	RecoveryNone          RecoveryKind = "none"
	RecoveryRecall        RecoveryKind = "recall"
	RecoveryRetrieveTool  RecoveryKind = "retrieve_tool"
	RecoveryPointer       RecoveryKind = "pointer"
)

// CostClass describes computational cost
type CostClass string

const (
	CostInstant CostClass = "instant"
	CostFast    CostClass = "fast"
	CostSlow    CostClass = "slow"
)

// Method interface for compression transforms
type Method interface {
	Metadata() MethodMetadata
	Compress(ctx context.Context, data []byte, opts Options) ([]byte, error)
}

// TokenCounter interface for token counting
type TokenCounter interface {
	Count(data []byte) (int, error)
	Basis() string // e.g., "o200k_base inferred"
}

// RecoveryProvider interface for storing/retrieving original payloads
type RecoveryProvider interface {
	Store(ctx context.Context, data []byte) (handle string, err error)
	Retrieve(ctx context.Context, handle string) ([]byte, error)
	RetrieveQuery(ctx context.Context, handle, query string) ([]byte, error)
	Verify(ctx context.Context, handle string) (byteLength int, sha256 string, err error)
	Close() error
}

// RecoveryRef represents a normalized recovery reference
type RecoveryRef struct {
	Raw   string
	ID    string // content hash prefix
	IsObj bool   // typed object vs byte payload
}


// Options for compression operations
type Options struct {
	Mode           Mode
	ContentType    ContentType
	Query          string
	Policy         string
	ForceLossless  bool
	ExternalRecovery bool
}

// Mode describes the compression mode
type Mode string

const (
	ModeCompress  Mode = "compress"
	ModeSimulate  Mode = "simulate"
	ModeDetect    Mode = "detect"
)

// Result of a compression operation
type Result struct {
	Output           []byte
	ContentType      ContentType
	Method           string
	Ratio            float64
	TokensBefore     int
	TokensAfter      int
	Basis            string
	TokenCountBasis  string
	RecoveryHandle   string
	RecoveryRequired bool
}

// SimResult of a simulation operation
type SimResult struct {
	WouldCompress    bool
	EstimatedRatio   float64
	EstimatedTokensAfter int
	Method           string
	ContentType      ContentType
}

// Engine interface for the compression engine
type Engine interface {
	Compress(ctx context.Context, data []byte, opts Options) (Result, error)
	Simulate(ctx context.Context, data []byte, opts Options) (SimResult, error)
	Retrieve(ctx context.Context, handle string, query string, verifyOnly bool) ([]byte, int, string, bool, error)
	Filter(ctx context.Context, data []byte, kind, command, query string) (Result, error)
	Detect(ctx context.Context, data []byte) DetectionResult
	Stats(ctx context.Context, scope StatsScope) (Stats, error)
	Close() error
}

// StatsScope for statistics
type StatsScope string

const (
	StatsScopeSession StatsScope = "session"
	StatsScopeStore   StatsScope = "store"
)

// Stats holds statistics
type Stats struct {
	Requests         int     `json:"requests"`
	Compressed       int     `json:"compressed"`
	PassedThrough    int     `json:"passed_through"`
	TokensBefore     int     `json:"tokens_before"`
	TokensAfter      int     `json:"tokens_after"`
	Ratio            float64 `json:"ratio"`
	Basis            string  `json:"basis"`
	Scope            string  `json:"scope"`
	Store            StoreStats `json:"store"`
}

// StoreStats for storage statistics
type StoreStats struct {
	RetainedPayloads  int    `json:"retained_payloads"`
	StorageBytes      int64  `json:"storage_bytes"`
	MaxStorageBytes   int64  `json:"max_storage_bytes"`
	Integrity         string `json:"integrity"`
}

// ErrorCode for structured errors
type ErrorCode string

const (
	ErrUnknownHandle     ErrorCode = "tsr_unknown_handle"
	ErrExpiredRecovery   ErrorCode = "tsr_expired_recovery"
	ErrCorruptRecovery   ErrorCode = "tsr_corrupt_recovery"
	ErrPayloadTooLarge   ErrorCode = "tsr_payload_too_large"
	ErrCompressFailed    ErrorCode = "tsr_compress_failed"
	ErrToolPanicked      ErrorCode = "tsr_tool_panicked"
)

// TSR_Error implements error with code
type TSR_Error struct {
	Code    ErrorCode
	Message string
	Err     error
}

func (e *TSR_Error) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

func (e *TSR_Error) Unwrap() error {
	return e.Err
}

func NewError(code ErrorCode, msg string, err error) *TSR_Error {
	return &TSR_Error{Code: code, Message: msg, Err: err}
}

// MarshalJSON for MCP tool error format
func (e *TSR_Error) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{
		"code":    e.Code,
		"message": e.Message,
	})
}