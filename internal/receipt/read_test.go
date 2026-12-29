package receipt_test

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/a-jay98/ledgerlens/internal/receipt"
	"github.com/a-jay98/ledgerlens/internal/statement/statementtest"
)

func need(t *testing.T, bins ...string) {
	t.Helper()
	for _, b := range bins {
		if _, err := exec.LookPath(b); err != nil {
			t.Skipf("%s not installed", b)
		}
	}
}

// testdata/photo is a made-up receipt, drawn and then crumpled, tilted and
// shaded by a script to look like a phone photo.
func checkPhoto(t *testing.T, data []byte) {
	t.Helper()
	r, err := (&receipt.Reader{TempDir: t.TempDir()}).Read(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Balanced() || r.Total != 8495 || r.Tax != 503 {
		t.Errorf("balanced %v, total %d, tax %d", r.Balanced(), r.Total, r.Tax)
	}
	if r.Merchant != "Costco" || !r.Date.Equal(time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("merchant %q, date %v", r.Merchant, r.Date)
	}
	want := []struct {
		code string
		net  int64
		qty  int
	}{{"60357", 799, 1}, {"1234567", 1899, 1}, {"30669", 1098, 2}, {"512515", 2297, 1}, {"998877", 1899, 1}}
	if len(r.Items) != len(want) {
		t.Fatalf("items = %+v", r.Items)
	}
	for i, w := range want {
		it := r.Items[i]
		if it.Code != w.code || it.Net() != w.net || it.Quantity != w.qty {
			t.Errorf("item %d = %+v, want %+v", i, it, w)
		}
		if it.Top <= 0 || it.Bottom <= it.Top || it.Bottom >= 1 {
			t.Errorf("item %d is at %v to %v", i, it.Top, it.Bottom)
		}
	}
	if len(r.View) == 0 {
		t.Error("no cleaned page")
	}
}

func TestReadsAPhonePhoto(t *testing.T) {
	need(t, "tesseract")
	b, err := os.ReadFile("testdata/photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	checkPhoto(t, b)
}

func TestReadsHEIC(t *testing.T) {
	need(t, "tesseract", "heif-dec")
	b, err := os.ReadFile("testdata/photo.heic")
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Sniff(b) != receipt.MediaHEIC {
		t.Fatalf("Sniff = %q", receipt.Sniff(b))
	}
	checkPhoto(t, b)
}

func TestReadsPDFText(t *testing.T) {
	need(t, "pdftotext")
	pdf := statementtest.PDF("COSTCO WHOLESALE\n\n60357 MIXED PEPPER 7.99\n1234567 KS PAPER TWL 10.00 GP\nSUBTOTAL 17.99\nTAX 1.20\n**** TOTAL 19.19\n2026/03/14 14:02")
	r, err := (&receipt.Reader{TempDir: t.TempDir()}).Read(t.Context(), pdf)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Balanced() || r.Total != 1919 || len(r.Items) != 2 || r.View != nil {
		t.Errorf("read %+v", r.Receipt)
	}
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestRefusesOddSizes(t *testing.T) {
	read := func(b []byte) error {
		_, err := (&receipt.Reader{TempDir: t.TempDir()}).Read(t.Context(), b)
		return err
	}
	for _, s := range []image.Point{{1, 1}, {100, 1}, {3000, 1}, {1, 3000}} {
		if err := read(pngOf(t, image.NewGray(image.Rectangle{Max: s}))); !errors.Is(err, receipt.ErrUnreadable) {
			t.Errorf("%v: %v", s, err)
		}
	}
	// 8 bytes a pixel once decoded.
	if err := read(pngOf(t, image.NewGray16(image.Rect(0, 0, 7000, 7000)))); !errors.Is(err, receipt.ErrUnreadable) {
		t.Errorf("a very large deep picture: %v", err)
	}
	need(t, "pdfinfo", "pdftotext", "pdftoppm", "tesseract")
	pdf := func(w, h int) []byte {
		return []byte(fmt.Sprintf("%%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 %d %d]>>endobj\ntrailer<</Root 1 0 R>>\n", w, h))
	}
	for _, s := range []image.Point{{1, 14400}, {14400, 1}, {50, 14400}} {
		if err := read(pdf(s.X, s.Y)); !errors.Is(err, receipt.ErrUnreadable) {
			t.Errorf("PDF page %v: %v", s, err)
		}
	}
}

func TestReadsALongScannedPDF(t *testing.T) {
	need(t, "pdfinfo", "pdftotext", "pdftoppm", "tesseract")
	f, err := os.Open("testdata/photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	src, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	// The photo on top of a strip 14 times as tall as it is wide.
	long := image.NewGray(image.Rect(0, 0, 1500, 21000))
	draw.Draw(long, long.Rect, image.White, image.Point{}, draw.Src)
	draw.Draw(long, src.Bounds(), src, image.Point{}, draw.Src)
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, long, nil); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "%%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n"+
		"3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 225 3150]/Contents 4 0 R/Resources<</XObject<</I 5 0 R>>>>>>endobj\n"+
		"4 0 obj<</Length 28>>stream\nq 225 0 0 3150 0 0 cm /I Do Q\nendstream endobj\n"+
		"5 0 obj<</Type/XObject/Subtype/Image/Width 1500/Height 21000/ColorSpace/DeviceGray/BitsPerComponent 8/Filter/DCTDecode/Length %d>>stream\n", jpg.Len())
	b.Write(jpg.Bytes())
	b.WriteString("\nendstream endobj\ntrailer<</Root 1 0 R>>\n")
	r, err := (&receipt.Reader{TempDir: t.TempDir()}).Read(t.Context(), b.Bytes())
	if err != nil || r.Total != 8495 {
		t.Errorf("total %d, %v", r.Total, err)
	}
}

func TestRefusesWhatIsNotAReceipt(t *testing.T) {
	need(t, "tesseract")
	var blank bytes.Buffer
	if err := jpeg.Encode(&blank, image.NewGray(image.Rect(0, 0, 300, 300)), nil); err != nil {
		t.Fatal(err)
	}
	r, err := (&receipt.Reader{TempDir: t.TempDir()}).Read(t.Context(), blank.Bytes())
	if err == nil && (len(r.Items) > 0 || r.HasTotal) || err != nil && !errors.Is(err, receipt.ErrUnreadable) {
		t.Errorf("a black picture: %+v, %v", r.Receipt, err)
	}
	for _, b := range [][]byte{nil, []byte("hello"), []byte("\xff\xd8\xff broken")} {
		if _, err := (&receipt.Reader{TempDir: t.TempDir()}).Read(t.Context(), b); !errors.Is(err, receipt.ErrUnreadable) {
			t.Errorf("%q: %v", b, err)
		}
	}
}
