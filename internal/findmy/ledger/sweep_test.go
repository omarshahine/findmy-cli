package ledger

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestLegacyWritesAfterMigrationRemainChronological(t *testing.T) {
	l, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := l.Append(context.Background(), []Observation{{Ts: base.Add(100 * time.Millisecond), Kind: "devices", Name: "Synthetic Unit"}}); err != nil {
		t.Fatal(err)
	}
	for _, stamp := range []string{"2026-01-01T00:00:00Z", "2026-01-01T00:00:00.01Z"} {
		if _, err := l.db.Exec(`INSERT INTO observations(ts,kind,name,raw_json,location,staleness,distance,battery) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, stamp, "devices", "Synthetic Unit", "{}", "", "", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	var version int
	if err := l.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 1 {
		t.Fatalf("migration version: %d %v", version, err)
	}
	rows, err := l.Query(context.Background(), QueryOptions{Until: base})
	if err != nil || len(rows) != 1 || !rows[0].Ts.Equal(base) {
		t.Fatalf("whole-second until: %+v %v", rows, err)
	}
	rows, err = l.Query(context.Background(), QueryOptions{Since: base, Until: base.Add(50 * time.Millisecond)})
	if err != nil || len(rows) != 2 || !rows[0].Ts.Equal(base) || !rows[1].Ts.Equal(base.Add(10*time.Millisecond)) {
		t.Fatalf("legacy bounds/order: %+v %v", rows, err)
	}
	rows, err = l.Query(context.Background(), QueryOptions{Limit: 1})
	if err != nil || len(rows) != 1 || !rows[0].Ts.Equal(base.Add(100*time.Millisecond)) {
		t.Fatalf("newest observation: %+v %v", rows, err)
	}
}

func TestMigrationWaitsForWriteLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	if _, err := legacy.Exec(schema); err != nil {
		t.Fatal(err)
	}
	conn, err := legacy.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	result := make(chan error, 1)
	go func() {
		l, err := Open(path)
		if err == nil {
			err = l.Close()
		}
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatalf("open did not wait for the migration write lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := conn.ExecContext(context.Background(), "COMMIT"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("migration did not complete after write lock release")
	}
}

func TestConcurrentFirstOpensKeepObservations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(schema); err != nil {
		t.Fatal(err)
	}
	legacy.Close()
	start := make(chan struct{})
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func(i int) {
			<-start
			l, err := Open(path)
			if err == nil {
				err = l.Append(context.Background(), []Observation{{Ts: time.Date(2026, 1, 1, 0, 0, 0, i, time.UTC), Kind: "devices", Name: "Synthetic Unit"}})
				l.Close()
			}
			results <- err
		}(i)
	}
	close(start)
	for i := 0; i < 8; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	rows, err := l.Query(context.Background(), QueryOptions{})
	if err != nil || len(rows) != 8 {
		t.Fatalf("concurrent observations: %+v %v", rows, err)
	}
}

func TestSweepTimestampMigrationAndBounds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stamp := range []string{"2026-01-01T00:00:00Z", "2026-01-01T00:00:00.1Z", "2026-01-01T00:00:00.12Z"} {
		_, err = l.db.Exec(`INSERT INTO observations(ts,kind,name,raw_json,location,staleness,distance,battery) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, stamp, "devices", "Test Unit", "{}", "", "", "", "")
		if err != nil {
			t.Fatal(err)
		}
	}
	l.db.Exec("PRAGMA user_version=0")
	l.Close()
	l, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows, err := l.Query(context.Background(), QueryOptions{Since: base, Until: base.Add(120 * time.Millisecond), Limit: 1})
	if err != nil || len(rows) != 1 || !rows[0].Ts.Equal(base.Add(120*time.Millisecond)) {
		t.Fatalf("newest bounded row: %+v, %v", rows, err)
	}
}
func TestSweepLiteralSubstring(t *testing.T) {
	l, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	err = l.Append(context.Background(), []Observation{{Ts: time.Now(), Name: "UnitABC", Kind: "devices"}, {Ts: time.Now(), Name: "Test %_ Unit", Kind: "devices"}})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := l.Query(context.Background(), QueryOptions{Name: "%_"})
	if err != nil || len(rows) != 1 || rows[0].Name != "Test %_ Unit" {
		t.Fatalf("literal substring: %+v %v", rows, err)
	}
}
func TestSweepMemoryPool(t *testing.T) {
	l, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if l.db.Stats().MaxOpenConnections != 1 {
		t.Fatal("memory ledger must use one connection")
	}
}

func TestUnicodeLiteralSubstring(t *testing.T) {
	l, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := l.Append(context.Background(), []Observation{{Ts: time.Now(), Kind: "devices", Name: "test unité_%"}}); err != nil {
		t.Fatal(err)
	}
	rows, err := l.Query(context.Background(), QueryOptions{Name: "UNITÉ_%"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("Unicode substring: %+v, %v", rows, err)
	}
}
