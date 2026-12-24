package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func (p *Renderer) Draw(m *app.Model) *image.RGBA {
	p.box(0, 0, 640, 480, base)
	switch {
	case m.Interactive && (m.Page == app.Welcome || m.Page == app.EnterKey || m.Page == app.PairPhone):
		p.deviceLogin(m)
	case m.Help && m.Page == app.Welcome:
		p.connectHelp()
	case m.Help:
		p.help(m)
	case m.Page == app.Welcome:
		p.welcome(m)
	case m.Page == app.Accounts:
		p.accounts(m)
	case m.Busy || m.Error != "":
		p.brand(true)
		msg := "Загружаем портфель…"
		if m.Error != "" {
			msg = m.Error
		}
		p.label(30, 228, -24, 580, ink, msg)
		if m.Busy {
			p.progress(30, 264, 460, m.Spinner)
			p.footer(p.key("Esc", "B"), "Отмена")
		} else {
			p.footer(p.key("R", "Y"), "Обновить", p.key("Esc", "B"), "К счетам")
		}
	case m.Page == app.Instrument && m.Selected() != "":
		p.instrument(m)
	case m.Page == app.Cash:
		p.cash(m)
	default:
		p.holdings(m)
	}
	if m.ConfirmLogout {
		p.logoutDialog(m.LogoutSelected, m.Interactive)
	}
	return p.img
}

func (p *Renderer) logoutDialog(leave, interactive bool) {
	shade := image.NewUniform(color.RGBA{A: 176})
	draw.Draw(p.img, p.img.Bounds(), shade, image.Point{}, draw.Over)
	p.round(90, 112, 460, 214, 15, edge)
	p.round(91, 113, 458, 212, 14, surface)
	p.text(118, 159, -27, ink, "Выйти из Финама?")
	p.text(118, 196, 18, muted, "Вы вернётесь на экран входа.")
	note := "Ключ останется на устройстве."
	if interactive {
		note = "Для нового входа понадобится ключ."
	}
	p.text(118, 221, 18, muted, note)
	p.button(118, 250, 194, "Остаться", !leave)
	p.button(328, 250, 194, "Выйти", leave)
	p.footer("← →", "Выбор", p.key("Enter", "A"), "Подтвердить", p.key("Esc", "B"), "Отмена")
}

// Indeterminate progress. The server does not report a percentage.
func (p *Renderer) progress(x, y, width, step int) {
	p.round(x, y, width, 6, 3, edge)
	at := int((1 - math.Cos(math.Pi*float64(step)/8)) * 0.5 * float64(width-68))
	p.round(x+at, y, 68, 6, 3, gold)
}

func (p *Renderer) welcome(m *app.Model) {
	p.brand(m.ConfirmFull)
	// A custom motif of stacked candlesticks, separate from the data views.
	for i, h := range []int{56, 76, 45, 91, 64, 108, 76, 112} {
		x, y := 399+i*30, 238-i*13
		c := rgb(0x5c4226)
		if i%3 != 1 {
			c = rgb(0x9a6523)
		}
		if m.Busy {
			d := float64(m.Spinner-i*2) * math.Pi / 8
			h += int(12 * math.Cos(d))
			if math.Cos(d) > 0.65 {
				c = gold
			}
		} else if i == 7 {
			c = gold
		}
		p.box(x+8, y-h/2-24, 2, h+48, c)
		p.round(x, y-h/2, 18, h, 4, c)
	}
	p.text(26, 114, -16, gold, "FINAM TRADE   /   ПОРТФЕЛЬ")
	title := "Ваши инвестиции"
	a, b := "Позиции, цены и графики", "на одном экране."
	button := "Подключить Финам"
	switch {
	case m.Busy:
		title = "Входим в Финам"
		a = "Проверяем ключ из файла"
		b = "и доступ к счетам…"
	case m.ConfirmFull:
		title = "Вы подключены"
		a = "Финам принял ключ из файла."
		b = "Можно открыть список счетов."
		button = "К счетам"
	case m.Error != "":
		title = "Нет подключения"
		a = "Проверьте сеть и файл ключа."
		b = ""
		button = "Повторить"
	}
	p.text(24, 166, -36, ink, title)
	p.text(26, 209, 19, muted, a)
	p.text(26, 237, 19, muted, b)
	if m.Busy {
		p.progress(26, 302, 304, m.Spinner)
		p.text(26, 362, 17, muted, "После входа вы сможете выбрать счёт.")
		p.footer(p.key("Esc", "B"), "Отменить вход", p.key("F1", "Start"), "Помощь")
		return
	}
	p.button(26, 294, 302, p.key("Enter", "A")+"    "+button, true)
	extra := "Для входа используем ключ Финама из файла на устройстве."
	if m.Error != "" {
		extra = m.Error
	}
	if m.ConfirmFull {
		extra = "Ключ разрешает торговлю. Здесь доступен только просмотр."
	}
	p.label(26, 385, 17, 590, muted, extra)
	back := "Выход"
	if m.ConfirmFull {
		back = "Выйти…"
	}
	p.footer(p.key("Enter", "A"), "Дальше", p.key("Esc", "B"), back, p.key("F1", "Start"), "Помощь")
}

func accountAmount(card app.AccountCard) string {
	amount := portfolio.Format(card.Equity, 2, 2, false)
	if amount != "—" && card.EquityCurrency == "RUB" {
		return amount + " ₽"
	}
	return amount
}

func (p *Renderer) accounts(m *app.Model) {
	p.brand(true)
	p.text(23, 102, -29, ink, "Выберите счёт")
	p.right(614, 100, 17, muted, fmt.Sprintf("%d / %d", m.Account+1, len(m.Accounts)))
	start := max(0, m.Account-2)
	for i := start; i < min(start+3, len(m.Accounts)); i++ {
		y := 126 + (i-start)*90
		active := i == m.Account
		card := m.Accounts[i]
		p.selection(y, 81, active)
		c := ink
		if active {
			c = gold
		}
		p.label(35, y+34, -23, 273, c, card.Alias)
		detail := card.Masked
		if card.Kind != "" {
			detail = card.Kind + "   ·   " + detail
		}
		p.label(35, y+61, 17, 306, muted, detail)
		switch {
		case card.Loading:
			p.progress(449, y+38, 152, m.Spinner)
		case card.Failed:
			p.right(601, y+47, 17, gold, "Не удалось обновить")
		default:
			p.number(601, y+49, -23, 248, true, ink, accountAmount(card))
		}
	}
	note := "Оценка включает деньги и стоимость открытых позиций."
	if m.LabelsFailed {
		note = "Не удалось прочитать подписи из accounts.json."
	}
	p.label(23, 412, 17, 600, muted, note)
	p.footer("↑ ↓", "Выбор", p.key("Enter", "A"), "Портфель", p.key("R", "Y"), "Обновить", p.key("Esc", "B"), "Выйти…")
}

func (p *Renderer) selection(y, h int, active bool) {
	if active {
		p.round(16, y, 608, h, 9, gold)
		p.round(18, y+2, 604, h-4, 7, focus)
	} else {
		p.round(16, y, 608, h, 9, surface)
	}
}

func (p *Renderer) head(m *app.Model, title string) {
	p.logo(19, 10)
	p.label(56, 35, -24, 242, ink, title)
	if m.Account < len(m.Accounts) {
		p.label(308, 33, -16, 92, muted, m.Accounts[m.Account].Alias)
	}
	stamp := "Снимок " + m.Updated.Format("15:04:05")
	accountFailed := m.AccountOffline && !m.AccountRetrying
	quotesFailed := m.QuotesOffline && !m.QuotesRetrying
	switch {
	case accountFailed || quotesFailed:
		p.right(621, 41, -14, chartDown, sources(accountFailed, quotesFailed)+" · нет обновлений")
	case m.AccountRetrying || m.QuotesRetrying:
		p.right(621, 41, -14, gold, "Обновляем "+strings.ToLower(sources(m.AccountRetrying, m.QuotesRetrying))+"…")
	case m.AccountPolling || m.QuotesPolling:
		p.right(621, 41, -14, gold, sources(m.AccountPolling, m.QuotesPolling)+" · раз в 15 с")
	default:
		p.right(621, 33, 16, muted, stamp)
		return
	}
	p.right(621, 21, 14, muted, stamp)
}

func sources(account, quotes bool) string {
	if account && quotes {
		return "Счёт и цены"
	}
	if account {
		return "Счёт"
	}
	return "Цены"
}

func (p *Renderer) connectHelp() {
	p.brand(false)
	p.text(24, 101, -26, ink, "Как подключиться")
	lines := []string{
		"1. Откройте api.finam.ru/tokens на компьютере.",
		"2. Выберите счета и права доступа для ключа.",
		"3. Сохраните ключ одной строкой в файле finam.txt.",
		"Папка в Windows",
		"%LOCALAPPDATA%\\Finambernic\\private",
		"4. Вернитесь назад и нажмите Enter. Выберите счёт.",
	}
	if !p.pc {
		lines[0] = "1. Откройте api.finam.ru/tokens на телефоне."
		lines[2] = "3. Введите ключ с помощью экранной клавиатуры"
		lines[3] = "или передайте его с телефона по QR-коду."
		lines[4] = "Подходит и ключ с полным доступом."
		lines[5] = "4. Нажмите A и выберите счёт."
	}
	for i, s := range lines {
		c := ink
		if i == 4 {
			c = gold
		}
		p.label(24, 148+i*40, 19, 590, c, s)
	}
	p.text(24, 407, 16, muted, "В файле ключ хранится открытым текстом. Ограничьте доступ.")
	p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
}

func (p *Renderer) help(m *app.Model) {
	p.logo(19, 10)
	p.text(56, 35, -24, ink, "Управление")
	for i, pair := range [][2]string{
		{"↑ ↓", "Выбор строки или периода графика"},
		{"← →", "Листать портфель по четыре строки"},
		{p.key("Enter", "A"), "Выбрать, открыть или увеличить график"},
		{"X", "За день / с открытия позиции · вид графика"},
		{p.key("Q / E", "L1 / R1"), "Переключить позиции и деньги"},
		{p.key("R", "Y"), "Заново загрузить портфель и котировки"},
		{p.key("Esc", "B"), "Назад · в списке счетов — запрос на выход"},
	} {
		y := 76 + i*34
		p.text(24, y, -17, gold, pair[0])
		p.label(118, y, 17, 495, ink, pair[1])
	}
	p.text(24, 321, 16, muted, "Итог с открытия — прибыль или убыток по открытой позиции.")
	p.text(24, 344, 16, muted, "В позициях могут учитываться неисполненные заявки.")
	if m.AccountReason != "" || m.QuotesReason != "" {
		for i, s := range []struct {
			name, reason string
			polling      bool
		}{{"Счёт", m.AccountReason, m.AccountPolling}, {"Цены", m.QuotesReason, m.QuotesPolling}} {
			if s.reason == "" {
				continue
			}
			msg := "данные могут устареть"
			if s.polling {
				msg = "резервное обновление каждые ~15 с"
			}
			p.label(24, 381+i*25, 16, 592, gold, s.name+" · "+s.reason+" · "+msg)
		}
	} else {
		p.text(24, 378, 16, muted, "Под ценой — время котировки (МСК) или источник «счёт».")
		p.text(24, 403, 16, muted, "Прочерк — нет данных или нельзя надёжно оценить позицию.")
	}
	p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
}
