package statement_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/a-jay98/ledgerlens/internal/statement"
	"github.com/a-jay98/ledgerlens/internal/statement/statementtest"
)

func extract(t *testing.T, data []byte) (statement.Document, error) {
	t.Helper()
	return (&statement.FileExtractor{}).Extract(context.Background(), "upload.bin", data)
}

func TestExtractPDFThroughPoppler(t *testing.T) {
	data := statementtest.PDF(
		"CARDMEMBER ONE\nDate        Details                 Amount\nJan 05      EXAMPLE CAFE            12.50",
		"Page two (parens) and \\ backslash",
	)
	d, err := extract(t, data)
	if err != nil {
		t.Fatal(err)
	}
	if d.MediaType != statement.MediaPDF || len(d.Pages) != 2 || d.OCR {
		t.Fatalf("doc = %+v", d)
	}
	// Column spacing survives -layout.
	lines := strings.Split(d.Pages[0], "\n")
	if len(lines) < 3 || strings.Index(lines[1], "Details") != strings.Index(lines[2], "EXAMPLE") ||
		strings.Index(lines[1], "Amount") != strings.Index(lines[2], "12.50") {
		t.Fatalf("layout lost:\n%s", d.Pages[0])
	}
	if !strings.Contains(d.Pages[1], "(parens) and \\ backslash") {
		t.Fatalf("escaping lost:\n%s", d.Pages[1])
	}
}

func TestExtractPDFWithoutTextLayer(t *testing.T) {
	d, err := extract(t, statementtest.PDF("", ""))
	if err != nil || d.Pages != nil || d.MediaType != statement.MediaPDF {
		t.Fatalf("got %+v, %v; want a PDF with Pages == nil and no error", d, err)
	}
}

func TestExtractPDFTooManyPages(t *testing.T) {
	pages := make([]string, statement.MaxPDFPages+1)
	for i := range pages {
		pages[i] = "x"
	}
	_, err := extract(t, statementtest.PDF(pages...))
	if !errors.Is(err, statement.ErrUnreadable) {
		t.Fatalf("err = %v, want unreadable", err)
	}
	pages = pages[:statement.MaxPDFPages]
	if d, err := extract(t, statementtest.PDF(pages...)); err != nil || len(d.Pages) != statement.MaxPDFPages {
		t.Fatalf("200 pages: %d pages, %v", len(d.Pages), err)
	}
}

func TestExtractDamagedAndEncryptedPDF(t *testing.T) {
	_, err := extract(t, []byte("%PDF-1.4\nthis is not a pdf\n"))
	if !errors.Is(err, statement.ErrUnreadable) {
		t.Fatalf("damaged: %v", err)
	}
	enc, rerr := os.ReadFile("testdata/encrypted.pdf")
	if rerr != nil {
		t.Fatal(rerr)
	}
	_, err = extract(t, enc)
	var ue *statement.UnreadableError
	if !errors.As(err, &ue) || !strings.Contains(ue.Detail, "password") {
		t.Fatalf("encrypted: %v, want a password detail", err)
	}
}

func TestExtractSniffsByContent(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"ofx1", []byte("OFXHEADER:100\r\nDATA:OFXSGML\r\n\r\n<OFX></OFX>"), statement.MediaOFX},
		{"ofx2", []byte("<?xml version=\"1.0\"?>\n<?OFX OFXHEADER=\"200\"?>\n<OFX></OFX>"), statement.MediaOFX},
		{"ofx bom", []byte("\xef\xbb\xbfOFXHEADER:100\n<OFX>"), statement.MediaOFX},
		{"csv", []byte("Date,Description,Amount\n2025-01-05,EXAMPLE CAFE,-12.50\n"), statement.MediaCSV},
		{"csv semicolon", []byte("Date;Amount\n05/01/2025;-12,50\n"), statement.MediaCSV},
		{"csv named .pdf is still csv", []byte("a,b\n1,2\n"), statement.MediaCSV},
		{"binary", []byte{0, 1, 2, 3, 0xff, 0xfe, 'a', ',', '\n', 'b', ',', '\n'}, ""},
		{"prose", []byte("hello there\nthis has no delimiter\n"), ""},
		{"one line", []byte("a,b,c"), ""},
		{"html", []byte("<html><body>hi</body></html>\n<p>x,y</p>"), ""},
	}
	for _, c := range cases {
		if got := statement.Sniff(c.data); got != c.want {
			t.Errorf("%s: Sniff = %q, want %q", c.name, got, c.want)
		}
	}
	for _, data := range [][]byte{nil, []byte("   "), []byte("hello")} {
		if _, err := extract(t, data); !errors.Is(err, statement.ErrUnreadable) {
			t.Errorf("%q: err = %v, want unreadable", data, err)
		}
	}
	if _, err := extract(t, make([]byte, statement.MaxFileBytes+1)); !errors.Is(err, statement.ErrUnreadable) {
		t.Errorf("oversize: %v", err)
	}
}

func TestExtractCSVEncodings(t *testing.T) {
	want := "Date,Description,Amount\n2025-01-05,CAFÉ €5,-12.50\n"
	for name, data := range map[string][]byte{
		"utf8":      []byte(want),
		"utf8 bom":  []byte("\xef\xbb\xbf" + want),
		"cp1252":    []byte("Date,Description,Amount\n2025-01-05,CAF\xc9 \x805,-12.50\n"),
		"cp1252 nl": []byte(strings.ReplaceAll("Date,Description,Amount\n2025-01-05,CAF\xc9 \x805,-12.50\n", "\n", "\r\n")),
	} {
		d, err := extract(t, data)
		if err != nil || d.MediaType != statement.MediaCSV {
			t.Fatalf("%s: %+v %v", name, d, err)
		}
		if got := strings.ReplaceAll(string(d.Data), "\r\n", "\n"); got != want {
			t.Errorf("%s: Data = %q, want %q", name, got, want)
		}
	}
}

func TestExtractHonoursContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := (&statement.FileExtractor{}).Extract(ctx, "a.pdf", statementtest.PDF("hello"))
	if err == nil || errors.Is(err, statement.ErrUnreadable) {
		t.Fatalf("err = %v, want the context error", err)
	}
}

func FuzzExtract(f *testing.F) {
	f.Add([]byte("a,b\n1,2\n"))
	f.Add([]byte("OFXHEADER:100\n<OFX><A>1</OFX>"))
	f.Add([]byte("\xff\xfe\x00 garbage"))
	f.Fuzz(func(t *testing.T, data []byte) {
		// Skip the PDF branch: it forks a process per input.
		if statement.Sniff(data) == statement.MediaPDF {
			return
		}
		d, err := extract(t, data)
		if err == nil && d.MediaType == "" {
			t.Fatal("success without a media type")
		}
		_ = statement.Redact(d)
	})
}
