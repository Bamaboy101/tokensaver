package ccr

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/tokensaver/tokensaver/internal/core"

	_ "modernc.org/sqlite"
)

var (
	ErrStorageChanged = errors.New("storage identity changed - possible corruption or replacement")
	ErrCapacityExceeded = errors.New("storage capacity exceeded")
	ErrNotFound = errors.New("recovery handle not found")
	ErrCorrupt = errors.New("stored data failed hash verification")
)

const (
	schemaVersion = 1
	maxPayloadSize = 100 * 1024 * 1024 // 100 MiB per payload default
)

// StoreConfig holds store configuration
type StoreConfig struct {
	Path           string // database path, empty for in-memory
	MaxBytes       int64  // total byte budget for retained payloads
	ReadOnly       bool
	InMemory       bool
}

// Store implements the RecoveryProvider interface with CCR semantics
type Store struct {
	db        *sql.DB
	config    StoreConfig
	mu        sync.Mutex
	gen       int64 // storage generation
	fileID    string // file identity for replacement detection
}

// NewStore creates a new CCR store
func NewStore(cfg StoreConfig) (*Store, error) {
	s := &Store{config: cfg}
	if err := s.open(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) open() error {
	var dsn string
	if s.config.InMemory || s.config.Path == "" {
		dsn = "file::memory:?cache=shared"
	} else {
		// Ensure directory exists
		if err := os.MkdirAll(filepath.Dir(s.config.Path), 0700); err != nil {
			return err
		}
		dsn = "file:" + s.config.Path + "?_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=on"
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1) // Single connection for WAL safety
	s.db = db

	// Initialize schema
	if err := s.initSchema(); err != nil {
		return err
	}

	// Load or create storage generation
	if err := s.loadGeneration(); err != nil {
		return err
	}

	// Verify file identity
	if err := s.verifyFileIdentity(); err != nil {
		return err
	}

	return nil
}

func (s *Store) initSchema() error {
	schema := `
	CREATE TABLE IF NOT EXISTS meta (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS blobs (
		handle TEXT PRIMARY KEY,      -- tsr_<sha256[:16]>
		sha256 TEXT NOT NULL,         -- full sha256 hex
		data BLOB NOT NULL,           -- original payload
		created_at INTEGER NOT NULL,  -- unix timestamp
		size INTEGER NOT NULL,        -- byte length
		content_type TEXT,            -- detected content type
		access_count INTEGER DEFAULT 0,
		last_access INTEGER
	);
	CREATE TABLE IF NOT EXISTS objects (
		id TEXT PRIMARY KEY,          -- typed object id
		sha256 TEXT NOT NULL,
		data BLOB NOT NULL,
		created_at INTEGER NOT NULL,
		expires_at INTEGER,           -- null = no expiry
		replaced_by TEXT,             -- tombstone replacement
		content_type TEXT
	);
	CREATE INDEX IF NOT EXISTS idx_blobs_created ON blobs(created_at);
	CREATE INDEX IF NOT EXISTS idx_objects_expires ON objects(expires_at);
	`
	_, err := s.db.Exec(schema)
	return err
}

func (s *Store) loadGeneration() error {
	row := s.db.QueryRow("SELECT value FROM meta WHERE key = 'generation'")
	var genStr string
	if err := row.Scan(&genStr); err == sql.ErrNoRows {
		// New database - create generation
		s.gen = time.Now().UnixNano()
		_, err = s.db.Exec("INSERT INTO meta (key, value) VALUES ('generation', ?)", fmt.Sprintf("%d", s.gen))
		return err
	} else if err != nil {
		return err
	}
	fmt.Sscanf(genStr, "%d", &s.gen)
	return nil
}

func (s *Store) verifyFileIdentity() error {
	if s.config.InMemory || s.config.Path == "" {
		s.fileID = "memory"
		return nil
	}

	info, err := os.Stat(s.config.Path)
	if err != nil {
		return err
	}

	// Create file identity from device+inode (not size, as it changes with WAL/checkpoints)
	// Use device and inode only - these are stable for a file
	s.fileID = fmt.Sprintf("%d-%d", info.Sys().(*syscall.Stat_t).Dev, info.Sys().(*syscall.Stat_t).Ino)

	row := s.db.QueryRow("SELECT value FROM meta WHERE key = 'file_identity'")
	var storedID string
	if err := row.Scan(&storedID); err == sql.ErrNoRows {
		// First time - store it
		_, err = s.db.Exec("INSERT INTO meta (key, value) VALUES ('file_identity', ?)", s.fileID)
		return err
	} else if err != nil {
		return err
	}

	if storedID != s.fileID {
		return ErrStorageChanged
	}
	return nil
}

// Store implements RecoveryProvider.Store - stores original payload before emitting compressed
func (s *Store) Store(ctx context.Context, data []byte) (string, error) {
	if len(data) > maxPayloadSize {
		return "", fmt.Errorf("%s: payload %d bytes exceeds max %d", core.ErrPayloadTooLarge, len(data), maxPayloadSize)
	}

	// Check capacity before storing
	if s.config.MaxBytes > 0 {
		var used int64
		err := s.db.QueryRow("SELECT COALESCE(SUM(size), 0) FROM blobs").Scan(&used)
		if err != nil {
			return "", err
		}
		if used+int64(len(data)) > s.config.MaxBytes {
			// Try reclaim
			if err := s.reclaim(int64(len(data))); err != nil {
				return "", ErrCapacityExceeded
			}
			// Verify reclaim freed enough space
			err = s.db.QueryRow("SELECT COALESCE(SUM(size), 0) FROM blobs").Scan(&used)
			if err != nil {
				return "", err
			}
			if used+int64(len(data)) > s.config.MaxBytes {
				return "", ErrCapacityExceeded
			}
		}
	}

	// Compute handle
	handle := core.MakeByteHandle(data)
	sha256Hex := fmt.Sprintf("%x", sha256.Sum256(data))

	// Store with hash verification
	now := time.Now().Unix()
	_, err := s.db.Exec(`
		INSERT OR REPLACE INTO blobs (handle, sha256, data, created_at, size, content_type, access_count, last_access)
		VALUES (?, ?, ?, ?, ?, ?, 0, ?)
	`, handle, sha256Hex, data, now, len(data), "", now)
	if err != nil {
		return "", err
	}

	return handle, nil
}

// Retrieve implements RecoveryProvider.Retrieve
func (s *Store) Retrieve(ctx context.Context, handle string) ([]byte, error) {
	ref, err := core.ParseRecoveryRef(handle)
	if err != nil {
		return nil, ErrNotFound
	}

	if ref.IsObj {
		return s.retrieveObject(ctx, ref.ID)
	}
	return s.retrieveBlob(ctx, ref.ID)
}

func (s *Store) retrieveBlob(ctx context.Context, id string) ([]byte, error) {
	row := s.db.QueryRow("SELECT data, sha256 FROM blobs WHERE handle = ?", "tsr_"+id)
	var data []byte
	var storedSHA string
	if err := row.Scan(&data, &storedSHA); err == sql.ErrNoRows {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}

	// Verify hash
	computed := fmt.Sprintf("%x", sha256.Sum256(data))
	if computed != storedSHA {
		return nil, ErrCorrupt
	}

	// Update access stats
	s.db.Exec("UPDATE blobs SET access_count = access_count + 1, last_access = ? WHERE handle = ?", time.Now().Unix(), "tsr_"+id)

	return data, nil
}

func (s *Store) retrieveObject(ctx context.Context, id string) ([]byte, error) {
	row := s.db.QueryRow("SELECT data, sha256, expires_at, replaced_by FROM objects WHERE id = ?", id)
	var data []byte
	var storedSHA string
	var expiresAt sql.NullInt64
	var replacedBy sql.NullString
	if err := row.Scan(&data, &storedSHA, &expiresAt, &replacedBy); err == sql.ErrNoRows {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}

	if replacedBy.Valid {
		return nil, ErrNotFound // tombstone
	}
	if expiresAt.Valid && expiresAt.Int64 < time.Now().Unix() {
		return nil, ErrNotFound // expired
	}

	computed := fmt.Sprintf("%x", sha256.Sum256(data))
	if computed != storedSHA {
		return nil, ErrCorrupt
	}

	return data, nil
}

// RetrieveQuery implements narrowed retrieval
func (s *Store) RetrieveQuery(ctx context.Context, handle, query string) ([]byte, error) {
	// For MVP: return full payload if query is empty, otherwise return full payload
	// Full implementation would parse the payload and extract relevant sections
	return s.Retrieve(ctx, handle)
}

// Verify implements RecoveryProvider.Verify
func (s *Store) Verify(ctx context.Context, handle string) (byteLength int, sha256Hex string, err error) {
	ref, err := core.ParseRecoveryRef(handle)
	if err != nil {
		return 0, "", ErrNotFound
	}

	if ref.IsObj {
		row := s.db.QueryRow("SELECT size, sha256 FROM objects WHERE id = ? AND (expires_at IS NULL OR expires_at > ?) AND replaced_by IS NULL", ref.ID, time.Now().Unix())
		var size int64
		if err := row.Scan(&size, &sha256Hex); err == sql.ErrNoRows {
			return 0, "", ErrNotFound
		} else if err != nil {
			return 0, "", err
		}
		return int(size), sha256Hex, nil
	}

	row := s.db.QueryRow("SELECT size, sha256 FROM blobs WHERE handle = ?", "tsr_"+ref.ID)
	var size int64
	if err := row.Scan(&size, &sha256Hex); err == sql.ErrNoRows {
		return 0, "", ErrNotFound
	} else if err != nil {
		return 0, "", err
	}
	return int(size), sha256Hex, nil
}

// reclaim frees space by removing oldest least-accessed blobs
func (s *Store) reclaim(needed int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Get candidates ordered by access_count asc, created_at asc
	rows, err := tx.Query("SELECT handle, size FROM blobs ORDER BY access_count ASC, created_at ASC")
	if err != nil {
		return err
	}
	defer rows.Close()

	var freed int64
	var toDelete []string
	for rows.Next() {
		var handle string
		var size int64
		if err := rows.Scan(&handle, &size); err != nil {
			return err
		}
		toDelete = append(toDelete, handle)
		freed += size
		if freed >= needed {
			break
		}
	}

	for _, handle := range toDelete {
		if _, err := tx.Exec("DELETE FROM blobs WHERE handle = ?", handle); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// Stats returns storage statistics
func (s *Store) Stats() (retained int, bytes int64, integrity string, err error) {
	err = s.db.QueryRow("SELECT COUNT(*), COALESCE(SUM(size), 0) FROM blobs").Scan(&retained, &bytes)
	if err != nil {
		return 0, 0, "", err
	}

	// Quick integrity check
	var checkResult string
	err = s.db.QueryRow("PRAGMA quick_check").Scan(&checkResult)
	if err != nil {
		integrity = "error"
	} else if checkResult == "ok" {
		integrity = "ok"
	} else {
		integrity = "corrupt"
	}

	return retained, bytes, integrity, nil
}

// Close closes the store
func (s *Store) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

// InMemoryStore creates an in-memory store for testing
func InMemoryStore() (*Store, error) {
	return NewStore(StoreConfig{InMemory: true})
}