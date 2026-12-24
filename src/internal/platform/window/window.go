// Package window presents a 640x480 framebuffer and maps device input to actions.
package window

import "github.com/Fooxboy/Finambernic/src/internal/app"

type Key = app.Key

const (
	Up      = app.Up
	Down    = app.Down
	Left    = app.Left
	Right   = app.Right
	Accept  = app.Accept
	Back    = app.Back
	Toggle  = app.Toggle
	Prev    = app.Prev
	Next    = app.Next
	Refresh = app.Refresh
	Help    = app.Help
	Close   = app.Close
)
