package csvsafe

import (
	"bytes"
	"strings"
	"testing"
)

// TestFormulaInjectionIsDisarmed covers every dangerous first character.
func TestFormulaInjectionIsDisarmed(t *testing.T) {
	for _, bad := range []string{"=HYPERLINK(\"http://x\")", "+1+1", "-2+3", "@SUM(A1)", "\tcmd", "\rcmd"} {
		if got := Cell(bad); !strings.HasPrefix(got, "'") {
			t.Errorf("Cell(%q) = %q", bad, got)
		}
	}
	if Cell("Sai Kirana") != "Sai Kirana" || Cell("") != "" || Cell("12.50") != "12.50" {
		t.Error("safe cells changed")
	}
	var b bytes.Buffer
	w := NewWriter(&b)
	_ = w.Write([]string{"name", "=cmd|' /C calc'!A0"})
	if err := w.Flush(); err != nil || !strings.Contains(b.String(), "'=cmd") {
		t.Fatalf("csv = %q, %v", b.String(), err)
	}
}
