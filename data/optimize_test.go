package data

import (
	"path/filepath"
	"testing"
)

// Optimize writes planner statistics for a store that has none, and Open
// leaves them alone (it runs no ANALYZE of its own).
func TestOptimizeWritesPlannerStatistics(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	seedBulkContext(t, s, 2000, []string{"t1"}, []string{"p1"})
	stats := func() (n int) {
		var has int
		if err := s.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name = 'sqlite_stat1'").Scan(&has); err != nil {
			t.Fatal(err)
		}
		if has == 0 {
			return 0
		}
		if err := s.db.QueryRow("SELECT COUNT(*) FROM sqlite_stat1 WHERE tbl = 'records'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := stats(); n != 0 {
		t.Fatalf("a new store has %d statistics rows before Optimize", n)
	}
	if err := s.Optimize(); err != nil {
		t.Fatal(err)
	}
	if n := stats(); n == 0 {
		t.Fatal("Optimize wrote no statistics for records")
	}
	var nilStore *Store
	if err := nilStore.Optimize(); err != nil {
		t.Fatal(err)
	}
}
