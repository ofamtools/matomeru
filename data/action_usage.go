package data

import "time"

// ActionUse is how often change sets name one action: how many there are
// and when the last was written.
type ActionUse struct {
	Count int
	Last  time.Time
}

// ChangeSetActions counts the change sets written after change set number
// after by their action (a verb's ID when a verb wrote them, else the store
// operation: create, patch, relate), and returns the newest number it read,
// so a caller can add later change sets to what it holds. One grouped query
// over the change sets table.
func (s *Store) ChangeSetActions(after int64) (map[string]ActionUse, int64, error) {
	rows, err := s.db.Query(`SELECT action, COUNT(*), MAX(created_at), MAX(number) FROM change_sets
		WHERE number > ? GROUP BY action`, after)
	if err != nil {
		return nil, after, err
	}
	defer rows.Close()
	out := map[string]ActionUse{}
	newest := after
	for rows.Next() {
		var action string
		var n int
		var last, number int64
		if err := rows.Scan(&action, &n, &last, &number); err != nil {
			return nil, after, err
		}
		out[action] = ActionUse{Count: n, Last: fromNano(last)}
		newest = max(newest, number)
	}
	return out, newest, rows.Err()
}
