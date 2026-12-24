package ui

import (
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

func TestNavigationScreens(t *testing.T) {
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		m := marketFixture()
		m.Accounts = []app.AccountCard{{Alias: "Основной"}}
		m.Portfolio.Rows = append(m.Portfolio.Rows, m.Market.Rows["SBER@MISX"])
		m.Page = app.Holdings
		tradeFrame(t, p, &m, "nav-portfolio")
		m.Handle(app.Help)
		m.Handle(app.Down)
		m.Handle(app.Right)
		if m.Menu.Item != app.NavDepth || !m.Menu.Open || Animating(&m) {
			t.Fatal("menu not focused on depth")
		}
		tradeFrame(t, p, &m, "nav-menu")
		m.Handle(app.Accept)
		if !m.Depth.Active || !Animating(&m) {
			t.Fatal("missing initial loading indicator")
		}
		m.Handle(app.Back)
		tradeFrame(t, p, &m, "nav-chart")
	}
}
