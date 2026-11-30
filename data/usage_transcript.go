package data

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
)

// usageFirstScanBytes bounds the first read of a transcript: a session log
// longer than this is counted from its tail on.
const usageFirstScanBytes = 64 << 20

// TranscriptUsage reads a pane's usage from its session transcript (a Claude
// project JSONL or a Codex rollout JSONL), read-only and incrementally: each
// Scan reads only the complete lines appended since the last one, so prompt
// and turn counts cover the whole session at the cost of the new tail.
type TranscriptUsage struct {
	path      string
	offset    int64
	lastMsgID string
	snap      UsageSnapshot
}

// transcriptUsageLine holds the few fields of a transcript record that say
// who spoke and how full the context is. Message bodies stay undecoded.
type transcriptUsageLine struct {
	Type        string `json:"type"`
	IsSidechain bool   `json:"isSidechain"`
	IsMeta      bool   `json:"isMeta"`
	Message     *struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			Input         int64 `json:"input_tokens"`
			CacheCreation int64 `json:"cache_creation_input_tokens"`
			CacheRead     int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
	Payload *struct {
		Type  string `json:"type"`
		Model string `json:"model"`
		Info  *struct {
			Last *struct {
				Total int64 `json:"total_tokens"`
			} `json:"last_token_usage"`
			Window int64 `json:"model_context_window"`
		} `json:"info"`
	} `json:"payload"`
}

// Scan reads what was appended to path since the last Scan and returns the
// usage of the session so far. A new path, or a file that shrank, starts
// over. It reports false when the file cannot be read.
func (t *TranscriptUsage) Scan(path string) (UsageSnapshot, bool) {
	path = strings.TrimSpace(path)
	f, size, ok := openTranscript(path)
	if !ok {
		return t.snap, false
	}
	defer f.Close()
	if path != t.path || size < t.offset {
		*t = TranscriptUsage{path: path}
	}
	if size == t.offset {
		return t.snap, true
	}
	skipPartial := false
	if t.offset == 0 && size > usageFirstScanBytes {
		t.offset = size - usageFirstScanBytes
		skipPartial = true // the first line of a tail is cut mid-record
	}
	if _, err := f.Seek(t.offset, io.SeekStart); err != nil {
		return t.snap, false
	}
	return t.snap, t.readLines(bufio.NewReaderSize(f, 256*1024), skipPartial)
}

// openTranscript opens the transcript file at path and returns its size; it
// reports false for an empty path, a directory or an unreadable file.
func openTranscript(path string) (*os.File, int64, bool) {
	if path == "" {
		return nil, 0, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, false
	}
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		_ = f.Close()
		return nil, 0, false
	}
	return f, info.Size(), true
}

// readLines ingests every complete line of r, advancing t.offset past each,
// and skips the first when skipPartial. It reports false on a read error.
func (t *TranscriptUsage) readLines(r *bufio.Reader, skipPartial bool) bool {
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			// A line without its newline is still being written: leave it
			// for the next scan.
			return errors.Is(err, io.EOF)
		}
		t.offset += int64(len(line))
		if skipPartial {
			skipPartial = false
			continue
		}
		t.ingest(bytes.TrimSpace(line))
	}
}

func (t *TranscriptUsage) ingest(line []byte) {
	if len(line) == 0 || line[0] != '{' {
		return
	}
	var rec transcriptUsageLine
	if json.Unmarshal(line, &rec) != nil || rec.IsSidechain || rec.IsMeta {
		return
	}
	switch {
	case rec.Type == "user" && rec.Message != nil:
		// A tool result is a user record too; only what a person typed counts.
		if !bytes.Contains(rec.Message.Content, []byte(`"tool_result"`)) {
			t.snap.PromptCount++
		}
	case rec.Type == "assistant" && rec.Message != nil:
		t.ingestAssistant(rec)
	case rec.Payload != nil:
		t.ingestCodex(rec)
	}
}

// ingestAssistant counts a Claude assistant record: one turn per response
// (Claude writes one record per content block of the same response), its
// model and its context tokens.
func (t *TranscriptUsage) ingestAssistant(rec transcriptUsageLine) {
	msg := rec.Message
	if msg.ID == "" || msg.ID != t.lastMsgID {
		t.snap.TurnCount++
	}
	t.lastMsgID = msg.ID
	if m := msg.Model; m != "" && m != "<synthetic>" {
		t.snap.Model = m
	}
	if u := msg.Usage; u != nil {
		if n := u.Input + u.CacheCreation + u.CacheRead; n > 0 {
			t.snap.ContextTokens = n
		}
	}
}

func (t *TranscriptUsage) ingestCodex(rec transcriptUsageLine) {
	p := rec.Payload
	switch {
	case rec.Type == "turn_context":
		if p.Model != "" {
			t.snap.Model = p.Model
		}
	case rec.Type == "event_msg" && p.Type == "user_message":
		t.snap.PromptCount++
	case rec.Type == "event_msg" && p.Type == "token_count":
		t.snap.TurnCount++
		if p.Info == nil {
			return
		}
		if p.Info.Last != nil && p.Info.Last.Total > 0 {
			t.snap.ContextTokens = p.Info.Last.Total
		}
		if p.Info.Window > 0 {
			t.snap.ContextLimit = p.Info.Window
		}
	}
}
