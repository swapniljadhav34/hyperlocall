// Package cache gives the app a small key-value store with expiry.
//
// Two drivers exist behind one interface:
//   - "memory": fast and free, but only inside one process. For a developer's PC and tests;
//     production refuses it (see package config).
//   - "redis":  Valkey (or Redis), shared by every process and server. Required in production.
//
// The cache is only ever used for data that can be rebuilt (menus, rate-limit counters,
// rider locations). Orders and money are never stored only in the cache.
package cache

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrMiss is returned by Get when the key does not exist or has expired.
var ErrMiss = errors.New("cache miss")

// Cache is the set of operations the app needs.
type Cache interface {
	// Get returns the stored bytes or ErrMiss.
	Get(ctx context.Context, key string) ([]byte, error)
	// Set stores bytes for ttl.
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	// Delete removes keys (missing keys are ignored).
	Delete(ctx context.Context, keys ...string) error
	// Incr adds 1 to a counter and returns the new value. The counter expires after ttl
	// (the expiry is set only when the counter is created). Used for rate limiting.
	Incr(ctx context.Context, key string, ttl time.Duration) (int64, error)
}

// ---------------------------------------------------------------- memory driver

// entry is one stored value in the memory cache.
type entry struct {
	value   []byte
	counter int64
	expires time.Time
}

// Memory is an in-process cache, safe for use from many goroutines.
type Memory struct {
	mu    sync.Mutex
	items map[string]*entry
	stop  chan struct{}
}

// maxMemoryItems stops the memory cache from growing without limit (e.g. during an attack).
const maxMemoryItems = 500_000

// NewMemory creates a memory cache and starts a background clean-up of expired keys.
func NewMemory() *Memory {
	m := &Memory{items: make(map[string]*entry), stop: make(chan struct{})}
	go m.sweep()
	return m
}

// Close stops the background clean-up.
func (m *Memory) Close() { close(m.stop) }

// sweep removes expired keys every 30 seconds.
func (m *Memory) sweep() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-m.stop:
			return
		case now := <-t.C:
			m.mu.Lock()
			for k, e := range m.items {
				if now.After(e.expires) {
					delete(m.items, k)
				}
			}
			m.mu.Unlock()
		}
	}
}

// makeRoom drops expired keys, and if still full, drops arbitrary keys. Caller holds the lock.
func (m *Memory) makeRoom(now time.Time) {
	if len(m.items) < maxMemoryItems {
		return
	}
	for k, e := range m.items {
		if now.After(e.expires) {
			delete(m.items, k)
		}
	}
	for k := range m.items {
		if len(m.items) < maxMemoryItems {
			break
		}
		delete(m.items, k)
	}
}

// Get implements Cache.
func (m *Memory) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.items[key]
	if !ok || time.Now().After(e.expires) || e.value == nil {
		return nil, ErrMiss
	}
	out := make([]byte, len(e.value))
	copy(out, e.value)
	return out, nil
}

// Set implements Cache.
func (m *Memory) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	now := time.Now()
	v := make([]byte, len(value))
	copy(v, value)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.makeRoom(now)
	m.items[key] = &entry{value: v, expires: now.Add(ttl)}
	return nil
}

// Delete implements Cache.
func (m *Memory) Delete(_ context.Context, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, k := range keys {
		delete(m.items, k)
	}
	return nil
}

// Incr implements Cache.
func (m *Memory) Incr(_ context.Context, key string, ttl time.Duration) (int64, error) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.items[key]
	if !ok || now.After(e.expires) {
		m.makeRoom(now)
		e = &entry{expires: now.Add(ttl)}
		m.items[key] = e
	}
	e.counter++
	return e.counter, nil
}

// ---------------------------------------------------------------- redis driver

// Redis stores data in a Redis/Valkey server shared by all API servers.
type Redis struct {
	client *redis.Client
}

// NewRedis connects to Redis using a URL such as redis://:password@host:6379/0.
func NewRedis(ctx context.Context, url string) (*Redis, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	client := redis.NewClient(opts)
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, err
	}
	return &Redis{client: client}, nil
}

// Client exposes the underlying client for Redis-only features (GEO, pub/sub).
func (r *Redis) Client() *redis.Client { return r.client }

// Get implements Cache.
func (r *Redis) Get(ctx context.Context, key string) ([]byte, error) {
	b, err := r.client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, ErrMiss
	}
	return b, err
}

// Set implements Cache.
func (r *Redis) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return r.client.Set(ctx, key, value, ttl).Err()
}

// Delete implements Cache.
func (r *Redis) Delete(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	return r.client.Del(ctx, keys...).Err()
}

// incrScript increments a counter and sets its expiry only when it is new, in one atomic step.
var incrScript = redis.NewScript(`
local v = redis.call('INCR', KEYS[1])
if v == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
return v`)

// Incr implements Cache.
func (r *Redis) Incr(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	return incrScript.Run(ctx, r.client, []string{key}, ttl.Milliseconds()).Int64()
}

// Ping checks that the memory cache answers (it always does).
func (m *Memory) Ping(context.Context) error { return nil }

// Ping checks that Valkey answers (used by /healthz).
func (r *Redis) Ping(ctx context.Context) error { return r.client.Ping(ctx).Err() }
