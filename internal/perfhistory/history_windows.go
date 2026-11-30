//go:build windows

package perfhistory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"motty/internal/systemtools"
)

// Sample is one point on the History page. Rates are bytes per second;
// Memory is bytes in use and CPU is a percentage of the whole machine.
type Sample struct {
	At      time.Time `json:"at"`
	CPU     float64   `json:"cpu"`
	Memory  uint64    `json:"memory"`
	Disk    float64   `json:"disk"`
	Network float64   `json:"network"`
}

const (
	sampleEvery = 15 * time.Second
	retention   = 8 * 24 * time.Hour
)

type storeState struct {
	sync.RWMutex
	samples []Sample
	path    string
	prev    systemtools.MachineState
	prevSet bool
	savedAt time.Time
}

var store storeState

var startOnce sync.Once

// Start begins recording. It is safe to call from every window: only the
// first call starts the recorder. path is the JSON file the samples survive
// in, normally inside the app data directory.
func Start(path string) {
	startOnce.Do(func() {
		store.path = path
		store.load()
		go store.loop()
	})
}

func (s *storeState) loop() {
	s.collect()
	ticker := time.NewTicker(sampleEvery)
	defer ticker.Stop()
	for range ticker.C {
		s.collect()
	}
}

func (s *storeState) collect() {
	sample, err := systemtools.MachineSample()
	if err != nil {
		return
	}
	now := time.Now()
	s.Lock()
	point := Sample{At: now, CPU: sample.CPUPercent, Memory: sample.MemoryUsed}
	if s.prevSet && now.Sub(s.lastAt()) > 0 {
		elapsed := now.Sub(s.lastAt()).Seconds()
		if sample.DiskRead >= s.prev.DiskRead && sample.DiskWrite >= s.prev.DiskWrite {
			point.Disk = float64(sample.DiskRead-s.prev.DiskRead+sample.DiskWrite-s.prev.DiskWrite) / elapsed
		}
		if sample.NetReceived >= s.prev.NetReceived && sample.NetSent >= s.prev.NetSent {
			point.Network = float64(sample.NetReceived-s.prev.NetReceived+sample.NetSent-s.prev.NetSent) / elapsed
		}
	}
	s.prev, s.prevSet = sample, true
	s.samples = append(s.samples, point)
	cutoff := now.Add(-retention)
	drop := 0
	for drop < len(s.samples) && s.samples[drop].At.Before(cutoff) {
		drop++
	}
	if drop > 0 {
		s.samples = append([]Sample(nil), s.samples[drop:]...)
	}
	shouldSave := s.savedAt.IsZero() || now.Sub(s.savedAt) >= time.Minute
	s.Unlock()
	if shouldSave {
		s.save()
	}
}

// lastAt is called with the lock held.
func (s *storeState) lastAt() time.Time {
	if len(s.samples) == 0 {
		return time.Time{}
	}
	return s.samples[len(s.samples)-1].At
}

func (s *storeState) load() {
	if s.path == "" {
		return
	}
	content, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var saved struct {
		Samples []Sample `json:"samples"`
	}
	if err := json.Unmarshal(content, &saved); err != nil || len(saved.Samples) == 0 {
		return
	}
	cutoff := time.Now().Add(-retention)
	for _, sample := range saved.Samples {
		if sample.At.After(cutoff) {
			s.samples = append(s.samples, sample)
		}
	}
	s.savedAt = time.Now()
}

func (s *storeState) save() {
	if s.path == "" {
		return
	}
	s.RLock()
	content, err := json.Marshal(struct {
		Version int      `json:"version"`
		Samples []Sample `json:"samples"`
	}{Version: 1, Samples: s.samples})
	s.savedAt = time.Now()
	s.RUnlock()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, content, 0o644); err != nil {
		return
	}
	_ = os.Rename(temp, s.path)
}

// Samples returns the recorded points at or after since, oldest first.
func Samples(since time.Time) []Sample {
	store.RLock()
	defer store.RUnlock()
	start := 0
	for start < len(store.samples) && store.samples[start].At.Before(since) {
		start++
	}
	if start >= len(store.samples) {
		return nil
	}
	return append([]Sample(nil), store.samples[start:]...)
}

// All returns every retained point, oldest first.
func All() []Sample {
	store.RLock()
	defer store.RUnlock()
	return append([]Sample(nil), store.samples...)
}

// Latest returns the newest point and whether one exists.
func Latest() (Sample, bool) {
	store.RLock()
	defer store.RUnlock()
	if len(store.samples) == 0 {
		return Sample{}, false
	}
	return store.samples[len(store.samples)-1], true
}
