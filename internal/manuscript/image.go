package manuscript

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"
	"unicode/utf8"

	_ "golang.org/x/image/webp"
)

type asset struct {
	Image
	id, name string
	used     bool
}

// The fallback uses only generated elements and escaped character data. SVG
// from the work directory is never accepted, even with a raster extension.
func titleCover(title, author string) Image {
	var svg strings.Builder
	svg.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 900"><rect width="600" height="900" fill="#f6f2e7"/>`)
	// Keep the type large on thumbnails, within a 780-unit title area.
	columns := func(s string, x, y, size, rows, maxCols int) {
		chars := []rune(s)
		if len(chars) > rows*maxCols {
			chars = chars[:rows*maxCols]
			chars[len(chars)-1] = '…'
		}
		for len(chars) > 0 {
			n := min(len(chars), rows)
			fmt.Fprintf(&svg, `<text x="%d" y="%d" writing-mode="vertical-rl" font-size="%d">%s</text>`, x, y, size, escape(string(chars[:n])))
			chars = chars[n:]
			x -= size * 3 / 2
		}
	}
	length := min(utf8.RuneCountInString(title), 51)
	count, size := 1, 96
	switch {
	case length > 26:
		count, size = 3, 56
	case length > 10:
		count, size = 2, 72
	}
	rows := max(1, (length+count-1)/count)
	size = min(size, 780/rows)
	columns(title, 390+(count-1)*size*3/4, 60, size, rows, count)
	nameLength := max(1, min(utf8.RuneCountInString(author), 21))
	columns(author, 130, 240, min(56, 600/nameLength), 21, 1)
	svg.WriteString("</svg>")
	return Image{"image/svg+xml", []byte(svg.String())}
}

func (r *renderer) picture(name string) *asset {
	if r.remaining < 0 {
		return nil
	}
	a, seen := r.byPath[name]
	if !seen {
		b, err := r.read(name, 5<<20)
		if err != nil {
			r.issue(true, "画像を読めません: "+err.Error())
			r.byPath[name] = nil
			return nil
		}
		if len(b) > r.remaining {
			r.remaining = -1
			r.issue(true, "画像の合計が 20 MiB を超えています")
			return nil
		}
		cfg, kind, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || (kind != "png" && kind != "jpeg" && kind != "webp") || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 16000000/cfg.Height {
			r.issue(true, "画像は 1600 万画素以内の PNG、JPEG、WebP にしてください")
			r.byPath[name] = nil
			return nil
		}
		if _, _, err = image.Decode(bytes.NewReader(b)); err != nil {
			r.issue(true, "壊れた画像です")
			r.byPath[name] = nil
			return nil
		}
		id := fmt.Sprintf("image%d", len(r.assets)+1)
		a = &asset{Image: Image{"image/" + kind, b}, id: id, name: id + "." + kind}
		r.assets = append(r.assets, a)
		r.byPath[name] = a
	}
	if a == nil {
		r.issue(true, "使えない画像です")
		return nil
	}
	// Each occurrence expands into a separate data URL in the preview.
	r.remaining -= len(a.Data)
	if r.remaining < 0 {
		r.issue(true, "画像の合計が 20 MiB を超えています")
		return nil
	}
	return a
}

func (im Image) dataURL() string {
	return "data:" + im.MediaType + ";base64," + base64.StdEncoding.EncodeToString(im.Data)
}
