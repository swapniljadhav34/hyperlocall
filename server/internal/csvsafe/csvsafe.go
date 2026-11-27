// Package csvsafe writes CSV files for download (reports, exports) without "formula injection":
// a cell that starts with = + - @ or a tab or carriage return would run as a formula when opened in
// Excel or Google Sheets, so such a cell is prefixed with an apostrophe.
package csvsafe

import (
	"encoding/csv"
	"io"
)

// Cell makes one value safe to put in a spreadsheet.
func Cell(v string) string {
	if v == "" {
		return v
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + v
	}
	return v
}

// Writer writes CSV rows with every cell made safe.
type Writer struct {
	// w is the underlying CSV writer.
	w *csv.Writer
}

// NewWriter returns a Writer on out.
func NewWriter(out io.Writer) *Writer { return &Writer{w: csv.NewWriter(out)} }

// Write writes one row.
func (s *Writer) Write(row []string) error {
	safe := make([]string, len(row))
	for i, v := range row {
		safe[i] = Cell(v)
	}
	return s.w.Write(safe)
}

// Flush writes any buffered rows and reports an error.
func (s *Writer) Flush() error {
	s.w.Flush()
	return s.w.Error()
}
