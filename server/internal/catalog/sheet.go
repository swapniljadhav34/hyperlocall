package catalog

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Limits that keep a hostile upload from exhausting the server.
const (
	maxSheetRows   = 20000    // rows per import
	maxSheetCols   = 40       // columns per row
	maxCellBytes   = 2000     // characters per cell
	maxUnzipBytes  = 40 << 20 // total uncompressed bytes read from an .xlsx (stops "zip bombs")
	maxSharedTexts = 200000
)

// ErrSheet is returned for files that cannot be read as a spreadsheet.
var ErrSheet = errors.New("the file is not a readable CSV or Excel (.xlsx) sheet")

// ReadSheet reads a CSV or XLSX file into rows of text cells. The first row is the header.
// It is written without third-party libraries so every byte read is under our control.
func ReadSheet(name string, data []byte) ([][]string, error) {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".xlsx") || bytes.HasPrefix(data, []byte("PK\x03\x04")):
		return readXLSX(data)
	default:
		return readCSV(data)
	}
}

// readCSV reads comma- or semicolon-separated text (Excel in some locales saves with ';').
func readCSV(data []byte) ([][]string, error) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF")) // Excel's UTF-8 marker
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%w: save it as CSV UTF-8", ErrSheet)
	}
	firstLine, _, _ := bytes.Cut(data, []byte("\n"))
	r := csv.NewReader(bytes.NewReader(data))
	if bytes.Count(firstLine, []byte(";")) > bytes.Count(firstLine, []byte(",")) {
		r.Comma = ';'
	}
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	var rows [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrSheet, err)
		}
		if len(rows) >= maxSheetRows+1 {
			return nil, fmt.Errorf("the file has more than %d rows; split it into smaller files", maxSheetRows)
		}
		rows = append(rows, clean(rec))
	}
	return rows, nil
}

// clean trims cells and enforces the size limits.
func clean(rec []string) []string {
	if len(rec) > maxSheetCols {
		rec = rec[:maxSheetCols]
	}
	out := make([]string, len(rec))
	for i, c := range rec {
		c = strings.TrimSpace(c)
		if len(c) > maxCellBytes {
			c = c[:maxCellBytes]
		}
		out[i] = c
	}
	return out
}

// limitedFile reads one file from the zip, counting towards the total unzip budget.
func limitedFile(f *zip.File, budget *int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(*budget) {
		return nil, fmt.Errorf("%w: the file is too large when unpacked", ErrSheet)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	// Never trust the size in the zip header: read at most the remaining budget + 1 byte.
	b, err := io.ReadAll(io.LimitReader(rc, *budget+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > *budget {
		return nil, fmt.Errorf("%w: the file is too large when unpacked", ErrSheet)
	}
	*budget -= int64(len(b))
	return b, nil
}

// readXLSX reads the first worksheet of an Excel workbook.
func readXLSX(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSheet, err)
	}
	budget := int64(maxUnzipBytes)
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}

	// Shared strings: most text cells point into this list.
	var shared []string
	if f, ok := files["xl/sharedStrings.xml"]; ok {
		b, err := limitedFile(f, &budget)
		if err != nil {
			return nil, err
		}
		var sst struct {
			Items []struct {
				T string `xml:"t"`
				R []struct {
					T string `xml:"t"`
				} `xml:"r"`
			} `xml:"si"`
		}
		if err := xml.Unmarshal(b, &sst); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrSheet, err)
		}
		if len(sst.Items) > maxSharedTexts {
			return nil, fmt.Errorf("%w: too many texts", ErrSheet)
		}
		for _, it := range sst.Items {
			s := it.T
			for _, r := range it.R { // rich text is split into runs
				s += r.T
			}
			shared = append(shared, s)
		}
	}

	sheet := files["xl/worksheets/sheet1.xml"]
	if sheet == nil {
		for name, f := range files {
			if strings.HasPrefix(name, "xl/worksheets/sheet") && strings.HasSuffix(name, ".xml") {
				sheet = f
				break
			}
		}
	}
	if sheet == nil {
		return nil, fmt.Errorf("%w: no worksheet found", ErrSheet)
	}
	b, err := limitedFile(sheet, &budget)
	if err != nil {
		return nil, err
	}
	var ws struct {
		Rows []struct {
			Cells []struct {
				Ref    string `xml:"r,attr"`
				Type   string `xml:"t,attr"`
				Value  string `xml:"v"`
				Inline struct {
					T string `xml:"t"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(b, &ws); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSheet, err)
	}
	if len(ws.Rows) > maxSheetRows+1 {
		return nil, fmt.Errorf("the file has more than %d rows; split it into smaller files", maxSheetRows)
	}
	var rows [][]string
	for _, row := range ws.Rows {
		cells := make([]string, 0, 8)
		for i, c := range row.Cells {
			col := i
			if c.Ref != "" {
				col = columnIndex(c.Ref)
			}
			if col < 0 || col >= maxSheetCols {
				continue
			}
			for len(cells) <= col {
				cells = append(cells, "")
			}
			var v string
			switch c.Type {
			case "s":
				idx, err := strconv.Atoi(c.Value)
				if err == nil && idx >= 0 && idx < len(shared) {
					v = shared[idx]
				}
			case "inlineStr":
				v = c.Inline.T
			default:
				v = c.Value
			}
			cells[col] = v
		}
		rows = append(rows, clean(cells))
	}
	return rows, nil
}

// columnIndex turns a cell reference such as "C12" into a zero-based column number (2).
func columnIndex(ref string) int {
	n := 0
	for _, ch := range ref {
		if ch < 'A' || ch > 'Z' {
			break
		}
		n = n*26 + int(ch-'A'+1)
		if n > 1000 {
			return -1
		}
	}
	return n - 1
}

// ParseRupees reads a price typed by a person ("₹1,299.50", "45", "45.5") into paise.
func ParseRupees(s string) (int64, error) {
	s = strings.TrimSpace(strings.NewReplacer("₹", "", "Rs.", "", "Rs", "", "INR", "", ",", "", " ", "").Replace(s))
	if s == "" {
		return 0, errors.New("empty")
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w < 0 || w > 10_000_000 {
		return 0, errors.New("not a price")
	}
	var p int64
	if hasFrac {
		if len(frac) > 2 {
			frac = frac[:2] // spreadsheets often keep float noise like 45.500000001
		}
		for len(frac) < 2 {
			frac += "0"
		}
		p, err = strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, errors.New("not a price")
		}
	}
	return w*100 + p, nil
}
