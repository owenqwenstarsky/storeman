package clean

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// HistoryEntry is one line of the deletion log.
type HistoryEntry struct {
	Time    time.Time `json:"time"`
	Method  string    `json:"method"` // trash | delete | command
	Label   string    `json:"label,omitempty"`
	Path    string    `json:"path,omitempty"`
	Command string    `json:"command,omitempty"`
	Bytes   int64     `json:"bytes"`
	Error   string    `json:"error,omitempty"`
}

// History records deletions.
type History interface {
	Append(HistoryEntry) error
}

// FileHistory appends JSON lines to a file.
type FileHistory struct {
	Path string
	mu   sync.Mutex
}

// Append implements History.
func (h *FileHistory) Append(e HistoryEntry) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(h.Path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(h.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return err
}

// ReadHistory returns the last limit entries (all if limit <= 0).
func ReadHistory(path string, limit int) ([]HistoryEntry, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []HistoryEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var e HistoryEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, sc.Err()
}
