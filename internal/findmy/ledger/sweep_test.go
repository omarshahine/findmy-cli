package ledger

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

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
