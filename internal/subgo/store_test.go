package subgo

import (
	"path/filepath"
	"testing"
	"time"
)

func TestStoreImportPersistenceAndCleanup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nodes.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}

	oldTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newTime := oldTime.Add(48 * time.Hour)
	oldURI := "vmess://old-node"
	newURI := "vless://id@example.com:443#new-node"

	result, err := store.Import([]string{oldURI, oldURI}, false, oldTime)
	if err != nil {
		t.Fatal(err)
	}
	if result.Added != 1 || result.Skipped != 1 || result.Total != 1 {
		t.Fatalf("unexpected first import: %+v", result)
	}
	if _, err := store.Import([]string{newURI}, false, newTime); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(reopened.List()); got != 2 {
		t.Fatalf("persisted node count = %d, want 2", got)
	}

	deleted, err := reopened.DeleteOlderThan(newTime.Add(-24 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}
	nodes := reopened.List()
	if len(nodes) != 1 || nodes[0].URI != newURI {
		t.Fatalf("nodes after cleanup = %+v", nodes)
	}
}

func TestStoreReplace(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "nodes.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Import([]string{"vmess://one", "vmess://two"}, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	result, err := store.Import([]string{"trojan://secret@example.com:443"}, true, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if result.Removed != 2 || result.Added != 1 || result.Total != 1 {
		t.Fatalf("unexpected replace result: %+v", result)
	}
}
