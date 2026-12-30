package stats

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/nokura-dev/goJPEGmini/internal/storage"
)

const (
	CurrentVersion = 1
	AppDirName     = "goJPEGmini"
	FileName       = "stats.json"
)

// Stats tracks cumulative signed byte savings and counts across runs.
type Stats struct {
	Version            int   `json:"version"`
	TotalPhotos        int   `json:"totalPhotos"`
	TotalOriginalBytes int64 `json:"totalOriginalBytes"`
	TotalOutputBytes   int64 `json:"totalOutputBytes"`
	TotalSavedBytes    int64 `json:"totalSavedBytes"` // signed: original - output
	FailedCount        int   `json:"failedCount"`
	CanceledCount      int   `json:"canceledCount"`
}

// ReductionRate returns total reduction ratio computed from summed bytes.
func (s Stats) ReductionRate() float64 {
	if s.TotalOriginalBytes <= 0 {
		return 0
	}
	return float64(s.TotalSavedBytes) / float64(s.TotalOriginalBytes)
}

// Default returns zeroed Stats with current schema version.
func Default() Stats {
	return Stats{Version: CurrentVersion}
}

// DefaultPath returns os.UserConfigDir()/goJPEGmini/stats.json.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(dir, AppDirName, FileName), nil
}

// Load reads stats from path, recovering safely to zeroed defaults if missing or corrupted.
func Load(path string) (Stats, bool, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), false, "", nil
		}
		return Default(), true, fmt.Sprintf("failed to read stats (%v); reset to defaults", err), nil
	}
	var s Stats
	if err := json.Unmarshal(data, &s); err != nil {
		return Default(), true, fmt.Sprintf("corrupted stats JSON (%v); reset to defaults", err), nil
	}
	s.Version = CurrentVersion
	return s, false, "", nil
}

// Save atomically persists stats to path.
func Save(path string, s Stats) error {
	s.Version = CurrentVersion
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal stats: %w", err)
	}
	data = append(data, '\n')
	return storage.AtomicWriteFile(path, data)
}

// Store provides concurrency-safe stats updates with optional persistence.
type Store struct {
	mu    sync.Mutex
	path  string
	stats Stats
}

// NewStore creates a Store backed by path (empty path disables disk writes).
func NewStore(path string, initial Stats) *Store {
	initial.Version = CurrentVersion
	return &Store{path: path, stats: initial}
}

// Snapshot returns a copy of current statistics.
func (s *Store) Snapshot() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

func (s *Store) update(mutate func(*Stats)) (Stats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mutate(&s.stats)
	snap := s.stats
	if s.path != "" {
		if err := Save(s.path, snap); err != nil {
			return snap, err
		}
	}
	return snap, nil
}

// RecordSuccess records one successfully saved output (signed savings allowed).
func (s *Store) RecordSuccess(origBytes, outBytes int64) (Stats, error) {
	return s.update(func(st *Stats) {
		st.TotalPhotos++
		st.TotalOriginalBytes += origBytes
		st.TotalOutputBytes += outBytes
		st.TotalSavedBytes += origBytes - outBytes
	})
}

// RecordFailure increments the failed job counter.
func (s *Store) RecordFailure() (Stats, error) {
	return s.update(func(st *Stats) {
		st.FailedCount++
	})
}

// RecordCanceled increments the canceled job counter.
func (s *Store) RecordCanceled() (Stats, error) {
	return s.update(func(st *Stats) {
		st.CanceledCount++
	})
}

// Reset zeroes all cumulative statistics and persists them.
func (s *Store) Reset() (Stats, error) {
	return s.update(func(st *Stats) {
		*st = Default()
	})
}
