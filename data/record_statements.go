package data

import (
	"database/sql"
	"sync"
)

// Write statements: the statements every change set runs (the revision and
// update-time stamps, the fields JSON, a record column, the change set row,
// an occurrence) are prepared once and reused by every later write.
//
// A write on records compiles every trigger on the table (the prop and
// value tallies) into its program, so preparing one per call cost most of a
// write's time. A statement runs unprepared the first time; once the
// transaction that ran it has ended, the store prepares it (prepareWanted),
// so preparing never waits for a connection a transaction holds. SQLite
// prepares a statement again by itself when the schema changes (a tally
// rebuild).
type writeStatements struct {
	mu    sync.Mutex
	ready map[string]*sql.Stmt
	want  map[string]bool
}

// recordUpdateSQL is the statement that sets cols of one record, by kind and
// id, in that order of arguments: the values, then kind, then id.
func recordUpdateSQL(cols ...string) string {
	q := "UPDATE records SET "
	for i, c := range cols {
		if i > 0 {
			q += ", "
		}
		q += c + " = ?"
	}
	return q + " WHERE kind = ? AND id = ?"
}

// execIn runs query in tx, through its prepared statement when the store
// has one; otherwise it runs it as is and asks prepareWanted for it.
func (s *Store) execIn(tx *sql.Tx, query string, args ...any) (sql.Result, error) {
	w := &s.stmts
	w.mu.Lock()
	st := w.ready[query]
	if st == nil {
		if w.want == nil {
			w.want = map[string]bool{}
		}
		w.want[query] = true
	}
	w.mu.Unlock()
	if st != nil {
		return tx.Stmt(st).Exec(args...)
	}
	return tx.Exec(query, args...)
}

// exec runs query in t's transaction (execIn).
func (t *txn) exec(query string, args ...any) (sql.Result, error) {
	return t.s.execIn(t.tx, query, args...)
}

// prepareWanted prepares the statements execIn ran unprepared. It runs
// after a write's transaction ends, so it holds no connection itself; a
// statement that fails to prepare runs unprepared again next time.
func (s *Store) prepareWanted() {
	w := &s.stmts
	w.mu.Lock()
	want := w.want
	w.want = nil
	w.mu.Unlock()
	for q := range want {
		st, err := s.db.Prepare(q)
		if err != nil {
			continue
		}
		w.mu.Lock()
		if w.ready == nil {
			w.ready = map[string]*sql.Stmt{}
		}
		if w.ready[q] == nil {
			w.ready[q] = st
			st = nil
		}
		w.mu.Unlock()
		if st != nil {
			_ = st.Close()
		}
	}
}

// closeWriteStatements closes every prepared statement.
func (s *Store) closeWriteStatements() {
	w := &s.stmts
	w.mu.Lock()
	ready := w.ready
	w.ready, w.want = nil, nil
	w.mu.Unlock()
	for _, st := range ready {
		_ = st.Close()
	}
}
