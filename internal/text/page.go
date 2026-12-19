package text

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash"
	"strings"
	"unicode/utf8"
)

const pageSize = 1 << 20

var ErrInvalidCursor = errors.New("invalid or stale text cursor")

type Page struct {
	Text       string `json:"text"`
	NextCursor string `json:"next_cursor,omitempty"`
}

type window struct {
	version hash.Hash
	cursor  []byte
	skip    uint64
	buf     strings.Builder
}

func newWindow(scope, cursor string) (*window, error) {
	w := &window{version: sha256.New()}
	w.version.Write([]byte(scope + "\x00"))
	if cursor != "" {
		data, err := base64.RawURLEncoding.Strict().DecodeString(cursor)
		if err != nil || len(data) != 8+sha256.Size {
			return nil, ErrInvalidCursor
		}
		w.cursor = data
		w.skip = binary.BigEndian.Uint64(data)
	}
	return w, nil
}

func (w *window) add(s string) error {
	w.version.Write([]byte(s))
	if w.skip >= uint64(len(s)) {
		w.skip -= uint64(len(s))
		return nil
	}
	s = s[w.skip:]
	w.skip = 0
	w.buf.WriteString(s[:min(len(s), pageSize+1-w.buf.Len())])
	return nil
}

func (w *window) token(offset uint64) []byte {
	data := binary.BigEndian.AppendUint64(nil, offset)
	sum := sha256.Sum256(w.version.Sum(data))
	return append(data, sum[:]...)
}

func (w *window) page() (Page, error) {
	var start uint64
	if w.cursor != nil {
		start = binary.BigEndian.Uint64(w.cursor)
		if w.buf.Len() == 0 || !bytes.Equal(w.cursor, w.token(start)) {
			return Page{}, ErrInvalidCursor
		}
	}
	s := w.buf.String()
	if len(s) <= pageSize {
		return Page{Text: s}, nil
	}
	end := pageSize
	for !utf8.RuneStart(s[end]) {
		end--
	}
	next := base64.RawURLEncoding.EncodeToString(w.token(start + uint64(end)))
	return Page{Text: s[:end], NextCursor: next}, nil
}
