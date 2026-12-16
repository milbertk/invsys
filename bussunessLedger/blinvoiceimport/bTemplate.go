package blinvoiceimport

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"strings"
)

// The template of the import (invsys #30): an Excel .xlsx (sheet 1 = the
// header to fill, the code columns formatted as text so Excel keeps the
// leading zeros; sheet 2 = the help of every column) or a CSV with the
// header only. English or Spanish headers (both are read back).

// TemplateFile is a file to download.
type TemplateFile struct {
	FileName    string
	ContentType string
	Content     []byte
}

// textColumns: codes and IDs (Excel must not turn "01" into 1).
var textColumns = map[string]bool{
	colReference: true, colDocumentType: true, colIDType: true, colID: true, colPhone: true, colActivity: true,
	colProductCode: true, colCabys: true, colUnit: true, colVat: true, colCurrency: true,
	colSaleCondition: true, colPaymentMethod: true,
}

// BImportTemplate returns the template (format XLSX | CSV, lang en | es).
func BImportTemplate(format, lang string) (*TemplateFile, error) {
	spanish := strings.EqualFold(strings.TrimSpace(lang), "es")
	base := "invoices_import_template"
	if spanish {
		base = "plantilla_importar_facturas"
	}
	switch strings.ToUpper(strings.TrimSpace(format)) {
	case "", FormatXLSX:
		content, err := templateXLSX(spanish)
		if err != nil {
			return nil, err
		}
		return &TemplateFile{FileName: base + ".xlsx", ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", Content: content}, nil
	case FormatCSV:
		return &TemplateFile{FileName: base + ".csv", ContentType: "text/csv; charset=utf-8", Content: templateCSV(spanish)}, nil
	}
	return nil, invalid("format: use xlsx or csv")
}

func headerOf(c Column, spanish bool) string {
	if spanish {
		return c.HeaderEs
	}
	return c.HeaderEn
}

// templateCSV: UTF-8 with BOM (Excel shows the accents); ";" in Spanish
// (the separator of Excel in Spanish), "," in English.
func templateCSV(spanish bool) []byte {
	var b bytes.Buffer
	b.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&b)
	if spanish {
		w.Comma = ';'
	}
	header := make([]string, len(Columns))
	for i, c := range Columns {
		header[i] = headerOf(c, spanish)
	}
	_ = w.Write(header)
	w.Flush()
	return b.Bytes()
}

func xmlText(value string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(value))
	return b.String()
}

// cellRef: (0, 0) -> "A1".
func cellRef(column, row int) string {
	name := ""
	for column >= 0 {
		name = string(rune('A'+column%26)) + name
		column = column/26 - 1
	}
	return fmt.Sprintf("%s%d", name, row+1)
}

func inlineCell(column, row int, value string, style int) string {
	return fmt.Sprintf(`<c r="%s" t="inlineStr" s="%d"><is><t xml:space="preserve">%s</t></is></c>`, cellRef(column, row), style, xmlText(value))
}

// templateXLSX builds the workbook by hand (only the standard library).
func templateXLSX(spanish bool) ([]byte, error) {
	sheetName, helpName := "Invoices", "Help"
	helpHeader := []string{"Column", "Required", "What to write", "Example"}
	requiredText := map[string]string{"YES": "Yes", "NO": "No", "IF": "Sometimes (see)"}
	if spanish {
		sheetName, helpName = "Facturas", "Ayuda"
		helpHeader = []string{"Columna", "Obligatoria", "Qué escribir", "Ejemplo"}
		requiredText = map[string]string{"YES": "Sí", "NO": "No", "IF": "A veces (ver)"}
	}

	// Sheet 1: the header, frozen, code columns as text.
	var sheet1 strings.Builder
	sheet1.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>` +
		`<cols>`)
	for i, c := range Columns {
		style := 0
		if textColumns[c.Key] {
			style = 2
		}
		width := len([]rune(headerOf(c, spanish))) + 4
		if width < 12 {
			width = 12
		}
		if c.Key == colDescription || c.Key == colName || c.Key == colNotes || c.Key == colEmail {
			width = 32
		}
		sheet1.WriteString(fmt.Sprintf(`<col min="%d" max="%d" width="%d" customWidth="1" style="%d"/>`, i+1, i+1, width, style))
	}
	sheet1.WriteString(`</cols><sheetData><row r="1">`)
	for i, c := range Columns {
		sheet1.WriteString(inlineCell(i, 0, headerOf(c, spanish), 1))
	}
	sheet1.WriteString(`</row></sheetData></worksheet>`)

	// Sheet 2: the help.
	var sheet2 strings.Builder
	sheet2.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		`<cols><col min="1" max="1" width="24" customWidth="1"/><col min="2" max="2" width="16" customWidth="1"/>` +
		`<col min="3" max="3" width="110" customWidth="1"/><col min="4" max="4" width="26" customWidth="1"/></cols><sheetData>`)
	sheet2.WriteString(`<row r="1">`)
	for i, h := range helpHeader {
		sheet2.WriteString(inlineCell(i, 0, h, 1))
	}
	sheet2.WriteString(`</row>`)
	for r, c := range Columns {
		help := c.HelpEn
		if spanish {
			help = c.HelpEs
		}
		sheet2.WriteString(fmt.Sprintf(`<row r="%d">`, r+2))
		sheet2.WriteString(inlineCell(0, r+1, headerOf(c, spanish), 1))
		sheet2.WriteString(inlineCell(1, r+1, requiredText[c.Required], 0))
		sheet2.WriteString(inlineCell(2, r+1, help, 0))
		sheet2.WriteString(inlineCell(3, r+1, c.Example, 2))
		sheet2.WriteString(`</row>`)
	}
	sheet2.WriteString(`</sheetData></worksheet>`)

	parts := []struct{ name, body string }{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
			`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>` +
			`<Override PartName="/xl/worksheets/sheet2.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>` +
			`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
			`</Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
			`</Relationships>`},
		{"xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
			`<sheets><sheet name="` + xmlText(sheetName) + `" sheetId="1" r:id="rId1"/><sheet name="` + xmlText(helpName) + `" sheetId="2" r:id="rId2"/></sheets>` +
			`</workbook>`},
		{"xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet2.xml"/>` +
			`<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
			`</Relationships>`},
		// Styles: 0 normal, 1 bold header (gray), 2 text ("@", keeps 01 and the zeros).
		{"xl/styles.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
			`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>` +
			`<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill>` +
			`<fill><patternFill patternType="solid"><fgColor rgb="FFE2E8F0"/><bgColor indexed="64"/></patternFill></fill></fills>` +
			`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
			`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
			`<cellXfs count="3"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>` +
			`<xf numFmtId="49" fontId="1" fillId="2" borderId="0" xfId="0" applyFont="1" applyFill="1" applyNumberFormat="1"/>` +
			`<xf numFmtId="49" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/></cellXfs>` +
			`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>` +
			`</styleSheet>`},
		{"xl/worksheets/sheet1.xml", sheet1.String()},
		{"xl/worksheets/sheet2.xml", sheet2.String()},
	}

	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, part := range parts {
		w, err := zw.Create(part.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(part.body)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
