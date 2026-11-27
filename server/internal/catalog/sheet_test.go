package catalog

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

// makeXLSX builds a minimal real .xlsx workbook (shared strings + one sheet) for tests.
func makeXLSX(t *testing.T, sheetXML, sharedXML string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"[Content_Types].xml":      `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`,
		"xl/workbook.xml":          `<?xml version="1.0"?><workbook/>`,
		"xl/sharedStrings.xml":     sharedXML,
		"xl/worksheets/sheet1.xml": sheetXML,
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestReadXLSX checks shared strings, numbers, inline strings and gaps between columns.
func TestReadXLSX(t *testing.T) {
	shared := `<sst><si><t>barcode</t></si><si><t>price</t></si><si><t>stock</t></si><si><r><t>Amul </t></r><r><t>Butter</t></r></si></sst>`
	sheet := `<worksheet><sheetData>
		<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="D1" t="s"><v>2</v></c></row>
		<row r="2"><c r="A2"><v>8901030865278</v></c><c r="B2"><v>56.5</v></c><c r="D2"><v>12</v></c></row>
		<row r="3"><c r="A3" t="inlineStr"><is><t>8901262150019</t></is></c><c r="B3" t="s"><v>3</v></c></row>
	</sheetData></worksheet>`
	rows, err := ReadSheet("stock.xlsx", makeXLSX(t, sheet, shared))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0][3] != "stock" || rows[1][0] != "8901030865278" || rows[1][3] != "12" || rows[2][1] != "Amul Butter" {
		t.Fatalf("rows = %q", rows)
	}
}

// TestXLSXZipBombRefused checks that a sheet claiming to unpack to a huge size is refused.
func TestXLSXZipBombRefused(t *testing.T) {
	huge := `<worksheet><sheetData>` + strings.Repeat(`<row><c><v>1</v></c></row>`, 2_000_000) + `</sheetData></worksheet>`
	_, err := ReadSheet("bomb.xlsx", makeXLSX(t, huge, `<sst/>`))
	if err == nil {
		t.Fatal("an oversized sheet must be refused")
	}
}

// TestReadCSVSemicolon checks Excel's semicolon CSV and the UTF-8 marker.
func TestReadCSVSemicolon(t *testing.T) {
	rows, err := ReadSheet("a.csv", []byte("\xEF\xBB\xBFBarcode;Selling Price;Qty\n8901030865278;\"1.299,00\";4\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0][0] != "Barcode" || normalizeHeader(rows[0][1]) != "selling price" {
		t.Fatalf("rows = %q", rows)
	}
	if headerAliases[normalizeHeader(rows[0][1])] != "price" || headerAliases[normalizeHeader(rows[0][2])] != "stock" {
		t.Fatal("aliases not matched")
	}
}

// TestParseRupees checks the price formats people type into sheets.
func TestParseRupees(t *testing.T) {
	cases := map[string]int64{"45": 4500, "45.5": 4550, "₹1,299.50": 129950, "Rs. 12.05": 1205, "56.500000001": 5650}
	for in, want := range cases {
		got, err := ParseRupees(in)
		if err != nil || got != want {
			t.Errorf("ParseRupees(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "abc", "-5", "1e9"} {
		if _, err := ParseRupees(bad); err == nil {
			t.Errorf("ParseRupees(%q) should fail", bad)
		}
	}
}
