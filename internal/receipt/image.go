package receipt

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // decoder
	"math"
)

const (
	maxPixels = 60_000_000 // a 48 MP phone photo fits
	minSide   = 50         // pixels; nothing smaller holds a line of print
	maxDecode = 320 << 20  // bytes of memory decoding may take
	workWidth = 1500       // width of the cleaned page: about 40 px per printed character
	maxWork   = 24_000_000 // pixels of the cleaned page
	maxSide   = 32_000     // tesseract refuses more
)

var errImage = errors.New("not a readable image")

// decode reads a JPEG or PNG as upright grey.
func decode(data []byte) (*image.Gray, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errImage
	}
	if cfg.Width < minSide || cfg.Height < minSide || cfg.Width > maxPixels/cfg.Height ||
		cfg.Width*cfg.Height*decodeCost(cfg, format, data) > maxDecode {
		return nil, errImage
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errImage
	}
	g := toGray(src)
	if format == "jpeg" {
		g = orient(g, exifOrientation(data))
	}
	return g, nil
}

// decodeCost is about how many bytes of memory decoding takes per pixel.
func decodeCost(cfg image.Config, format string, data []byte) int {
	planes := 3
	switch cfg.ColorModel {
	case color.CMYKModel:
		planes = 4
	case color.GrayModel:
		planes = 1
	}
	switch {
	case format == "jpeg" && progressive(data):
		return planes * 5 // four bytes of coefficients for every sample, kept to the end
	case format == "jpeg":
		return planes
	case cfg.ColorModel == color.RGBA64Model || cfg.ColorModel == color.NRGBA64Model || cfg.ColorModel == color.Gray16Model:
		return 8
	}
	return 4
}

// progressive reports whether a JPEG's frame header is a progressive one.
func progressive(b []byte) bool {
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xff {
			i++ // stray bytes between segments, which the decoder skips too
			continue
		}
		m := b[i+1]
		switch {
		case m == 0xc2:
			return true
		case m == 0xc0 || m == 0xc1 || m == 0xda:
			return false
		case m == 0xff:
			i++
		case m == 0 || m == 1 || m >= 0xd0 && m <= 0xd9:
			i += 2
		default:
			i += 2 + int(binary.BigEndian.Uint16(b[i+2:]))
		}
	}
	return false
}

func toGray(src image.Image) *image.Gray {
	b := src.Bounds()
	g := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	switch s := src.(type) {
	case *image.Gray:
		for y := range b.Dy() {
			copy(g.Pix[y*g.Stride:], s.Pix[y*s.Stride:y*s.Stride+b.Dx()])
		}
	case *image.YCbCr: // JPEG: the Y plane is the grey picture
		for y := range b.Dy() {
			copy(g.Pix[y*g.Stride:], s.Y[y*s.YStride:y*s.YStride+b.Dx()])
		}
	default:
		for y := range b.Dy() {
			for x := range b.Dx() {
				r, gr, bl, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
				// Transparent parts of a screenshot are paper.
				v := (299*r + 587*gr + 114*bl) / 1000
				g.SetGray(x, y, color.Gray{Y: uint8((v + 0xffff - a) >> 8)}) //nolint:gosec // premultiplied, so at most 0xffff
			}
		}
	}
	return g
}

// orient applies an EXIF orientation (1 to 8).
func orient(g *image.Gray, o int) *image.Gray {
	if o < 2 || o > 8 {
		return g
	}
	w, h := g.Rect.Dx(), g.Rect.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	d := image.NewGray(image.Rect(0, 0, dw, dh))
	for y := range dh {
		for x := range dw {
			var sx, sy int
			switch o {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			d.Pix[y*d.Stride+x] = g.Pix[sy*g.Stride+sx]
		}
	}
	return d
}

// exifOrientation finds tag 0x0112 in a JPEG's APP1 segment; 1 when absent or damaged.
func exifOrientation(b []byte) int {
	for i := 2; i+4 <= len(b) && b[i] == 0xff; {
		marker, n := b[i+1], int(binary.BigEndian.Uint16(b[i+2:]))
		if marker == 0xda || n < 2 || i+2+n > len(b) {
			return 1
		}
		seg := b[i+4 : i+2+n]
		i += 2 + n
		if marker != 0xe1 || !bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
			continue
		}
		t := seg[6:]
		if len(t) < 8 {
			return 1
		}
		var bo binary.ByteOrder = binary.LittleEndian
		if t[0] == 'M' {
			bo = binary.BigEndian
		}
		off := int64(bo.Uint32(t[4:]))
		if off+2 > int64(len(t)) {
			return 1
		}
		for k := range int64(bo.Uint16(t[off:])) {
			e := off + 2 + 12*k
			if e+12 > int64(len(t)) {
				return 1
			}
			if bo.Uint16(t[e:]) == 0x0112 {
				return int(bo.Uint16(t[e+8:]))
			}
		}
		return 1
	}
	return 1
}

type point struct{ x, y float64 }

// clean turns a photo into a flat, evenly lit, upright page: the paper is found
// and its perspective undone, the lighting divided out and what tilt is left
// removed. A picture that is all paper (a screenshot, a scan) skips the first step.
func clean(g *image.Gray) *image.Gray {
	quad, ok := findPaper(g)
	if !ok {
		w, h := float64(g.Rect.Dx()-1), float64(g.Rect.Dy()-1)
		quad = [4]point{{0, 0}, {w, 0}, {w, h}, {0, h}}
	}
	page := flatten(warp(g, quad))
	if a := tilt(page); math.Abs(a) > 0.0015 {
		page = shear(page, a)
	}
	return page
}

// findPaper looks for the receipt: the largest bright region, and the four
// corners that enclose it. It says no when the picture has no clear paper edge.
func findPaper(g *image.Gray) ([4]point, bool) {
	const side = 400
	w, h := g.Rect.Dx(), g.Rect.Dy()
	step := max(1, max(w, h)/side)
	sw, sh := w/step, h/step
	if sw < 20 || sh < 20 {
		return [4]point{}, false
	}
	small := make([]uint8, sw*sh)
	var hist [256]int
	for y := range sh {
		for x := range sw {
			// The bright end of the block, so that print does not count as background.
			var m uint8
			for _, d := range [5][2]int{{0, 0}, {step / 2, 0}, {0, step / 2}, {step / 2, step / 2}, {step - 1, step - 1}} {
				m = max(m, g.Pix[(y*step+d[1])*g.Stride+x*step+d[0]])
			}
			small[y*sw+x] = m
			hist[m]++
		}
	}
	th, apart := otsu(hist[:], sw*sh)
	if apart < 35 {
		return [4]point{}, false
	}
	// Largest connected bright region.
	label := make([]bool, sw*sh)
	var best []int
	for i := range small {
		if label[i] || small[i] <= th {
			continue
		}
		label[i] = true
		reg := []int{i}
		for k := 0; k < len(reg); k++ {
			x, y := reg[k]%sw, reg[k]/sw
			for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				nx, ny := x+d[0], y+d[1]
				if nx < 0 || ny < 0 || nx >= sw || ny >= sh {
					continue
				}
				if j := ny*sw + nx; !label[j] && small[j] > th {
					label[j] = true
					reg = append(reg, j)
				}
			}
		}
		if len(reg) > len(best) {
			best = reg
		}
	}
	if len(best) < sw*sh/12 || len(best) > sw*sh*93/100 {
		return [4]point{}, false
	}
	// Corners: the extremes along the diagonals, measured along the region's own
	// proportions so that a long narrow strip works like a square.
	minX, maxX, minY, maxY := sw, 0, sh, 0
	for _, i := range best {
		minX, maxX = min(minX, i%sw), max(maxX, i%sw)
		minY, maxY = min(minY, i/sw), max(maxY, i/sw)
	}
	bw, bh := float64(maxX-minX+1), float64(maxY-minY+1)
	var c [4]point
	score := [4]float64{math.Inf(1), math.Inf(1), math.Inf(1), math.Inf(1)}
	for _, i := range best {
		x, y := float64(i%sw), float64(i/sw)
		u, v := (x-float64(minX))/bw, (y-float64(minY))/bh
		for k, s := range [4]float64{u + v, v - u, -u - v, u - v} {
			if s < score[k] {
				score[k], c[k] = s, point{x, y}
			}
		}
	}
	area := math.Abs((c[2].x-c[0].x)*(c[3].y-c[1].y)-(c[3].x-c[1].x)*(c[2].y-c[0].y)) / 2
	// The region has to fill its quadrilateral, or it is not a sheet of paper.
	if area < 1 || float64(len(best)) < 0.8*area || float64(len(best)) > 1.25*area {
		return [4]point{}, false
	}
	// A little inside the edge, which would otherwise be read as strokes.
	mid := point{(c[0].x + c[1].x + c[2].x + c[3].x) / 4, (c[0].y + c[1].y + c[2].y + c[3].y) / 4}
	for k := range c {
		c[k].x += (mid.x - c[k].x) * 0.025
		c[k].y += (mid.y - c[k].y) * 0.01
		c[k].x = (c[k].x + 0.5) * float64(step)
		c[k].y = (c[k].y + 0.5) * float64(step)
	}
	return c, true
}

// otsu returns the threshold that best separates two groups, and how far apart their means are.
func otsu(hist []int, n int) (uint8, float64) {
	var sum float64
	for i, c := range hist {
		sum += float64(i * c)
	}
	var wb, sb, bestVar, apart float64
	var th uint8
	for i, c := range hist {
		wb += float64(c)
		sb += float64(i * c)
		wf := float64(n) - wb
		if wb == 0 || wf == 0 {
			continue
		}
		d := (sum-sb)/wf - sb/wb
		if v := wb * wf * d * d; v > bestVar {
			bestVar, th, apart = v, uint8(i), d //nolint:gosec // below 256
		}
	}
	return th, apart
}

func dist(a, b point) float64 { return math.Hypot(a.x-b.x, a.y-b.y) }

// warp maps the quadrilateral (clockwise from top left) onto a page workWidth wide.
func warp(g *image.Gray, q [4]point) *image.Gray {
	sw := max(dist(q[0], q[1]), dist(q[3], q[2]))
	sh := max(dist(q[0], q[3]), dist(q[1], q[2]))
	w := float64(workWidth)
	h := w * sh / max(sw, 1)
	if w*h > maxWork {
		f := math.Sqrt(maxWork / (w * h))
		w, h = w*f, h*f
	}
	if h > maxSide {
		w, h = w*maxSide/h, maxSide
	}
	return project(g, q, max(1, int(w)), max(1, int(h)))
}

// shrink makes a page w pixels wide, keeping its shape.
func shrink(g *image.Gray, w int) *image.Gray {
	x, y := float64(g.Rect.Dx()-1), float64(g.Rect.Dy()-1)
	return project(g, [4]point{{0, 0}, {x, 0}, {x, y}, {0, y}}, w, max(1, g.Rect.Dy()*w/g.Rect.Dx()))
}

// project draws the quadrilateral q of g onto a page of dw by dh.
func project(g *image.Gray, q [4]point, dw, dh int) *image.Gray {
	w, h := float64(dw), float64(dh)
	sw := max(dist(q[0], q[1]), dist(q[3], q[2]))
	d := image.NewGray(image.Rect(0, 0, dw, dh))

	// Projective map from the unit square to q (Heckbert).
	dx1, dx2, dx3 := q[1].x-q[2].x, q[3].x-q[2].x, q[0].x-q[1].x+q[2].x-q[3].x
	dy1, dy2, dy3 := q[1].y-q[2].y, q[3].y-q[2].y, q[0].y-q[1].y+q[2].y-q[3].y
	det := dx1*dy2 - dx2*dy1
	var m6, m7 float64
	if math.Abs(det) > 1e-9 {
		m6 = (dx3*dy2 - dx2*dy3) / det
		m7 = (dx1*dy3 - dx3*dy1) / det
	}
	m0, m1 := q[1].x-q[0].x+m6*q[1].x, q[3].x-q[0].x+m7*q[3].x
	m3, m4 := q[1].y-q[0].y+m6*q[1].y, q[3].y-q[0].y+m7*q[3].y
	// Averaging over the source area keeps thin strokes when shrinking.
	n := min(4, max(1, int(math.Round(sw/w))))
	for y := range dh {
		for x := range dw {
			var s float64
			for j := range n {
				for i := range n {
					u := (float64(x) + (float64(i)+0.5)/float64(n)) / w
					v := (float64(y) + (float64(j)+0.5)/float64(n)) / h
					z := m6*u + m7*v + 1
					s += sample(g, (m0*u+m1*v+q[0].x)/z, (m3*u+m4*v+q[0].y)/z)
				}
			}
			d.Pix[y*d.Stride+x] = uint8(s / float64(n*n))
		}
	}
	return d
}

func sample(g *image.Gray, x, y float64) float64 {
	w, h := g.Rect.Dx(), g.Rect.Dy()
	x, y = min(max(x, 0), float64(w-1)), min(max(y, 0), float64(h-1))
	x0, y0 := int(x), int(y)
	x1, y1 := min(x0+1, w-1), min(y0+1, h-1)
	fx, fy := x-float64(x0), y-float64(y0)
	p := func(x, y int) float64 { return float64(g.Pix[y*g.Stride+x]) }
	return (p(x0, y0)*(1-fx)+p(x1, y0)*fx)*(1-fy) + (p(x0, y1)*(1-fx)+p(x1, y1)*fx)*fy
}

// flatten divides the lighting out: shadows, creases and grey thermal paper
// become white, and print keeps its contrast to the paper around it.
func flatten(g *image.Gray) *image.Gray {
	const cell = 24
	w, h := g.Rect.Dx(), g.Rect.Dy()
	cw, ch := (w+cell-1)/cell, (h+cell-1)/cell
	bg := make([]float64, cw*ch)
	for cy := range ch {
		for cx := range cw {
			var hist [256]int
			n := 0
			// Neighbouring cells too: a cell full of print has little paper in it.
			for y := max(0, (cy-1)*cell); y < min(h, (cy+2)*cell); y += 2 {
				for x := max(0, (cx-1)*cell); x < min(w, (cx+2)*cell); x += 2 {
					hist[g.Pix[y*g.Stride+x]]++
					n++
				}
			}
			left := n / 5 // the 80th percentile is paper
			v := 255
			for ; v > 1 && left > hist[v]; v-- {
				left -= hist[v]
			}
			bg[cy*cw+cx] = float64(v)
		}
	}
	d := image.NewGray(g.Rect)
	for y := range h {
		fy := min(max((float64(y)+0.5)/cell-0.5, 0), float64(ch-1))
		y0 := int(fy)
		y1 := min(y0+1, ch-1)
		fy -= float64(y0)
		for x := range w {
			fx := min(max((float64(x)+0.5)/cell-0.5, 0), float64(cw-1))
			x0 := int(fx)
			x1 := min(x0+1, cw-1)
			fx -= float64(x0)
			b := (bg[y0*cw+x0]*(1-fx)+bg[y0*cw+x1]*fx)*(1-fy) + (bg[y1*cw+x0]*(1-fx)+bg[y1*cw+x1]*fx)*fy
			v := float64(g.Pix[y*g.Stride+x]) / b
			// Paper noise above 0.88 goes to white; real print is well below.
			d.Pix[y*d.Stride+x] = uint8(min(max((v-0.25)/(0.88-0.25), 0), 1) * 255)
		}
	}
	return d
}

// tilt finds the slope of the text lines (radians, small) as the shear whose
// row sums vary the most: print and gaps then line up with the rows.
func tilt(g *image.Gray) float64 {
	const step = 3
	w, h := g.Rect.Dx()/step, g.Rect.Dy()/step
	type px struct{ x, y int }
	var ink []px
	for y := range h {
		for x := range w {
			if g.Pix[y*step*g.Stride+x*step] < 110 {
				ink = append(ink, px{x, y})
			}
		}
	}
	if len(ink) < 200 {
		return 0
	}
	score := func(a float64) float64 {
		rows := make([]int, h+2*w)
		for _, p := range ink {
			rows[p.y+w+int(math.Round(-a*float64(p.x)))]++
		}
		var s float64
		for i := 1; i < len(rows); i++ {
			d := float64(rows[i] - rows[i-1])
			s += d * d
		}
		return s
	}
	best, at := score(0), 0.0
	for _, r := range [2][2]float64{{0.2, 0.01}, {0.01, 0.0015}} {
		mid := at
		for a := mid - r[0]; a <= mid+r[0]; a += r[1] {
			if s := score(a); s > best {
				best, at = s, a
			}
		}
	}
	return at
}

// shear moves columns up or down so that lines of slope a become level.
func shear(g *image.Gray, a float64) *image.Gray {
	w, h := g.Rect.Dx(), g.Rect.Dy()
	d := image.NewGray(g.Rect)
	for y := range h {
		for x := range w {
			sy := float64(y) + a*(float64(x)-float64(w)/2)
			v := 255.0
			if sy >= 0 && sy <= float64(h-1) {
				v = sample(g, float64(x), sy)
			}
			d.Pix[y*d.Stride+x] = uint8(v)
		}
	}
	return d
}

// turn rotates a page by quarter turns clockwise.
func turn(g *image.Gray, quarters int) *image.Gray {
	return orient(g, [4]int{1, 6, 3, 8}[quarters&3])
}

// view encodes the page for showing next to the lines read from it.
func view(g *image.Gray) ([]byte, error) {
	var b bytes.Buffer
	err := jpeg.Encode(&b, g, &jpeg.Options{Quality: 60})
	return b.Bytes(), err
}
