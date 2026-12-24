package window

import (
	"encoding/binary"
	"fmt"
	"image"
	"reflect"
	"runtime"
	"time"

	"github.com/ebitengine/purego"
)

// Keep to SDL 2.0.12, the version loaded by the Stock OS app launcher.
// The dynamic loader chooses the firmware's SDL and its matching video driver.
type sdl struct {
	Init                 func(uint32) int32
	Quit                 func()
	CreateWindow         func(string, int32, int32, int32, int32, uint32) uintptr
	DestroyWindow        func(uintptr)
	ShowCursor           func(int32) int32
	CreateRenderer       func(uintptr, int32, uint32) uintptr
	DestroyRenderer      func(uintptr)
	RenderSetLogicalSize func(uintptr, int32, int32) int32
	CreateTexture        func(uintptr, uint32, int32, int32, int32) uintptr
	DestroyTexture       func(uintptr)
	UpdateTexture        func(uintptr, uintptr, []byte, int32) int32
	RenderClear          func(uintptr) int32
	RenderCopy           func(uintptr, uintptr, uintptr, uintptr) int32
	RenderPresent        func(uintptr)
	PollEvent            func(*sdlEvent) int32
	NumJoysticks         func() int32
	JoystickNameForIndex func(int32) string
	JoystickOpen         func(int32) uintptr
	JoystickClose        func(uintptr)
	IsGameController     func(int32) int32
	GameControllerOpen   func(int32) uintptr
	GameControllerClose  func(uintptr)
}

func (s *sdl) bind(lib uintptr) error {
	v := reflect.ValueOf(s).Elem()
	for i := 0; i < v.NumField(); i++ {
		name := "SDL_" + v.Type().Field(i).Name
		sym, err := purego.Dlsym(lib, name)
		if err != nil {
			return fmt.Errorf("SDL2: missing %s", name)
		}
		purego.RegisterFunc(v.Field(i).Addr().Interface(), sym)
	}
	return nil
}

// SDL_Event is a 56-byte union. Button, hat and keyboard events share offsets
// 12 and 13, with the physical keyboard scancode at offset 16.
type sdlEvent struct {
	kind          uint32
	_             uint32
	windowEvent   uint8
	_             [3]byte
	button, state uint8
	_             uint16
	scan          int32
	_             [4]byte
	_             [4]uint64
}

const (
	sdlQuit           = 0x100
	sdlWindow         = 0x200
	sdlKeyDown        = 0x300
	sdlJoyHat         = 0x602
	sdlJoyDown        = 0x603
	sdlControllerDown = 0x651
	sdlRendererReset  = 0x2001
)

// Use physical labels on the Anbernic pad. The generic SDL mapping on some
// firmware versions swaps both A/B and X/Y to match Xbox button positions.
var anbernicButtons = [...]Key{Accept, Back, Refresh, Toggle, Prev, Next, 0, Help}
var controllerButtons = [...]Key{Accept, Back, Toggle, Refresh, 0, 0, Help, 0, 0, Prev, Next, Up, Down, Left, Right}
var keyboard = [...]Key{
	8: Next, 20: Prev, 21: Refresh, 27: Toggle, // E Q R X
	40: Accept, 41: Back, 42: Back, 58: Help, // Enter Esc Backspace F1
	79: Right, 80: Left, 81: Down, 82: Up,
}

func (e sdlEvent) key(rawPad bool) Key {
	switch e.kind {
	case sdlQuit:
		return Close
	case sdlWindow:
		if e.windowEvent == 14 { // SDL_WINDOWEVENT_CLOSE
			return Close
		}
	case sdlKeyDown:
		if e.scan >= 0 && int(e.scan) < len(keyboard) {
			k := keyboard[e.scan]
			if e.state == 0 || k == Up || k == Down || k == Left || k == Right {
				return k
			}
		}
	case sdlControllerDown:
		if !rawPad && int(e.button) < len(controllerButtons) {
			return controllerButtons[e.button]
		}
	case sdlJoyDown:
		if rawPad && int(e.button) < len(anbernicButtons) {
			return anbernicButtons[e.button]
		}
	case sdlJoyHat:
		if rawPad && e.button == 0 {
			switch e.state {
			case 1:
				return Up
			case 2:
				return Right
			case 4:
				return Down
			case 8:
				return Left
			}
		}
	}
	return 0
}

func (s *sdl) openPad() (raw bool, closePad func()) {
	n := s.NumJoysticks()
	for i := int32(0); i < n; i++ {
		if s.JoystickNameForIndex(i) == "ANBERNIC-keys" {
			if pad := s.JoystickOpen(i); pad != 0 {
				return true, func() { s.JoystickClose(pad) }
			}
		}
	}
	for i := int32(0); i < n; i++ {
		if s.IsGameController(i) != 0 {
			if pad := s.GameControllerOpen(i); pad != 0 {
				return false, func() { s.GameControllerClose(pad) }
			}
		}
	}
	return false, func() {}
}

// Run presents an opaque 640×480 RGBA buffer. SDL owns its copy of the
// pixels after UpdateTexture, so idle frames do not require a redraw.
func Run(frame func([]Key) (*image.RGBA, bool)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := purego.Dlopen("libSDL2-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return fmt.Errorf("SDL2: cannot load libSDL2-2.0.so.0")
	}
	defer purego.Dlclose(lib)
	var s sdl
	if err := s.bind(lib); err != nil {
		return err
	}
	const videoAndGameController = 0x20 | 0x2000
	if s.Init(videoAndGameController) != 0 {
		return fmt.Errorf("SDL2: initialization failed")
	}
	defer s.Quit()
	const fullscreenDesktop = 0x1001
	const w, h = 640, 480
	win := s.CreateWindow("Finambernic", 0, 0, w, h, fullscreenDesktop)
	if win == 0 {
		return fmt.Errorf("SDL2: cannot create window")
	}
	defer s.DestroyWindow(win)
	s.ShowCursor(0)
	raw, closePad := s.openPad()
	defer closePad()
	// No acceleration requirement. SDL can select its software renderer.
	renderer := s.CreateRenderer(win, -1, 0)
	if renderer == 0 {
		return fmt.Errorf("SDL2: cannot create renderer")
	}
	defer s.DestroyRenderer(renderer)
	if s.RenderSetLogicalSize(renderer, w, h) != 0 {
		return fmt.Errorf("SDL2: cannot set logical size")
	}
	// SDL_PIXELFORMAT_RGBA32 is ABGR8888 on little-endian Linux.
	pixels := uint32(0x16762004)
	if binary.NativeEndian.Uint16([]byte{1, 0}) != 1 {
		pixels = 0x16462004
	}
	const streaming = 1
	texture := s.CreateTexture(renderer, pixels, streaming, w, h)
	if texture == 0 {
		return fmt.Errorf("SDL2: cannot create texture")
	}
	defer func() { s.DestroyTexture(texture) }()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var event sdlEvent
	var last *image.RGBA
	keys := make([]Key, 0, 8)
	for {
		keys = keys[:0]
		redraw, reset := false, false
		for i := 0; i < 128 && s.PollEvent(&event) != 0; i++ {
			if k := event.key(raw); k != 0 {
				keys = append(keys, k)
			}
			if event.kind == sdlWindow {
				redraw = true
			}
			if event.kind == sdlRendererReset {
				reset = true
			}
		}
		img, done := frame(keys)
		if done {
			return nil
		}
		if reset {
			s.DestroyTexture(texture)
			texture = s.CreateTexture(renderer, pixels, streaming, w, h)
			if texture == 0 {
				return fmt.Errorf("SDL2: cannot restore texture")
			}
			if img == nil {
				img = last
			}
		}
		if img != nil {
			if img.Rect.Dx() != w || img.Rect.Dy() != h || img.Stride < w*4 || img.Stride > (len(img.Pix)-w*4)/(h-1) {
				return fmt.Errorf("SDL2: invalid framebuffer")
			}
			if s.UpdateTexture(texture, 0, img.Pix, int32(img.Stride)) != 0 {
				return fmt.Errorf("SDL2: texture upload failed")
			}
			last, redraw = img, true
		}
		if redraw && last != nil {
			if s.RenderClear(renderer) != 0 || s.RenderCopy(renderer, texture, 0, 0) != 0 {
				return fmt.Errorf("SDL2: render failed")
			}
			s.RenderPresent(renderer)
		}
		<-ticker.C
	}
}
