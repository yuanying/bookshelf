package manuscript

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"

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
	return Image{"image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 900"><rect width="600" height="900" fill="#f6f2e7"/><text x="380" y="60" writing-mode="vertical-rl" font-size="42">` + escape(title) + `</text><text x="150" y="430" writing-mode="vertical-rl" font-size="28">` + escape(author) + `</text></svg>`)}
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
