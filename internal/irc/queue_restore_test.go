package irc

import (
	"testing"

	"github.com/jenga201/dinoga/internal/config"
	"github.com/jenga201/dinoga/internal/packs"
	"github.com/jenga201/dinoga/internal/state"
)

func TestRestoreQueued(t *testing.T) {
	c := New(config.Config{FileDir: t.TempDir()}, nil)
	p := packs.Pack{Number: 1, Name: "a.bin", Path: "/data/a.bin"}
	c.mu.Lock()
	c.packlist = []packs.Pack{p}
	c.mu.Unlock()

	c.restoredQueue = []state.QueueRecord{
		{Nick: "alice", Pack: "/data/a.bin", Net: 0},
		{Nick: "bob", Pack: "/data/other.bin", Net: 0}, // no longer listed -> dropped
	}
	nc := &netConn{c: c, idx: 0}
	c.restoreQueued(nc)

	if len(c.restoredQueue) != 0 {
		t.Fatalf("restoredQueue not drained: %#v", c.restoredQueue)
	}

	c.qmu.Lock()
	defer c.qmu.Unlock()
	if len(c.pending) != 1 {
		t.Fatalf("pending = %d, want 1", len(c.pending))
	}
	for _, item := range c.pending {
		if item.nick != "alice" || item.pack.Path != "/data/a.bin" || item.nc.idx != 0 {
			t.Fatalf("pending item = %#v", item)
		}
	}
	// bob's item was dropped (pack not in the list).
	if got := c.q.Snapshot().QueueLen; got != 1 {
		t.Fatalf("queue len = %d, want 1", got)
	}
}

func TestQueueSnapshotOrder(t *testing.T) {
	c := New(config.Config{FileDir: t.TempDir()}, nil)
	p := packs.Pack{Number: 1, Name: "a.bin", Path: "/data/a.bin"}

	c.qmu.Lock()
	c.pending = map[string]*queueItem{
		"2": {nick: "bob", pack: p, nc: &netConn{c: c, idx: 1}},
		"1": {nick: "alice", pack: p, nc: &netConn{c: c, idx: 0}},
	}
	c.qmu.Unlock()

	c.restoreMu.Lock()
	c.restoredQueue = []state.QueueRecord{{Nick: "carol", Pack: "/data/c.bin", Net: 2}}
	c.restoreMu.Unlock()

	snap := c.queueSnapshot()
	if len(snap) != 3 {
		t.Fatalf("snapshot len = %d, want 3", len(snap))
	}
	// Restored entries first, then pending entries in numeric submit-key order.
	wantNicks := []string{"carol", "alice", "bob"}
	for i, want := range wantNicks {
		if snap[i].Nick != want {
			t.Fatalf("snap[%d].Nick = %q, want %q (full: %#v)", i, snap[i].Nick, want, snap)
		}
	}
	if snap[1].Net != 0 || snap[2].Net != 1 {
		t.Fatalf("pending net indexes = %#v", snap[1:])
	}
}
