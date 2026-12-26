package ui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"golang.org/x/image/math/fixed"
)

func (p *Renderer) news(m *app.Model) {
	v := &m.News
	if v.Reading {
		p.newsArticle(v)
		return
	}
	p.logo(19, 11)
	p.text(56, 35, -24, ink, "Новости компаний")
	if !v.AsOf.IsZero() {
		status, c := "Подключаемся", muted
		if v.StreamProblem != "" {
			status, c = "Снимок на "+v.AsOf.In(chartMSK).Format("15:04"), gold
		} else if v.Live {
			status, c = "Подписка активна", chartUp
		}
		p.round(602-p.width(-16, status), 22, 9, 9, 5, c)
		p.right(620, 32, -16, c, status)
	}
	p.newsScopes(v)
	back, refresh := p.key("Esc", "B"), p.key("R", "Y")
	switch {
	case v.Loading:
		p.loadingDots(318, 223, m.Spinner, gold)
		p.centered(267, -21, ink, "Загружаем новости")
		p.footer(back, "Назад")
		return
	case v.Problem != "":
		p.analyticsNotice("Новости недоступны", v.Problem, false, 0)
		p.footer(refresh, "Повторить", back, "Назад")
		return
	case len(v.Items) == 0:
		title, hint := "За 7 дней новостей нет", "Попробуйте другую вкладку."
		if len(v.Symbols) == 0 {
			switch v.Scope {
			case app.NewsFavorites:
				title, hint = "Избранное пусто", "Добавьте бумаги в избранное на экране «Рынок»."
			case app.NewsPortfolio:
				title, hint = "В портфеле нет бумаг", "Можно посмотреть новости из избранного."
			default:
				title, hint = "Бумага не выбрана", "Откройте график бумаги и нажмите ↑."
			}
		}
		p.centered(228, -21, ink, title)
		p.centered(263, 17, muted, hint)
	default:
		start := v.Index / app.PageSize * app.PageSize
		for i := start; i < min(len(v.Items), start+app.PageSize); i++ {
			p.newsRow(v.Items[i], v.Symbols, 99+(i-start)*77, i == v.Index)
		}
		p.right(620, 425, 16, muted, fmt.Sprintf("%d / %d", v.Index+1, len(v.Items)))
	}
	msg, c := "За 7 дней  ·  Время московское", muted
	switch {
	case v.Notice != "":
		msg, c = v.Notice, gold
	case v.StreamProblem != "":
		msg, c = v.StreamProblem, gold
	case v.More:
		msg = "Последние публикации за 7 дней  ·  МСК"
	}
	if len(v.Symbols) > 0 {
		p.label(20, 425, 16, 508, c, msg)
	}
	switch {
	case len(v.Items) > 0:
		p.footer("↑ ↓", "Выбор", "← →", "Листать", p.key("Enter", "A"), "Читать", refresh, "Обновить", back, "Назад")
	case len(v.Symbols) > 0:
		p.footer(refresh, "Обновить", back, "Назад")
	default:
		p.footer(back, "Назад")
	}
}

func (p *Renderer) newsScopes(v *app.NewsView) {
	p.marketBadge(16, 57, 34, p.key("Q", "L1"))
	p.marketBadge(590, 57, 34, p.key("E", "R1"))
	first := app.NewsCompany
	if v.Company == "" {
		first = app.NewsPortfolio
	}
	w := 528 / int(app.NewsFavorites-first+1)
	ticker, _ := domain.SplitSymbol(v.Company)
	for i, title := range []string{ticker, "Портфель", "Избранное"} {
		if app.NewsScope(i) < first {
			continue
		}
		x := 59 + (i-int(first))*w
		bg, fg := surface, muted
		if v.Scope == app.NewsScope(i) {
			bg, fg = gold, base
		}
		p.round(x, 52, w-6, 36, 8, bg)
		p.label(x+max(8, (w-6-p.width(-17, title))/2), 76, -17, w-22, fg, title)
	}
}

func newsSource(s string) string {
	if strings.EqualFold(s, "finam") {
		return "Финам"
	}
	return s
}

func newsTag(item domain.NewsItem, symbols []string) string {
	var tags []string
	for _, s := range item.Symbols {
		if slices.Contains(symbols, s) {
			ticker, _ := domain.SplitSymbol(s)
			if !slices.Contains(tags, ticker) {
				tags = append(tags, ticker)
			}
		}
	}
	if len(tags) > 2 {
		return fmt.Sprintf("%s  +%d", strings.Join(tags[:2], "  ·  "), len(tags)-2)
	}
	return strings.Join(tags, "  ·  ")
}

func (p *Renderer) newsRow(item domain.NewsItem, symbols []string, y int, selected bool) {
	bg, fg, accent := surface, ink, rgb(0x91c7ff)
	if selected {
		bg, fg, accent = focus, gold, gold
		p.round(16, y, 608, 73, 10, gold)
	}
	p.round(18, y+2, 604, 69, 8, bg)
	at := item.PublishedAt.In(chartMSK)
	p.text(31, y+31, -19, fg, at.Format("15:04"))
	p.text(32, y+54, 16, muted, at.Format("02.01"))
	p.box(94, y+13, 1, 47, edge)
	headline := item.Title
	if strings.TrimSpace(headline) == "" {
		headline = item.Text
	}
	lines := p.newsWrap(headline, 17, 496, 3)
	if len(lines) == 1 {
		y += 9
	}
	p.label(109, y+21, -15, 277, accent, newsTag(item, symbols))
	source := newsSource(item.Source)
	p.label(max(398, 607-p.width(15, source)), y+21, 15, 209, muted, source)
	for i, line := range lines[:min(2, len(lines))] {
		if i == 1 && len(lines) > 2 {
			line += "…"
		}
		p.label(109, y+42+i*20, 17, 498, ink, line)
	}
}

// Measure by glyph, breaking at whitespace where possible. Long URLs and
// words without spaces must advance by at least one rune on every line.
func (p *Renderer) newsWrap(text string, size, width, limit int) []string {
	var lines []string
	face := p.face(size)
	for len(text) > 0 && (limit == 0 || len(lines) < limit) {
		text = strings.TrimLeftFunc(text, unicode.IsSpace)
		if text == "" {
			break
		}
		end, space := len(text), -1
		var advance fixed.Int26_6
		var prev rune
		for i, r := range text {
			if r == '\n' || r == '\r' {
				end = i
				break
			}
			if unicode.IsSpace(r) {
				space = i
			}
			if i > 0 {
				advance += face.Kern(prev, r)
			}
			a, _ := face.GlyphAdvance(r)
			advance += a
			if advance.Ceil() > width && i > 0 {
				end = i
				if space > 0 {
					end = space
				}
				break
			}
			prev = r
		}
		lines = append(lines, text[:end])
		text = text[end:]
	}
	return lines
}

// ArticleLines is called once on open. Scrolling and quote redraws reuse
// the measured lines without traversing the entire publication each frame.
func (p *Renderer) ArticleLines(article domain.NewsItem) []app.NewsLine {
	var lines []app.NewsLine
	for _, s := range p.newsWrap(article.Title, -21, 556, 0) {
		lines = append(lines, app.NewsLine{Text: s, Heading: true})
	}
	body := article.Text
	if body == "" {
		body = "Источник опубликовал только заголовок."
	}
	for paragraph := range strings.SplitSeq(body, "\n") {
		if strings.TrimSpace(paragraph) == "" {
			continue
		}
		if len(lines) > 0 {
			lines = append(lines, app.NewsLine{})
		}
		for _, s := range p.newsWrap(paragraph, 19, 556, 0) {
			lines = append(lines, app.NewsLine{Text: s})
		}
	}
	return lines
}

func (p *Renderer) newsArticle(v *app.NewsView) {
	a := v.Article
	p.logo(19, 11)
	p.label(56, 34, -21, 290, ink, newsSource(a.Source))
	p.right(620, 34, 17, muted, a.PublishedAt.In(chartMSK).Format("02.01.2006   15:04 МСК"))
	p.round(16, 53, 608, 341, 11, surface)
	top := max(0, min(v.Top, len(v.Lines)-app.NewsLines))
	last := min(top+app.NewsLines, len(v.Lines))
	for i, line := range v.Lines[top:last] {
		size, c := 19, ink
		if line.Heading {
			size, c = -21, gold
		}
		p.text(32, 84+i*26, size, c, line.Text)
	}
	if len(v.Lines) > app.NewsLines {
		h := max(15, 308*app.NewsLines/len(v.Lines))
		p.round(607, 69, 5, 308, 2, edge)
		p.round(607, 69+(308-h)*top/(len(v.Lines)-app.NewsLines), 5, h, 2, gold)
	}
	if v.Revised {
		p.label(20, 423, 16, 485, gold, "Публикация изменена. Откройте её заново.")
	} else {
		p.label(20, 423, -16, 485, muted, newsTag(a, v.Symbols))
	}
	p.right(620, 423, 16, muted, fmt.Sprintf("%d%%", 100*last/max(1, len(v.Lines))))
	p.footer("↑ ↓", "По строке", "← →", "По странице", p.key("Esc", "B"), "К новостям")
}

func (p *Renderer) newsHelp() {
	p.logo(19, 11)
	p.text(56, 35, -24, ink, "Новости компаний")
	for i, row := range [][2]string{
		{p.key("Q / E", "L1 / R1"), "Бумага, портфель или избранное"},
		{"↑ ↓", "Выбрать новость или прокрутить текст"},
		{"← →", "Перейти на страницу вперёд или назад"},
		{p.key("Enter", "A"), "Прочитать публикацию"},
		{p.key("R", "Y"), "Обновить список и подключиться заново"},
		{p.key("Esc", "B"), "К списку или на предыдущий экран"},
	} {
		p.text(24, 84+i*34, -17, gold, row[0])
		p.text(121, 84+i*34, 18, ink, row[1])
	}
	p.round(16, 289, 608, 133, 10, surface)
	p.text(32, 321, 17, ink, "Лента за 7 дней. Время указано по Москве.")
	p.text(32, 349, 17, ink, "Финам связывает новости с конкретными бумагами.")
	p.text(32, 377, 17, ink, "С графика нажмите ↑ для новостей одной бумаги.")
	p.text(32, 405, 17, muted, "Если нет связи, обновите ленту из списка.")
	p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
}
