package inktrace

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strconv"
)

const maxEdges = 300000

// BitmapToPDF traces a transparent PNG with a small palette. The caller
// should keep the original bitmap when the image exceeds the tracing budget.
func BitmapToPDF(ctx context.Context, data []byte, size ...PageSize) ([]byte, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if len(data) > 16<<20 {
		return nil, ErrLimit
	}
	cfg, e := png.DecodeConfig(bytes.NewReader(data))
	if e != nil {
		return nil, e
	}
	w, h := cfg.Width, cfg.Height
	if e = checkSize(w, h); e != nil {
		return nil, e
	}
	im, e := png.Decode(bytes.NewReader(data))
	if e != nil {
		return nil, e
	}
	// Zero padding makes every edge test identical at the page boundary.
	stride := w + 2
	labels := make([]byte, stride*(h+2))
	var colors []uint32
	cache := map[uint32]byte{}
	transparent := false
	nrgba, _ := im.(*image.NRGBA)
	for y := 0; y < h; y++ {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		for x := 0; x < w; x++ {
			var c color.NRGBA
			if nrgba != nil {
				c = nrgba.NRGBAAt(x, y)
			} else {
				c = color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
			}
			if c.A <= 8 {
				transparent = true
				continue
			}
			rgb := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
			label := cache[rgb]
			if label == 0 {
				for i, col := range colors {
					dr, dg, db := int(c.R)-int(col>>16), int(c.G)-int(col>>8&255), int(c.B)-int(col&255)
					if dr*dr+dg*dg+db*db <= 24*24 {
						label = byte(i + 1)
						break
					}
				}
				if label == 0 {
					if len(colors) >= 16 {
						return nil, ErrLimit
					}
					colors = append(colors, rgb)
					label = byte(len(colors))
				}
				if len(cache) < 4096 {
					cache[rgb] = label
				}
			}
			labels[(y+1)*stride+x+1] = label
		}
	}
	if len(colors) == 0 {
		return nil, ErrEmpty
	}
	if !transparent {
		return nil, ErrInvalid
	}
	// Clockwise edges keep foreground on the right. Opposite edges of
	// touching colours belong to separate contours.
	step := [4]int{1, stride, -1, -stride}
	offset := [4]int{0, 1, stride + 1, stride}
	layers := make([]boundary, len(colors))
	for i := range layers {
		layers[i] = boundary{edges: make(map[int]byte)}
	}
	count := 0
	for y := 0; y < h; y++ {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		for x := 0; x < w; x++ {
			p := y*stride + x
			idx := p + stride + 1
			label := labels[idx]
			if label == 0 {
				continue
			}
			l := &layers[label-1]
			for dir, delta := range [4]int{-stride, 1, stride, -1} {
				if labels[idx+delta] == label {
					continue
				}
				count++
				if count > maxEdges {
					return nil, ErrLimit
				}
				v := p + offset[dir]
				if l.edges[v] == 0 {
					l.starts = append(l.starts, v)
				}
				l.edges[v] |= 1 << dir
			}
		}
	}
	var ops bytes.Buffer
	for i, l := range layers {
		setColor(&ops, colors[i])
		for _, start := range l.starts {
			for l.edges[start] != 0 {
				if e = ctx.Err(); e != nil {
					return nil, e
				}
				points, err := l.walk(start, step)
				if err != nil {
					return nil, err
				}
				contour(&ops, points, stride, len(colors) == 1)
				if ops.Len() > maxStream {
					return nil, ErrLimit
				}
			}
		}
		ops.WriteString("f*\n")
	}
	return pdf(w, h, ops.Bytes(), size...)
}

type boundary struct {
	edges  map[int]byte
	starts []int
}

func (l boundary) walk(start int, step [4]int) ([]int, error) {
	var pts []int
	cur, prev := start, -1
	for {
		dir := -1
		for _, d := range [4]int{(prev + 1) & 3, prev & 3, (prev + 3) & 3, (prev + 2) & 3} {
			if l.edges[cur]&(1<<d) != 0 {
				dir = d
				break
			}
		}
		if dir < 0 {
			return nil, ErrInvalid
		}
		l.edges[cur] &^= 1 << dir
		if dir != prev {
			pts = append(pts, cur)
		}
		cur += step[dir]
		if cur == start {
			return pts, nil
		}
		prev = dir
	}
}

// Cut a quarter pixel off short stair steps. Preserve hard rectangular
// corners and shared boundaries, where rounding would open seams.
func contour(b *bytes.Buffer, pts []int, s int, smooth bool) {
	op := " m\n"
	emit := func(x, y float64) {
		var scratch [48]byte
		buf := scratch[:0]
		buf = strconv.AppendFloat(buf, x, 'f', -1, 64)
		buf = append(buf, ' ')
		buf = strconv.AppendFloat(buf, y, 'f', -1, 64)
		buf = append(buf, op...)
		b.Write(buf)
		op = " l\n"
	}
	n := len(pts)
	for i, p := range pts {
		a, c := pts[(i+n-1)%n], pts[(i+1)%n]
		x, y := float64(p%s), float64(p/s)
		if smooth && n > 8 && unit(a-p, s) && unit(c-p, s) {
			for _, q := range [2]int{a, c} {
				emit(x+(float64(q%s)-x)*.25, y+(float64(q/s)-y)*.25)
			}
		} else {
			emit(x, y)
		}
	}
	b.WriteString("h\n")
}
func unit(d, s int) bool { return d == 1 || d == -1 || d == s || d == -s }
