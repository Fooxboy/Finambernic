package ui

import (
	"bytes"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func newsFixture() app.Model {
	at := time.Date(2026, 8, 12, 15, 12, 0, 0, chartMSK)
	v := app.NewsView{Scope: app.NewsPortfolio, Company: "SBER@MISX", Symbols: []string{"SBER@MISX", "AFLT@MISX", "ROSN@MISX", "YDEX@MISX"}}
	body := "Акционеры рассмотрят предложение совета директоров на ближайшем собрании. В повестку также включили утверждение годового отчёта.\n\nРазмер выплаты и дату закрытия реестра объявят после голосования. Материалы собрания появятся на сайте компании.\n\nУчастники смогут направить свои вопросы заранее. Представители компании расскажут о результатах полугодия и планах на осень.\n\nЭто демонстрационный пример для проверки экрана чтения."
	var items []domain.NewsItem
	for i, title := range []string{
		"Аэрофлот откроет новые рейсы из Москвы в Иркутск",
		"Совет директоров Сбербанка предложил направить часть прибыли на дивиденды",
		"Роснефть опубликовала операционные результаты за первое полугодие",
		"Яндекс представит новые сервисы на осенней конференции",
		"Объявлена дата собрания акционеров",
	} {
		symbol := []string{"AFLT@MISX", "SBER@MISX", "ROSN@MISX", "YDEX@MISX", "SBER@MISX"}[i]
		items = append(items, domain.NewsItem{ID: int64(i + 1), Version: 1, Source: "Демо", Symbols: []string{symbol}, Title: title, PublishedAt: at.Add(-time.Duration(i*i*16+i*21+4) * time.Minute)})
	}
	items[1].Text = body
	v.ApplyHistory(at, items, false)
	v.Index, v.Live = 1, true
	return app.Model{Page: app.News, News: v}
}

func TestNewsScreens(t *testing.T) {
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		m := newsFixture()
		v := &m.News
		frame := func(name string) { t.Helper(); tradeFrame(t, p, &m, "news-"+name) }
		frame("list")
		if p.img.RGBAAt(31, 176) != gold || Animating(&m) {
			t.Fatal("wrong focus or loading")
		}
		if m.Handle(app.Accept) != app.LayoutArticle {
			t.Fatal("no article layout requested")
		}
		v.Lines = p.ArticleLines(v.Article)
		frame("article")
		start := bytes.Clone(p.img.Pix)
		m.Handle(app.Right)
		frame("end")
		if v.Top == 0 || bytes.Equal(start, p.img.Pix) || v.Top+app.NewsLines != len(v.Lines) {
			t.Fatal("page did not reach end of article")
		}
		m.Handle(app.Back)
		m.Handle(app.Prev)
		frame("loading")
		if !Animating(&m) {
			t.Fatal("missing loading indicator")
		}
		v.ApplyHistory(time.Now(), nil, false)
		v.StreamProblem = "Подписка · нет связи"
		frame("offline")
		m.Handle(app.Prev)
		frame("empty")
		v.Fail("Финам отклонил запрос.")
		frame("error")
		m.Help = true
		frame("help")
	}
}

func TestNewsWrapDoesNotDropText(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	title := strings.Repeat("Широкий заголовок  ", 70)
	body := "\r\nПервая строка\r\n\r\n" + strings.Repeat("ёЯёРУabc", 1024) + " дальше\tтекст"
	var b strings.Builder
	for _, line := range p.ArticleLines(domain.NewsItem{Title: title, Text: body}) {
		size := 19
		if line.Heading {
			size = -21
		}
		if !utf8.ValidString(line.Text) || p.width(size, line.Text) > 556 {
			t.Fatalf("invalid article line of width %d", p.width(size, line.Text))
		}
		b.WriteString(line.Text)
	}
	squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
	if squash(b.String()) != squash(title+body) {
		t.Fatal("lost part of the article")
	}
}
