package ui

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func signed(n *domain.Decimal) string { return portfolio.Format(n, 2, 2, true) }

func openResult(n *domain.Decimal) string {
	s := signed(n)
	switch {
	case strings.HasPrefix(s, "−"):
		return "Убыток по открытым позициям"
	case strings.HasPrefix(s, "+"):
		return "Прибыль по открытым позициям"
	default:
		return "Итог по открытым позициям"
	}
}

func tone(n *domain.Decimal) color.RGBA {
	s := signed(n)
	if strings.HasPrefix(s, "−") {
		return chartDown
	}
	if strings.HasPrefix(s, "+") {
		return chartUp
	}
	return muted
}
func volume(r portfolio.Row) string {
	if r.Lots != nil {
		return portfolio.Format(r.Lots, 0, 6, false) + " лот."
	}
	if r.Position.Quantity == nil {
		return "—"
	}
	return portfolio.Format(r.Position.Quantity, 0, 6, false) + " шт."
}

func isBond(r portfolio.Row) bool {
	return r.Asset.Bond != nil || strings.EqualFold(r.Asset.Type, "BONDS")
}

// Pending metadata for an ISIN must not turn a bond quote into a ruble amount.
func pendingCode(r portfolio.Row) bool {
	return r.Asset.Type == "" && len(r.Ticker) == 12
}

// Quote currency alone cannot determine a bond's display unit. On MOEX
// bond prices are quoted in percent of par. Keep unknown scales unlabeled.
func priceUnit(r portfolio.Row, currency string) string {
	if isBond(r) {
		if r.Venue == "MISX" {
			return "%"
		}
		return ""
	}
	if pendingCode(r) {
		return ""
	}
	return currency
}

func price(n *domain.Decimal, unit string) string {
	s := portfolio.Format(n, 2, 6, false)
	if unit != "" && s != "—" {
		return s + " " + unit
	}
	return s
}

func positionName(r portfolio.Row) string {
	if name := strings.Join(strings.Fields(r.Name), " "); name != "" && isBond(r) {
		return name
	}
	return r.Ticker
}

// The issue number often comes last. Keep that suffix visible even if the
// issuer's name is too long to fit the row.
func (p *Renderer) rowName(r portfolio.Row) (string, int) {
	name := positionName(r)
	const w = 140
	for _, size := range []int{-20, -18, -16, -14} {
		if p.width(size, name) <= w {
			return name, size
		}
	}
	chars := []rune(name)
	if len(chars) > 5 {
		ending := "…" + string(chars[len(chars)-5:])
		for i := min(12, len(chars)-5); i > 0; i-- {
			short := string(chars[:i]) + ending
			if p.width(-15, short) <= w {
				return short, -15
			}
		}
	}
	return name, -14
}

func cardLabels(r portfolio.Row) (title, detail string) {
	code := r.Ticker
	if isBond(r) && r.Asset.ISIN != "" {
		code = r.Asset.ISIN
	}
	if r.Venue != "" {
		code += " · " + r.Venue
	}
	if isBond(r) {
		if strings.TrimSpace(r.Name) == "" {
			return "Облигация", code
		}
		return positionName(r), code
	}
	if pendingCode(r) {
		return "Инструмент", code
	}
	return code, r.Name
}

func (p *Renderer) holdings(m *app.Model) {
	p.head(m, "Портфель")
	p.round(16, 54, 608, 83, 11, surface)
	p.box(310, 68, 1, 55, edge)
	p.text(31, 80, 16, muted, "Оценка счёта")
	p.number(30, 117, -30, 266, false, ink, portfolio.Format(m.Portfolio.Equity, 2, 2, false))
	n := m.Portfolio.UnrealizedProfit
	p.text(330, 80, 16, muted, openResult(n))
	p.number(330, 115, -25, 278, false, tone(n), signed(n))
	rows := m.Portfolio.Rows
	if len(rows) == 0 {
		p.text(30, 244, -24, ink, "Открытых позиций нет")
		p.text(30, 278, 18, muted, p.key("Q / E", "L1 / R1")+" откроет остатки по валютам")
	} else {
		index := fmt.Sprintf("%d / %d", m.Index+1, len(rows))
		p.label(29, 162, 15, 144, muted, "Актив   "+index)
		p.text(190, 162, 15, muted, "График · 5 мин")
		p.right(422, 162, 15, muted, "Цена")
		header := "Оценка / За день"
		if m.Total {
			header = "Оценка / С открытия"
		}
		p.right(607, 162, 15, muted, header)
		for i := m.Offset; i < min(m.Offset+app.PageSize, len(rows)); i++ {
			r := rows[i]
			y := 171 + 66*(i-m.Offset)
			p.selection(y, 62, i == m.Index)
			c := ink
			if i == m.Index {
				c = gold
			}
			name, size := p.rowName(r)
			p.label(30, y+26, size, 140, c, name)
			p.number(30, y+49, 16, 140, false, muted, volume(r))
			h, ok := m.History[app.Series{Symbol: r.Position.Symbol, Period: "M5"}]
			if len(h.Bars) > 0 {
				spark(p.img, image.Rect(173, y+8, 302, y+54), h.Bars)
			} else {
				empty := "…"
				if ok {
					empty = "—"
				}
				p.text(224, y+36, 16, muted, empty)
			}
			unit := priceUnit(r, r.Currency)
			listUnit := ""
			if unit == "%" {
				listUnit = unit
			}
			p.number(422, y+26, -19, 113, true, ink, price(r.Price, listUnit))
			source := "счёт"
			if r.FromQuote {
				source = "рынок"
				if !r.Quote.Timestamp.IsZero() {
					source = r.Quote.Timestamp.In(chartMSK).Format("15:04")
				}
			}
			if unit != "" && unit != "%" {
				source = unit + " · " + source
			}
			p.number(422, y+49, 14, 115, true, muted, source)
			p.number(607, y+26, -19, 175, true, ink, portfolio.Format(r.Value, 2, 2, false))
			pnl := r.Position.DailyPnL
			if m.Total {
				pnl = r.Position.UnrealizedPnL
			}
			p.number(607, y+49, 17, 175, true, tone(pnl), signed(pnl))
		}
	}
	toggle := "С открытия"
	if m.Total {
		toggle = "За день"
	}
	p.footer(p.key("Enter", "A"), "График", "X", toggle, p.key("Q E", "L R"), "Деньги", p.key("O", "Select"), "Заявки", p.key("Esc", "B"), "Счета")
}

func (p *Renderer) cash(m *app.Model) {
	p.head(m, "Деньги")
	p.text(24, 87, -23, ink, "Собственные средства")
	p.text(25, 114, 17, muted, "Доступно для торговли без заёмных средств")
	entries := m.Portfolio.Cash
	if len(entries) == 0 {
		p.text(25, 208, 20, muted, "Финам не вернул остатки по валютам")
	}
	start := max(0, m.CashIndex-4)
	for i := start; i < min(start+5, len(entries)); i++ {
		y := 139 + (i-start)*58
		p.selection(y, 53, m.CashIndex == i)
		v := entries[i]
		p.text(35, y+34, -20, gold, v.Currency)
		p.number(601, y+34, -22, 405, true, ink, portfolio.Format(portfolio.CashAmount(v), 2, 9, false))
	}
	p.footer("↑ ↓", "Валюты", p.key("Esc", "B"), "Позиции", p.key("R", "Y"), "Обновить", p.key("O", "Select"), "Заявки", p.key("F1", "Start"), "Помощь")
}

func (p *Renderer) instrument(m *app.Model) {
	r := m.Portfolio.Rows[m.Index]
	title, detail := cardLabels(r)
	p.head(m, title)
	unit := priceUnit(r, r.Currency)
	p.number(20, 88, -30, 266, false, ink, price(r.Price, unit))
	if isBond(r) || pendingCode(r) {
		p.number(618, 84, 18, 321, true, muted, detail)
	} else {
		p.label(296, 84, 18, 321, muted, detail)
	}
	for i, s := range []string{"5 мин", "1 час", "1 день"} {
		x := 18 + i*79
		c := muted
		if i == m.Period {
			p.round(x, 102, 73, 28, 6, gold)
			c = base
		}
		p.text(x+(73-p.width(-15, s))/2, 122, -15, c, s)
	}
	at := "Цена из снимка счёта · график МСК"
	if unit == "%" {
		at = "Снимок счёта · % от номинала · график МСК"
	}
	if r.FromQuote {
		at = "Последняя сделка · график МСК"
	}
	if r.FromQuote && !r.Quote.Timestamp.IsZero() {
		at = "Котировка " + r.Quote.Timestamp.In(chartMSK).Format("02.01 15:04:05") + " МСК"
	}
	p.right(618, 122, 15, muted, at)
	y2 := 308
	if m.Enlarged {
		y2 = 429
	}
	p.round(16, 139, 608, y2-139, 9, surface)
	key := app.Series{Symbol: r.Position.Symbol, Period: app.Periods[m.Period]}
	h, ok := m.History[key]
	if !ok || h.Failed {
		msg := "Загружаем свечи…"
		if ok {
			msg = "История недоступна · обновите портфель"
		}
		p.text(37, (139+y2)/2, 18, muted, msg)
	} else {
		bars := h.Bars[max(0, len(h.Bars)-56):]
		chart(p.img, image.Rect(23, 145, 618, y2-6), bars, m.Line, func(x, y int, s string) { p.label(x, y, 14, 622-x, muted, s) })
	}
	if !m.Enlarged {
		avg := price(r.Position.AveragePrice, priceUnit(r, r.Position.AveragePriceCurrency))
		for i, d := range []struct {
			name, value string
			c           color.RGBA
		}{
			{"Позиция", volume(r), ink}, {"Средняя цена", avg, ink}, {"За день", signed(r.Position.DailyPnL), tone(r.Position.DailyPnL)}, {"С открытия", signed(r.Position.UnrealizedPnL), tone(r.Position.UnrealizedPnL)},
		} {
			x := 20 + i*154
			p.text(x, 333, 16, muted, d.name)
			p.number(x, 359, -18, 145, false, d.c, d.value)
		}
		p.tradeButtons(r)
	}
	mode, expand := "Линия", "Крупнее"
	if m.Line {
		mode = "Свечи"
	}
	if m.Enlarged {
		expand = "Детали"
		p.footer("↑ ↓", "Период", "X", mode, p.key("Enter", "A"), expand, p.key("Esc", "B"), "Назад")
		return
	}
	p.footer("↑ ↓", "Период", p.key("Q", "L1"), mode, p.key("Enter", "A"), expand, p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Помощь")
}

func (p *Renderer) tradeButtons(r portfolio.Row) {
	if isBond(r) || r.Asset.Option != nil || r.Asset.Future != nil {
		p.round(16, 378, 608, 47, 9, surface)
		p.text(32, 408, 17, muted, "Подать заявку можно на акции и фонды.")
		return
	}
	for i, b := range []struct {
		key, action string
		price       *domain.Decimal
		fg, bg      color.RGBA
	}{
		{"X", "Купить", r.Quote.Ask, chartUp, rgb(0x123b32)},
		{"Y", "Продать", r.Quote.Bid, chartDown, rgb(0x47242d)},
	} {
		x := 16 + i*310
		p.round(x, 376, 298, 49, 9, b.bg)
		p.round(x+14, 387, 27, 27, 7, b.fg)
		p.text(x+27-p.width(-17, b.key)/2, 407, -17, base, b.key)
		p.text(x+52, 408, -20, b.fg, b.action)
		if b.price != nil && !b.price.IsZero() && portfolio.OrdinaryPrice(r.Asset) {
			p.number(x+282, 407, -18, 136, true, ink, orderAmount(b.price, r.Asset.QuoteCurrency))
		}
	}
}
