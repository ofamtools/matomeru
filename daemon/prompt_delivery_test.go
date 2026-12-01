package daemon

import (
	"context"
	"strings"
	"testing"
)

func TestPromptDeliveryShellBareEnterAndCancel(t *testing.T) {
	deliver := PromptDelivery(t.TempDir())
	var w []string
	write := func(b []byte) error { w = append(w, string(b)); return nil }

	if err := deliver(context.Background(), "zsh", "ls", write); err != nil || len(w) != 1 || w[0] != "ls\r" {
		t.Fatalf("shell: %q %v", w, err)
	}
	w = nil
	if err := deliver(context.Background(), "claude", "", write); err != nil || len(w) != 1 || w[0] != "\r" {
		t.Fatalf("bare Enter: %q %v", w, err)
	}
	w = nil
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := deliver(ctx, "claude", "hi", write); err == nil || len(w) != 1 || strings.Contains(w[0], "\r") {
		t.Fatalf("cancelled: %q %v (no Enter allowed)", w, err)
	}
}
