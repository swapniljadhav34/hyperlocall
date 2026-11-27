package cache

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// exercise runs the same checks against any Cache driver.
func exercise(t *testing.T, c Cache, prefix string) {
	t.Helper()
	ctx := context.Background()
	key := prefix + "k"
	if _, err := c.Get(ctx, key); !errors.Is(err, ErrMiss) {
		t.Fatalf("empty get: %v", err)
	}
	if err := c.Set(ctx, key, []byte("v1"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if got, err := c.Get(ctx, key); err != nil || string(got) != "v1" {
		t.Fatalf("get = %q, %v", got, err)
	}
	if err := c.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, key); !errors.Is(err, ErrMiss) {
		t.Fatalf("get after delete: %v", err)
	}
	counter := prefix + "n"
	_ = c.Delete(ctx, counter)
	for want := int64(1); want <= 3; want++ {
		if n, err := c.Incr(ctx, counter, time.Minute); err != nil || n != want {
			t.Fatalf("incr = %d, %v; want %d", n, err, want)
		}
	}
	short := prefix + "short"
	_ = c.Set(ctx, short, []byte("x"), 50*time.Millisecond)
	time.Sleep(120 * time.Millisecond)
	if _, err := c.Get(ctx, short); !errors.Is(err, ErrMiss) {
		t.Fatalf("expired key still returned: %v", err)
	}
	_ = c.Delete(ctx, counter)
}

// TestMemory checks the in-process driver.
func TestMemory(t *testing.T) {
	m := NewMemory()
	defer m.Close()
	exercise(t, m, "t:")

	// Get must return a copy, so a caller changing the bytes cannot change the cache.
	ctx := context.Background()
	_ = m.Set(ctx, "copy", []byte("abc"), time.Minute)
	got, _ := m.Get(ctx, "copy")
	got[0] = 'X'
	again, _ := m.Get(ctx, "copy")
	if string(again) != "abc" {
		t.Fatal("cache value changed through a returned slice")
	}
}

// TestRedis checks the Valkey/Redis driver when TEST_REDIS_URL is set
// (for example redis://localhost:6390/15).
func TestRedis(t *testing.T) {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("TEST_REDIS_URL not set: skipping the Valkey driver test")
	}
	r, err := NewRedis(context.Background(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	exercise(t, r, "hltest:"+time.Now().Format("150405.000")+":")
}
