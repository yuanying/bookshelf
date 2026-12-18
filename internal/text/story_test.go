package text_test

import (
	"encoding/base64"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/yuanying/bookshelf/internal/text"
)

func TestStoryKeepsHTMLAndImageNamesForBundling(t *testing.T) {
	const dir = "yukkuri/db/ss/02/2345"
	const fragment = "朝<br />水 &amp; 空"
	books := fstest.MapFS{
		dir + "/index.txt":  {Data: []byte(base64.StdEncoding.EncodeToString([]byte(fragment)) + "\n")},
		dir + "/index.yaml": {Data: []byte(":images:\n- lake.png\n- sky.jpg\n")},
	}
	story, err := text.ReadStory(books, "yukkuri:2345")
	if err != nil || story.Dir != dir || story.HTML != fragment || !slices.Equal(story.Images, []string{"lake.png", "sky.jpg"}) {
		t.Fatalf("story = %+v, %v", story, err)
	}
}

func TestStoryRejectsImagesOutsideItsDirectory(t *testing.T) {
	books := fstest.MapFS{
		"yukkuri/db/ss/00/1/index.txt":  {Data: []byte("YQ==")},
		"yukkuri/db/ss/00/1/index.yaml": {Data: []byte(":images: [../other.png]")},
	}
	if _, err := text.ReadStory(books, "yukkuri:1"); err == nil {
		t.Fatal("accepted image outside the SS directory")
	}
}
