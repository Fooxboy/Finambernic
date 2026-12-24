package window

import (
	"slices"
	"testing"
)

func TestWindowsInput(t *testing.T) {
	var d desktop
	const keyDown, keyUp, sysKeyUp, repeat = 0x0100, 0x0101, 0x0105, 1 << 30
	d.proc(0, keyDown, 0x0d, 0)
	d.proc(0, keyDown, 0x0d, repeat)
	d.proc(0, keyUp, 0x0d, repeat)
	d.proc(0, keyDown, 'O', 0)
	d.proc(0, keyDown, 'O', repeat)
	d.proc(0, keyDown, 0x26, repeat)
	d.proc(0, keyDown, 0x0d, 0)
	d.proc(0, sysKeyUp, 0x0d, repeat)
	want := []Key{Accept, ReleaseAccept, OrdersKey, Up, Accept, ReleaseAccept}
	if !slices.Equal(d.keys, want) {
		t.Fatalf("got %v, want %v", d.keys, want)
	}
}

func TestWindowsCancelHold(t *testing.T) {
	for _, m := range []struct{ msg, wp uintptr }{
		{0x0008, 0},                                         // focus loss
		{0x0211, 0},                                         // menu
		{0x0231, 0},                                         // resize
		{0x0218, 4}, {0x0218, 6}, {0x0218, 7}, {0x0218, 18}, // power
	} {
		var d desktop
		d.proc(0, 0x0100, 0x0d, 0)
		d.proc(0, m.msg, m.wp, 0)
		d.proc(0, 0x0100, 0x0d, 1<<30)
		if !slices.Equal(d.keys, []Key{Accept, CancelHold}) {
			t.Errorf("message %#x (%d): got %v", m.msg, m.wp, d.keys)
		}
	}
}
