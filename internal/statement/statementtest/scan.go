package statementtest

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// ScanPDF builds an image-only PDF, one page per argument: each page is drawn
// like PDF draws it, rasterised by pdftoppm at 300 dpi and embedded as a
// greyscale image, so the result has no text layer. An empty page stays white.
// It returns an error rather than failing a test so callers can skip when
// poppler is missing.
func ScanPDF(pages ...string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "ledgerlens-scan-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	src := filepath.Join(dir, "src.pdf")
	if err := os.WriteFile(src, PDF(pages...), 0o600); err != nil {
		return nil, err
	}
	type img struct {
		w, h int
		pix  []byte
	}
	imgs := make([]img, len(pages))
	for i := range pages {
		out := filepath.Join(dir, "p")
		//nolint:gosec // fixed binary, our own temp paths
		if b, err := exec.CommandContext(context.Background(), "pdftoppm", "-r", "300", "-gray", "-f", fmt.Sprint(i+1), "-l", fmt.Sprint(i+1), "-singlefile", src, out).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("pdftoppm: %w: %s", err, b)
		}
		raw, err := os.ReadFile(out + ".pgm") //nolint:gosec // our own temp file
		if err != nil {
			return nil, err
		}
		var w, h, maxv int
		var magic string
		n, err := fmt.Sscanf(string(raw[:min(len(raw), 64)]), "%s\n%d %d\n%d\n", &magic, &w, &h, &maxv)
		if err != nil || n != 4 || magic != "P5" {
			return nil, fmt.Errorf("unexpected pgm header")
		}
		imgs[i] = img{w, h, raw[len(raw)-w*h:]}
	}

	var buf bytes.Buffer
	var offsets []int
	obj := func(dict string, stream []byte) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n", len(offsets))
		if stream == nil {
			fmt.Fprintf(&buf, "%s\nendobj\n", dict)
			return
		}
		fmt.Fprintf(&buf, "%s\nstream\n", dict)
		buf.Write(stream)
		buf.WriteString("\nendstream\nendobj\n")
	}
	buf.WriteString("%PDF-1.4\n")
	kids := ""
	for i := range imgs {
		kids += fmt.Sprintf("%d 0 R ", 3+3*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>", nil)
	obj(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(imgs), kids), nil)
	for i, im := range imgs {
		wpt, hpt := float64(im.w)*72/300, float64(im.h)*72/300
		var z bytes.Buffer
		zw := zlib.NewWriter(&z)
		_, _ = zw.Write(im.pix)
		_ = zw.Close()
		content := fmt.Sprintf("q %.2f 0 0 %.2f 0 0 cm /Im0 Do Q", wpt, hpt)
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /XObject << /Im0 %d 0 R >> >> /Contents %d 0 R >>",
			wpt, hpt, 5+3*i, 4+3*i), nil)
		obj(fmt.Sprintf("<< /Length %d >>", len(content)), []byte(content))
		obj(fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>",
			im.w, im.h, z.Len()), z.Bytes())
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return buf.Bytes(), nil
}
