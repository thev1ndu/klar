# 6 — Learning Store: Fix Caching

## What This Component Does

The **Learning Store** remembers every successful correction so that the same API change never requires an LLM call twice. It is an in-memory concurrent map that is persisted to a JSON file on every write (so fixes survive Pod restarts when the file is on a mounted volume).

## Package: `internal/store`

### File: `store.go`

```go
type Store interface {
    Get(key string) (*Entry, bool)
    Put(key string, entry *Entry)
    List() []Entry
    Len() int
}

type Entry struct {
    Key           string    `json:"key"`
    TargetURL     string    `json:"target_url"`
    OriginalBody  []byte    `json:"original_body"`
    CorrectedBody []byte    `json:"corrected_body"`
    Source        string    `json:"source"`     // "rules" | "llm"
    Confidence    float32   `json:"confidence"`
    HitCount      int       `json:"hit_count"`
    CreatedAt     time.Time `json:"created_at"`
    LastUsedAt    time.Time `json:"last_used_at"`
}
```

### Cache Key

The key is a deterministic hash of `(targetHost + method + sorted request fields)`.  
This means the same logical request structure maps to the same cache key regardless of field values — allowing the cache to generalise across users.

```go
func CacheKey(targetURL, method string, bodyFields []string) string {
    sort.Strings(bodyFields)
    raw := targetURL + "|" + method + "|" + strings.Join(bodyFields, ",")
    sum := sha256.Sum256([]byte(raw))
    return hex.EncodeToString(sum[:8])   // 16-char hex key
}
```

### Persistence

On every `Put`, the store serialises all entries to `$STORE_PATH` (default `/data/fixes.json`). On startup, if the file exists it is loaded into memory. Writes are debounced — at most one file write per 500ms — to avoid thrashing on bursts.

### Eviction

The store is capped at `MAX_STORE_ENTRIES` (default `10000`). When the cap is reached, the entry with the oldest `LastUsedAt` is evicted (LRU).

### Thread Safety

All methods are protected by a single `sync.RWMutex`. Reads use `RLock`; writes use `Lock`.

## Kubernetes Volume Mount

To persist across restarts, mount a `PersistentVolumeClaim` at `/data`:

```yaml
volumeMounts:
  - name: fix-store
    mountPath: /data
volumes:
  - name: fix-store
    persistentVolumeClaim:
      claimName: mcp-gateway-store
```

For the MVP, an `emptyDir` volume is used (fixes are lost on restart but the system is still functional).

## Future: Distributed Sync

In a multi-instance deployment, each pod's store can be synced via the MCP control plane:
- Pod A learns a fix and publishes it to the MCP plane
- Pod B polls `mcpgw://fixes` and imports new entries it doesn't have

This is planned for Phase 2/3 and is out of scope for the MVP.
