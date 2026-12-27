package inktrace

import (
	"bytes"
	"context"
	"encoding/xml"
	"image"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"

	"golang.org/x/image/vector"
)

const MaxSVGBytes = 2 << 20
const namespace = "http://www.w3.org/2000/svg"

// SVGToPDF accepts only closed absolute M/L/C/Z paths and solid circles.
func SVGToPDF(ctx context.Context, src []byte, size ...PageSize) ([]byte, error) {
	p, e := parse(ctx, src, nil)
	if e != nil {
		return nil, e
	}
	return pdf(p.w, p.h, p.ops.Bytes(), size...)
}

// MatchesPreview checks the crop, coverage and colours before accepting a
// client's vector alternative. Small edge differences arise from antialiasing.
func MatchesPreview(ctx context.Context, src []byte, preview image.Image) bool {
	if preview == nil {
		return false
	}
	bounds := preview.Bounds()
	if checkSize(bounds.Dx(), bounds.Dy()) != nil {
		return false
	}
	mask := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	if _, e := parse(ctx, src, mask); e != nil {
		return false
	}
	var diff, total int64
	for y := 0; y < bounds.Dy(); y++ {
		if ctx.Err() != nil {
			return false
		}
		for x := 0; x < bounds.Dx(); x++ {
			r, g, b, a := preview.At(x+bounds.Min.X, y+bounds.Min.Y).RGBA()
			c := mask.RGBAAt(x, y)
			delta := func(v uint32, u byte) int64 { return int64(math.Abs(float64(v>>8) - float64(u))) }
			d := delta(a, c.A) + delta(r, c.R) + delta(g, c.G) + delta(b, c.B)
			// Every visible mark needs a counterpart, even when most of
			// the page matches. Allow a pixel for rasterizer differences.
			if c.A > 32 && a>>8 <= 8 && !nearInk(preview, x+bounds.Min.X, y+bounds.Min.Y) ||
				a>>8 > 32 && c.A <= 8 && !nearInk(mask, x, y) {
				return false
			}
			if a>>8 > 192 && c.A > 192 {
				for _, pair := range [][2]uint32{{r, uint32(c.R)}, {g, uint32(c.G)}, {b, uint32(c.B)}} {
					if math.Abs(float64(pair[0])/float64(a)-float64(pair[1])/float64(c.A)) > .2 {
						return false
					}
				}
			}
			if d > 600 {
				return false
			}
			diff += d
			total += int64(a>>8) + int64(c.A)
		}
	}
	return total > 0 && diff*10 <= total*3
}

func nearInk(m image.Image, x, y int) bool {
	for j := y - 1; j <= y+1; j++ {
		for i := x - 1; i <= x+1; i++ {
			if image.Pt(i, j).In(m.Bounds()) {
				_, _, _, a := m.At(i, j).RGBA()
				if a>>8 > 8 {
					return true
				}
			}
		}
	}
	return false
}

type page struct {
	w, h   int
	ops    bytes.Buffer
	mask   *image.RGBA
	raster vector.Rasterizer
	work   int
	travel float64
}

func parse(ctx context.Context, src []byte, mask *image.RGBA) (*page, error) {
	if len(src) > MaxSVGBytes {
		return nil, ErrLimit
	}
	if bytes.ContainsAny(src, "&!") {
		return nil, ErrInvalid
	}
	p := &page{mask: mask}
	dec := xml.NewDecoder(bytes.NewReader(src))
	depth := 0
	for {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		tok, e := dec.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, ErrInvalid
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Space != "" && t.Name.Space != namespace {
				return nil, ErrInvalid
			}
			a := map[string]string{}
			for _, v := range t.Attr {
				if v.Name.Space != "" || len(a) >= 5 {
					return nil, ErrInvalid
				}
				if _, ok := a[v.Name.Local]; ok {
					return nil, ErrInvalid
				}
				a[v.Name.Local] = v.Value
			}
			switch {
			case depth == 0 && p.w == 0 && t.Name.Local == "svg":
				if ns, ok := a["xmlns"]; ok {
					if ns != namespace {
						return nil, ErrInvalid
					}
					delete(a, "xmlns")
				}
				box := strings.Fields(a["viewBox"])
				if len(a) != 1 || len(box) != 4 || box[0] != "0" || box[1] != "0" {
					return nil, ErrInvalid
				}
				p.w, _ = strconv.Atoi(box[2])
				p.h, _ = strconv.Atoi(box[3])
				if e = checkSize(p.w, p.h); e != nil {
					return nil, e
				}
				if mask != nil && mask.Bounds() != image.Rect(0, 0, p.w, p.h) {
					return nil, ErrInvalid
				}
			case depth == 1:
				if e = p.shape(ctx, t.Name.Local, a); e != nil {
					return nil, e
				}
				if p.ops.Len() > maxStream {
					return nil, ErrLimit
				}
			default:
				return nil, ErrInvalid
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return nil, ErrInvalid
			}
		default:
			return nil, ErrInvalid
		}
	}
	if depth != 0 || (mask == nil && p.ops.Len() == 0) {
		return nil, ErrEmpty
	}
	return p, nil
}

type segment struct {
	op     byte
	points [6]float64
}

func scalar(s string) (float64, bool) {
	v, e := strconv.ParseFloat(s, 64)
	return math.Round(v*1000) / 1000, e == nil && math.Abs(v) <= 24000 && len(s) <= 24
}
func path(d string) ([]segment, error) {
	// Whitespace separates coordinates. Command letters can touch numbers.
	var out []segment
	open := false
	count := 0
	for d = strings.TrimSpace(d); len(d) > 0; d = strings.TrimSpace(d) {
		s := segment{op: d[0]}
		d = d[1:]
		n := 0
		switch {
		case s.op == 'M' && !open:
			open = true
			count = 0
			n = 2
		case s.op == 'L' && open:
			n = 2
			count++
		case s.op == 'C' && open:
			n = 6
			count += 2
		case s.op == 'Z' && open && count >= 2:
			open = false
		default:
			return nil, ErrInvalid
		}
		for i := 0; i < n; i++ {
			d = strings.TrimLeft(d, " \t\n\r")
			j := strings.IndexAny(d, " MLCZ\t\r\n")
			if j < 0 {
				j = len(d)
			}
			v, ok := scalar(d[:j])
			if !ok {
				return nil, ErrInvalid
			}
			s.points[i] = v
			d = d[j:]
		}
		out = append(out, s)
		if len(out) > 32000 {
			return nil, ErrLimit
		}
	}
	if open || len(out) == 0 {
		return nil, ErrInvalid
	}
	return out, nil
}

func (p *page) shape(ctx context.Context, name string, a map[string]string) error {
	fill := a["fill"]
	if len(fill) != 7 || fill[0] != '#' {
		return ErrInvalid
	}
	rgb, e := strconv.ParseUint(fill[1:], 16, 24)
	if e != nil {
		return ErrInvalid
	}
	var parts []segment
	var circle string
	switch {
	case name == "circle" && len(a) == 4:
		x, okX := scalar(a["cx"])
		y, okY := scalar(a["cy"])
		r, okR := scalar(a["r"])
		if !okX || !okY || !okR || r <= 0 || r > 12000 {
			return ErrInvalid
		}
		if p.mask == nil {
			// Reuse a unit circle in local coordinates. Repeated curves compress
			// much better than four sets of absolute control points per sample.
			circle = "q " + number(r) + " 0 0 " + number(r) + " " + number(x) + " " + number(y) + " cm\n" +
				"1 0 m 1 .552285 .552285 1 0 1 c -.552285 1 -1 .552285 -1 0 c -1 -.552285 -.552285 -1 0 -1 c .552285 -1 1 -.552285 1 0 c h f Q\n"
		}
		k := r * .55228475
		parts = []segment{
			{'M', [6]float64{x + r, y}},
			{'C', [6]float64{x + r, y + k, x + k, y + r, x, y + r}},
			{'C', [6]float64{x - k, y + r, x - r, y + k, x - r, y}},
			{'C', [6]float64{x - r, y - k, x - k, y - r, x, y - r}},
			{'C', [6]float64{x + k, y - r, x + r, y - k, x + r, y}},
			{op: 'Z'}}
	case name == "path" && len(a) == 2:
		parts, e = path(a["d"])
		if e != nil {
			return e
		}
	default:
		return ErrInvalid
	}
	// Clipping alone cannot bound the cost of repeatedly crossing a page.
	box := image.Rectangle{}
	var startX, startY, prevX, prevY float64
	for idx, s := range parts {
		if idx%128 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		if s.op == 'Z' {
			p.travel += math.Abs(startX-prevX) + math.Abs(startY-prevY)
		}

		for j := 0; j < arity(s.op); j += 2 {
			x, y := s.points[j], s.points[j+1]
			if s.op == 'M' {
				startX, startY = x, y
			} else {
				p.travel += math.Abs(x-prevX) + math.Abs(y-prevY)
			}
			prevX, prevY = x, y
			box = box.Union(image.Rect(int(math.Floor(x)), int(math.Floor(y)), int(math.Ceil(x))+1, int(math.Ceil(y))+1))
		}
	}
	if p.travel > 8<<20 {
		return ErrLimit
	}
	box = box.Intersect(image.Rect(0, 0, p.w, p.h))
	if box.Empty() {
		return ErrInvalid
	}
	if p.mask == nil {
		setColor(&p.ops, uint32(rgb))
		if circle != "" {
			p.ops.WriteString(circle)
			return nil
		}
		for _, s := range parts {
			for j := 0; j < arity(s.op); j++ {
				p.ops.WriteString(number(s.points[j]))
				p.ops.WriteByte(' ')
			}
			p.ops.WriteByte(map[byte]byte{'M': 'm', 'L': 'l', 'C': 'c', 'Z': 'h'}[s.op])
			p.ops.WriteByte('\n')
		}
		p.ops.WriteString("f\n")
		return nil
	}
	p.work += box.Dx() * box.Dy()
	if p.work > 32<<20 {
		return ErrLimit
	}
	z := &p.raster
	z.Reset(box.Dx(), box.Dy())
	for i, s := range parts {
		if i%128 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		var v [6]float32
		for i := 0; i < arity(s.op); i += 2 {
			v[i] = float32(s.points[i]) - float32(box.Min.X)
			v[i+1] = float32(s.points[i+1]) - float32(box.Min.Y)
		}
		switch s.op {
		case 'M':
			z.MoveTo(v[0], v[1])
		case 'L':
			z.LineTo(v[0], v[1])
		case 'C':
			z.CubeTo(v[0], v[1], v[2], v[3], v[4], v[5])
		case 'Z':
			z.ClosePath()
		}
	}
	z.Draw(p.mask, box, image.NewUniform(color.RGBA{byte(rgb >> 16), byte(rgb >> 8), byte(rgb), 255}), image.Point{})
	return nil
}
func arity(op byte) int {
	if op == 'Z' {
		return 0
	}
	if op == 'C' {
		return 6
	}
	return 2
}
