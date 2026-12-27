package inktrace

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func render(t *testing.T, doc []byte) image.Image {
	t.Helper()
	if bytes.Contains(doc, []byte("/Image")) || !bytes.Contains(doc, []byte("xref")) {
		t.Fatal("expected vector PDF")
	}
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("Poppler missing")
	}
	path := filepath.Join(t.TempDir(), "page")
	cmd := exec.Command("pdftoppm", "-singlefile", "-png", "-r", "216", "-", path)
	cmd.Stdin = bytes.NewReader(doc)
	if out, err := cmd.CombinedOutput(); err != nil || len(out) > 0 {
		t.Fatal(err, string(out))
	}
	raw, err := os.ReadFile(path + ".png")
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return img
}
func TestPage(t *testing.T) {
	doc, err := pdf(20, 40, []byte("0 0 8 8 re f\n"))
	if err != nil {
		t.Fatal(err)
	}
	img := render(t, doc)
	if img.Bounds() != image.Rect(0, 0, 60, 120) {
		t.Fatal(img.Bounds())
	}
	r, _, _, _ := img.At(2, 2).RGBA()
	b, _, _, _ := img.At(2, 114).RGBA()
	if r != 0 || b != 65535 {
		t.Fatal("inverted")
	}
}

func TestSizedPage(t *testing.T) {
	doc, e := pdf(20, 40, []byte("0 0 20 40 re f\n"), PageSize{100, 50})
	if e != nil {
		t.Fatal(e)
	}
	img := render(t, doc)
	if img.Bounds() != image.Rect(0, 0, 300, 150) {
		t.Fatal(img.Bounds())
	}
	r, _, _, _ := img.At(285, 120).RGBA()
	if r != 0 {
		t.Fatal("path not scaled")
	}
}
