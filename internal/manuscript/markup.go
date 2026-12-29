package manuscript

import (
	"fmt"
	"html"
	"regexp"
	"strings"
)

// Consume whole constructs, not pairs of independent opening/closing tags.
// An unmatched delimiter makes the line literal, including any nested markup.
var tokens = regexp.MustCompile(strings.Join([]string{
	`(?:｜[^｜《》［］!]+|[\p{Han}々〆ヶ]+)《[^｜《》［］!]+》`,
	`［＃傍点］[^［］｜《》!]+［＃傍点終わり］`,
	`［＃縦中横］[^［］｜《》!]+［＃縦中横終わり］`,
	`!\[[^\[\]]*\]\([^()]*\)`,
	`[0-9]+`, `！？`,
	`(［＃|｜|《|》|!\[|</?[a-zA-Z]|\*\*|\]\(|^#{3,} )`, // unsupported
}, "|"))

// ContainsQuote matches the text selected in the reader, with or without
// ruby annotations. Do not treat generated labels, alt text or notes as prose.
func (r Result) ContainsQuote(quote string) bool {
	compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
	q := compact(quote)
	return q != "" && (strings.Contains(compact(r.body), q) || strings.Contains(compact(r.withReadings), q) || strings.Contains(compact(r.plainReadings), q))
}

func escape(s string) string { return html.EscapeString(s) }

type lines struct{ book, preview, plain, body, withReadings, plainReadings strings.Builder }

func (l *lines) both(s string) { l.book.WriteString(s); l.preview.WriteString(s) }

func (r *renderer) convert(source string) (string, string) {
	var out lines
	heading := 0
	for line := range strings.SplitAfterSeq(source, "\n") {
		if line == "" {
			break
		}
		line = strings.TrimSuffix(line, "\n")
		switch line {
		case "***":
			out.both(`<hr/>`)
			out.plain.WriteString("***\n")
		case "":
			out.both(`<br/>`)
			out.plain.WriteByte('\n')
		default:
			tag := "div"
			attr := ""
			if strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ") {
				hashes, text, _ := strings.Cut(line, " ")
				line = text
				tag = fmt.Sprintf("h%d", len(hashes))
				heading++
				id := fmt.Sprintf("h%d", heading)
				if r.file == bodyFile {
					attr = ` id="` + id + `"`
					fmt.Fprintf(&r.nav, `<li><a href="body.xhtml#%s">`, id)
				}
				out.plain.WriteString("# ")
			}
			out.both("<" + tag + attr + ">")
			r.inline(&out, line, attr != "")
			if attr != "" {
				r.nav.WriteString("</a></li>")
			}
			out.both("</" + tag + ">")
			if !strings.HasSuffix(out.plain.String(), "\n") {
				out.plain.WriteByte('\n')
			}
		}
		r.line++
	}
	if r.file == bodyFile {
		r.Text = out.plain.String()
		r.body, r.withReadings, r.plainReadings = out.body.String(), out.withReadings.String(), out.plainReadings.String()
	}
	return out.book.String(), out.preview.String()
}

func (r *renderer) inline(out *lines, line string, heading bool) {
	label := func(s string) {
		out.body.WriteString(s)
		out.withReadings.WriteString(s)
		out.plainReadings.WriteString(s)
		if heading {
			r.nav.WriteString(escape(s))
		}
	}
	matches := tokens.FindAllStringSubmatchIndex(line, -1)
	literal := false
	for _, m := range matches {
		if m[2] >= 0 {
			r.issue(false, "解釈できない記法を行ごと文字として残しました")
			out.both(escape(line))
			out.plain.WriteString(line)
			label(line)
			literal = true
			break
		}
	}
	pos := 0
	for _, m := range matches {
		value := line[m[0]:m[1]]
		if !literal {
			before := line[pos:m[0]]
			out.both(escape(before))
			out.plain.WriteString(before)
			label(before)
			pos = m[1]
		}
		if strings.HasPrefix(value, "![") && strings.HasSuffix(value, ")") {
			alt, name, _ := strings.Cut(value[2:len(value)-1], "](")
			a := r.picture(strings.TrimSpace(name))
			if literal {
				continue
			}
			if a != nil {
				r.illustration(out, a, escape(alt))
				if heading {
					r.nav.WriteString(escape(alt))
				}
				continue
			}
		}
		if literal {
			continue
		}
		switch {
		case strings.HasSuffix(value, "》"):
			base, reading, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(value, "｜"), "》"), "《")
			out.both(`<ruby>` + escape(base) + `<rt>` + escape(reading) + `</rt></ruby>`)
			label(base)
			out.withReadings.WriteString(reading)
			out.plainReadings.WriteString("（" + reading + "）")
			out.plain.WriteString(base + "（" + reading + "）")
			continue
		case strings.HasPrefix(value, "［＃傍点］"):
			value = strings.TrimSuffix(strings.TrimPrefix(value, "［＃傍点］"), "［＃傍点終わり］")
			out.both(`<span class="dots">` + escape(value) + `</span>`)
		case strings.HasPrefix(value, "［＃縦中横］") || len(value) == 2 || value == "！？":
			value = strings.TrimSuffix(strings.TrimPrefix(value, "［＃縦中横］"), "［＃縦中横終わり］")
			out.both(`<span class="combine">` + escape(value) + `</span>`)
		default:
			out.both(escape(value))
		}
		out.plain.WriteString(value)
		label(value)
	}
	if !literal {
		out.both(escape(line[pos:]))
		out.plain.WriteString(line[pos:])
		label(line[pos:])
	}
}

func (r *renderer) illustration(out *lines, a *asset, alt string) {
	a.used = true
	fmt.Fprintf(&out.book, `<img alt="%s" src="%s"/>`, alt, a.name)
	fmt.Fprintf(&out.preview, `<img alt="%s" src="%s"/>`, alt, a.dataURL())
	if r.file == bodyFile {
		r.Images = append(r.Images, a.Image)
		n := len(r.Images)
		link := ""
		if r.info.ImageURL != "" {
			link = fmt.Sprintf(": %s/%d", r.info.ImageURL, n)
			if r.info.ImageVersion > 0 {
				link += fmt.Sprintf("?version=%d", r.info.ImageVersion)
			}
		}
		if out.plain.Len() > 0 && !strings.HasSuffix(out.plain.String(), "\n") {
			out.plain.WriteByte('\n')
		}
		fmt.Fprintf(&out.plain, "［挿絵 %d%s］\n", n, link)
	}
}
