package ui

import (
	"image"
	"image/color"
	"strings"
	"unicode"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func (p *Renderer) newsFace(size int, style app.NewsStyle) font.Face {
	if size != 19 {
		return p.face(size)
	}
	if style&app.NewsBold != 0 {
		return p.face(-19)
	}
	if style&app.NewsItalic == 0 {
		return p.face(19)
	}
	if p.newsItalic == nil {
		f, err := opentype.Parse(goitalic.TTF)
		if err != nil {
			panic(err)
		}
		p.newsItalic, err = opentype.NewFace(f, &opentype.FaceOptions{Size: 19, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			panic(err)
		}
	}
	return p.newsItalic
}

// Each offset is a rune boundary. Carry the style at a soft break over to
// the next line, including breaks inside long unspaced words.
func (p *Renderer) wrapArticle(block app.NewsLine, width, limit int) []app.NewsLine {
	if block.Text == "" {
		return []app.NewsLine{{}}
	}
	size := 19
	if block.Heading {
		size = -21
	}
	if limit > 0 { // Two visible preview lines and a lookahead.
		size = 17
	}
	var lines []app.NewsLine
	spans := block.Spans
	var initial app.NewsStyle
	for start := 0; start < len(block.Text) && (limit == 0 || len(lines) < limit); {
		for len(spans) > 0 && spans[0].Start <= start {
			initial, spans = spans[0].Style, spans[1:]
		}
		face := p.newsFace(size, initial)
		end, space, next := len(block.Text), -1, 0
		var advance fixed.Int26_6
		var prev rune
		for i, r := range block.Text[start:] {
			at := start + i
			if r == '₽' {
				r = 'Р'
			}
			if next < len(spans) && spans[next].Start == at {
				face = p.newsFace(size, spans[next].Style)
				next++
			} else if i > 0 {
				advance += face.Kern(prev, r)
			}
			if unicode.IsSpace(r) {
				space = at
			}
			a, _ := face.GlyphAdvance(r)
			advance += a
			if advance.Ceil() > width && i > 0 {
				end = at
				if space > start {
					end = space
				}
				break
			}
			prev = r
		}
		line := app.NewsLine{Text: block.Text[start:end], Heading: block.Heading, Quote: block.Quote}
		if initial != 0 {
			line.Spans = append(line.Spans, app.NewsSpan{Style: initial})
		}
		for _, s := range spans {
			if s.Start >= end {
				break
			}
			line.Spans = append(line.Spans, app.NewsSpan{Start: s.Start - start, Style: s.Style})
		}
		lines = append(lines, line)
		start = len(block.Text) - len(strings.TrimLeftFunc(block.Text[end:], unicode.IsSpace))
	}
	return lines
}

func (p *Renderer) drawNewsLine(x, y, size int, line app.NewsLine) {
	c := ink
	if line.Quote {
		p.box(x, y-19, 3, 26, gold)
		x += 15
		c = muted
	}
	if line.Heading {
		size, c = -21, gold
	}
	d := font.Drawer{Dst: p.img, Dot: fixed.P(x, y)}
	spans := line.Spans
	var style app.NewsStyle
	for start := 0; start < len(line.Text); {
		if len(spans) > 0 && spans[0].Start == start {
			style, spans = spans[0].Style, spans[1:]
		}
		end := len(line.Text)
		if len(spans) > 0 {
			end = spans[0].Start
		}
		fg := c
		if style&app.NewsLink != 0 {
			fg = rgb(0x91c7ff)
		}
		d.Face = p.newsFace(size, style)
		p.drawNewsRun(&d, line.Text[start:end], fg)
		start = end
	}
}

// Use the same ruble sign as the portfolio, including inside styled text.
func (p *Renderer) drawNewsRun(d *font.Drawer, s string, fg color.RGBA) {
	d.Src = image.NewUniform(fg)
	for {
		before, rest, found := strings.Cut(s, "₽")
		d.DrawString(before)
		if !found {
			return
		}
		x := d.Dot.X.Ceil()
		d.DrawString("Р")
		p.rubleBars(x, d.Dot.Y.Ceil(), d.Dot.X.Ceil()-x, fg)
		s = rest
	}
}
