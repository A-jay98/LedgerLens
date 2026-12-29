package receipt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/a-jay98/ledgerlens/internal/toolrun"
)

// Media types Sniff recognises.
const (
	MediaPDF  = "application/pdf"
	MediaJPEG = "image/jpeg"
	MediaPNG  = "image/png"
	MediaHEIC = "image/heic"
)

const (
	maxPages    = 5
	maxText     = 2 << 20
	maxPicture  = 64 << 20
	maxInfo     = 64 << 10
	stepTimeout = 90 * time.Second
	// good is a reading worth stopping at even if it does not add up.
	minItems = 1
)

var (
	heifSize = regexp.MustCompile(`(?m)^image: (\d+)x(\d+)`)
	pdfPage  = regexp.MustCompile(`(?m)^Page +(\d+) size: +([\d.]+) x ([\d.]+) pts.*\nPage +\d+ rot: +(\d+)`)

	// ErrUnreadable means the file is not a receipt this package can read.
	ErrUnreadable = errors.New("receipt: unreadable")
	// ErrUnavailable means a program needed to read it is not installed.
	ErrUnavailable = errors.New("receipt: reading is not available on this server")
)

// Sniff classifies a file by content; empty when it is none of the kinds read here.
func Sniff(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return MediaJPEG
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return MediaPNG
	case len(b) > 12 && string(b[4:8]) == "ftyp":
		switch string(b[8:12]) {
		case "heic", "heix", "heim", "heis", "hevc", "hevx", "mif1", "msf1":
			return MediaHEIC
		}
	case bytes.Contains(b[:min(len(b), 1024)], []byte("%PDF-")):
		return MediaPDF
	}
	return ""
}

// Result is a reading with the cleaned page it came from.
type Result struct {
	Receipt
	// View is the cleaned page as JPEG, nil when the text did not come from a
	// picture. Item positions are fractions of its height.
	View []byte
}

// Reader reads receipts with poppler, libheif and tesseract from PATH.
type Reader struct {
	// TempDir is where private working directories go; empty means os.TempDir.
	TempDir string
}

// Read reads one receipt file. Errors matching ErrUnreadable are about the
// file; others (a missing program, a cancelled context) are not.
func (x *Reader) Read(ctx context.Context, data []byte) (Result, error) {
	dir, err := os.MkdirTemp(x.TempDir, "ledgerlens-receipt-")
	if err != nil {
		return Result{}, fmt.Errorf("receipt: temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	switch Sniff(data) {
	case MediaPDF:
		return x.readPDF(ctx, dir, data)
	case MediaHEIC:
		if data, err = convertHEIC(ctx, dir, data); err != nil {
			return Result{}, err
		}
	case MediaJPEG, MediaPNG:
	default:
		return Result{}, ErrUnreadable
	}
	g, err := decode(data)
	if err != nil {
		return Result{}, ErrUnreadable
	}
	return readPage(ctx, dir, clean(g))
}

func run(ctx context.Context, dir string, maxOut int, bin string, args ...string) ([]byte, error) {
	out, err := toolrun.Run(ctx, dir, stepTimeout, maxOut, bin, args...)
	switch {
	case errors.Is(err, toolrun.ErrUnavailable):
		return nil, fmt.Errorf("%w: %s", ErrUnavailable, bin)
	case errors.Is(err, toolrun.ErrFailed), errors.Is(err, toolrun.ErrTimeout), errors.Is(err, toolrun.ErrOutput):
		return nil, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	return out, err
}

// load reads a picture a program wrote into our directory.
func load(path string) ([]byte, error) {
	if st, err := os.Stat(path); err != nil || st.Size() > maxPicture {
		return nil, ErrUnreadable
	}
	return os.ReadFile(path) //nolint:gosec // our own temp file
}

func convertHEIC(ctx context.Context, dir string, data []byte) ([]byte, error) {
	in, out := filepath.Join(dir, "in.heic"), filepath.Join(dir, "heic.jpg")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return nil, err
	}
	// Converting takes memory for every pixel, so ask for the size first.
	info, err := run(ctx, dir, maxInfo, "heif-info", in)
	if err != nil {
		return nil, err
	}
	sizes := heifSize.FindAllSubmatch(info, -1)
	for _, m := range sizes {
		w, _ := strconv.Atoi(string(m[1]))
		h, _ := strconv.Atoi(string(m[2]))
		if w < minSide || h < minSide || w > maxPixels/h {
			return nil, ErrUnreadable
		}
	}
	if len(sizes) == 0 || len(sizes) > maxPages {
		return nil, ErrUnreadable
	}
	if _, err := run(ctx, dir, 1<<16, "heif-dec", "-q", "92", in, out); err != nil {
		return nil, err
	}
	if len(sizes) > 1 { // then each gets a number; the first is the photo
		out = filepath.Join(dir, "heic-1.jpg")
	}
	return load(out)
}

func (x *Reader) readPDF(ctx context.Context, dir string, data []byte) (Result, error) {
	in := filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return Result{}, err
	}
	last := strconv.Itoa(maxPages)
	text, err := run(ctx, dir, maxText, "pdftotext", "-layout", "-l", last, in, "-")
	if err != nil {
		return Result{}, err
	}
	if len(bytes.TrimSpace(text)) > 40 {
		var lines []Line
		for _, l := range strings.Split(strings.ReplaceAll(string(text), "\f", "\n"), "\n") {
			lines = append(lines, Line{Text: l})
		}
		return Result{Receipt: Parse(lines)}, nil
	}
	// A scan: its pages one under the other are one receipt. The file says how
	// large a page is drawn, so the size is worked out here and not left to it.
	info, err := run(ctx, dir, maxInfo, "pdfinfo", "-f", "1", "-l", last, in)
	if err != nil {
		return Result{}, err
	}
	var pages []*image.Gray
	for _, m := range pdfPage.FindAllSubmatch(info, -1) {
		pw, _ := strconv.ParseFloat(string(m[2]), 64)
		ph, _ := strconv.ParseFloat(string(m[3]), 64)
		if turn := string(m[4]); turn == "90" || turn == "270" {
			pw, ph = ph, pw
		}
		if pw < 1 || ph < 1 {
			return Result{}, ErrUnreadable
		}
		w := min(workWidth, math.Sqrt(maxWork*pw/ph), maxSide*pw/ph)
		if w < minSide || w*ph/pw < minSide {
			return Result{}, ErrUnreadable
		}
		n := string(m[1])
		out := filepath.Join(dir, "p"+n)
		if _, err := run(ctx, dir, 1<<10, "pdftoppm", "-scale-to-x", strconv.Itoa(int(w)), "-scale-to-y", strconv.Itoa(int(w*ph/pw)),
			"-gray", "-png", "-singlefile", "-f", n, "-l", n, in, out); err != nil {
			return Result{}, err
		}
		b, err := load(out + ".png")
		if err != nil {
			return Result{}, err
		}
		g, err := decode(b)
		if err != nil {
			return Result{}, ErrUnreadable
		}
		pages = append(pages, clean(g))
	}
	if len(pages) == 0 {
		return Result{}, ErrUnreadable
	}
	return readPage(ctx, dir, stack(pages))
}

// stack puts pages under each other at one width, narrower when they are long
// together, so that none is left out.
func stack(pages []*image.Gray) *image.Gray {
	if len(pages) == 1 {
		return pages[0]
	}
	tall := 0.0 // height for a width of one
	for _, p := range pages {
		tall += float64(p.Rect.Dy()) / float64(p.Rect.Dx())
	}
	w := max(1, int(min(workWidth, math.Sqrt(maxWork/tall), maxSide/tall)))
	h := 0
	for i, p := range pages {
		if p.Rect.Dx() != w {
			pages[i] = shrink(p, w)
		}
		h += pages[i].Rect.Dy()
	}
	d := image.NewGray(image.Rect(0, 0, w, h))
	for i := range d.Pix {
		d.Pix[i] = 255
	}
	y := 0
	for _, p := range pages {
		for r := range p.Rect.Dy() {
			copy(d.Pix[(y+r)*d.Stride:], p.Pix[r*p.Stride:r*p.Stride+p.Rect.Dx()])
		}
		y += p.Rect.Dy()
	}
	return d
}

// readPage reads a cleaned page. The receipt's own arithmetic says whether a
// reading is right, so readings are made until one adds up; when none does,
// they correct each other where that makes the sums work, and the best is kept.
func readPage(ctx context.Context, dir string, page *image.Gray) (Result, error) {
	var got []Receipt
	try := func(g *image.Gray, psm string) (bool, error) {
		lines, err := ocr(ctx, dir, g, psm)
		if err != nil {
			return false, err
		}
		r := Parse(lines)
		got = append(got, r)
		return r.Balanced() && !r.unsure(), nil
	}
	ok, err := try(page, "6")
	if err != nil {
		return Result{}, err
	}
	if !ok && len(got[0].Items) < minItems && !got[0].HasTotal {
		// Nothing like a receipt: the photo may be lying on its side or upside down.
		for q := 1; q < 4 && !ok; q++ {
			t := turn(page, q)
			t = warp(t, [4]point{{0, 0}, {float64(t.Rect.Dx() - 1), 0}, {float64(t.Rect.Dx() - 1), float64(t.Rect.Dy() - 1)}, {0, float64(t.Rect.Dy() - 1)}})
			if ok, err = try(t, "6"); err != nil {
				return Result{}, err
			}
			if r := got[len(got)-1]; ok || len(r.Items) >= minItems && r.HasTotal {
				page, got = t, []Receipt{r}
				break
			}
		}
	}
	if !ok {
		if ok, err = try(page, "4"); err != nil {
			return Result{}, err
		}
	}
	if !ok {
		if _, err = try(soften(page), "6"); err != nil {
			return Result{}, err
		}
	}
	r := reconcile(got)
	if len(r.Items) == 0 && !r.HasTotal {
		return Result{}, ErrUnreadable
	}
	v, err := view(page)
	if err != nil {
		return Result{}, err
	}
	return Result{Receipt: r, View: v}, nil
}

// soften blurs a page slightly: a second opinion on broken or noisy print.
func soften(g *image.Gray) *image.Gray {
	w, h := g.Rect.Dx(), g.Rect.Dy()
	d := image.NewGray(g.Rect)
	copy(d.Pix, g.Pix)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			s := 0
			for j := -1; j <= 1; j++ {
				o := (y+j)*g.Stride + x
				s += int(g.Pix[o-1]) + 2*int(g.Pix[o]) + int(g.Pix[o+1])
				if j == 0 {
					s += int(g.Pix[o-1]) + 2*int(g.Pix[o]) + int(g.Pix[o+1])
				}
			}
			d.Pix[y*d.Stride+x] = uint8(s / 16) //nolint:gosec // a mean of bytes
		}
	}
	return d
}

func (r Receipt) unsure() bool {
	for _, i := range r.Items {
		if i.Unsure {
			return true
		}
	}
	return false
}

// ocr runs tesseract over a page and returns its lines, top to bottom.
func ocr(ctx context.Context, dir string, g *image.Gray, psm string) ([]Line, error) {
	in := filepath.Join(dir, "page.pgm")
	w, h := g.Rect.Dx(), g.Rect.Dy()
	b := append([]byte(fmt.Sprintf("P5\n%d %d\n255\n", w, h)), g.Pix...)
	if err := os.WriteFile(in, b, 0o600); err != nil {
		return nil, err
	}
	out, err := run(ctx, dir, maxText, "tesseract", in, "stdout", "--dpi", "300", "--psm", psm, "tsv")
	if err != nil {
		return nil, err
	}
	return linesOf(string(out), h), nil
}

// linesOf puts tesseract's words back into lines.
func linesOf(tsv string, height int) []Line {
	type acc struct {
		text        strings.Builder
		top, bottom int
	}
	var out []Line
	cur, key := acc{}, ""
	flush := func() {
		if cur.text.Len() > 0 {
			out = append(out, Line{Text: cur.text.String(), Top: float64(cur.top) / float64(height), Bottom: float64(cur.bottom) / float64(height)})
		}
		cur = acc{}
	}
	for _, row := range strings.Split(tsv, "\n") {
		f := strings.SplitN(row, "\t", 12)
		if len(f) != 12 || f[0] != "5" || strings.TrimSpace(f[11]) == "" {
			continue
		}
		if k := f[1] + "/" + f[2] + "/" + f[3] + "/" + f[4]; k != key {
			flush()
			key = k
		}
		top, _ := strconv.Atoi(f[7])
		hgt, _ := strconv.Atoi(f[9])
		if cur.text.Len() == 0 {
			cur.top, cur.bottom = top, top+hgt
		} else {
			cur.text.WriteByte(' ')
			cur.top, cur.bottom = min(cur.top, top), max(cur.bottom, top+hgt)
		}
		cur.text.WriteString(strings.TrimSpace(f[11]))
	}
	flush()
	return out
}
