package main

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/yuanying/bookshelf/internal/catalog"
	"github.com/yuanying/bookshelf/internal/model"
)

var coverTypes = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml",
}

// A Kindle cover is about 1 MB. The shelf asks for one of these widths instead.
var coverWidths = map[string]int{"160": 160, "320": 320, "640": 640}

// coverCache keeps the shrunken covers in memory. They are rebuilt from the
// EPUBs on demand, so a restart or an eviction only costs time.
type coverCache struct {
	sync.Mutex
	images          map[string][]byte
	maxBytes, bytes int
	decoders        chan struct{}
}

const maxCachedCovers = 1024

func newCoverCache() *coverCache {
	return &coverCache{images: make(map[string][]byte), decoders: make(chan struct{}, 2)}
}

func (c *coverCache) get(key string, make func() ([]byte, error)) ([]byte, error) {
	c.Lock()
	data, ok := c.images[key]
	c.Unlock()
	if ok {
		return data, nil
	}
	data, err := make()
	if err != nil {
		return nil, err
	}
	c.Lock()
	defer c.Unlock()
	if c.maxBytes > 0 && cap(data) > c.maxBytes {
		return data, nil
	}
	if len(c.images) >= maxCachedCovers || c.maxBytes > 0 && c.bytes+cap(data) > c.maxBytes {
		clear(c.images)
		c.bytes = 0
	}
	c.bytes += cap(data) - cap(c.images[key])
	c.images[key] = data
	return data, nil
}

func serveCover(w http.ResponseWriter, r *http.Request, idx *catalog.Index, cache *coverCache) {
	width := 0
	if value := r.URL.Query().Get("w"); value != "" {
		if width = coverWidths[value]; width == 0 {
			respond(w, nil, catalog.ErrInvalidSearch)
			return
		}
	}
	item, err := idx.GetItem(r.Context(), model.ItemID(r.PathValue("id")))
	if err != nil {
		respond(w, nil, err)
		return
	}
	mediaType := coverTypes[strings.ToLower(path.Ext(item.Cover))]
	var name string
	for _, file := range item.Files {
		if file.Format == model.FormatEPUB {
			name = file.Path
			break
		}
	}
	if mediaType == "" || name == "" {
		respond(w, nil, fs.ErrNotExist)
		return
	}
	f, err := idx.FS().Open(name)
	if err != nil {
		respond(w, nil, err)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		respond(w, nil, err)
		return
	}
	// The cover changes only when the EPUB does, so the tag needs no image bytes.
	tag := fmt.Sprintf(`"%x-%x-%d"`, info.ModTime().UnixNano(), info.Size(), width)
	read := func() ([]byte, error) {
		book, err := catalog.ReadEPUB(f)
		if err != nil {
			return nil, err
		}
		entry, err := book.CoverImage()
		if err != nil || entry.UncompressedSize64 > 32<<20 {
			return nil, fs.ErrNotExist
		}
		cover, err := entry.Open()
		if err != nil {
			return nil, err
		}
		defer func() { _ = cover.Close() }()
		const maxCover = 32 << 20
		return io.ReadAll(io.LimitReader(cover, maxCover))
	}
	var data []byte
	if width == 0 {
		data, err = read()
	} else {
		data, err = cache.get(string(item.ID)+tag, func() ([]byte, error) {
			select {
			case cache.decoders <- struct{}{}:
				defer func() { <-cache.decoders }()
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			original, err := read()
			if err != nil {
				return nil, err
			}
			small := shrink(original, width, 0)
			if small == nil {
				return nil, fs.ErrNotExist
			}
			return small, nil
		})
	}
	if err != nil {
		respond(w, nil, err)
		return
	}
	if width != 0 && http.DetectContentType(data) == "image/jpeg" {
		mediaType = "image/jpeg"
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("ETag", tag)
	if item.Collection == model.CollectionWorks {
		w.Header().Set("Cache-Control", "no-store")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	}
	// An SVG cover opened as a document must not run its scripts on this origin.
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", info.ModTime(), bytes.NewReader(data))
}

func shrink(original []byte, width, maxHeight int) []byte {
	config, _, err := image.DecodeConfig(bytes.NewReader(original))
	if err != nil {
		return original
	}
	if config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 24_000_000 {
		return nil
	}
	if config.Width <= width && (maxHeight == 0 || config.Height <= maxHeight) {
		return original
	}
	decoded, _, err := image.Decode(bytes.NewReader(original))
	if err != nil {
		return original
	}
	bounds := decoded.Bounds()
	source := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(source, source.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(source, source.Bounds(), decoded, bounds.Min, draw.Over)
	height := max(1, bounds.Dy()*width/bounds.Dx())
	if maxHeight > 0 && height > maxHeight {
		height = maxHeight
		width = max(1, bounds.Dx()*height/bounds.Dy())
	}
	small := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		top, bottom := y*bounds.Dy()/height, max((y+1)*bounds.Dy()/height, y*bounds.Dy()/height+1)
		for x := range width {
			left, right := x*bounds.Dx()/width, max((x+1)*bounds.Dx()/width, x*bounds.Dx()/width+1)
			var red, green, blue int
			for row := top; row < bottom; row++ {
				pixels := source.Pix[row*source.Stride+left*4 : row*source.Stride+right*4]
				for i := 0; i < len(pixels); i += 4 {
					red, green, blue = red+int(pixels[i]), green+int(pixels[i+1]), blue+int(pixels[i+2])
				}
			}
			count := (bottom - top) * (right - left)
			offset := y*small.Stride + x*4
			small.Pix[offset], small.Pix[offset+1], small.Pix[offset+2], small.Pix[offset+3] =
				uint8(red/count), uint8(green/count), uint8(blue/count), 255
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, small, &jpeg.Options{Quality: 85}); err != nil {
		return original
	}
	return out.Bytes()
}
