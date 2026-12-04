// Package ledger stores Find My observations in an append-only SQLite history.
//
// Schema:
//
//	CREATE TABLE observations (
//	    id INTEGER PRIMARY KEY,
//	    ts TEXT NOT NULL,
//	    kind TEXT NOT NULL,
//	    name TEXT NOT NULL,
//	    location TEXT,
//	    staleness TEXT,
//	    distance TEXT,
//	    battery TEXT,
//	    raw_json TEXT NOT NULL
//	);
//
// The raw_json column preserves the full parsed record so future structured
// fields can be recovered without changing this minimal v1 schema.
package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const timestampLayout = "2006-01-02T15:04:05.000000000Z"

const schema = `
CREATE TABLE IF NOT EXISTS observations (
	id INTEGER PRIMARY KEY,
	ts TEXT NOT NULL,
	kind TEXT NOT NULL,
	name TEXT NOT NULL,
	location TEXT,
	staleness TEXT,
	distance TEXT,
	battery TEXT,
	raw_json TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_observations_name_ts ON observations(name, ts);
CREATE INDEX IF NOT EXISTS idx_observations_kind_ts ON observations(kind, ts);
`

type Ledger struct {
	db *sql.DB
}

type Observation struct {
	Ts        time.Time       `json:"ts"`
	Kind      string          `json:"kind"`
	Name      string          `json:"name"`
	Location  string          `json:"location,omitempty"`
	Staleness string          `json:"staleness,omitempty"`
	Distance  string          `json:"distance,omitempty"`
	Battery   string          `json:"battery,omitempty"`
	Raw       json.RawMessage `json:"raw_json"`
}

type QueryOptions struct {
	Name  string
	Kind  string
	Since time.Time
	Until time.Time
	Limit int
}

func Open(path string) (*Ledger, error) {
	if path == "" {
		path = DefaultPath()
	}
	if err := mkdirForDB(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite ledger: %w", err)
	}
	if path == ":memory:" {
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
	}
	if err := normalizeTimestamps(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Ledger{db: db}, nil
}

func mkdirForDB(path string) error {
	if path == ":memory:" || strings.HasPrefix(path, "file:") {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create ledger directory: %w", err)
	}
	return nil
}

func (l *Ledger) Close() error {
	if l == nil || l.db == nil {
		return nil
	}
	return l.db.Close()
}

func (l *Ledger) Append(ctx context.Context, obs []Observation) error {
	if len(obs) == 0 {
		return nil
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin ledger append: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO observations (ts, kind, name, location, staleness, distance, battery, raw_json)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
`)
	if err != nil {
		return fmt.Errorf("prepare ledger append: %w", err)
	}
	defer stmt.Close()

	for _, o := range obs {
		raw := o.Raw
		if len(raw) == 0 {
			raw = json.RawMessage("{}")
		}
		if _, err := stmt.ExecContext(
			ctx,
			o.Ts.UTC().Format(timestampLayout),
			o.Kind,
			o.Name,
			o.Location,
			o.Staleness,
			o.Distance,
			o.Battery,
			string(raw),
		); err != nil {
			return fmt.Errorf("append ledger observation: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit ledger append: %w", err)
	}
	return nil
}

func (l *Ledger) Query(ctx context.Context, opts QueryOptions) ([]Observation, error) {
	opts.Name = strings.TrimSpace(opts.Name)
	rows, err := l.query(ctx, opts, true)
	if err != nil {
		return nil, err
	}
	if opts.Name == "" || len(rows) > 0 {
		return rows, nil
	}
	return l.query(ctx, opts, false)
}

func (l *Ledger) query(ctx context.Context, opts QueryOptions, exactName bool) ([]Observation, error) {
	limit := opts.Limit
	if limit <= 0 {
		limit = 100
	}

	where := []string{"1=1"}
	args := []any{}
	if opts.Name != "" {
		if exactName {
			where = append(where, "lower(name) = lower(?)")
			args = append(args, opts.Name)
		} else {
			where = append(where, "instr(lower(name), lower(?)) > 0")
			args = append(args, strings.ToLower(opts.Name))
		}
	}
	if opts.Kind != "" {
		where = append(where, "kind = ?")
		args = append(args, opts.Kind)
	}
	if !opts.Since.IsZero() {
		where = append(where, "ts >= ?")
		args = append(args, opts.Since.UTC().Format(timestampLayout))
	}
	if !opts.Until.IsZero() {
		where = append(where, "ts <= ?")
		args = append(args, opts.Until.UTC().Format(timestampLayout))
	}
	args = append(args, limit)

	// Every writer stores UTC, but older binaries may still append whole
	// seconds or short fractions after migration. Pad them in this query so
	// bounds, ordering and LIMIT share the same nanosecond-precision key.
	query := fmt.Sprintf(`
WITH normalized AS (
	SELECT substr(ts, 1, 19) || '.' ||
		substr(rtrim(substr(ts, 21), 'Z') || '000000000', 1, 9) || 'Z' AS ts,
		kind, name, location, staleness, distance, battery, raw_json
	FROM observations
)
SELECT ts, kind, name, location, staleness, distance, battery, raw_json
FROM (
	SELECT ts, kind, name, location, staleness, distance, battery, raw_json
	FROM normalized
	WHERE %s
	ORDER BY ts DESC
	LIMIT ?
)
ORDER BY ts ASC
`, strings.Join(where, " AND "))

	sqlRows, err := l.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query ledger observations: %w", err)
	}
	defer sqlRows.Close()

	var out []Observation
	for sqlRows.Next() {
		var o Observation
		var ts, raw string
		if err := sqlRows.Scan(&ts, &o.Kind, &o.Name, &o.Location, &o.Staleness, &o.Distance, &o.Battery, &raw); err != nil {
			return nil, fmt.Errorf("scan ledger observation: %w", err)
		}
		parsed, err := time.Parse(time.RFC3339Nano, ts)
		if err != nil {
			return nil, fmt.Errorf("parse ledger timestamp: %w", err)
		}
		o.Ts = parsed
		o.Raw = json.RawMessage(raw)
		out = append(out, o)
	}
	if err := sqlRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ledger observations: %w", err)
	}
	return out, nil
}

func DefaultPath() string {
	if env := os.Getenv("FINDMY_HISTORY_DB"); env != "" {
		return env
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "findmy-cli", "history.sqlite")
}

// Normalize legacy variable-width timestamps atomically, once per database.
func normalizeTimestamps(db *sql.DB) error {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout=5000"); err != nil {
		return err
	}
	// Acquire the write lock before reading the schema version. Concurrent
	// openers wait here rather than racing to upgrade deferred read locks.
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer conn.ExecContext(ctx, "ROLLBACK")
	commit := func() error { _, err := conn.ExecContext(ctx, "COMMIT"); return err }
	if _, err := conn.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("initialize sqlite ledger: %w", err)
	}
	var version int
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version >= 1 {
		return commit()
	}
	rows, err := conn.QueryContext(ctx, "SELECT id, ts FROM observations")
	if err != nil {
		return err
	}
	type stamp struct {
		id int64
		ts string
	}
	var stamps []stamp
	for rows.Next() {
		var x stamp
		if err := rows.Scan(&x.id, &x.ts); err != nil {
			rows.Close()
			return err
		}
		parsed, err := time.Parse(time.RFC3339Nano, x.ts)
		if err != nil {
			rows.Close()
			return fmt.Errorf("migrate ledger timestamp: %w", err)
		}
		x.ts = parsed.UTC().Format(timestampLayout)
		stamps = append(stamps, x)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, x := range stamps {
		if _, err := conn.ExecContext(ctx, "UPDATE observations SET ts=? WHERE id=?", x.ts, x.id); err != nil {
			return err
		}
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA user_version=1"); err != nil {
		return err
	}
	return commit()
}
