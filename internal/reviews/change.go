package reviews

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"github.com/dlclark/regexp2/v2"
	"github.com/yuanying/bookshelf/internal/model"
)

type Brief struct {
	ID         model.ItemID `json:"id"`
	Collection string       `json:"collection"`
	Title      string       `json:"title"`
	Authors    []string     `json:"authors"`
	Cover      bool         `json:"cover,omitempty"`
}

func (b Brief) valid() bool {
	return b.ID != "" && b.Authors != nil && (b.Collection == "kindle" || b.Collection == "narou" || b.Collection == "yukkuri")
}

type Locator struct {
	CFI      string   `json:"cfi"`
	Fraction *float64 `json:"fraction"`
	Label    string   `json:"label"`
}

func (l Locator) valid() bool { return l.Fraction != nil && *l.Fraction >= 0 && *l.Fraction <= 1 }

type Reading struct {
	Book     Brief      `json:"book"`
	Status   string     `json:"status,omitempty"`
	Last     *Locator   `json:"last,omitempty"`
	Opened   *time.Time `json:"opened,omitempty"`
	Finished *time.Time `json:"finished,omitempty"`
}
type Bookmark struct {
	Locator
	Book    Brief     `json:"book"`
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Note    string    `json:"note"`
	Excerpt string    `json:"excerpt"`
	Created time.Time `json:"created"`
}
type Shelf struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Note    string    `json:"note"`
	Books   []Brief   `json:"books"`
	Created time.Time `json:"created"`
}
type Rule struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Title      string `json:"title"`
	Author     string `json:"author"`
	Collection string `json:"collection"`
}

func (c *Change) validate() ([]model.ItemID, error) {
	if strings.TrimSpace(c.ID) == "" || len(c.ID) > 1024 || c.UpdatedAt.IsZero() || len(c.Value) > 1<<20 {
		return nil, ErrInvalidChange
	}
	if c.Deleted {
		switch c.Kind {
		case "reading", "bookmark", "shelf", "rule":
			c.Value = nil
			return nil, nil
		}
		return nil, ErrInvalidChange
	}
	dec := json.NewDecoder(bytes.NewReader(c.Value))
	dec.DisallowUnknownFields()
	var value any
	var ids []model.ItemID
	switch c.Kind {
	case "reading":
		var r Reading
		if dec.Decode(&r) != nil || !r.Book.valid() || string(r.Book.ID) != c.ID || (r.Last != nil && !r.Last.valid()) {
			return nil, ErrInvalidChange
		}
		switch r.Status {
		case "", "want", "reading", "finished":
		default:
			return nil, ErrInvalidChange
		}
		ids = append(ids, r.Book.ID)
		value = r
	case "bookmark":
		var b Bookmark
		if dec.Decode(&b) != nil || b.ID != c.ID || !b.Book.valid() || !b.Locator.valid() || b.Created.IsZero() {
			return nil, ErrInvalidChange
		}
		ids = append(ids, b.Book.ID)
		value = b
	case "shelf":
		var s Shelf
		if dec.Decode(&s) != nil || s.ID != c.ID || s.Books == nil || s.Created.IsZero() {
			return nil, ErrInvalidChange
		}
		for _, b := range s.Books {
			if !b.valid() {
				return nil, ErrInvalidChange
			}
			ids = append(ids, b.ID)
		}
		value = s
	case "rule":
		var r Rule
		if dec.Decode(&r) != nil || r.ID != c.ID || strings.TrimSpace(r.Name) == "" || (r.Collection != "kindle" && r.Collection != "narou" && r.Collection != "both") {
			return nil, ErrInvalidChange
		}
		for _, pattern := range []string{r.Title, r.Author} {
			if len(pattern) > 16384 {
				return nil, ErrInvalidChange
			}
			if _, err := regexp2.Compile(pattern, regexp2.ECMAScript|regexp2.Unicode); err != nil {
				return nil, ErrInvalidChange
			}
		}
		value = r
	default:
		return nil, ErrInvalidChange
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, ErrInvalidChange
	}
	c.Value = encoded
	return ids, nil
}
