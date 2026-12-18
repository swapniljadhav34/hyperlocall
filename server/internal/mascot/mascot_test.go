package mascot

import "testing"

func TestKeys(t *testing.T) {
	if len(Keys) != 99 {
		t.Fatalf("%d keys, want 99", len(Keys))
	}
	seen := map[string]bool{}
	for _, k := range Keys {
		if !KeyRe.MatchString(k) {
			t.Errorf("bad key %q", k)
		}
		if seen[k] {
			t.Errorf("duplicate key %q", k)
		}
		seen[k] = true
	}
}
