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
	if unsafe.Sizeof(e) != 56 || unsafe.Offsetof(e.windowEvent) != 8 || unsafe.Offsetof(e.button) != 12 || unsafe.Offsetof(e.state) != 13 || unsafe.Offsetof(e.scan) != 16 {
		t.Fatal("event layout differs from SDL2 ABI")
	}
}

func TestSDLInput(t *testing.T) {
	for _, tt := range []struct {
		event sdlEvent
		raw   bool
		want  Key
	}{
		{sdlEvent{kind: sdlQuit}, false, Close},
		{sdlEvent{kind: sdlWindow, windowEvent: 14}, false, Close},
		{sdlEvent{kind: sdlKeyDown, scan: 40}, false, Accept},
		{sdlEvent{kind: sdlKeyDown, scan: 40, state: 1}, false, 0},
		{sdlEvent{kind: sdlKeyDown, scan: 79, state: 1}, false, Right},
		{sdlEvent{kind: sdlKeyDown, scan: -1}, false, 0},
		{sdlEvent{kind: sdlControllerDown, button: 0}, true, 0},
		{sdlEvent{kind: sdlControllerDown, button: 0}, false, Accept},
		{sdlEvent{kind: sdlControllerDown, button: 13}, false, Left},
		{sdlEvent{kind: sdlJoyDown, button: 0}, false, 0},
		{sdlEvent{kind: sdlJoyDown, button: 0}, true, Accept},
		{sdlEvent{kind: sdlJoyDown, button: 1}, true, Back},
		{sdlEvent{kind: sdlJoyDown, button: 2}, true, Refresh},
		{sdlEvent{kind: sdlJoyDown, button: 3}, true, Toggle},
		{sdlEvent{kind: sdlJoyDown, button: 4}, true, Prev},
		{sdlEvent{kind: sdlJoyDown, button: 5}, true, Next},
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
			if push(&sdlEvent{kind: sdlRendererReset}) != 1 {
				t.Fatal("cannot simulate renderer reset")
			}
			return nil, false
		case 3:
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
	})
	if err != nil || n != 4 {
		t.Fatalf("rendered %d frames, error %v", n, err)
	}
}
