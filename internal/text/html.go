package text

import (
	"strings"

	"golang.org/x/net/html"
)

func (out *part) plain(source string, resolve func(string) string) error {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return err
	}
	var line strings.Builder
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
	illustrate := func(n *html.Node, key string) {
		if resolve == nil {
			return
		}
		for _, a := range n.Attr {
			if a.Key == key {
				if name := resolve(a.Val); name != "" {
					flush()
					out.image(name)
				}
				return
			}
		}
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
		case "img":
			illustrate(n, "src")
			return
		case "svg":
			for child := range n.Descendants() {
				if child.Type == html.ElementNode && child.Data == "image" {
					illustrate(child, "href")
				}
			}
			return
		case "head", "script", "style", "rp", "template":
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
	return nil
}
