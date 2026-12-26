package ui

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func TestNewsArticleFormatting(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, raw, want string }{
		{"blocks", "<P>Итоги<br/>за год</P><p>Прогноз</p>", "Итоги\nза год\n\nПрогноз"},
		{"entities", "<p>&laquo;А&amp;Б&raquo;&nbsp;&#8212; 3%</p>", "«А&Б» — 3%"},
		{"escaped HTML", "&lt;p&gt;Обзор&lt;/p&gt;", "Обзор"},
		{"inline", `<p>Рост <strong>4</strong>% по <a href="https://example.org">данным</a> <i>компании</i>.</p>`, "Рост 4% по данным компании."},
		{"hidden", "<style>body{}</style><p>Отчёт</p><!--служебное--><script>void 0</script>", "Отчёт"},
		{"plain", "Рост < 5%, прибыль > 10%, Р/Е < 4", "Рост < 5%, прибыль > 10%, Р/Е < 4"},
		{"numbers", "> 5%\n- 2%\n2*3*4", "> 5%\n\n- 2%\n\n2*3*4"},
		{"list paragraphs", "<ol><li><p>Объём</p></li><li>Срок</li></ol>", "1. Объём\n2. Срок"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var text []string
			for _, line := range p.ArticleLines(domain.NewsItem{Text: tc.raw}) {
				text = append(text, strings.Join(strings.Fields(line.Text), " "))
			}
			if got := strings.TrimSpace(strings.Join(text, "\n")); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNewsInlineStyles(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`<p><b>Рост</b> <em>прибыли</em> <a href="https://example.org">компании</a></p>`,
		"**Рост** *прибыли* [компании](https://example.org)",
	} {
		lines := p.ArticleLines(domain.NewsItem{Text: s})
		if len(lines) != 1 || lines[0].Text != "Рост прибыли компании" {
			t.Fatalf("unexpected article %v", lines)
		}
		spans := lines[0].Spans
		if len(spans) != 3 || spans[0].Style != app.NewsBold || spans[1].Style != app.NewsItalic || spans[2].Style != app.NewsLink || spans[2].Start != len("Рост прибыли ") {
			t.Fatalf("lost styles %+v", spans)
		}
	}
	s := strings.Repeat("Широкий", 80)
	lines := p.ArticleLines(domain.NewsItem{Text: "<b>" + s + "</b>"})
	for _, line := range lines {
		if len(line.Spans) != 1 || line.Spans[0].Start != 0 || line.Spans[0].Style != app.NewsBold || p.width(-19, line.Text) > 556 {
			t.Fatal("broken style or width on wrapped line")
		}
	}
}

func TestNewsFormattedFrame(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	m := newsFixture()
	a := &m.News.Items[m.News.Index]
	a.Title = "&lt;p&gt;Компания представила &amp;laquo;План роста&amp;raquo;&lt;/p&gt;"
	a.Text = `<p>Выручка выросла на <strong>12,5%</strong> и достигла <b>48 млрд ₽</b>.<br>Подробности в <a href="https://example.org">отчёте компании</a>.</p>
	<h2>Итоги полугодия</h2>
	<ul><li>Продажи выросли на <b>8%</b>.</li><li>Компания открыла <b>15</b> магазинов.</li></ul>
	<blockquote>«Во втором полугодии сохраним темп», — <em>директор компании</em>.</blockquote>
	<p>Это демонстрационный пример для проверки форматирования.</p>`
	if m.Handle(app.Accept) != app.LayoutArticle {
		t.Fatal("layout request missing")
	}
	m.News.Lines = p.ArticleLines(m.News.Article)
	tradeFrame(t, p, &m, "news-formatted")
	m.Handle(app.Right)
	tradeFrame(t, p, &m, "news-formatted-end")
	if m.News.Top <= 0 || m.News.Top+app.NewsLines != len(m.News.Lines) {
		t.Fatal("wrong last page")
	}
}

func TestNewsArticleHeadingsAndList(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	lines := p.ArticleLines(domain.NewsItem{
		Title: "<b>Отчёт</b>",
		Text:  "<h2>Показатели</h2><ul><li>Продажи</li><li>Прибыль</li></ul>",
	})
	var headings, rows []string
	for _, line := range lines {
		if line.Heading {
			headings = append(headings, line.Text)
		} else if s := strings.TrimSpace(line.Text); s != "" {
			rows = append(rows, s)
		}
	}
	if strings.Join(headings, " ") != "Отчёт Показатели" || len(rows) != 2 ||
		!strings.HasSuffix(rows[0], "Продажи") || !strings.HasSuffix(rows[1], "Прибыль") {
		t.Fatalf("wrong headings or list boundaries: %q, %q", headings, rows)
	}
}

func TestNewsListFormatting(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	m := newsFixture()
	item := &m.News.Items[0]
	item.Title = "А & Б"
	plain := bytes.Clone(p.Draw(&m).Pix)
	for _, fallback := range []bool{false, true} {
		item.Title = "<p>А &amp; Б</p>"
		if fallback {
			item.Title, item.Text = "", item.Title
		}
		if !bytes.Equal(plain, p.Draw(&m).Pix) {
			t.Errorf("list preview differs from plain headline, fallback=%t", fallback)
		}
	}
}

func TestNewsLongHTMLWrap(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	word := strings.Repeat("ШирокийЁ", 192)
	var got strings.Builder
	for _, line := range p.ArticleLines(domain.NewsItem{Text: "<p><span>" + word + "</span></p>"}) {
		if !utf8.ValidString(line.Text) || p.width(19, line.Text) > 556 {
			t.Fatal("broken rune or overflowing line")
		}
		got.WriteString(line.Text)
	}
	if got.String() != word {
		t.Fatal("long word changed or retained markup")
	}
}
