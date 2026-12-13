package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/tokensaver/tokensaver/internal/core"
	"github.com/tokensaver/tokensaver/internal/ccr"
)

var (
	ErrStoreFailed = errors.New("recovery store failed")
)

type Engine struct {
	detector      *Detector
	registry      *MethodRegistry
	counter       core.TokenCounter
	recovery      core.RecoveryProvider
	store         *ccr.Store
	stats         EngineStats
	maxInputBytes int64
}

type EngineStats struct {
	Requests      atomic.Int64
	Compressed    atomic.Int64
	PassedThrough atomic.Int64
	TokensBefore  atomic.Int64
	TokensAfter   atomic.Int64
}

func New() (*Engine, error) {
	store, err := ccr.NewStore(ccr.StoreConfig{
		Path:     getCCRPath(),
		MaxBytes: 512 * 1024 * 1024, // 512 MiB default
	})
	if err != nil {
		return nil, fmt.Errorf("ccr store: %w", err)
	}

	eng := &Engine{
		detector:      NewDetector(),
		registry:      NewMethodRegistry(),
		counter:       core.DefaultCounter,
		recovery:      store,
		store:         store,
		maxInputBytes: 16 * 1024 * 1024, // 16 MiB default
	}
	return eng, nil
}

func getCCRPath() string {
	// Check environment variable
	if path := os.Getenv("TOKENTSAVER_CCR_DB"); path != "" {
		return path
	}
	// Default to ~/.tokensaver/ccr.db
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".tokensaver", "ccr.db")
}

func (e *Engine) Compress(ctx context.Context, data []byte, opts core.Options) (core.Result, error) {
	if int64(len(data)) > e.maxInputBytes {
		return core.Result{}, core.NewError(core.ErrPayloadTooLarge, "input exceeds size limit", nil)
	}

	e.stats.Requests.Add(1)

	// Detect content type
	detectResult := e.detector.Detect(ctx, data)
	contentType := detectResult.Type
	if opts.ContentType != "" {
		contentType = opts.ContentType
	}

	// Count tokens before
	tokensBefore, _ := e.counter.Count(data)

	// Get method chain for content type
	methods := e.registry.GetByContentType(contentType)
	if len(methods) == 0 {
		methods = e.registry.GetByContentType(core.ContentTypeText)
	}

	// Apply methods in order (lossless first, then lossy if smaller)
	var current []byte = data
	var appliedMethod string
	var output []byte

	for _, m := range methods {
		meta := m.Metadata()
		if opts.ForceLossless && meta.Lossy {
			continue
		}

		result, err := m.Compress(ctx, current, opts)
		if err != nil {
			continue // Skip failed method
		}

		tokensAfter, _ := e.counter.Count(result)
		ratio := float64(tokensAfter) / float64(tokensBefore)
		if tokensBefore == 0 {
			ratio = 1.0
		}

		// Accept if smaller (or lossless)
		if !meta.Lossy || ratio < 1.0 {
			current = result
			appliedMethod = meta.ID
			output = result
		}
	}

	// If nothing applied or not smaller, return original
	if output == nil || bytes.Equal(output, data) {
		e.stats.PassedThrough.Add(1)
		e.stats.TokensBefore.Add(int64(tokensBefore))
		e.stats.TokensAfter.Add(int64(tokensBefore))
		return core.Result{
			Output:           data,
			ContentType:      contentType,
			Method:           "none",
			Ratio:            0,
			TokensBefore:     tokensBefore,
			TokensAfter:      tokensBefore,
			Basis:            "inferred",
			TokenCountBasis:  e.counter.Basis(),
			RecoveryHandle:   "",
			RecoveryRequired: false,
		}, nil
	}

	// Count final tokens
	tokensAfter, _ := e.counter.Count(output)
	ratio := float64(tokensAfter) / float64(tokensBefore)
	if tokensBefore == 0 {
		ratio = 1.0
	}

	// Store original if lossy method was used
	var handle string
	var recoveryRequired bool
	for _, m := range methods {
		if m.Metadata().ID == appliedMethod && m.Metadata().Lossy {
			recoveryRequired = true
			break
		}
	}

	if recoveryRequired {
		var err error
		handle, err = e.recovery.Store(ctx, data)
		if err != nil {
			// Store failed - return original unchanged
			e.stats.PassedThrough.Add(1)
			e.stats.TokensBefore.Add(int64(tokensBefore))
			e.stats.TokensAfter.Add(int64(tokensBefore))
			return core.Result{
				Output:           data,
				ContentType:      contentType,
				Method:           "none",
				Ratio:            0,
				TokensBefore:     tokensBefore,
				TokensAfter:      tokensBefore,
				Basis:            "inferred",
				TokenCountBasis:  e.counter.Basis(),
				RecoveryHandle:   "",
				RecoveryRequired: false,
			}, nil
		}
	}

	e.stats.Compressed.Add(1)
	e.stats.TokensBefore.Add(int64(tokensBefore))
	e.stats.TokensAfter.Add(int64(tokensAfter))

	return core.Result{
		Output:           output,
		ContentType:      contentType,
		Method:           appliedMethod,
		Ratio:            ratio,
		TokensBefore:     tokensBefore,
		TokensAfter:      tokensAfter,
		Basis:            "inferred",
		TokenCountBasis:  e.counter.Basis(),
		RecoveryHandle:   handle,
		RecoveryRequired: recoveryRequired,
	}, nil
}

func (e *Engine) Simulate(ctx context.Context, data []byte, opts core.Options) (core.SimResult, error) {
	// Run compression but don't store
	result, err := e.Compress(ctx, data, opts)
	if err != nil {
		return core.SimResult{}, err
	}
	return core.SimResult{
		WouldCompress:        result.RecoveryRequired,
		EstimatedRatio:       result.Ratio,
		EstimatedTokensAfter: result.TokensAfter,
		Method:               result.Method,
		ContentType:          result.ContentType,
	}, nil
}

func (e *Engine) Retrieve(ctx context.Context, handle, query string, verifyOnly bool) ([]byte, int, string, bool, error) {
	if verifyOnly {
		byteLen, sha256Hex, err := e.recovery.Verify(ctx, handle)
		return nil, byteLen, sha256Hex, false, err
	}

	if query != "" {
		data, err := e.recovery.RetrieveQuery(ctx, handle, query)
		return data, 0, "", true, err
	}

	data, err := e.recovery.Retrieve(ctx, handle)
	if err != nil {
		return nil, 0, "", false, err
	}
	return data, len(data), "", false, nil
}

func (e *Engine) Filter(ctx context.Context, data []byte, kind, command, query string) (core.Result, error) {
	// For MVP: apply detection and appropriate methods
	// In M5 this will use RTK-derived filter pack
	return e.Compress(ctx, data, core.Options{
		ContentType: core.ContentType(kind),
		Query:       query,
	})
}

func (e *Engine) Detect(ctx context.Context, data []byte) core.DetectionResult {
	return e.detector.Detect(ctx, data)
}

func (e *Engine) Stats(ctx context.Context, scope core.StatsScope) (core.Stats, error) {
	var storeStats core.StoreStats
	if e.store != nil {
		ret, bytes, integrity, _ := e.store.Stats()
		storeStats = core.StoreStats{
			RetainedPayloads: ret,
			StorageBytes:     bytes,
			MaxStorageBytes:  512 * 1024 * 1024,
			Integrity:        integrity,
		}
	}

	return core.Stats{
		Requests:      int(e.stats.Requests.Load()),
		Compressed:    int(e.stats.Compressed.Load()),
		PassedThrough: int(e.stats.PassedThrough.Load()),
		TokensBefore:  int(e.stats.TokensBefore.Load()),
		TokensAfter:   int(e.stats.TokensAfter.Load()),
		Ratio:         float64(e.stats.TokensAfter.Load()) / float64(max(1, e.stats.TokensBefore.Load())),
		Basis:         "inferred",
		Scope:         string(scope),
		Store:         storeStats,
	}, nil
}

func (e *Engine) Close() error {
	if e.store != nil {
		return e.store.Close()
	}
	return nil
}

func max(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}