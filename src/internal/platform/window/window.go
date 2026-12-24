// Package window presents a 640x480 framebuffer and maps device input to actions.
package window

import (
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

type Key = app.Key

const (
	Up            = app.Up
	Down          = app.Down
	Left          = app.Left
	Right         = app.Right
	Accept        = app.Accept
	Back          = app.Back
	Toggle        = app.Toggle
	Prev          = app.Prev
	Next          = app.Next
	Refresh       = app.Refresh
	Help          = app.Help
	Close         = app.Close
	ActionY       = app.ActionY
	OrdersKey     = app.OrdersKey
	ReleaseAccept = app.ReleaseAccept
	CancelHold    = app.CancelHold
)

// Some handhelds suspend the process without notifying SDL. Check wall time
// as well as elapsed time because the monotonic clock can stop during sleep.
type frameClock struct{ last time.Time }

func (c *frameClock) check(keys []Key, now time.Time) []Key {
	last := c.last
	c.last = now
	const maxGap = 500 * time.Millisecond
	if !last.IsZero() {
		wall := now.Round(0).Sub(last.Round(0))
		if wall < 0 || wall > maxGap || now.Sub(last) > maxGap {
			return append(keys, CancelHold)
		}
	}
	return keys
}
