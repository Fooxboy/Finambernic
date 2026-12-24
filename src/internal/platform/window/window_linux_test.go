package window

import (
	"image"
	"os"
	"slices"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
)

func TestSDLEventLayout(t *testing.T) {
	var e sdlEvent
	if unsafe.Sizeof(e) != 56 || unsafe.Offsetof(e.button) != 12 || unsafe.Offsetof(e.state) != 13 || unsafe.Offsetof(e.scan) != 16 {
		t.Fatal("event layout differs from SDL2 ABI")
	}
	// SDL_WindowEvent has a uint32 windowID at offset 8, then the event
	// discriminator at offset 12. Neither byte is a controller button here.
	raw := (*[56]byte)(unsafe.Pointer(&e))
	e.kind = sdlWindow
	raw[8], raw[12] = 14, 13
	if got := e.key(false); got != CancelHold {
		t.Fatalf("focus loss mistaken for window ID, got %d", got)
	}
}

func TestSDLInput(t *testing.T) {
	for _, tt := range []struct {
		event sdlEvent
		raw   bool
		want  Key
	}{
		{sdlEvent{kind: sdlQuit}, false, Close},
		{sdlEvent{kind: sdlTerminating}, false, Close},
		{sdlEvent{kind: sdlWindow, button: 14}, false, Close},
		{sdlEvent{kind: sdlWindow, button: 2}, false, CancelHold},
		{sdlEvent{kind: sdlWindow, button: 7}, false, CancelHold},
		{sdlEvent{kind: sdlWindow, button: 13}, false, CancelHold},
		{sdlEvent{kind: sdlControllerRemoved}, false, CancelHold},
		{sdlEvent{kind: sdlControllerRemapped}, false, CancelHold},
		{sdlEvent{kind: sdlJoyRemoved}, true, CancelHold},
		{sdlEvent{kind: sdlWillBackground}, true, CancelHold},
		{sdlEvent{kind: sdlDidBackground}, true, CancelHold},
		{sdlEvent{kind: sdlWillForeground}, true, CancelHold},
		{sdlEvent{kind: sdlDidForeground}, true, CancelHold},
		{sdlEvent{kind: sdlRendererReset}, true, CancelHold},
		{sdlEvent{kind: sdlKeyDown, scan: 40}, false, Accept},
		{sdlEvent{kind: sdlKeyDown, scan: 40, state: 1}, false, 0},
		{sdlEvent{kind: sdlKeyUp, scan: 40}, false, ReleaseAccept},
		{sdlEvent{kind: sdlKeyDown, scan: 88}, false, Accept},
		{sdlEvent{kind: sdlKeyUp, scan: 88}, false, ReleaseAccept},
		{sdlEvent{kind: sdlKeyDown, scan: 18}, false, OrdersKey},
		{sdlEvent{kind: sdlKeyDown, scan: 18, state: 1}, false, 0},
		{sdlEvent{kind: sdlKeyUp, scan: 18}, false, 0},
		{sdlEvent{kind: sdlKeyDown, scan: 79, state: 1}, false, Right},
		{sdlEvent{kind: sdlKeyDown, scan: -1}, false, 0},
		{sdlEvent{kind: sdlControllerDown, button: 0}, true, 0},
		{sdlEvent{kind: sdlControllerDown, button: 0}, false, Accept},
		{sdlEvent{kind: sdlControllerUp, button: 0}, false, ReleaseAccept},
		{sdlEvent{kind: sdlControllerUp, button: 0}, true, 0},
		{sdlEvent{kind: sdlControllerUp, button: 1}, false, 0},
		{sdlEvent{kind: sdlControllerDown, button: 4}, false, OrdersKey},
		{sdlEvent{kind: sdlControllerDown, button: 13}, false, Left},
		{sdlEvent{kind: sdlJoyDown, button: 0}, false, 0},
		{sdlEvent{kind: sdlJoyDown, button: 0}, true, Accept},
		{sdlEvent{kind: sdlJoyUp, button: 0}, true, ReleaseAccept},
		{sdlEvent{kind: sdlJoyUp, button: 0}, false, 0},
		{sdlEvent{kind: sdlJoyUp, button: 1}, true, 0},
		{sdlEvent{kind: sdlJoyDown, button: 1}, true, Back},
		{sdlEvent{kind: sdlJoyDown, button: 2}, true, ActionY},
		{sdlEvent{kind: sdlKeyDown, scan: 28}, false, ActionY},
		{sdlEvent{kind: sdlControllerDown, button: 3}, false, ActionY},
		{sdlEvent{kind: sdlJoyDown, button: 3}, true, Toggle},
		{sdlEvent{kind: sdlJoyDown, button: 4}, true, Prev},
		{sdlEvent{kind: sdlJoyDown, button: 5}, true, Next},
		{sdlEvent{kind: sdlJoyDown, button: 6}, true, OrdersKey},
		{sdlEvent{kind: sdlJoyDown, button: 7}, true, Help},
		{sdlEvent{kind: sdlJoyDown, button: 200}, true, 0},
		{sdlEvent{kind: sdlJoyHat, state: 1}, true, Up},
		{sdlEvent{kind: sdlJoyHat, state: 2}, true, Right},
		{sdlEvent{kind: sdlJoyHat, state: 4}, true, Down},
		{sdlEvent{kind: sdlJoyHat, state: 8}, true, Left},
		{sdlEvent{kind: sdlJoyHat, state: 0}, true, 0},
	} {
		if got := tt.event.key(tt.raw); got != tt.want {
			t.Errorf("%+v raw=%t: got %d want %d", tt.event, tt.raw, got, tt.want)
		}
	}
}

func TestSDLHoldRequiresFreshPressInForeground(t *testing.T) {
	var in sdlInput
	for i, step := range []struct {
		event sdlEvent
		want  Key
	}{
		{sdlEvent{kind: sdlJoyDown}, Accept},
		{sdlEvent{kind: sdlJoyDown}, 0},
		{sdlEvent{kind: sdlJoyUp}, ReleaseAccept},
		{sdlEvent{kind: sdlJoyDown}, Accept},
		{sdlEvent{kind: sdlWindow, button: 13}, CancelHold},
		{sdlEvent{kind: sdlJoyDown}, 0},
		{sdlEvent{kind: sdlWindow, button: 7}, CancelHold},
		{sdlEvent{kind: sdlWindow, button: 12}, 0},
		{sdlEvent{kind: sdlJoyDown}, 0},
		{sdlEvent{kind: sdlWindow, button: 9}, 0},
		{sdlEvent{kind: sdlJoyDown}, Accept},
		{sdlEvent{kind: sdlWillBackground}, CancelHold},
		{sdlEvent{kind: sdlKeyDown, scan: 40}, 0},
		{sdlEvent{kind: sdlWillForeground}, CancelHold},
		{sdlEvent{kind: sdlJoyDown}, 0},
		{sdlEvent{kind: sdlDidForeground}, CancelHold},
		{sdlEvent{kind: sdlKeyDown, scan: 40, state: 1}, 0},
		{sdlEvent{kind: sdlKeyDown, scan: 40}, Accept},
	} {
		if got := in.key(step.event, true); got != step.want {
			t.Errorf("step %d: got %d, want %d", i, got, step.want)
		}
	}
}

// Setting SDL_VIDEODRIVER=dummy opts in to testing with the real library
// without opening a native window.
func TestSDLSoftwareRenderer(t *testing.T) {
	if os.Getenv("SDL_VIDEODRIVER") != "dummy" {
		t.Skip("requires SDL2 with SDL_VIDEODRIVER=dummy")
	}
	t.Setenv("SDL_RENDER_DRIVER", "software")
	lib, err := purego.Dlopen("libSDL2-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	defer purego.Dlclose(lib)
	var push func(*sdlEvent) int32
	purego.RegisterLibFunc(&push, lib, "SDL_PushEvent")
	n := 0
	err = Run(func(keys []Key) (*image.RGBA, bool) {
		n++
		switch n {
		case 1:
			if push(&sdlEvent{kind: sdlKeyDown, scan: 40}) != 1 {
				t.Fatal("cannot send Enter")
			}
			return image.NewRGBA(image.Rect(0, 0, 640, 480)), false
		case 2:
			if !slices.Contains(keys, Accept) {
				t.Fatal("Enter did not reach frame")
			}
			if push(&sdlEvent{kind: sdlKeyUp, scan: 40}) != 1 || push(&sdlEvent{kind: sdlRendererReset}) != 1 {
				t.Fatal("cannot simulate release and renderer reset")
			}
			return nil, false
		case 3:
			if !slices.Contains(keys, ReleaseAccept) || !slices.Contains(keys, CancelHold) {
				t.Fatalf("frame lost release or reset: %v", keys)
			}
			if push(&sdlEvent{kind: sdlQuit}) != 1 {
				t.Fatal("cannot send quit")
			}
			return nil, false
		default:
			if !slices.Contains(keys, Close) {
				t.Fatal("quit did not reach frame")
			}
			return nil, true
		}
	}, nil)
	if err != nil || n != 4 {
		t.Fatalf("rendered %d frames, error %v", n, err)
	}
}
