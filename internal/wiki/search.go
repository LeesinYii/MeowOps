package wiki

import (
	"sort"
	"strings"
	"unicode"
)

// Hit is one page that matched a query, with enough of the text around the match
// to tell why it matched. A list of titles alone forces the reader to open each
// page to find out whether it is the one they meant.
type Hit struct {
	Page    Page
	Score   int
	Snippet string
	// Matched names the field that scored highest, so a result list can say
	// where the query was found instead of leaving the reader to guess.
	Matched string
}

// searchWeights set how much each field contributes. A title match is worth far
// more than a body match: with tens of thousands of material pages, a word that
// appears once in a long article is weak evidence, while a word in the title is
// what the page is about.
const (
	weightTitleExact = 120
	weightTitle      = 60
	weightAlias      = 48
	weightTag        = 34
	weightDesc       = 22
	weightBody       = 8
	// weightBodyRepeat caps how much repeating a word in one page can add. A
	// long article that says "ffmpeg" forty times is not forty times as
	// relevant as one that says it once.
	weightBodyRepeat = 12
	// weightAllTokens rewards a page that holds every word of the query. One
	// word out of three is a much weaker match than three out of three.
	weightAllTokens = 40
	// weightBodyExact rewards a body that holds the query as one run of words.
	// A page saying "知识管理" is about it; a page saying "知识" and, elsewhere,
	// "管理" is only near it.
	weightBodyExact = 45
)

// minCoverage is the share of the query's words a page must hold to be a
// result at all. A three-word Chinese query splits into three pairs, and a page
// that holds one of them is a coincidence rather than an answer: searching
// "知识管理" must not return every page that mentions 知识星球.
const minCoverage = 0.5

// proximityWindow is how many bytes apart two of the query's words may sit and
// still count as being said together. Chinese runs about three bytes a
// character, so this is roughly eighty characters: a sentence and its
// neighbour, not the far end of a long article.
const proximityWindow = 240

// Search finds the pages that mention the query, best first. The query is split
// the way Chinese and English are both written: Latin text by word, Chinese by
// overlapping pairs, because a search engine here has no dictionary and a pair
// is the smallest unit that carries meaning in an unsegmented language.
func (bundle *Bundle) Search(query string, limit int) ([]Hit, error) {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.search(query, limit)
}

// search is the unlocked half of Search.
func (bundle *Bundle) search(query string, limit int) ([]Hit, error) {
	pages, err := bundle.pagesLocked()
	if err != nil {
		return nil, err
	}
	return SearchIn(pages, query, limit), nil
}

// SearchIn scores pages that were already read, best first.
//
// A reload has the pages in hand and then asks for the results of the query on
// screen; walking the library again to answer a question it just read is the
// cost this split removes. The order of the results is the same as Search's.
func SearchIn(pages []Page, query string, limit int) []Hit {
	tokens := queryTokens(query)
	if len(tokens) == 0 {
		return nil
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	hits := make([]Hit, 0, 16)
	for _, page := range pages {
		hit, ok := scorePage(page, tokens, needle)
		if !ok {
			continue
		}
		hits = append(hits, hit)
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if !hits[i].Page.Updated.Equal(hits[j].Page.Updated) {
			return hits[i].Page.Updated.After(hits[j].Page.Updated)
		}
		return hits[i].Page.Title < hits[j].Page.Title
	})
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// scorePage adds up what each field is worth. It reports false when the page
// holds none of the query's words, which is the common case and should cost no
// snippet work.
func scorePage(page Page, tokens []string, needle string) (Hit, bool) {
	title := strings.ToLower(page.Title)
	body := strings.ToLower(page.Body)
	description := strings.ToLower(page.Description)
	var tags strings.Builder
	for _, tag := range page.Tags {
		tags.WriteString(strings.ToLower(tag))
		tags.WriteByte(' ')
	}
	tagText := tags.String()
	var aliases strings.Builder
	for _, alias := range page.Aliases {
		aliases.WriteString(strings.ToLower(alias))
		aliases.WriteByte(' ')
	}
	aliasText := aliases.String()

	score := 0
	found := 0
	best := ""
	titleNames := needle != "" && strings.Contains(title, needle)
	tagNames := needle != "" && strings.Contains(tagText, needle)
	aliasNames := needle != "" && strings.Contains(aliasText, needle)
	for _, token := range tokens {
		tokenTitle := strings.Contains(title, token)
		tokenBody := strings.Contains(body, token)
		tokenAlias := strings.Contains(aliasText, token)
		tokenTag := strings.Contains(tagText, token)
		tokenDesc := strings.Contains(description, token)
		if !tokenTitle && !tokenBody && !tokenAlias && !tokenTag && !tokenDesc {
			continue
		}
		found++
		if tokenTitle {
			score += weightTitle
			if best == "" {
				best = "title"
			}
		}
		if tokenAlias {
			score += weightAlias
			if best == "" {
				best = "alias"
			}
		}
		if tokenTag {
			score += weightTag
			if best == "" {
				best = "tag"
			}
		}
		if tokenDesc {
			score += weightDesc
			if best == "" {
				best = "description"
			}
		}
		if tokenBody {
			count := strings.Count(body, token)
			score += weightBody
			if extra := (count - 1) * weightBody; extra > 0 {
				score += min(extra, weightBodyRepeat)
			}
			if best == "" {
				best = "body"
			}
		}
	}
	if found == 0 {
		return Hit{}, false
	}
	if needle != "" && strings.Contains(title, needle) {
		score += weightTitleExact
		best = "title"
	}
	if needle != "" && strings.Contains(aliasText, needle) {
		score += weightAlias
		best = "alias"
	}
	if len(tokens) > 1 && float64(found)/float64(len(tokens)) < minCoverage {
		return Hit{}, false
	}
	// A page whose title, alias or tag names the query is about it. Anything
	// else has to say the words near each other: an article that mentions 知识 in
	// one section and 管理 two screens later is not about 知识管理, however many
	// of the words it happens to contain.
	if len(tokens) > 1 && !titleNames && !tagNames && !aliasNames {
		need := min(2, len(tokens))
		if !bodyProximity(body, tokens, need) {
			return Hit{}, false
		}
	}
	if needle != "" && strings.Contains(body, needle) {
		score += weightBodyExact
		if best == "" {
			best = "body"
		}
	}
	if found == len(tokens) && len(tokens) > 1 {
		score += weightAllTokens
	}
	if page.Starred {
		// A page the reader marked is the one they are more likely to mean when
		// several pages match equally. It breaks ties rather than winning them.
		score += 15
	}
	return Hit{
		Page:    page,
		Score:   score,
		Snippet: snippetAround(page.Body, needle, tokens),
		Matched: best,
	}, true
}

// snippetAround returns the text around the first hit, so a result row shows the
// sentence that matched instead of the page's opening line.
func snippetAround(body, needle string, tokens []string) string {
	flat := flattenSpace(body)
	if flat == "" {
		return ""
	}
	lower := strings.ToLower(flat)
	at := -1
	// The whole query first: the sentence that says it in one go is the one
	// worth showing, even when some of its words also appear earlier.
	if needle != "" {
		at = strings.Index(lower, needle)
	}
	if at < 0 {
		for _, token := range tokens {
			if index := strings.Index(lower, token); index >= 0 && (at < 0 || index < at) {
				at = index
			}
		}
	}
	if at < 0 {
		return clipRunes(flat, 0, 90)
	}
	// The index is a byte offset into ASCII-lowered text; Chinese keeps its byte
	// length through ToLower, so slicing on it lands on a rune boundary.
	start := at
	for start > 0 && at-start < 45 && !isSpaceByte(flat[start-1]) {
		start--
	}
	end := at
	for end < len(flat) && end-at < 90 {
		end++
	}
	return clipRunes(flat, start, end)
}

// flattenSpace folds a body onto one line, because a snippet cut across a
// paragraph break shows a blank gap in the middle of a sentence.
func flattenSpace(body string) string {
	var buf strings.Builder
	buf.Grow(len(body))
	lastSpace := false
	for _, r := range body {
		if r == '\n' || r == '\t' || r == '\r' {
			if !lastSpace {
				buf.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		lastSpace = r == ' '
		buf.WriteRune(r)
	}
	return strings.TrimSpace(buf.String())
}

func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\n' || b == '\t'
}

// clipRunes cuts a byte range out of a string that is already rune-aligned and
// trims the noise an excerpt should not start or end with.
func clipRunes(text string, start, end int) string {
	if start < 0 {
		start = 0
	}
	if end > len(text) {
		end = len(text)
	}
	if start >= end {
		return ""
	}
	return strings.Trim(text[start:end], " ,.;:!?，。；：！？、")
}

// queryTokens splits a query into the units a match is scored on: Latin runs by
// word, Chinese runs by overlapping pairs. Overlapping pairs are what make a
// query like "语义搜索" find a page that says "语义检索": both share "语义".
func queryTokens(query string) []string {
	var tokens []string
	seen := make(map[string]bool, 8)
	add := func(token string) {
		token = strings.ToLower(strings.TrimSpace(token))
		if token == "" || seen[token] {
			return
		}
		seen[token] = true
		tokens = append(tokens, token)
	}
	var latin strings.Builder
	var cjk []rune
	flushLatin := func() {
		if latin.Len() > 0 {
			add(latin.String())
			latin.Reset()
		}
	}
	flushCJK := func() {
		switch len(cjk) {
		case 0:
		case 1:
			add(string(cjk))
		default:
			for i := 0; i+1 < len(cjk); i++ {
				add(string(cjk[i : i+2]))
			}
		}
		cjk = cjk[:0]
	}
	for _, r := range query {
		switch {
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			flushLatin()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			latin.WriteRune(r)
		default:
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()
	return tokens
}

// bodyProximity reports whether body holds need distinct words of the query
// within one window. It looks at the first few occurrences of each word rather
// than every one: a long article repeats its words, and the pair that matters is
// almost always among the early ones.
func bodyProximity(body string, tokens []string, need int) bool {
	type occurrence struct {
		at    int
		token int
	}
	var found []occurrence
	for index, token := range tokens {
		at := 0
		for count := 0; count < 6; count++ {
			rel := strings.Index(body[at:], token)
			if rel < 0 {
				break
			}
			at += rel
			found = append(found, occurrence{at: at, token: index})
			at += len(token)
		}
	}
	if len(found) < need {
		return false
	}
	sort.Slice(found, func(i, j int) bool { return found[i].at < found[j].at })
	seen := make(map[int]bool, len(tokens))
	for start := range found {
		clear(seen)
		for end := start; end < len(found) && found[end].at-found[start].at <= proximityWindow; end++ {
			seen[found[end].token] = true
			if len(seen) >= need {
				return true
			}
		}
	}
	return false
}
