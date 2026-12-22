// Package statementtest has helpers for parser tests.
package statementtest

import (
	"bytes"
	"fmt"
	"strings"
)

// PDF builds a minimal PDF with one page per argument, each line of text set
// in 10 pt Courier at a fixed 12 pt leading, so `pdftotext -layout` returns
// the columns as written. Non-ASCII characters become '?'. It exists so parser
// tests go through the real poppler path without binary fixtures.
func PDF(pages ...string) []byte {
	if len(pages) == 0 {
		pages = []string{""}
	}
	var buf bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	buf.WriteString("%PDF-1.4\n")
	// Object ids: 1 catalog, 2 pages, 3 font, then (page, content) pairs.
	kids := make([]string, len(pages))
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(pages), strings.Join(kids, " ")))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>")
	for i, text := range pages {
		lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
		height := max(792, 12*len(lines)+80)
		var cs strings.Builder
		fmt.Fprintf(&cs, "BT /F1 10 Tf 12 TL 36 %d Td\n", height-40)
		for _, l := range lines {
			fmt.Fprintf(&cs, "(%s) Tj T*\n", escape(l))
		}
		cs.WriteString("ET")
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 %d] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", height, 5+2*i))
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", cs.Len(), cs.String()))
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return buf.Bytes()
}

func escape(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r == '(' || r == ')' || r == '\\':
			sb.WriteByte('\\')
			sb.WriteRune(r)
		case r >= 0x20 && r < 0x7F:
			sb.WriteRune(r)
		case r == '\t':
			sb.WriteString("    ")
		default:
			sb.WriteByte('?')
		}
	}
	return sb.String()
}
