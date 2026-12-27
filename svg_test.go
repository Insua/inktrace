package inktrace

import (
	"context"
	"image"
	"image/draw"
	"strings"
	"testing"
)

const ink = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><path fill="#ff0000" d="M1 1 L10 1 C10 2 12 11 1 10 Z"/><circle cx="24" cy="24" r="3" fill="#111111"/></svg>`

func TestInk(t *testing.T) {
	pdf, e := SVGToPDF(context.Background(), []byte(ink))
	if e != nil {
		t.Fatal(e)
	}
	img := render(t, pdf)
	r, g, _, _ := img.At(12, 12).RGBA()
	if r != 65535 || g != 0 {
		t.Fatal("path")
	}
	r, g, _, _ = img.At(72, 72).RGBA()
	if r != 0x1111 || g != r {
		t.Fatal("circle", r, g)
	}
}
func TestRejectSVG(t *testing.T) {
	for _, bad := range []string{"<script/>", "<image href='file:x'/>", "<!DOCTYPE svg>", "&xx;", "<path fill='red' d='M1 2 Z'/>", "<path fill='#123456' d='L1 2 Z'/>", "<circle cx='1e99' cy='0' r='1' fill='#000000'/>"} {
		if _, e := SVGToPDF(context.Background(), []byte(strings.Replace(ink, "</svg>", bad+"</svg>", 1))); e == nil {
			t.Error(bad)
		}
	}
}
func TestPreview(t *testing.T) {
	ctx := context.Background()
	m := image.NewRGBA(image.Rect(0, 0, 20, 20))
	draw.Draw(m, image.Rect(2, 2, 12, 12), image.Black, image.Point{}, draw.Src)
	src := []byte(`<svg viewBox="0 0 20 20"><path fill="#000000" d="M2 2L12 2L12 12L2 12Z"/></svg>`)
	if !MatchesPreview(ctx, src, m) {
		t.Fatal("expected exact preview")
	}
	draw.Draw(m, m.Bounds(), image.White, image.Point{}, draw.Src)
	if MatchesPreview(ctx, src, m) {
		t.Fatal("different preview")
	}
}
