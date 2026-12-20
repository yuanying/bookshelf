package text_test

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/yuanying/bookshelf/internal/testanko"
	"github.com/yuanying/bookshelf/internal/text"
)

func TestStoryImagesFollowPageThenUnlinkedAttachmentsWithoutGaps(t *testing.T) {
	root := t.TempDir()
	const dir = "yukkuri/db/ss/02/2345/"
	put(t, root, testanko.Path, testanko.DB(t, testanko.Work{No: 2345, Date: "2024-01-02 00:00:00", Attachments: []string{"z.png", "b.png", "a.png", "missing.png", "../outside.png"}}))
	put(t, root, dir+"index.txt", "YQ==")
	put(t, root, dir+"index.html", `<a href="/published/src/z.png"></a><a href="published/src/gone.png"></a><a href="published/src/c.png"></a><a href="published/src/../outside.png"></a>`)
	for _, name := range []string{"a.png", "b.png", "c.png", "z.png", "../outside.png"} {
		put(t, root, dir+name, name)
	}
	idx := scan(t, root)
	for i, want := range []string{"z.png", "c.png", "a.png", "b.png"} {
		data, _, err := text.Image(t.Context(), idx, "yukkuri:2345", i+1)
		if err != nil || string(data) != want {
			t.Fatalf("image %d = %q, %v", i+1, data, err)
		}
	}
	if _, _, err := text.Image(t.Context(), idx, "yukkuri:2345", 5); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("unexpected fifth image: %v", err)
	}
}
