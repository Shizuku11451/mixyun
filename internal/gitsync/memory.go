package gitsync

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Memory is a repository kept in memory, for the tests of what syncs
// through one.
type Memory struct {
	mu      sync.Mutex
	commits []map[string][]byte
	blobs   map[string][]byte
}

// NewMemory returns an empty repository.
func NewMemory() *Memory { return &Memory{blobs: map[string][]byte{}} }

func (m *Memory) ID() string { return "memory" }

func (m *Memory) Head(context.Context) (Head, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.head(), nil
}

func (m *Memory) head() Head {
	n := len(m.commits)
	if n == 0 {
		return Head{}
	}
	return Head{SHA: "c" + strconv.Itoa(n), Tree: "t" + strconv.Itoa(n), Time: time.Date(2026, 1, 1, 0, n, 0, 0, time.UTC)}
}

func (m *Memory) Tree(_ context.Context, h Head) ([]Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, err := strconv.Atoi(strings.TrimPrefix(h.SHA, "c"))
	if err != nil || i < 1 || i > len(m.commits) {
		return nil, nil
	}
	var out []Entry
	for _, p := range sortedKeys(m.commits[i-1]) {
		out = append(out, Entry{Path: p, Mode: "100644", Type: "blob", SHA: blobSHA(m.commits[i-1][p])})
	}
	return out, nil
}

func (m *Memory) Blob(_ context.Context, sha string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, ok := m.blobs[sha]
	if !ok {
		return nil, ErrNoRepo
	}
	return data, nil
}

func (m *Memory) Push(_ context.Context, parent Head, tree []Entry, blobs map[string][]byte, _ string) (Head, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if parent.SHA != m.head().SHA {
		return Head{}, ErrMoved
	}
	for sha, data := range blobs {
		m.blobs[sha] = data
	}
	files := map[string][]byte{}
	for _, e := range tree {
		if e.Path == ReadmeFile && m.blobs[e.SHA] == nil {
			m.blobs[e.SHA] = []byte(readme)
		}
		files[e.Path] = m.blobs[e.SHA]
	}
	m.commits = append(m.commits, files)
	return m.head(), nil
}

// File returns the file p of the last commit, "" when it has none.
func (m *Memory) File(p string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.commits) == 0 {
		return ""
	}
	return string(m.commits[len(m.commits)-1][p])
}
