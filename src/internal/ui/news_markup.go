package ui

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	xhtml "golang.org/x/net/html"
)

// Some sources send HTML fragments, others escape the whole fragment or
// send plain text. Only treat recognizable tags as markup. In particular,
// comparisons such as "P/E < 5" must survive unchanged.
var newsHTML = regexp.MustCompile("(?i)<!--|</?(?:p|br|div|span|b|strong|em|i|a|u|s|small|font|sub|sup|h[1-6]|ol|ul|li|blockquote|section|article|hr|img|figure|table|tr|th|td|html|body|head|script|style|iframe|svg|noscript|template)(?:[[:space:]/>])")

type newsBuilder struct {
	lines                      []app.NewsLine
	text                       strings.Builder
	spans                      []app.NewsSpan
	style                      app.NewsStyle
	marker                     string
	space, gap, heading, quote bool
}

func (b *newsBuilder) write(s string, style app.NewsStyle) {
	for _, r := range s {
		if unicode.IsSpace(r) {
			b.space = b.text.Len() > 0
			continue
		}
		if b.marker != "" {
			// A list item can itself start with a paragraph.
			b.text.WriteString(b.marker)
			b.marker = ""
		}
		if b.space {
			b.text.WriteByte(' ')
			b.space = false
		}
		if b.style != style {
			b.spans = append(b.spans, app.NewsSpan{Start: b.text.Len(), Style: style})
			b.style = style
		}
		b.text.WriteRune(r)
	}
}

// A paragraph gets one blank line. Hard breaks and list items use the
// next baseline. Ignore leading, trailing and repeated empty blocks.
func (b *newsBuilder) flush(gap bool) {
	if b.text.Len() > 0 {
		if b.gap && len(b.lines) > 0 {
			b.lines = append(b.lines, app.NewsLine{})
		}
		b.lines = append(b.lines, app.NewsLine{Text: b.text.String(), Heading: b.heading, Quote: b.quote, Spans: b.spans})
		b.text.Reset()
		b.spans, b.style, b.space, b.gap = nil, 0, false, false
	}
	b.gap = b.gap || gap
}

func newsBlocks(raw string, preview bool) []app.NewsLine {
	var b newsBuilder
	if !newsHTML.MatchString(raw) {
		raw = html.UnescapeString(raw)
		if !newsHTML.MatchString(raw) {
			b.plain(raw, preview)
			return b.lines
		}
	}
	// The tokenizer decodes character references in text tokens. Never
	// execute embedded content, follow hrefs or load remote resources.
	z := xhtml.NewTokenizer(strings.NewReader(raw))
	var skip string
	var bold, italic, link int
	var lists []int
	for {
		kind := z.Next()
		if kind == xhtml.ErrorToken || preview && len(b.lines) > 0 {
			b.flush(false)
			return b.lines
		}
		if kind == xhtml.TextToken {
			if skip != "" {
				continue
			}
			var style app.NewsStyle
			if bold > 0 {
				style |= app.NewsBold
			}
			if italic > 0 {
				style |= app.NewsItalic
			}
			if link > 0 {
				style |= app.NewsLink
			}
			b.write(string(z.Text()), style)
			continue
		}
		if kind != xhtml.StartTagToken && kind != xhtml.EndTagToken && kind != xhtml.SelfClosingTagToken {
			continue
		}
		rawTag, _ := z.TagName()
		tag := string(rawTag)
		end := kind == xhtml.EndTagToken
		if skip != "" {
			if tag == skip && end {
				skip = ""
			}
			continue
		}
		if kind == xhtml.SelfClosingTagToken && tag != "br" && tag != "hr" {
			continue
		}
		change := 1
		if end {
			change = -1
		}
		switch tag {
		case "head", "script", "style", "iframe", "noscript", "template", "svg":
			if !end {
				skip = tag
			}
		case "h1", "h2", "h3", "h4", "h5", "h6":
			b.flush(true)
			b.heading = !end
		case "blockquote":
			b.flush(true)
			b.quote = !end
		case "p", "div", "section", "article", "hr", "figure", "figcaption", "table":
			b.flush(len(lists) == 0)
		case "br", "tr":
			b.flush(false)
		case "td", "th":
			if !end && b.text.Len() > 0 {
				b.write(" · ", 0)
			}
		case "ul", "ol":
			b.flush(len(lists) == 0)
			b.marker = ""
			if end {
				if len(lists) > 0 {
					lists = lists[:len(lists)-1]
				}
				b.gap = len(lists) == 0
			} else if tag == "ol" {
				lists = append(lists, 1)
			} else {
				lists = append(lists, 0)
			}
		case "li":
			b.flush(false)
			b.marker = ""
			if !end {
				b.marker = "• "
				if i := len(lists) - 1; i >= 0 && lists[i] > 0 {
					b.marker = strconv.Itoa(lists[i]) + ". "
					lists[i]++
				}
			}
		case "strong", "b":
			bold = max(0, bold+change)
		case "em", "i":
			italic = max(0, italic+change)
		case "a":
			link = max(0, link+change)
		}
	}
}

// This is deliberately limited to common news copy, not a Markdown
// renderer. Only paired inline markers consume text.
var newsInline = regexp.MustCompile(`\*\*([^*]+)\*\*|__([^_]+)__|\*([^*]+)\*|\[([^\]]+)\]\([^)]*\)`)

func (b *newsBuilder) plain(raw string, preview bool) {
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		b.heading, b.quote = false, false
		// Preserve comparisons and signed values such as "> 7%" and "- 2%".
		prefix, rest, _ := strings.Cut(line, " ")
		list := (prefix == "-" || prefix == "*") && rest != "" && !startsWithNumber(rest)
		if head := strings.TrimLeft(line, "#"); len(head) != len(line) && strings.HasPrefix(head, " ") {
			b.heading, line = true, head
		} else if prefix == ">" && rest != "" && !startsWithNumber(rest) {
			b.quote, line = true, rest
		} else if list {
			b.marker, line = "• ", rest
		}
		last := 0
		for _, m := range newsInline.FindAllStringSubmatchIndex(line, -1) {
			start, end, style := m[2], m[3], app.NewsBold
			switch {
			case m[4] >= 0:
				start, end = m[4], m[5]
			case m[6] >= 0:
				start, end, style = m[6], m[7], app.NewsItalic
			case m[8] >= 0:
				start, end, style = m[8], m[9], app.NewsLink
			}
			// A multiplication such as 2*3*4 isn't emphasis.
			prev, _ := utf8.DecodeLastRuneInString(line[:m[0]])
			if strings.TrimSpace(line[start:end]) != line[start:end] || style == app.NewsItalic && unicode.IsDigit(prev) && startsWithNumber(line[start:end]) {
				continue
			}
			b.write(line[last:m[0]], 0)
			b.write(line[start:end], style)
			last = m[1]
		}
		b.write(line[last:], 0)
		b.flush(!list)
		if preview && len(b.lines) > 0 {
			break
		}
	}
}

func startsWithNumber(s string) bool {
	r, _ := utf8.DecodeRuneInString(strings.TrimSpace(s))
	return unicode.IsDigit(r)
}

func newsHeadline(title, fallback string) string {
	if !strings.ContainsAny(title, "<&*_[]#\n\r") && strings.TrimSpace(title) != "" {
		return title
	}
	var parts []string
	for _, block := range newsBlocks(title, false) {
		if block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, " ")
	}
	if blocks := newsBlocks(fallback, true); len(blocks) > 0 {
		return blocks[0].Text
	}
	return "Без заголовка"
}
