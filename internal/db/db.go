package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Store wraps the embedded SQLite database handle, optionally scoped to one Free Company ID.
type Store struct {
	sql  *sql.DB
	loc  *time.Location
	fcID int64
}

// FCID returns the active Free Company workspace ID for this handle (defaults to 1).
func (s *Store) FCID() int64 {
	if s != nil && s.fcID > 0 {
		return s.fcID
	}
	return 1
}

// ForFC returns a shallow Store view scoped to the specified Free Company ID.
func (s *Store) ForFC(fcID int64) *Store {
	if s == nil {
		return nil
	}
	if fcID <= 0 {
		fcID = 1
	}
	return &Store{
		sql:  s.sql,
		loc:  s.loc,
		fcID: fcID,
	}
}

// SetLocation configures the timezone used to format timestamps read from the database.
func (s *Store) SetLocation(loc *time.Location) {
	if s != nil {
		s.loc = loc
	}
}

func (s *Store) location() *time.Location {
	if s != nil && s.loc != nil {
		return s.loc
	}
	return time.Local
}

// Open opens (or creates) a SQLite database in WAL mode and runs schema migrations.
func Open(dbPath string) (*Store, error) {
	if dbPath != ":memory:" {
		dir := filepath.Dir(dbPath)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("create data dir: %w", err)
		}
	}

	dsn := dbPath
	if dbPath == ":memory:" {
		dsn = "file::memory:?cache=shared"
	}

	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	conn.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA synchronous = NORMAL;",
	}
	if dbPath != ":memory:" {
		pragmas = append([]string{"PRAGMA journal_mode = WAL;"}, pragmas...)
	}
	for _, p := range pragmas {
		if _, err := conn.Exec(p); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("apply pragma %q: %w", p, err)
		}
	}

	s := &Store{sql: conn}
	if err := s.migrate(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}
	return s, nil
}

// Close closes the underlying SQLite connection pool.
func (s *Store) Close() error {
	if s == nil || s.sql == nil {
		return nil
	}
	return s.sql.Close()
}

// Ping verifies database responsiveness.
func (s *Store) Ping() error {
	return s.sql.Ping()
}
