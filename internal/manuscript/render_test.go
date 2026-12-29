package manuscript_test

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"image"
	"image/png"
	"io"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/yuanying/bookshelf/internal/manuscript"
)

func draft(body string) fstest.MapFS {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8)))
	return fstest.MapFS{"本文.md": {Data: []byte("---\ntitle: 波 & 風\n---\n" + body)}, "絵/a.jpg": {Data: b.Bytes()}}
}

func render(t *testing.T, files fs.FS) manuscript.Result {
	t.Helper()
	r, err := manuscript.Render(files, manuscript.Info{Author: "例者", Published: time.Unix(1234567890, 0)})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPlainTextPreservesLinesAndNumbersOnlyBodyImages(t *testing.T) {
	f := draft("# 朝\r\n　｜灯《ひ》\n\n次\n## 昼\n前![図](絵/a.jpg)後\n![再](絵/a.jpg)\n")
	f["覚え書き.md"] = &fstest.MapFile{Data: []byte("秘密![図](絵/a.jpg)")}
	r := render(t, f)
	if r.Text != "# 朝\n　灯（ひ）\n\n次\n# 昼\n前\n［挿絵 1］\n後\n［挿絵 2］\n" || len(r.Images) != 2 || r.Images[0].MediaType != "image/png" {
		t.Fatalf("%q images=%d issues=%v", r.Text, len(r.Images), r.Issues)
	}
}

func TestUnparsedMarkupIsNotLostAcrossHeadings(t *testing.T) {
	body := "［＃傍点］外［＃傍点］内［＃傍点終わり］［＃傍点終わり］\n｜未完《\n# 章\n続き》\n［＃不明］\n"
	r := render(t, draft(body))
	if r.Text != body || !r.Publishable() || len(r.Issues) < 4 || r.Issues[0].Line != 4 {
		t.Fatalf("%q %+v", r.Text, r.Issues)
	}
}

func TestImplicitRubyUsesOnlyThePrecedingKanjiRun(t *testing.T) {
	r := render(t, draft("あの山々《やまやま》と関ヶ原《せきがはら》、〆日《しめび》。\nかな《よみ》\n"))
	if r.Text != "あの山々（やまやま）と関ヶ原（せきがはら）、〆日（しめび）。\nかな《よみ》\n" || len(r.Issues) != 1 || r.Issues[0].Line != 5 || !r.Publishable() {
		t.Fatalf("%q %+v", r.Text, r.Issues)
	}
}

func TestQuoteAcceptsReadingsCopiedFromReaderOrPlainText(t *testing.T) {
	r := render(t, draft("朝の｜海《うみ》へ。"))
	for _, quote := range []string{"朝の海うみへ。", "朝の海（うみ）へ。"} {
		if !r.ContainsQuote(quote) {
			t.Errorf("rejected %s", quote)
		}
	}
}

func TestNavigationUsesHeadingTextWithoutMarkup(t *testing.T) {
	r := render(t, draft("# ｜あした《あす》の［＃傍点］朝［＃傍点終わり］ & 空《そら》\n## ［＃縦中横］AB［＃縦中横終わり］"))
	z, err := zip.NewReader(bytes.NewReader(r.EPUB), int64(len(r.EPUB)))
	if err != nil {
		t.Fatal(err)
	}
	nav, err := fs.ReadFile(z, "nav.xhtml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(nav), ">あしたの朝 &amp; 空</a>") || !strings.Contains(string(nav), ">AB</a>") {
		t.Fatal(string(nav))
	}
}

func TestCoverBalancesTitleAcrossColumns(t *testing.T) {
	half := "海のむこう海のむこう"
	f := draft("")
	f["本文.md"].Data = []byte("---\ntitle: " + half + half + "\n---\n本文")
	var svg struct {
		Columns []string `xml:"text"`
	}
	if err := xml.Unmarshal(render(t, f).Cover.Data, &svg); err != nil {
		t.Fatal(err)
	}
	if len(svg.Columns) != 3 || svg.Columns[0] != half || svg.Columns[1] != half {
		t.Fatal(svg.Columns)
	}
}

func TestLongTitleWrapsWithoutLosingCharacters(t *testing.T) {
	title := strings.Repeat("海のむこう", 8)
	f := draft("")
	f["本文.md"].Data = []byte("---\ntitle: " + title + "\n---\n本文")
	r := render(t, f)
	var svg struct {
		Columns []string `xml:"text"`
	}
	if err := xml.Unmarshal(r.Cover.Data, &svg); err != nil {
		t.Fatal(err)
	}
	if len(svg.Columns) < 3 || strings.Join(svg.Columns, "") != title+"例者" {
		t.Fatal(svg.Columns)
	}
}

func TestFieldsAndUnknownFieldLocation(t *testing.T) {
	f := draft("")
	f["本文.md"].Data = []byte("---\ntitle: 海\nauthor: 他人\ncover: 絵/a.jpg\ncontest: 夏\ntheme: 白\nseries: 砂\nsynopsis: |\n  遠くへ\n---\n朝")
	r := render(t, f)
	if !r.Publishable() || r.Title != "海" || r.Contest != "夏" || r.Theme != "白" || r.Series != "砂" || r.Synopsis != "遠くへ" || !bytes.Equal(r.Cover.Data, f["絵/a.jpg"].Data) || len(r.Issues) != 1 || r.Issues[0].Line != 3 {
		t.Fatalf("fields=%+v issues=%v", r.Fields, r.Issues)
	}
}

func TestRejectUnsafeOrUnreadableSources(t *testing.T) {
	for _, name := range []string{"../a", "https://example.org/a", "absent", "bad.png", "truncated", "link", "dir/a.jpg", "large"} {
		t.Run(name, func(t *testing.T) {
			f := draft("本文\n![]( " + name + " )")
			f["bad.png"] = &fstest.MapFile{Data: []byte("<svg/>")}
			f["truncated"] = &fstest.MapFile{Data: f["絵/a.jpg"].Data[:36]}
			f["large"] = &fstest.MapFile{Data: make([]byte, 5<<20+1)}
			f["link"] = &fstest.MapFile{Mode: fs.ModeSymlink, Data: []byte("絵/a.jpg")}
			f["dir"] = &fstest.MapFile{Mode: fs.ModeSymlink, Data: []byte("絵")}
			r := render(t, f)
			if r.Publishable() || r.Issues[0].File != "本文.md" || r.Issues[0].Line != 5 {
				t.Fatal(r.Issues)
			}
		})
	}
}

func TestBadCoverPointsAtField(t *testing.T) {
	f := draft("")
	f["本文.md"].Data = []byte("---\ntitle: 朝\ncover: ../image.png\n---\n本文")
	r := render(t, f)
	if r.Publishable() || r.Issues[0].Line != 3 {
		t.Fatal(r.Issues)
	}
}

func TestRequiredTitleAndSourceLimits(t *testing.T) {
	for _, body := range []string{"本文", "---\ntitle: '　'\n---\n本文", "---\ntitle: 朝\n---\n" + strings.Repeat("a", 1<<20+1), "---\ntitle: \"A\\0B\"\n---\n本文"} {
		f := draft("")
		f["本文.md"].Data = []byte(body)
		if render(t, f).Publishable() {
			t.Fatal("invalid manuscript accepted")
		}
	}
	for _, name := range []string{"本文.md", "覚え書き.md"} {
		f := draft("本文")
		f["other"] = f["本文.md"]
		f[name] = &fstest.MapFile{Mode: fs.ModeSymlink, Data: []byte("other")}
		if render(t, f).Publishable() {
			t.Fatal(name)
		}
	}
}

func TestOnlyGeneratedElementsAndLocalReferences(t *testing.T) {
	f := draft(`# 朝
　｜雪《ゆき》［＃傍点］音［＃傍点終わり］12！？［＃縦中横］AB［＃縦中横終わり］
***
![" onerror="x](絵/a.jpg)
<script>alert(1)</script><style>@import 'x'</style><img src="//example.org">`)
	f["覚え書き.md"] = &fstest.MapFile{Data: []byte("# 秘密")}
	r := render(t, f)
	if !r.Publishable() {
		t.Fatal(r.Issues)
	}
	z, err := zip.NewReader(bytes.NewReader(r.EPUB), int64(len(r.EPUB)))
	if err != nil {
		t.Fatal(err)
	}
	pages := map[string]string{"preview": string(r.HTML)}
	for _, file := range z.File {
		if strings.HasSuffix(file.Name, ".png") || file.Name == "mimetype" || file.Name == "style.css" {
			continue
		}
		b, err := fs.ReadFile(z, file.Name)
		if err != nil {
			t.Fatal(err)
		}
		pages[file.Name] = string(b)
	}
	for name, s := range pages {
		d := xml.NewDecoder(strings.NewReader(s))
		for {
			tok, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			tag, ok := tok.(xml.StartElement)
			if !ok {
				continue
			}
			switch tag.Name.Local {
			case "html", "head", "meta", "title", "link", "body", "section", "h1", "h2", "div", "p", "br", "hr", "ruby", "rt", "span", "img", "a", "style", "nav", "ol", "li", "container", "rootfiles", "rootfile", "package", "metadata", "identifier", "language", "creator", "date", "manifest", "item", "spine", "itemref", "svg", "rect", "text":
			default:
				t.Errorf("unexpected %s", tag.Name.Local)
			}
			for _, a := range tag.Attr {
				if strings.HasPrefix(a.Name.Local, "on") {
					t.Error(a)
				}
				if a.Name.Local != "src" && a.Name.Local != "href" {
					continue
				}
				if strings.HasPrefix(a.Value, "#") {
					continue
				}
				if name == "preview" {
					if !strings.HasPrefix(a.Value, "data:image/") {
						t.Error(a)
					}
					continue
				}
				target, _, _ := strings.Cut(a.Value, "#")
				if _, err := fs.Stat(z, target); err != nil {
					t.Error(err)
				}
			}
		}
		if name != "preview" && name != "notes.xhtml" && strings.Contains(s, "秘密") {
			t.Errorf("spoiler in %s", name)
		}
	}
	for name, wants := range map[string][]string{"book.opf": {`idref="notes" linear="no"`, "例者", "2009-02-13"}, "body.xhtml": {"ネタバレ", `href="notes.xhtml"`, "&lt;script&gt;", "<rt>ゆき</rt>"}, "notes.xhtml": {"秘密"}, "nav.xhtml": {"朝"}, "preview": {"vertical-rl", "text-emphasis", "text-combine-upright", ">12</span>", ">！？</span>", ">AB</span>", "秘密"}} {
		for _, want := range wants {
			if !strings.Contains(pages[name], want) {
				t.Errorf("%s missing %q", name, want)
			}
		}
	}
}
