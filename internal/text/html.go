package text

import (
	"strings"

	"golang.org/x/net/html"
)

func plain(source string) (string, error) {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return "", err
	}
	var out, line strings.Builder
	var space, heading bool
	flush := func() {
		if line.Len() > 0 {
			if heading {
				out.WriteString("# ")
			}
			out.WriteString(line.String())
			out.WriteByte('\n')
			line.Reset()
		}
		space = false
	}
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.TextNode {
			for _, r := range n.Data {
				switch r {
				case ' ', '\t', '\r', '\n', '\f':
					space = line.Len() > 0
				default:
					if space {
						line.WriteByte(' ')
						space = false
					}
					line.WriteRune(r)
				}
			}
			return
		}
		switch n.Data {
		case "head", "script", "style", "img", "svg", "rp", "template":
			return
		case "br", "hr":
			flush()
		case "h1", "h2", "h3", "h4", "h5", "h6":
			flush()
			heading = true
			defer func() { flush(); heading = false }()
		case "p", "div", "li", "section", "article", "blockquote", "tr", "dt", "dd", "pre":
			flush()
			defer flush()
		case "rt":
			space = false
			line.WriteRune('（')
			defer func() { line.WriteRune('）'); space = false }()
		}
		for child := range n.ChildNodes() {
			visit(child)
		}
	}
	visit(doc)
	flush()
	return out.String(), nil
}
