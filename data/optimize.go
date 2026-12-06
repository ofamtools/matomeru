package data

import (
	"context"
	"fmt"
)

// optimizeAnalysisLimit bounds the rows ANALYZE reads per index, so
// Optimize stays quick on a large store (a full ANALYZE of a 280 MB store
// took 2 s; SQLite recommends 100 to 1000 for an approximate one).
const optimizeAnalysisLimit = 400

// Optimize gives the query planner statistics (sqlite_stat1) for the tables
// that lack them or outgrew theirs: PRAGMA optimize with a bounded
// analysis_limit, looking at every table (0x10000) rather than only those
// this connection queried. A store that never had statistics plans its
// queries blind; the hot lookups name their index, and Optimize covers the
// rest. Open does not run it, and it is not free: the first run on a
// 280 MB store that never had statistics took 5.7 s under the write lock
// (later runs only look at tables that grew), so a caller runs it in the
// background and by choice (setting database.optimizeOnStart).
func (s *Store) Optimize() error {
	if s == nil || s.db == nil {
		return nil
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA analysis_limit=%d", optimizeAnalysisLimit)); err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, "PRAGMA optimize=0x10002")
	return err
}
