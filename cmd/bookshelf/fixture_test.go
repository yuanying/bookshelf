package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"hash/crc32"
	"html"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The synthetic shelf mirrors the shapes of the real one: vertical right-to-left
// Kindle EPUBs in series, a narou work with episodes, and yukkuri short stories.

var fixtureNarration = []string{
	"朝の光が窓枠を越えて、机の上の地図をゆっくりと温めていた。",
	"風は北から吹き、乾いた草の匂いを運んできた。",
	"彼女は古い手帳を開き、昨日の続きを一行だけ書き足した。",
	"遠くで鐘が三度鳴り、鳥たちがいっせいに飛び立った。",
	"階段は思っていたよりも長く、踊り場ごとに小さな窓があった。",
	"湯気の立つ茶碗を両手で包むと、指先にようやく血が戻ってくる。",
	"約束の時刻を過ぎても、桟橋には誰の影もなかった。",
	"灯りをひとつ消すたびに、部屋は海の底のように静かになった。",
	"少年は答えるかわりに、ポケットから磨いた石を取り出して見せた。",
	"雨は夜半にあがり、石畳には星の欠片のような水たまりが残った。",
	"扉の向こうからは、誰かが本の頁をめくる音だけが聞こえていた。",
	"地図の余白には、見たことのない文字で短い註が書きこまれている。",
	"潮が引くと、岩場のあいだに細い道があらわれる。",
	"時計は十二分だけ遅れていたが、この町では誰もそれを気にしなかった。",
	"丘の上の木は一本きりで、その影は夕方になると駅まで届いた。",
	"手紙の封は切られておらず、宛名のインクだけがすこし滲んでいた。",
	"彼は窓を開け、冷えた空気を胸の奥まで吸いこんだ。",
	"古い外套の裏地には、前の持ち主の名前が縫いとられていた。",
	"波の音は数えているうちに、いつのまにか自分の呼吸と重なっていく。",
	"棚のいちばん上の箱には、乾いた花と切符の束がしまわれていた。",
	"道は森の手前で二つに分かれ、どちらにも道標はなかった。",
	"夜明け前の空は、薄い硝子を何枚も重ねたような色をしている。",
	"老人は帽子を膝に置き、長いあいだ海のほうを見ていた。",
	"鍵は思いのほか軽く、掌にのせると体温ですぐに温まった。",
	"市場の裏手では、猫が三匹、魚箱の上で丸くなっていた。",
	"記録簿の最後の頁には、日付のない一行が残されている。",
	"霧が晴れると、対岸の灯がひとつずつ数えられるようになった。",
	"彼女の歩幅は小さかったが、一度も立ち止まることはなかった。",
	"井戸の水は夏でも冷たく、桶の縁に小さな虹をつくった。",
	"列車は定刻に着いたが、降りてきたのは郵便袋だけだった。",
	"屋根裏の床板は、踏むたびに古い歌のような音をたてる。",
	"砂の上の足跡は、波打ち際でふいに途切れていた。",
	"書きかけの譜面には、最後の小節だけが鉛筆で濃く塗られていた。",
	"温室の硝子は曇っていて、外の雪は白い影にしか見えない。",
	"彼は栞をはさみ、続きは明日にすると決めた。",
	"港の旗は半分だけ揚がり、風のない朝を告げていた。",
	"暖炉の灰のなかに、燃え残った紙片が一枚だけあった。",
	"川沿いの柳は、去年よりもすこしだけ水面に近づいている。",
	"名前を呼ばれた気がして振りかえったが、そこには坂道があるだけだった。",
	"星図の端に描かれた小さな舟は、どの星座にも属していない。",
	"窓硝子に指で書いた文字は、朝にはもう読めなくなっていた。",
	"遠雷が二度ひびき、それきり空は黙ってしまった。",
	"引き出しの奥から出てきたのは、片方だけの手袋だった。",
	"坂の途中のパン屋は、開店の一時間前から甘い匂いをさせている。",
	"彼女は地面に小枝で円を描き、その中心に種をひとつ置いた。",
	"渡し舟の船頭は、行き先を聞かずに櫂を水に入れた。",
	"雪解けの水が樋を走り、庭の石をひとつずつ起こしていく。",
	"夕暮れの鐘が鳴るころ、町の影はみな東へ伸びていた。",
}

var fixtureDialogue = []string{
	"「ここから先は、地図に載っていないんだ」",
	"「それでも行くのかい」",
	"「帰ってきたら、続きを聞かせて」",
	"「灯りは消さないでおくよ。目印になるから」",
	"「昨日と同じ場所に、同じ石があるとはかぎらない」",
	"「その手紙、まだ開けていないの？」",
	"「遅れたんじゃない。時間のほうが早すぎたんだ」",
	"「名前を忘れても、道は覚えているものさ」",
	"「雨があがったら、屋根にのぼってみよう」",
	"「数えてごらん。昨日より星がひとつ多い」",
	"「鍵はあなたが持っていて。わたしはすぐ失くすから」",
	"「ほら、聞こえるだろう。潮が変わる音だ」",
	"「約束は、覚えている人のものだよ」",
	"「もう一度だけ、最初から話して」",
	"「怖くはないよ。ただ、少し寒いだけ」",
	"「それは誰の頁？」",
}

var fixtureRuby = [][2]string{
	{"桟橋", "さんばし"}, {"手帳", "てちょう"}, {"石畳", "いしだたみ"}, {"踊り場", "おどりば"}, {"栞", "しおり"},
	{"外套", "がいとう"}, {"譜面", "ふめん"}, {"櫂", "かい"}, {"樋", "とい"}, {"遠雷", "えんらい"}, {"註", "ちゅう"},
}

type fixtureRandom uint32

func (r *fixtureRandom) next(n int) int {
	*r = *r*1103515245 + 12345
	return int(uint32(*r)>>16) % n
}

// fixtureProse returns paragraphs of plain text. An empty paragraph is a scene break.
func fixtureProse(seed, count int) []string {
	r := fixtureRandom(seed)
	var paragraphs []string
	for len(paragraphs) < count {
		switch roll := r.next(10); {
		case roll < 3:
			paragraphs = append(paragraphs, fixtureDialogue[r.next(len(fixtureDialogue))])
		case roll == 3 && len(paragraphs) > 3:
			paragraphs = append(paragraphs, "")
		default:
			var b strings.Builder
			b.WriteString("　")
			for range 2 + r.next(3) {
				b.WriteString(fixtureNarration[r.next(len(fixtureNarration))])
			}
			paragraphs = append(paragraphs, b.String())
		}
	}
	return paragraphs
}

func fixtureParagraphs(seed, count int) string {
	var b strings.Builder
	for _, paragraph := range fixtureProse(seed, count) {
		if paragraph == "" {
			b.WriteString("<p><br/></p>\n")
			continue
		}
		text := html.EscapeString(paragraph)
		for _, ruby := range fixtureRuby {
			text = strings.Replace(text, ruby[0], "<ruby>"+ruby[0]+"<rt>"+ruby[1]+"</rt></ruby>", 1)
		}
		b.WriteString("<p>" + text + "</p>\n")
	}
	return b.String()
}

type fixtureChapter struct{ title, body string }

type fixtureBook struct {
	title, author, publisher, date, identifier, synopsis string
	hue                                                  int
	htmlClass                                            string // AozoraEpub3 marks vertical text with a class.
	cover                                                bool
	coverPhoto                                           bool // A large JPEG like a Kindle cover, instead of the titled SVG.
	chapters                                             []fixtureChapter
}

func fixtureColumns(title string, size int) []string {
	var columns []string
	for _, part := range strings.Fields(strings.ReplaceAll(title, "　", " ")) {
		runes := []rune(part)
		for len(runes) > size {
			columns = append(columns, string(runes[:size]))
			runes = runes[size:]
		}
		columns = append(columns, string(runes))
	}
	return columns
}

func fixtureCoverSVG(book fixtureBook) string {
	title, _, _ := strings.Cut(book.title, " (")
	title, _, _ = strings.Cut(title, "【")
	var text strings.Builder
	for i, column := range fixtureColumns(title, 10) {
		fmt.Fprintf(&text, `<text x="%d" y="150" font-size="52" font-weight="700" fill="hsl(%d 30%% 16%%)" style="writing-mode:vertical-rl">%s</text>`,
			470-i*70, book.hue, html.EscapeString(column))
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 850" width="600" height="850" font-family="'Hiragino Mincho ProN','Yu Mincho','Noto Serif CJK JP','Noto Serif JP',serif">
<rect width="600" height="850" fill="hsl(%[1]d 42%% 78%%)"/>
<circle cx="170" cy="640" r="230" fill="hsl(%[2]d 46%% 62%%)" opacity=".55"/>
<circle cx="330" cy="690" r="150" fill="hsl(%[3]d 50%% 46%%)" opacity=".5"/>
<rect x="34" y="34" width="532" height="782" fill="none" stroke="hsl(%[1]d 30%% 16%%)" stroke-width="3"/>
%[4]s
<text x="70" y="150" font-size="30" fill="hsl(%[1]d 30%% 16%%)" style="writing-mode:vertical-rl">%[5]s</text>
</svg>`, book.hue, (book.hue+28)%360, (book.hue+200)%360, text.String(), html.EscapeString(book.author))
}

const fixtureIllustration = `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 480 640" width="480" height="640">
<rect width="480" height="640" fill="#f3efe6"/>
<circle cx="350" cy="130" r="60" fill="#e9c46a"/>
<path d="M0 470 Q120 420 240 470 T480 470 V640 H0Z" fill="#457b9d"/>
<path d="M0 520 Q120 480 240 520 T480 520 V640 H0Z" fill="#1d3557"/>
<path d="M215 470 L230 210 H262 L277 470Z" fill="#fff" stroke="#1d3557" stroke-width="6"/>
<rect x="222" y="170" width="48" height="42" fill="#e76f51" stroke="#1d3557" stroke-width="6"/>
<path d="M214 170 L246 132 L278 170Z" fill="#1d3557"/>
</svg>`

func fixturePage(class, title, body string) string {
	if class != "" {
		class = ` class="` + class + `"`
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="ja" lang="ja"` + class + `>
<head><meta charset="UTF-8"/><title>` + html.EscapeString(title) + `</title><link rel="stylesheet" type="text/css" href="../style/book.css"/></head>
<body>` + body + `</body></html>`
}

func fixtureEPUB(t *testing.T, book fixtureBook) []byte {
	t.Helper()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	add := func(name, content string) {
		t.Helper()
		w, err := archive.Create(name)
		if err == nil {
			_, err = w.Write([]byte(content))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	const mime = "application/epub+zip"
	w, err := archive.CreateRaw(&zip.FileHeader{
		Name: "mimetype", Method: zip.Store, CRC32: crc32.ChecksumIEEE([]byte(mime)),
		CompressedSize64: uint64(len(mime)), UncompressedSize64: uint64(len(mime)),
	})
	if err == nil {
		_, err = w.Write([]byte(mime))
	}
	if err != nil {
		t.Fatal(err)
	}
	add("META-INF/container.xml", `<?xml version="1.0" encoding="UTF-8"?>
<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0">
<rootfiles><rootfile full-path="item/standard.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`)
	vertical := "html"
	if book.htmlClass != "" {
		vertical = "." + book.htmlClass
	}
	add("item/style/book.css", vertical+` { writing-mode: vertical-rl; -webkit-writing-mode: vertical-rl; -epub-writing-mode: vertical-rl; }
body { font-family: serif; line-height: 1.8; }
h1 { font-size: 1.6em; margin: 3em 1em; }
h2 { font-size: 1.25em; margin: 0 1.5em 0 2em; }
p { margin: 0; text-align: justify; }
.author { margin-top: 12em; }
.colophon { font-size: .85em; }
.illustration { text-align: center; }
.illustration img { max-width: 100%; max-height: 100%; }
`)
	var manifest, spine, nav strings.Builder
	page := func(id, title, body string, listed bool) {
		add("item/xhtml/"+id+".xhtml", fixturePage(book.htmlClass, title, body))
		fmt.Fprintf(&manifest, `<item id="%[1]s" href="xhtml/%[1]s.xhtml" media-type="application/xhtml+xml"/>`+"\n", id)
		fmt.Fprintf(&spine, `<itemref idref="%s"/>`+"\n", id)
		if listed {
			fmt.Fprintf(&nav, `<li><a href="xhtml/%s.xhtml">%s</a></li>`+"\n", id, html.EscapeString(title))
		}
	}
	switch {
	case book.coverPhoto:
		add("item/image/cover.jpg", string(fixtureCoverJPEG(t, book.hue)))
		manifest.WriteString(`<item id="cover" href="image/cover.jpg" media-type="image/jpeg" properties="cover-image"/>` + "\n")
	case book.cover:
		add("item/image/cover.svg", fixtureCoverSVG(book))
		manifest.WriteString(`<item id="cover" href="image/cover.svg" media-type="image/svg+xml" properties="cover-image"/>` + "\n")
	}
	add("item/image/lighthouse.svg", fixtureIllustration)
	manifest.WriteString(`<item id="lighthouse" href="image/lighthouse.svg" media-type="image/svg+xml"/>` + "\n")
	page("p-title", "扉", `<h1>`+html.EscapeString(book.title)+`</h1><p class="author">`+html.EscapeString(book.author)+`</p>`, false)
	for i, chapter := range book.chapters {
		body := `<h2>` + html.EscapeString(chapter.title) + `</h2><p><br/></p>` + chapter.body
		if i == 1 {
			body += `<p class="illustration"><img src="../image/lighthouse.svg" alt="挿絵"/></p>`
		}
		if i == 0 {
			// A book must not be able to run code in the reader's page.
			body += `<script>parent.document.documentElement.dataset.bookScript = "ran"</script>`
		}
		page(fmt.Sprintf("p-%03d", i+1), chapter.title, body, true)
	}
	page("p-colophon", "奥付", `<div class="colophon"><p>`+html.EscapeString(book.title)+`</p><p>著者　`+html.EscapeString(book.author)+
		`</p><p>発行　`+html.EscapeString(book.publisher)+`</p><p>これは画面の確認用に合成した本です。</p></div>`, true)
	add("item/nav.xhtml", `<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="ja"><head><title>目次</title></head>
<body><nav epub:type="toc"><h1>目次</h1><ol>
`+nav.String()+`</ol></nav></body></html>`)
	add("item/standard.opf", fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" xml:lang="ja" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:title>%s</dc:title><dc:creator>%s</dc:creator><dc:publisher>%s</dc:publisher><dc:date>%s</dc:date>
<dc:language>ja</dc:language><dc:identifier id="uid">%s</dc:identifier><dc:description>%s</dc:description>
<meta property="dcterms:modified">2026-12-19T00:00:00Z</meta>
</metadata>
<manifest>
<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
<item id="style" href="style/book.css" media-type="text/css"/>
%s</manifest>
<spine page-progression-direction="rtl">
%s</spine>
</package>`, html.EscapeString(book.title), html.EscapeString(book.author), html.EscapeString(book.publisher), book.date,
		book.identifier, html.EscapeString(book.synopsis), manifest.String(), spine.String()))
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func fixtureChapters(seed int, titles ...string) []fixtureChapter {
	chapters := make([]fixtureChapter, len(titles))
	for i, title := range titles {
		chapters[i] = fixtureChapter{title, fixtureParagraphs(seed*31+i, 34+(seed+i)%9)}
	}
	return chapters
}

// fixtureCoverJPEG paints a 1200x1800 night sea in the given hue.
func fixtureCoverJPEG(t *testing.T, hue int) []byte {
	t.Helper()
	const width, height = 1200, 1800
	tint := func(shift int, light float64) color.RGBA {
		angle := float64((hue+shift)%360) * math.Pi / 180
		channel := func(phase float64) uint8 {
			return uint8(255 * max(0, min(1, light+0.22*math.Cos(angle-phase))))
		}
		return color.RGBA{R: channel(0), G: channel(2 * math.Pi / 3), B: channel(4 * math.Pi / 3), A: 255}
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		sky := tint(0, 0.78-0.3*float64(y)/height)
		for x := range width {
			c := sky
			dx, dy := float64(x-820), float64(y-520)
			wave := 1180 + 40*math.Sin(float64(x)/90) + 18*math.Sin(float64(x)/37)
			switch {
			case dx*dx+dy*dy < 210*210:
				c = tint(40, 0.9)
			case float64(y) > wave+260:
				c = tint(200, 0.22)
			case float64(y) > wave:
				c = tint(180, 0.36)
			}
			img.SetRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 88}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func fixturePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 480, 320))
	for y := range 320 {
		for x := range 480 {
			dx, dy := x-360, y-90
			c := color.RGBA{R: uint8(244 - y/4), G: uint8(214 - y/3), B: uint8(170 + y/5), A: 255}
			switch {
			case dx*dx+dy*dy < 46*46:
				c = color.RGBA{R: 255, G: 244, B: 214, A: 255}
			case y > 230+(x%120-60)*(x%120-60)/90:
				c = color.RGBA{R: 44, G: 74, B: 104, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

var fixtureStoryTitles = []string{
	"朝焼けの丘", "潮だまりの地図", "空の時計", "風のたより", "雨やどり", "水辺の家", "灯台の猫", "切符のない駅",
	"屋根裏の星図", "渡し舟の朝", "硝子の温室", "坂道のパン屋", "遠雷", "片方の手袋", "柳と川", "封を切らない手紙",
	"十二分遅れの町", "井戸の虹", "半旗の港", "燃え残りの紙片", "名前のない舟", "雪解けの庭", "小枝の円", "夕暮れの鐘",
	"霧の対岸", "郵便袋だけの列車", "一本きりの木", "磨いた石", "海の底の部屋", "踊り場の窓", "乾いた花", "最後の小節",
	"窓の文字", "魚箱の猫", "道標のない森", "数えた波",
}

type fixtureStory struct {
	no     int
	title  string
	author string
}

// writeFixture fills root with the synthetic shelf and returns its yukkuri stories in listing order.
func writeFixture(t *testing.T, root string) []fixtureStory {
	t.Helper()
	write := func(name string, data []byte) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}

	voyage := []string{"第一章　北の岬", "第二章　霧笛", "第三章　測候所の冬", "第四章　遠い灯", "終章　航海日誌"}
	books := []fixtureBook{
		{title: "灯台守の航海日誌　北洋測候所記録 (架空の新文芸)", author: "汐見 航", publisher: "架空書房", date: "2023-04-17", identifier: "urn:asin:B0FIXTURE1", hue: 205,
			synopsis: "北の岬の灯台に赴任した見習いの記録係は、前任者が残した日付のない航海日誌を見つける。", chapters: fixtureChapters(1, voyage...)},
		{title: "灯台守の航海日誌　北洋測候所記録II (架空の新文芸)", author: "汐見 航", publisher: "架空書房", date: "2024-01-17", identifier: "urn:asin:B0FIXTURE2", hue: 215,
			synopsis: "流氷に閉ざされた冬、測候所に一通の電信が届く。日誌の続きを書いていたのは誰か。", chapters: fixtureChapters(2, voyage...)},
		{title: "灯台守の航海日誌　北洋測候所記録III (架空の新文芸)", author: "汐見 航", publisher: "架空書房", date: "2025-02-17", identifier: "urn:asin:B0FIXTURE3", hue: 225,
			synopsis: "春の最初の船が運んできたのは、三十年前に出されたはずの返信だった。", chapters: fixtureChapters(3, voyage...)},
		{title: "月を拾ったのは誰か【電子特別版】 (架空スニーカー文庫)", author: "犬飼 朔", publisher: "架空出版", date: "2023-09-29", identifier: "urn:asin:B0FIXTURE4", hue: 48,
			synopsis: "月が落ちた翌朝、町の四人はそれぞれ違う証言をした。", chapters: fixtureChapters(4, "序章", "第一章　井戸番の証言", "第二章　船頭の証言", "第三章　パン屋の証言", "終章")},
		{title: "月を拾ったのは誰か　潮騒の章【電子特別版】 (架空スニーカー文庫)", author: "犬飼 朔", publisher: "架空出版", date: "2024-08-01", identifier: "urn:asin:B0FIXTURE5", hue: 32,
			synopsis: "月を拾った少女が港町を去ってから一年。潮騒だけが知っている後日談。", chapters: fixtureChapters(5, "序章", "第一章　引き潮", "第二章　満ち潮", "終章")},
		{title: "硝子の植物園 完全版 温室三部作 (架空ワークス文庫)", author: "紅野 いと", publisher: "架空ワークス", date: "2022-03-25", identifier: "urn:asin:B0FIXTURE6", hue: 150,
			synopsis: "雪に埋もれた植物園で、庭師見習いは一度も咲いたことのない花の世話を任される。", chapters: fixtureChapters(6, "一　冬の温室", "二　種の名前", "三　硝子の雨", "四　春")},
		{title: "雨の標本箱 完全版 温室三部作 (架空ワークス文庫)", author: "紅野 いと", publisher: "架空ワークス", date: "2022-04-22", identifier: "urn:asin:B0FIXTURE7", hue: 172,
			synopsis: "降った雨をひと粒ずつ標本にする老人と、その弟子になった少女の物語。", chapters: fixtureChapters(7, "一　標本箱", "二　七月の雨", "三　乾いた季節", "四　最後のひと粒")},
		{title: "ここは夜明けの停車場", author: "間野 かい", publisher: "架空書房", date: "2024-03-06", identifier: "urn:asin:B0FIXTURE8", hue: 330,
			synopsis: "始発の来ない駅で、駅員はひとりだけの乗客を待ちつづける。", chapters: fixtureChapters(8, "零時", "三時", "五時", "夜明け")},
	}
	for _, book := range books {
		book.cover = true
		book.coverPhoto = book.hue == 150 || book.hue == 172 || book.hue == 330
		label := strings.NewReplacer("　", " ").Replace(book.title)
		write("kindle/["+book.author+"] "+label+".epub", fixtureEPUB(t, book))
	}

	episodes := []string{"白い門", "夜の温室", "朝の手紙", "庭師の帳面", "満月の約束", "欠けた石段", "百年前の宛名", "雨の日の来客", "月のない夜", "種を蒔く人", "返事", "門が閉じる前に"}
	var toc strings.Builder
	toc.WriteString("story: 満月の夜だけ門が開く庭。見習い庭師の灯は、百年前に届いた手紙の返事を探す。\nsubtitles:\n")
	garden := fixtureBook{title: "月の庭", author: "椿 透", publisher: "カクヨム", date: "2024-07-18", identifier: "urn:uuid:5f0c9f0e-0000-4000-8000-000000000123", htmlClass: "vrtl"}
	const novelDir = "narou/小説データ/カクヨム/123 月の庭/"
	for i, subtitle := range episodes {
		fmt.Fprintf(&toc, "- {index: '%d', subtitle: %s}\n", i+1, subtitle)
		body := fixtureParagraphs(900+i, 26+i%7)
		garden.chapters = append(garden.chapters, fixtureChapter{fmt.Sprintf("第%d話　%s", i+1, subtitle), body})
		write(fmt.Sprintf("%s本文/%d %s.yaml", novelDir, i+1, subtitle),
			[]byte("element:\n  body: |\n    "+strings.ReplaceAll(strings.TrimSpace(body), "\n", "\n    ")+"\n"))
	}
	write("narou/.narou/database.yaml", []byte(`1:
  title: 月の庭
  author: 椿 透
  sitename: カクヨム
  file_title: 123 月の庭
  general_firstup: 2024-07-18 00:01:00.000000000 +09:00
  tags: [庭園, 手紙, 現代ファンタジー]
2:
  title: 星屑郵便局の配達員は今日も宛先不明の手紙を届ける
  author: 夜野 ひかり
  sitename: 小説家になろう
  file_title: n0001zz 星屑郵便局の配達員は今日も宛先不明の手紙を届ける
  general_firstup: 2025-11-03 18:00:00.000000000 +09:00
  tags: [ほのぼの, 郵便, 連載中]
`))
	write(novelDir+"toc.yaml", []byte(toc.String()))
	write(novelDir+"[椿 透] 月の庭.epub", fixtureEPUB(t, garden))
	write(novelDir+"[椿 透] 月の庭.mobi", []byte("mobi fixture"))
	const postDir = "narou/小説データ/小説家になろう/n0001zz 星屑郵便局の配達員は今日も宛先不明の手紙を届ける/"
	post := fixtureBook{title: "星屑郵便局の配達員は今日も宛先不明の手紙を届ける", author: "夜野 ひかり", publisher: "小説家になろう", date: "2025-11-03",
		identifier: "urn:uuid:5f0c9f0e-0000-4000-8000-000000000456", htmlClass: "vrtl"}
	toc.Reset()
	toc.WriteString("story: 宛先のない手紙ばかりが届く郵便局で、新米配達員は星の数だけ寄り道をする。\nsubtitles:\n")
	for i := range 40 {
		subtitle := fmt.Sprintf("%d通目　%s", i+1, fixtureStoryTitles[i%len(fixtureStoryTitles)])
		fmt.Fprintf(&toc, "- {index: '%d', subtitle: %s}\n", i+1, subtitle)
		body := fixtureParagraphs(1500+i, 18+i%5)
		post.chapters = append(post.chapters, fixtureChapter{subtitle, body})
		write(fmt.Sprintf("%s本文/%d %s.yaml", postDir, i+1, subtitle),
			[]byte("element:\n  body: |\n    "+strings.ReplaceAll(strings.TrimSpace(body), "\n", "\n    ")+"\n"))
	}
	write(postDir+"toc.yaml", []byte(toc.String()))
	write(postDir+"[夜野 ひかり] 星屑郵便局の配達員は今日も宛先不明の手紙を届ける.epub", fixtureEPUB(t, post))

	write("tech/[森 洋] 雲の観測ノート.pdf", []byte("clouds"))
	write("tech/[森 洋] 天気図の読み方.epub", fixtureEPUB(t, fixtureBook{
		title: "天気図の読み方", author: "森 洋", publisher: "架空技術社", date: "2021-06-01", identifier: "urn:isbn:9780000000002", hue: 95,
		synopsis: "等圧線と前線から明日の空を読む入門書。", cover: true, chapters: fixtureChapters(9, "1 等圧線", "2 前線"),
	}))
	write("comics/[小野] ちいさな港.zip", []byte("port"))

	authors := []string{"青井", "青井", "青井", "黒川あん", "黒川あん", "白石", ""}
	genres := [][]string{{"愛で", "日常"}, {"観察"}, {"旅", "風景"}, {"ほのぼの"}, {"不思議", "夜"}}
	var rows strings.Builder
	var stories []fixtureStory
	for i, title := range fixtureStoryTitles {
		no := 4100 + i*7
		author := authors[i%len(authors)]
		var spans strings.Builder
		for _, genre := range genres[i%len(genres)] {
			spans.WriteString("<span>" + genre + "</span>")
		}
		credit := ""
		if author != "" {
			credit = fmt.Sprintf("<a>%s(%d)</a>", author, 5)
		}
		fmt.Fprintf(&rows, `<tr><td><img src="icoBadge"></td><td>anko%d</td><td><a>%s</a></td><td>%s</td><td></td>
<td></td><td>%s</td><td>%d</td><td></td><td></td><td></td><td></td><td>%dKB</td><td>24/%02d/%02d 21:%02d:00</td></tr>`,
			no, title, spans.String(), credit, (i*37+11)%190, 3+i%14, 1+i%12, 1+(i*5)%27, i%60)
		stories = append(stories, fixtureStory{no, title, author})
		dir := fmt.Sprintf("yukkuri/db/ss/%02d/%d/", no/1000, no)
		if i == 5 {
			continue // Listed on the site but never downloaded.
		}
		body := strings.Join(fixtureProse(4000+i, 22+(i*13)%40), "<br />\n") + "<br />\n<br />\nおしまい<br />\n"
		write(dir+"index.txt", []byte(base64.StdEncoding.EncodeToString([]byte(body))))
		if i == 0 {
			write(dir+"index.yaml", []byte(":images: [hill.png]\n"))
			write(dir+"hill.png", fixturePNG(t))
		}
	}
	write("yukkuri/db/raw/001.html", []byte("<table>"+rows.String()+"</table>"))
	return stories
}
