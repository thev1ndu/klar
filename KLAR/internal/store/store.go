package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type Entry struct {
	Key           string    `json:"key"`
	TargetURL     string    `json:"target_url"`
	OriginalBody  []byte    `json:"original_body"`
	CorrectedBody []byte    `json:"corrected_body"`
	Source        string    `json:"source"`
	Confidence    float32   `json:"confidence"`
	HitCount      int       `json:"hit_count"`
	CreatedAt     time.Time `json:"created_at"`
	LastUsedAt    time.Time `json:"last_used_at"`
}

type Store interface {
	Get(key string) (*Entry, bool)
	Put(key string, entry *Entry)
	List() []Entry
	Len() int
}

type memStore struct {
	mu          sync.RWMutex
	entries     map[string]*Entry
	maxEntries  int
	path        string
	writePending bool
	writeCh     chan struct{}
}

func New(maxEntries int, path string) Store {
	s := &memStore{
		entries:    make(map[string]*Entry),
		maxEntries: maxEntries,
		path:       path,
		writeCh:    make(chan struct{}, 1),
	}
	s.loadFromDisk()
	go s.debounceWriter()
	return s
}

func (s *memStore) Get(key string) (*Entry, bool) {
	s.mu.RLock()
	e, ok := s.entries[key]
	s.mu.RUnlock()
	if ok {
		s.mu.Lock()
		e.HitCount++
		e.LastUsedAt = time.Now()
		s.mu.Unlock()
		s.scheduleSave()
	}
	return e, ok
}

func (s *memStore) Put(key string, entry *Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries) >= s.maxEntries {
		s.evictLRU()
	}
	entry.CreatedAt = time.Now()
	entry.LastUsedAt = time.Now()
	s.entries[key] = entry
	s.scheduleSave()
}

func (s *memStore) List() []Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, *e)
	}
	return out
}

func (s *memStore) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.entries)
}

func (s *memStore) evictLRU() {
	var oldest *Entry
	for _, e := range s.entries {
		if oldest == nil || e.LastUsedAt.Before(oldest.LastUsedAt) {
			oldest = e
		}
	}
	if oldest != nil {
		delete(s.entries, oldest.Key)
	}
}

func (s *memStore) scheduleSave() {
	select {
	case s.writeCh <- struct{}{}:
	default:
	}
}

func (s *memStore) debounceWriter() {
	for range s.writeCh {
		time.Sleep(500 * time.Millisecond)
		s.saveToDisk()
		// drain any extra signals accumulated during the sleep
		for {
			select {
			case <-s.writeCh:
			default:
				goto drained
			}
		}
	drained:
	}
}

func (s *memStore) saveToDisk() {
	if s.path == "" {
		return
	}
	s.mu.RLock()
	data, err := json.Marshal(s.entries)
	s.mu.RUnlock()
	if err != nil {
		return
	}
	_ = os.WriteFile(s.path, data, 0600)
}

func (s *memStore) loadFromDisk() {
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var loaded map[string]*Entry
	if err := json.Unmarshal(data, &loaded); err != nil {
		return
	}
	s.entries = loaded
}

// CacheKey builds a deterministic key from the target URL, method, and
// the set of field names present in the request body.
func CacheKey(targetURL, method string, bodyFields []string) string {
	fields := make([]string, len(bodyFields))
	copy(fields, bodyFields)
	sort.Strings(fields)
	raw := targetURL + "|" + method + "|" + strings.Join(fields, ",")
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:8])
}
