package subsystems

import "ofam.dev/matomeru/subsystems/values"

// peerReader is one values.GraphReader over the record store and the peer
// subsystems that answer a noun of their own (the filesystem's file): a
// peer's kind reads from that peer, every other kind from primary. The UI
// reads through it, so a peer's records open and page like any other.
type peerReader struct {
	primary values.GraphReader
	peers   map[string]values.GraphReader
}

var _ values.GraphReader = peerReader{}

func (r peerReader) reader(kind string) values.GraphReader {
	if peer, ok := r.peers[kind]; ok {
		return peer
	}
	return r.primary
}

func (r peerReader) Load(ref values.Ref) (values.Record, error) { return r.reader(ref.Kind).Load(ref) }

func (r peerReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return r.reader(spec.Kind).Query(spec)
}

func (r peerReader) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	return r.reader(from.Kind).Related(from, targetKind)
}

func (r peerReader) Schema(kind string) (values.Schema, bool) { return r.reader(kind).Schema(kind) }

// Rev grows with a change on any side.
func (r peerReader) Rev() int64 {
	rev := r.primary.Rev()
	for _, peer := range r.peers {
		rev += peer.Rev()
	}
	return rev
}
