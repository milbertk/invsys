package blinvoiceimport

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Reading the file of the import (invsys #30): the first sheet of an Excel
// .xlsx file or a CSV file (comma, semicolon or tab; UTF-8 or the Windows
// encoding of Excel). Only the Go standard library: an .xlsx is a zip of XML
// files. Old .xls files are refused (save them as .xlsx or CSV).

const (
	// MaxFileBytes: the biggest file accepted.
	MaxFileBytes = 2 << 20
	// MaxRows: the most invoices (rows without the header) in one file.
	MaxRows = 500
	// maxColumns: columns read per row.
	maxColumns = 60
	// maxPartBytes: the biggest XML part read from an .xlsx (a zip can be
	// small and very big when opened).
	maxPartBytes = 20 << 20
)

// Formats of the file.
const (
	FormatXLSX = "XLSX"
	FormatCSV  = "CSV"
)

// readSheet returns the rows of the file (cells as text, without spaces at
// the ends) and its format.
func readSheet(fileName string, data []byte) ([][]string, string, error) {
	if len(data) == 0 {
		return nil, "", invalid("the file is empty")
	}
	if len(data) > MaxFileBytes {
		return nil, "", invalid("the file is too big (maximum %d MB)", MaxFileBytes>>20)
	}
	name := strings.ToLower(strings.TrimSpace(fileName))
	switch {
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		rows, err := readXLSX(data)
		return rows, FormatXLSX, err
	case bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}) || strings.HasSuffix(name, ".xls"):
		return nil, "", invalid("old Excel files (.xls) are not read: save it as .xlsx (Excel workbook) or CSV")
	case strings.HasSuffix(name, ".xlsx"):
		return nil, "", invalid("the .xlsx file is damaged: open it in Excel and save it again")
	}
	rows, err := readCSV(data)
	return rows, FormatCSV, err
}

// ---- CSV ----

// readCSV reads a CSV file (pure, tested).
func readCSV(data []byte) ([][]string, error) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF")) // BOM of "CSV UTF-8"
	if !utf8.Valid(data) {
		data = windows1252ToUTF8(data) // "CSV" of Excel in Spanish Windows
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	// Excel can write "sep=;" in the first line.
	separator := rune(0)
	if first, rest, ok := strings.Cut(text, "\n"); ok && strings.HasPrefix(strings.ToLower(strings.TrimSpace(first)), "sep=") {
		if sep := []rune(strings.TrimSpace(first)[4:]); len(sep) == 1 {
			separator = sep[0]
		}
		text = rest
	}
	if separator == 0 {
		separator = guessSeparator(text)
	}

	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = separator
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	rows := [][]string{}
	filled := 0
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, invalid("the CSV file cannot be read (%s)", csvProblem(err))
		}
		row := cleanRow(record)
		if len(row) > 0 {
			filled++
		}
		if filled > MaxRows+1 {
			return nil, invalid("the file has more than %d invoices; split it in smaller files", MaxRows)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// guessSeparator: the separator used most in the first line (the header).
func guessSeparator(text string) rune {
	first, _, _ := strings.Cut(text, "\n")
	best, count := ',', strings.Count(first, ",")
	for _, candidate := range []rune{';', '\t'} {
		if n := strings.Count(first, string(candidate)); n > count {
			best, count = candidate, n
		}
	}
	return best
}

func csvProblem(err error) string {
	var parseErr *csv.ParseError
	if errors.As(err, &parseErr) {
		return fmt.Sprintf("line %d", parseErr.Line)
	}
	return "unexpected format"
}

// windows1252: the characters 0x80-0x9F of Windows-1252 (the rest of the
// bytes are the same as Latin-1).
var windows1252 = [32]rune{
	'€', 0x81, '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', 0x8D, 'Ž', 0x8F,
	0x90, '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', 0x9D, 'ž', 'Ÿ',
}

func windows1252ToUTF8(data []byte) []byte {
	var out strings.Builder
	out.Grow(len(data) + len(data)/4)
	for _, b := range data {
		switch {
		case b < 0x80:
			out.WriteByte(b)
		case b < 0xA0:
			out.WriteRune(windows1252[b-0x80])
		default:
			out.WriteRune(rune(b))
		}
	}
	return []byte(out.String())
}

// cleanRow trims the cells and drops the empty cells at the end.
func cleanRow(record []string) []string {
	if len(record) > maxColumns {
		record = record[:maxColumns]
	}
	row := make([]string, len(record))
	for i, cell := range record {
		row[i] = strings.TrimSpace(strings.ReplaceAll(cell, " ", " "))
	}
	for len(row) > 0 && row[len(row)-1] == "" {
		row = row[:len(row)-1]
	}
	return row
}

// ---- XLSX ----

type xlsxWorkbook struct {
	Sheets []struct {
		Name string `xml:"name,attr"`
		RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
	} `xml:"sheets>sheet"`
}

type xlsxRelations struct {
	Items []struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
	} `xml:"Relationship"`
}

type xlsxText struct {
	T    string `xml:"t"`
	Runs []struct {
		T string `xml:"t"`
	} `xml:"r"`
}

func (t xlsxText) text() string {
	if len(t.Runs) == 0 {
		return t.T
	}
	var b strings.Builder
	b.WriteString(t.T)
	for _, r := range t.Runs {
		b.WriteString(r.T)
	}
	return b.String()
}

type xlsxSharedStrings struct {
	Items []xlsxText `xml:"si"`
}

type xlsxSheet struct {
	Rows []struct {
		Cells []struct {
			Ref    string   `xml:"r,attr"`
			Type   string   `xml:"t,attr"`
			Value  string   `xml:"v"`
			Inline xlsxText `xml:"is"`
		} `xml:"c"`
	} `xml:"sheetData>row"`
}

// readXLSX reads the first sheet of an .xlsx file (pure, tested).
func readXLSX(data []byte) ([][]string, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, invalid("the .xlsx file is damaged: open it in Excel and save it again")
	}
	files := map[string]*zip.File{}
	for _, f := range archive.File {
		files[strings.TrimPrefix(f.Name, "/")] = f
	}

	var workbook xlsxWorkbook
	if err := readPart(files, "xl/workbook.xml", &workbook); err != nil || len(workbook.Sheets) == 0 {
		return nil, invalid("the .xlsx file has no sheets")
	}
	sheetPath := "xl/worksheets/sheet1.xml"
	var relations xlsxRelations
	if err := readPart(files, "xl/_rels/workbook.xml.rels", &relations); err == nil {
		for _, rel := range relations.Items {
			if rel.ID == workbook.Sheets[0].RID {
				target := strings.TrimPrefix(rel.Target, "/")
				if !strings.HasPrefix(target, "xl/") {
					target = path.Join("xl", target)
				}
				sheetPath = path.Clean(target)
			}
		}
	}

	var shared xlsxSharedStrings
	if _, ok := files["xl/sharedStrings.xml"]; ok {
		if err := readPart(files, "xl/sharedStrings.xml", &shared); err != nil {
			return nil, invalid("the .xlsx file is damaged (texts): open it in Excel and save it again")
		}
	}
	var sheet xlsxSheet
	if err := readPart(files, sheetPath, &sheet); err != nil {
		return nil, invalid("the first sheet of the .xlsx file cannot be read")
	}

	rows := [][]string{}
	filled := 0
	for _, xmlRow := range sheet.Rows {
		row := []string{}
		next := 0
		for _, cell := range xmlRow.Cells {
			column := next
			if cell.Ref != "" {
				if c, ok := columnIndex(cell.Ref); ok {
					column = c
				}
			}
			next = column + 1
			if column >= maxColumns {
				continue
			}
			for len(row) <= column {
				row = append(row, "")
			}
			row[column] = cellText(cell.Type, cell.Value, cell.Inline, shared.Items)
		}
		rows = append(rows, cleanRow(row))
		if len(rows[len(rows)-1]) > 0 {
			filled++
		}
		if filled > MaxRows+1 {
			return nil, invalid("the file has more than %d invoices; split it in smaller files", MaxRows)
		}
	}
	return rows, nil
}

// readPart decodes one XML part of the zip (with a size limit).
func readPart(files map[string]*zip.File, name string, target any) error {
	f, ok := files[name]
	if !ok {
		return fmt.Errorf("missing %s", name)
	}
	if f.UncompressedSize64 > maxPartBytes {
		return fmt.Errorf("%s is too big", name)
	}
	reader, err := f.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	return xml.NewDecoder(io.LimitReader(reader, maxPartBytes)).Decode(target)
}

// cellText: the text of a cell as the user sees it (numbers without
// the float noise of Excel: 1234.5600000000001 -> 1234.56).
func cellText(cellType, value string, inline xlsxText, shared []xlsxText) string {
	switch cellType {
	case "s":
		i, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || i < 0 || i >= len(shared) {
			return ""
		}
		return shared[i].text()
	case "inlineStr":
		return inline.text()
	case "b":
		if strings.TrimSpace(value) == "1" {
			return "TRUE"
		}
		return "FALSE"
	case "str", "e", "d":
		return value
	}
	return numberText(value)
}

// numberText writes an Excel number without float noise (pure, tested).
func numberText(value string) string {
	value = strings.TrimSpace(value)
	f, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return value
	}
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatFloat(f, 'f', 0, 64) // IDs, CABYS codes, phones
	}
	if math.Abs(f) < 1e7 {
		f = math.Round(f*1e8) / 1e8
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// columnIndex: "C7" -> 2.
func columnIndex(ref string) (int, bool) {
	column := 0
	letters := 0
	for _, r := range strings.ToUpper(ref) {
		if r < 'A' || r > 'Z' {
			break
		}
		column = column*26 + int(r-'A'+1)
		letters++
	}
	if letters == 0 || letters > 3 {
		return 0, false
	}
	return column - 1, true
}
