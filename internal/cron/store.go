package cron

import (
	"context"
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

type SQLiteCronStore struct {
	db *sql.DB
}

func NewSQLiteCronStore(dbPath string) (*SQLiteCronStore, error) {
	// modernc.org/sqlite v1.46.1 ignores the legacy pragma shorthand keys
	// (?_busy_timeout=... etc.) in the DSN but honours the _pragma form.
	// Only busy_timeout is applied: without it, two processes opening the
	// same database at once fail with an immediate SQLITE_BUSY during
	// initialize. WAL, synchronous and foreign_keys stay at driver
	// defaults — enabling them is a separate operational follow-up.
	dsn := dbPath + "?_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open cron sqlite store: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	store := &SQLiteCronStore{db: db}
	if err := store.initialize(); err != nil {
		_ = db.Close()
		return nil, err
	}

	return store, nil
}

// WithTx runs fn inside a database transaction.
func (s *SQLiteCronStore) WithTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLiteCronStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}
