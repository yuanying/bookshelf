package catalog

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yuanying/bookshelf/internal/model"
	"golang.org/x/net/html"
	"golang.org/x/sync/errgroup"
)

func (s *scan) yukkuri() error {
	const raw = "yukkuri/db/raw"
	pages, err := fs.ReadDir(s.fs, raw)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	seen := make(map[model.ItemID]bool)
	for _, page := range pages {
		if ignored(page.Name()) || !page.Type().IsRegular() || path.Ext(page.Name()) != ".html" {
			continue
		}
		entries, err := listing(s, path.Join(raw, page.Name()), parseStories)
		if err != nil {
			return err
		}
		summaries, err := s.summaries(entries)
		if err != nil {
			return err
		}
		for i, entry := range entries {
			if seen[entry.ID] {
				continue
			}
			seen[entry.ID] = true
			summary := summaries[i]
			if err := s.add(entry, summary.stamp, func(item *model.Item) error {
				if summary.name == "" {
					return nil
				}
				data, err := fs.ReadFile(s.fs, summary.name)
				item.Synopsis = strings.TrimSpace(string(data))
				return err
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// StoryDir returns the bookshelf-relative directory for a yukkuri item.
func StoryDir(id model.ItemID) (string, error) {
	number, ok := strings.CutPrefix(string(id), "yukkuri:")
	no, err := strconv.ParseUint(number, 10, 32)
	if !ok || err != nil {
		return "", fs.ErrInvalid
	}
	return fmt.Sprintf("yukkuri/db/ss/%02d/%d", no/1000, no), nil
}

type summaryFile struct{ name, stamp string }

// Overlap NFS lookups within one listing page. Only the scan owner writes SQLite.
func (s *scan) summaries(entries []model.Item) ([]summaryFile, error) {
	files := make([]summaryFile, len(entries))
	var group errgroup.Group
	group.SetLimit(8)
	for i, entry := range entries {
		group.Go(func() error {
			if err := s.ctx.Err(); err != nil {
				return err
			}
			dir, err := StoryDir(entry.ID)
			if err != nil {
				return err
			}
			name := path.Join(dir, "summary.txt")
			stamp, err := s.fileStamp(name)
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			files[i] = summaryFile{name: name, stamp: stamp}
			return nil
		})
	}
	return files, group.Wait()
}

var authorCount = regexp.MustCompile(`\([0-9]+\)$`)

func parseStories(data []byte) ([]model.Item, error) {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var entries []model.Item
	for row := range doc.Descendants() {
		if row.Type != html.ElementNode || row.Data != "tr" {
			continue
		}
		var cells []*html.Node
		for child := range row.ChildNodes() {
			if child.Type == html.ElementNode && child.Data == "td" {
				cells = append(cells, child)
			}
		}
		if len(cells) == 0 || !hasBadge(cells[0]) {
			continue
		}
		if len(cells) < 14 {
			return nil, errors.New("incomplete yukkuri row")
		}
		number := strings.TrimPrefix(nodeText(cells[1]), "anko")
		if _, err := strconv.ParseUint(number, 10, 32); err != nil {
			return nil, err
		}
		rating, err := strconv.Atoi(nodeText(cells[7]))
		if err != nil {
			return nil, err
		}
		posted, err := time.ParseInLocation("06/01/02 15:04:05", nodeText(cells[13]), japan)
		if err != nil {
			return nil, err
		}
		entry := model.Item{
			ID: model.ItemID("yukkuri:" + number), Collection: model.CollectionYukkuri,
			Title: cmp.Or(anchorText(cells[2]), "anko"+number), Subtitle: nodeText(cells[4]), Rating: &rating,
			Size: nodeText(cells[12]), Date: &posted,
		}
		if author := strings.TrimSpace(authorCount.ReplaceAllString(anchorText(cells[6]), "")); author != "" {
			entry.Authors = []string{author}
		}
		for genre := range cells[3].Descendants() {
			if genre.Type == html.ElementNode && genre.Data == "span" {
				entry.Tags = append(entry.Tags, nodeText(genre))
			}
		}
		if entry.Subtitle != "" {
			entry.Tags = append(entry.Tags, entry.Subtitle)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func hasBadge(cell *html.Node) bool {
	for node := range cell.Descendants() {
		if node.Type == html.ElementNode && node.Data == "img" {
			for _, attr := range node.Attr {
				if attr.Key == "src" && strings.Contains(attr.Val, "icoBadge") {
					return true
				}
			}
		}
	}
	return false
}

func anchorText(cell *html.Node) string {
	for node := range cell.Descendants() {
		if node.Type == html.ElementNode && node.Data == "a" {
			return nodeText(node)
		}
	}
	return ""
}

func nodeText(node *html.Node) string {
	var b strings.Builder
	for child := range node.Descendants() {
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
		}
	}
	return strings.TrimSpace(b.String())
}
