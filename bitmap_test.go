package inktrace

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func sample(n int) []byte {
	m := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 1; y < n-1; y++ {
		for x := 1; x < n-1; x++ {
			d := (x-n/2)*(x-n/2) + (y-n/2)*(y-n/2)
			if d < n*n/5 && d > n*n/8 {
				m.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
			}
		}
	}
	m.SetNRGBA(0, 0, color.NRGBA{A: 8})
	m.SetNRGBA(1, 1, color.NRGBA{A: 9})
	m.SetNRGBA(2, 2, color.NRGBA{A: 255})
	var b bytes.Buffer
	png.Encode(&b, m)
	return b.Bytes()
}
func TestSealHole(t *testing.T) {
	doc, e := BitmapToPDF(context.Background(), sample(64))
	if e != nil {
		t.Fatal(e)
	}
	m := render(t, doc)
	for _, p := range []struct {
		x, y int
		r, g uint32
	}{{32, 32, 65535, 65535}, {32, 6, 65535, 0}, {0, 0, 65535, 65535}, {1, 1, 0, 0}, {2, 2, 0, 0}, {2, 1, 65535, 65535}} {
		r, g, _, _ := m.At(3*p.x+1, 3*p.y+1).RGBA()
		if r != p.r || g != p.g {
			t.Errorf("%v got %d,%d", p, r, g)
		}
	}
}
func TestLimits(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := BitmapToPDF(ctx, sample(20)); e != context.Canceled {
		t.Fatal(e)
	}
	var b bytes.Buffer
	png.Encode(&b, image.NewAlpha(image.Rect(0, 0, 8, 8)))
	if _, e := BitmapToPDF(context.Background(), b.Bytes()); !errors.Is(e, ErrEmpty) {
		t.Fatal(e)
	}
	if checkSize(10000, 10000) != ErrLimit {
		t.Fatal("pixel limit")
	}
}
func BenchmarkSeal(b *testing.B) {
	data := sample(512)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, e := BitmapToPDF(context.Background(), data); e != nil {
			b.Fatal(e)
		}
	}
}
