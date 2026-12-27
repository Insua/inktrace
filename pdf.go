// Package inktrace renders transparent ink and stamps as single-page vector PDFs.
package inktrace

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"strconv"
)

var (
	ErrLimit   = errors.New("inktrace: complexity limit exceeded")
	ErrEmpty   = errors.New("inktrace: no visible ink")
	ErrInvalid = errors.New("inktrace: unsupported input")
)

const (
	maxPixels    = 8 << 20
	maxDimension = 12000
	maxStream    = 16 << 20
)

func checkSize(w, h int) error {
	if w <= 0 || h <= 0 {
		return ErrInvalid
	}
	if w > maxDimension || h > maxDimension || w*h > maxPixels {
		return ErrLimit
	}
	return nil
}
func number(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
func setColor(b *bytes.Buffer, rgb uint32) {
	for _, s := range []uint{16, 8, 0} {
		b.WriteString(strconv.FormatFloat(float64(rgb>>s&255)/255, 'f', 5, 64))
		b.WriteByte(' ')
	}
	b.WriteString("rg\n")
}
func pdf(w, h int, ops []byte) ([]byte, error) {
	if len(ops) == 0 {
		return nil, ErrEmpty
	}
	if len(ops) > maxStream {
		return nil, ErrLimit
	}
	var stream, b bytes.Buffer
	z, _ := zlib.NewWriterLevel(&stream, zlib.BestSpeed)
	fmt.Fprintf(z, "1 0 0 -1 0 %d cm\n", h)
	z.Write(ops)
	z.Close()
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	var offsets []int
	object := func(body string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n<< %s >>\n", len(offsets), body)
	}
	object("/Type /Catalog /Pages 2 0 R")
	b.WriteString("endobj\n")
	object("/Type /Pages /Kids [3 0 R] /Count 1")
	b.WriteString("endobj\n")
	object(fmt.Sprintf("/Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Resources << >> /Contents 4 0 R", w, h))
	b.WriteString("endobj\n")
	object(fmt.Sprintf("/Length %d /Filter /FlateDecode", stream.Len()))
	b.WriteString("stream\n")
	b.Write(stream.Bytes())
	b.WriteString("\nendstream\nendobj\n")
	xref := b.Len()
	b.WriteString("xref\n0 5\n0000000000 65535 f \n")
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size 5 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)
	return b.Bytes(), nil
}
