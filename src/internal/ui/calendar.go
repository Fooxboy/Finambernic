package ui

import (
	"fmt"
	"image/color"
	"strconv"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

func (p *Renderer) calendar(m *app.Model) {
	c := &m.Calendar
	p.logo(19, 10)
	p.text(56, 35, -24, ink, "Календарь выплат")
	p.orderAccount(m)
	back, refresh := p.key("Esc", "B"), p.key("R", "Y")
	switch {
	case c.Loading:
		p.loadingDots(318, 223, m.Spinner, gold)
		p.centered(267, -21, ink, "Загружаем календарь")
		p.footer(back, "Назад")
		return
	case c.AsOf.IsZero():
		p.analyticsNotice("Календарь недоступен", c.Problem, false, 0)
		p.footer(refresh, "Обновить", back, "Назад")
		return
	case c.Detail && c.Index >= 0 && c.Index < len(c.Rows):
		p.payoutDetail(c, c.Rows[c.Index])
		return
	}

	p.calendarControls(c)
	index := max(0, min(c.Index, len(c.Rows)-1))
	p.calendarMonth(c, index)
	if len(c.Rows) == 0 {
		p.emptyMonth(c)
	} else {
		start := index / app.PageSize * app.PageSize
		for i := start; i < min(len(c.Rows), start+app.PageSize); i++ {
			p.payoutRow(c.Rows[i], 103+(i-start)*76, c.Actual, index == i)
		}
	}
	if c.Problem != "" {
		p.label(20, 425, -16, 600, gold, operationText(c.Problem))
	} else {
		message, fg := "Для дивидендов указана дата закрытия реестра.", muted
		switch {
		case c.Incomplete:
			message, fg = "В сумму вошли только известные выплаты.", gold
		case c.Actual:
			message = "Доходы из истории счёта по дате операции."
		}
		p.text(20, 425, 16, fg, message)
		p.right(620, 425, 15, muted, c.AsOf.In(chartMSK).Format("На 02.01  15:04 МСК"))
	}
	keys := []string{"← →", "К событию", refresh, "Обновить", back, "Назад"}
	if len(c.Rows) > 0 {
		keys = append([]string{"↑ ↓", "Выбор", p.key("Enter", "A"), "Детали"}, keys...)
	}
	p.footer(keys...)
}

func (p *Renderer) calendarControls(c *app.CalendarView) {
	months := [...]string{"Январь", "Февраль", "Март", "Апрель", "Май", "Июнь",
		"Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь"}
	title := months[c.Month.Month()-1] + " " + strconv.Itoa(c.Month.Year())
	p.marketBadge(16, 59, 36, p.key("Q", "L1"))
	p.marketBadge(264, 59, 36, p.key("E", "R1"))
	p.text(158-p.width(-20, title)/2, 79, -20, ink, title)
	p.marketBadge(312, 59, 30, "X")
	for i, label := range []string{"Прогноз", "Зачислено"} {
		x, bg, fg := 350+i*140, surface, muted
		if c.Actual == (i == 1) {
			bg, fg = gold, base
		}
		p.round(x, 54, 134, 36, 8, bg)
		p.text(x+(134-p.width(-17, label))/2, 78, -17, fg, label)
	}
}

func payoutColor(kind string) color.RGBA {
	switch kind {
	case "DIVIDEND":
		return chartUp
	case "COUPON":
		return rgb(0x91c7ff)
	case "AMORTIZATION":
		return rgb(0xc0adff)
	}
	return gold
}

func (p *Renderer) calendarMonth(c *app.CalendarView, index int) {
	p.round(16, 103, 284, 297, 11, surface)
	title := "До налогов"
	if c.Actual {
		title = "За месяц"
	}
	if c.Incomplete {
		title = "Часть суммы"
	}
	p.text(30, 128, 16, muted, title)
	if len(c.Rows) != 0 {
		p.right(286, 128, 16, muted, fmt.Sprintf("%d / %d", index+1, len(c.Rows)))
	}
	if c.Currency == "MULTI" {
		p.text(30, 158, -20, ink, "Разные валюты")
	} else {
		p.number(30, 158, -26, 256, false, ink, analyticsValue(c.Total, c.Currency, false, !c.Actual))
	}
	p.box(28, 171, 260, 1, edge)
	for i, label := range []string{"Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"} {
		p.text(44+i*38-p.width(-15, label)/2, 193, -15, muted, label)
	}

	// One highlighted date for the selected event. Multiple payments can
	// share a day; keep them separate in the list and show up to two dots.
	type day struct {
		marks [2]color.RGBA
		n     int
	}
	var days [32]day
	selected := 0
	for i, row := range c.Rows {
		d := &days[row.Date.Day()]
		if i == index {
			selected = row.Date.Day()
		}
		if d.n < len(d.marks) {
			d.marks[d.n] = payoutColor(row.Kind)
			d.n++
		}
	}
	month := c.Month
	today := c.AsOf.In(chartMSK)
	first := (int(month.Weekday()) + 6) % 7 // Monday first
	last := month.AddDate(0, 1, -1).Day()
	spacing := min(43, 192/((first+last+6)/7))
	for n := 1; n <= last; n++ {
		cell := first + n - 1
		x, y := 44+(cell%7)*38, 199+spacing/2+(cell/7)*spacing
		mark := days[n]
		s, size, fg := strconv.Itoa(n), 17, muted
		if mark.n != 0 {
			size, fg = -17, ink
		}
		if n == selected {
			p.round(x-16, y-15, 32, 30, 8, gold)
			fg = base
		} else if today.Year() == month.Year() && today.Month() == month.Month() && today.Day() == n {
			p.round(x-16, y-15, 32, 30, 8, edge)
			fg = gold
		}
		for i := range mark.n {
			col := mark.marks[i]
			if n == selected {
				col = base
			}
			p.round(x-2+8*i-4*(mark.n-1), y+8, 4, 4, 2, col)
		}
		p.text(x-p.width(size, s)/2, y+5, size, fg, s)
	}
}

func (p *Renderer) emptyMonth(c *app.CalendarView) {
	title, hint := "Событий нет", "Попробуйте другой месяц"
	if c.Actual {
		title = "Нет зачислений"
	}
	if c.Problem != "" || c.Incomplete {
		title, hint = "Данных недостаточно", "Нажмите "+p.key("R", "Y")+", чтобы обновить"
	}
	p.round(312, 103, 312, 297, 11, surface)
	p.round(444, 185, 48, 45, 9, gold)
	p.round(447, 198, 42, 29, 6, surface)
	for _, x := range []int{455, 477} {
		p.round(x-2, 179, 5, 12, 2, gold)
	}
	p.round(460, 211, 16, 3, 1, gold)
	p.text(468-p.width(-21, title)/2, 269, -21, ink, title)
	p.text(468-p.width(17, hint)/2, 300, 17, muted, hint)
}

func payoutName(row app.PayoutRow) string {
	if row.Name != "" {
		return operationText(row.Name)
	}
	if row.Symbol != "" {
		return operationText(displaySymbol(row.Symbol))
	}
	if row.Description != "" {
		return operationText(row.Description)
	}
	return "Выплата"
}

func (p *Renderer) payoutRow(row app.PayoutRow, y int, actual, selected bool) {
	bg, fg := surface, ink
	if selected {
		bg, fg = focus, gold
		p.round(312, y, 312, 69, 10, gold)
	}
	p.round(314, y+2, 308, 65, 8, bg)
	accent := payoutColor(row.Kind)
	p.round(324, y+14, 38, 41, 10, base)
	date := row.Date.Format("02")
	p.text(343-p.width(-20, date)/2, y+42, -20, accent, date)
	p.label(373, y+28, -18, 238, fg, payoutName(row))
	label := row.Label()
	p.text(373, y+53, 16, accent, label)
	amount := analyticsValue(row.Amount, row.Currency, false, !actual)
	p.number(612, y+53, -18, 230-p.width(16, label), true, ink, amount)
}

func (p *Renderer) payoutDetail(c *app.CalendarView, row app.PayoutRow) {
	p.round(16, 57, 608, 88, 10, surface)
	p.text(32, 90, -20, payoutColor(row.Kind), row.Label())
	p.label(32, 122, -21, 318, ink, payoutName(row))
	caption := "Прогноз до налогов"
	amount := analyticsValue(row.Amount, row.Currency, false, true)
	if c.Actual {
		caption, amount = "По счёту", orderAmount(row.Amount, row.Currency)
	} else if row.Kind == "OFFER" {
		caption, amount = "Вне прогноза", "—"
	}
	p.right(607, 89, 16, muted, caption)
	p.number(607, 123, -26, 249, true, ink, amount)

	y := 181
	line := func(label, value string) {
		p.text(26, y, 17, muted, label)
		p.number(611, y, -18, 352, true, ink, value)
		p.box(26, y+13, 585, 1, edge)
		y += 39
	}
	if row.Symbol != "" {
		line("Инструмент", operationText(displaySymbol(row.Symbol)))
	}
	if c.Actual {
		line("Дата операции", row.Date.In(chartMSK).Format("02.01.2006   15:04 МСК"))
		p.text(26, y+6, 17, muted, "Описание операции")
		detail := operationText(row.Description)
		if detail == "" {
			detail = "Финам не передал описание."
		}
		p.orderHint(y+37, 18, ink, detail)
	} else {
		label, hint := "Дата события", "Расчёт по текущей позиции. Сумма может измениться."
		switch row.Kind {
		case "DIVIDEND":
			label = "Закрытие реестра"
			hint = "Право на дивиденды определяют по реестру. Деньги могут поступить позднее."
		case "OFFER":
			label = "Дата оферты"
			hint = "Оферта требует решения владельца. В прогноз её сумма не входит."
		case "COUPON":
			label = "Дата купона"
		case "AMORTIZATION":
			label = "Дата амортизации"
			hint = "Амортизация возвращает часть номинала облигации. Сумма входит в прогноз."
		}
		line(label, row.Date.Format("02.01.2006"))
		if !row.RecordDate.IsZero() {
			line("Закрытие реестра", row.RecordDate.Format("02.01.2006"))
			year, month, day := c.AsOf.In(chartMSK).Date()
			if row.Amount == nil && row.RecordDate.Before(time.Date(year, month, day, 0, 0, 0, 0, chartMSK)) {
				hint = "Реестр уже закрыт. По текущему остатку нельзя определить размер выплаты."
			}
		}
		unit := orderAmount(row.Unit, row.Currency)
		if row.Unit != nil && row.Currency == "" {
			unit = "Валюта неизвестна"
		}
		line("За одну бумагу", unit)
		line("В портфеле", operationQuantity(row.Quantity, false))
		p.orderHint(375, 16, muted, hint)
	}
	if c.Problem != "" {
		p.label(24, 422, 16, 506, gold, operationText(c.Problem))
	}
	p.right(610, 422, 16, muted, fmt.Sprintf("%d / %d", c.Index+1, len(c.Rows)))
	p.footer("↑ ↓", "Событие", p.key("Esc", "B"), "К списку")
}

func (p *Renderer) calendarHelp() {
	p.logo(19, 10)
	p.text(56, 35, -24, ink, "Календарь выплат")
	for i, row := range [][2]string{
		{p.key("Q / E", "L1 / R1"), "Предыдущий или следующий месяц"},
		{"← →", "Перейти к месяцу с событиями"},
		{"↑ ↓", "Выбрать событие в списке или деталях"},
		{p.key("Enter", "A"), "Открыть подробности выплаты"},
		{"X", "Переключить прогноз и зачисления"},
		{p.key("R", "Y"), "Обновить календарь из списка"},
		{p.key("Esc", "B"), "Назад"},
	} {
		p.text(24, 80+i*33, -17, gold, row[0])
		p.text(114, 80+i*33, 18, ink, row[1])
	}
	p.round(16, 302, 608, 122, 10, surface)
	p.text(30, 331, 16, ink, "Прогноз на 12 месяцев учитывает текущее количество бумаг.")
	p.text(30, 356, 16, ink, "У дивидендов указана дата закрытия реестра.")
	p.text(30, 381, 16, muted, "Зачисления — доходы по счёту за текущий и три прошлых")
	p.text(30, 406, 16, muted, "месяца. Даты и время указаны по Москве.")
	p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
}
