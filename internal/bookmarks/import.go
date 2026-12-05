package bookmarks

import (
	"context"
	"fmt"
	"html"
	"os"
	"regexp"
	"sort"
	"strings"
)

// ImportResult says what an import did. Skipped counts links already in the
// library, which is the normal result of importing the same browser twice.
type ImportResult struct {
	Imported   int
	Skipped    int
	Categories int
}

var (
	bookmarkLinkPattern = regexp.MustCompile(`(?is)<a\s+[^>]*href\s*=\s*"([^"]+)"[^>]*>(.*?)(?:</a>|</dt>)`)
	bookmarkFolder      = regexp.MustCompile(`(?is)<h3[^>]*>(.*?)</h3>`)
	htmlTagPattern      = regexp.MustCompile(`(?is)<[^>]*>`)
)

// ImportHTML reads the Netscape bookmark file that Chrome, Edge, Firefox and
// Safari export. It is a flat reader on purpose: the browser's folder nesting
// is preserved only as the nearest folder before a link, because the first
// release of the library has flat categories.
func (store *Store) ImportHTML(ctx context.Context, path string) (ImportResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ImportResult{}, fmt.Errorf("bookmarks: read import: %w", err)
	}
	return store.ImportHTMLData(ctx, data)
}

// ImportHTMLData imports the bytes of a Netscape bookmark file.
func (store *Store) ImportHTMLData(ctx context.Context, data []byte) (ImportResult, error) {
	var result ImportResult
	folder := ""
	seenCategories := map[string]int64{}
	// Walk folders and links in document order. A folder heading changes the
	// category for the links that follow it until the next heading.
	matches := bookmarkFolder.FindAllStringSubmatchIndex(string(data), -1)
	links := bookmarkLinkPattern.FindAllStringSubmatchIndex(string(data), -1)
	type mark struct {
		at     int
		folder bool
		group  []int
	}
	marks := make([]mark, 0, len(matches)+len(links))
	for _, group := range matches {
		marks = append(marks, mark{at: group[0], folder: true, group: group})
	}
	for _, group := range links {
		marks = append(marks, mark{at: group[0], group: group})
	}
	// Stable order matters: a heading and a link never share an offset, but
	// sorting by offset keeps the document's own sequence.
	sort.SliceStable(marks, func(i, j int) bool { return marks[i].at < marks[j].at })
	for _, item := range marks {
		text := string(data)
		if item.folder {
			folder = cleanHTMLText(text[item.group[2]:item.group[3]])
			continue
		}
		address := html.UnescapeString(strings.TrimSpace(text[item.group[2]:item.group[3]]))
		title := cleanHTMLText(text[item.group[4]:item.group[5]])
		if !strings.HasPrefix(strings.ToLower(address), "http://") &&
			!strings.HasPrefix(strings.ToLower(address), "https://") {
			result.Skipped++
			continue
		}
		if _, err := store.GetByURL(ctx, address); err == nil {
			result.Skipped++
			continue
		}
		input := Input{URL: address, Title: title}
		if folder != "" {
			id, ok := seenCategories[strings.ToLower(folder)]
			if !ok {
				category, err := store.AddCategory(ctx, folder)
				if err != nil {
					return result, err
				}
				id = category.ID
				seenCategories[strings.ToLower(folder)] = id
				result.Categories++
			}
			input.CategoryID = id
		}
		if _, err := store.Add(ctx, input); err != nil {
			// One malformed link must not abort an import of thousands.
			result.Skipped++
			continue
		}
		result.Imported++
	}
	return result, nil
}

func cleanHTMLText(value string) string {
	value = htmlTagPattern.ReplaceAllString(value, "")
	value = html.UnescapeString(value)
	return strings.Join(strings.Fields(value), " ")
}
