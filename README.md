# inktrace

Pure Go tracing for transparent PNG stamps and handwritten ink. Both entry points return a single-page PDF with vector paths, a transparent background and one PDF point per input unit.

```go
import "github.com/Insua/inktrace"

doc, err := inktrace.BitmapToPDF(ctx, pngBytes)
doc, err = inktrace.SVGToPDF(ctx, svgBytes)
```

Keep the original image for fallback. PNG tracing drops alpha values up to 8 and makes remaining ink opaque. It groups nearby colours and follows pixel boundaries, retaining holes and trimming short stair steps. Opaque backgrounds, photos and images with more than 16 colour groups are outside its scope. PNG limits are 16 MiB, 8,388,608 pixels, 12,000 per side and 300,000 exposed edges.

## Ink format

```xml
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 80">
  <path fill="#112233" d="M10 20 C20 10 40 20 50 40 L10 30 Z"/>
  <circle fill="#112233" cx="70" cy="20" r="3"/>
</svg>
```

The 2 MiB SVG subset uses integer viewport dimensions, absolute uppercase M, L, C, Z commands, whitespace-separated coordinates, nonzero fills and six-digit RGB colours. Close every subpath. Omit XML declarations, styling, transforms, text, references and scripts. Use MatchesPreview with the original decoded image to check the crop and approximate visible appearance before accepting a second representation.

Run `go test -race ./...` and `go test -bench . -benchmem`. Install Poppler for rendered-output tests.

Supply an optional third argument such as `inktrace.PageSize{Width: 100, Height: 50}` to fit the entire source to a specific PDF rectangle. Both dimensions must be positive and at most 14,400 points. For a proportional fit, choose dimensions with the same ratio as the input.
