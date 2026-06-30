package subgo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type Node struct {
	ID        string    `json:"id"`
	URI       string    `json:"uri"`
	CreatedAt time.Time `json:"created_at"`
}

type ImportResult struct {
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
	Removed int `json:"removed"`
	Total   int `json:"total"`
}

type diskData struct {
	Version int    `json:"version"`
	Nodes   []Node `json:"nodes"`
}

type Store struct {
	mu       sync.RWMutex
	filePath string
	nodes    map[string]Node
}

func OpenStore(filePath string) (*Store, error) {
	store := &Store{filePath: filePath, nodes: make(map[string]Node)}
	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read data file: %w", err)
	}

	var saved diskData
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, fmt.Errorf("decode data file: %w", err)
	}
	for _, node := range saved.Nodes {
		store.nodes[node.ID] = node
	}
	return store, nil
}

func (s *Store) List() []Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return sortedNodes(s.nodes)
}

func (s *Store) Import(uris []string, replace bool, now time.Time) (ImportResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := ImportResult{}
	if replace {
		result.Removed = len(s.nodes)
		s.nodes = make(map[string]Node)
	}

	for _, uri := range uris {
		id := nodeID(uri)
		if _, exists := s.nodes[id]; exists {
			result.Skipped++
			continue
		}
		s.nodes[id] = Node{ID: id, URI: uri, CreatedAt: now.UTC()}
		result.Added++
	}
	result.Total = len(s.nodes)

	if err := s.saveLocked(); err != nil {
		return ImportResult{}, err
	}
	return result, nil
}

func (s *Store) Delete(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.nodes[id]; !exists {
		return false, nil
	}
	delete(s.nodes, id)
	return true, s.saveLocked()
}

func (s *Store) DeleteAll() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := len(s.nodes)
	if count == 0 {
		return 0, nil
	}
	s.nodes = make(map[string]Node)
	return count, s.saveLocked()
}

func (s *Store) DeleteOlderThan(cutoff time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for id, node := range s.nodes {
		if node.CreatedAt.Before(cutoff) {
			delete(s.nodes, id)
			count++
		}
	}
	if count == 0 {
		return 0, nil
	}
	return count, s.saveLocked()
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(diskData{Version: 1, Nodes: sortedNodes(s.nodes)}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode data: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}

	temp, err := os.CreateTemp(filepath.Dir(s.filePath), ".nodes-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary data file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)

	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return fmt.Errorf("set data permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write data: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync data: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close data: %w", err)
	}

	// Windows cannot rename over an existing file. Removing it first keeps this
	// implementation portable; the temporary file still prevents partial writes.
	if err := os.Remove(s.filePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("replace data file: %w", err)
	}
	if err := os.Rename(tempName, s.filePath); err != nil {
		return fmt.Errorf("replace data file: %w", err)
	}
	return nil
}

func nodeID(uri string) string {
	sum := sha256.Sum256([]byte(uri))
	return hex.EncodeToString(sum[:12])
}

func sortedNodes(nodes map[string]Node) []Node {
	result := make([]Node, 0, len(nodes))
	for _, node := range nodes {
		result = append(result, node)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].ID < result[j].ID
		}
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})
	return result
}
