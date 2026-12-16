package blinvoiceimport

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestReadCSVSeparatorsAndEncodings(t *testing.T) {
	cases := map[string][]byte{
		"comma":     []byte("Reference,Customer name,Unit price\r\nV-1,\"Pérez, Ana\",1000.50\r\n"),
		"semicolon": []byte("\xEF\xBB\xBFReferencia;Nombre cliente;Precio unitario\nV-1;Pérez, Ana;1000,50\n"),
		"tab":       []byte("Reference\tCustomer name\tUnit price\nV-1\tPérez, Ana\t1000.50\n"),
		"sep line":  []byte("sep=;\nReferencia;Nombre cliente;Precio unitario\nV-1;Pérez, Ana;1000,50\n"),
		// Excel "CSV" in Spanish Windows: Windows-1252 (é = 0xE9).
		"windows": []byte("Referencia;Nombre cliente;Precio unitario\nV-1;P\xE9rez, Ana;1000,50\n"),
	}
	for name, data := range cases {
		rows, format, err := readSheet("facturas.csv", data)
		if err != nil || format != FormatCSV {
			t.Fatalf("%s: %v %s", name, err, format)
		}
		if len(rows) != 2 || len(rows[1]) != 3 || rows[1][1] != "Pérez, Ana" || !strings.HasPrefix(rows[1][2], "1000") {
			t.Fatalf("%s: rows = %q", name, rows)
		}
	}
}

func TestReadSheetRefusals(t *testing.T) {
	if _, _, err := readSheet("a.csv", nil); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty: %v", err)
	}
	if _, _, err := readSheet("old.xls", []byte{0xD0, 0xCF, 0x11, 0xE0, 1, 2}); err == nil || !strings.Contains(err.Error(), ".xls") {
		t.Fatalf("xls: %v", err)
	}
	if _, _, err := readSheet("bad.xlsx", []byte("hello")); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("damaged: %v", err)
	}
	big := bytes.Repeat([]byte("a"), MaxFileBytes+1)
	if _, _, err := readSheet("big.csv", big); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Fatalf("big: %v", err)
	}
	var many strings.Builder
	many.WriteString("Reference\n")
	for i := 0; i <= MaxRows+1; i++ {
		many.WriteString("V\n")
	}
	if _, _, err := readSheet("many.csv", []byte(many.String())); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("many: %v", err)
	}
}

// xlsxOf builds a small workbook like Excel does (shared strings, numbers
// with float noise, a cell without r, a second sheet ignored).
func xlsxOf(t *testing.T, sheet1 string) []byte {
	t.Helper()
	parts := map[string]string{
		"xl/workbook.xml": `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
			`<sheets><sheet name="Datos" sheetId="1" r:id="rId7"/><sheet name="Otra" sheetId="2" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Target="worksheets/sheet1.xml"/><Relationship Id="rId7" Target="/xl/worksheets/sheet2.xml"/></Relationships>`,
		"xl/sharedStrings.xml": `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><t>Referencia</t></si>` +
			`<si><r><t>Nombre </t></r><r><t>cliente</t></r></si><si><t>Precio unitario</t></si><si><t>CABYS</t></si><si><t>Pérez, Ana</t></si></sst>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>WRONG SHEET</t></is></c></row></sheetData></worksheet>`,
		"xl/worksheets/sheet2.xml": sheet1,
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for name, body := range parts {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(body))
	}
	_ = zw.Close()
	return out.Bytes()
}

func TestReadXLSX(t *testing.T) {
	data := xlsxOf(t, `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`+
		`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c><c r="E1" t="s"><v>3</v></c></row>`+
		`<row r="2"><c r="A2" t="inlineStr"><is><t>V-1</t></is></c><c t="s"><v>4</v></c><c r="C2"><v>1234.5600000000001</v></c><c r="E2"><v>8314100000100</v></c></row>`+
		`<row r="4"><c r="A4" t="str"><v>V-2</v></c><c r="C4"><v>0.13</v></c><c r="E4"><v>4.3210000000000E+12</v></c></row>`+
		`</sheetData></worksheet>`)
	rows, format, err := readSheet("facturas.xlsx", data)
	if err != nil || format != FormatXLSX {
		t.Fatalf("%v %s", err, format)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %q", rows)
	}
	if rows[0][1] != "Nombre cliente" || rows[0][3] != "" || rows[0][4] != "CABYS" {
		t.Fatalf("header = %q", rows[0])
	}
	if rows[1][0] != "V-1" || rows[1][1] != "Pérez, Ana" || rows[1][2] != "1234.56" || rows[1][4] != "8314100000100" {
		t.Fatalf("row 2 = %q", rows[1])
	}
	if rows[2][0] != "V-2" || rows[2][2] != "0.13" || rows[2][4] != "4321000000000" {
		t.Fatalf("row 4 = %q", rows[2])
	}
}

func TestColumnIndex(t *testing.T) {
	for ref, want := range map[string]int{"A1": 0, "Z9": 25, "AA10": 26, "AZ3": 51} {
		if got, ok := columnIndex(ref); !ok || got != want {
			t.Errorf("columnIndex(%q) = %d", ref, got)
		}
	}
	if _, ok := columnIndex("12"); ok {
		t.Error("columnIndex(12)")
	}
}

func TestTemplatesReadBack(t *testing.T) {
	for _, lang := range []string{"en", "es"} {
		for _, format := range []string{"xlsx", "csv"} {
			file, err := BImportTemplate(format, lang)
			if err != nil {
				t.Fatalf("%s %s: %v", format, lang, err)
			}
			rows, _, err := readSheet(file.FileName, file.Content)
			if err != nil {
				t.Fatalf("%s %s read: %v", format, lang, err)
			}
			positions, unknown, err := mapHeader(rows[0])
			if err != nil || len(unknown) != 0 || len(positions) != len(Columns) {
				t.Fatalf("%s %s header: %v %v %d", format, lang, err, unknown, len(positions))
			}
		}
	}
	if _, err := BImportTemplate("pdf", "en"); err == nil {
		t.Fatal("pdf template")
	}
	file, _ := BImportTemplate("csv", "es")
	if !strings.HasPrefix(file.FileName, "plantilla") || !bytes.HasPrefix(file.Content, []byte("\xEF\xBB\xBFReferencia;")) {
		t.Fatalf("csv es = %s %q", file.FileName, file.Content[:20])
	}
	if cellRef(0, 0) != "A1" || cellRef(27, 1) != "AB2" {
		t.Fatal("cellRef")
	}
}
