package window

import (
	"slices"
	"testing"
	"time"
)

func TestFrameClockCancelsInterruptedHold(t *testing.T) {
	var clock frameClock
	now := time.Now()
	for _, step := range []struct {
		after      time.Duration
		keys, want []Key
	}{
		{0, []Key{Accept}, []Key{Accept}},
		{30 * time.Millisecond, nil, nil},
		{time.Second, nil, []Key{CancelHold}},
		{25 * time.Millisecond, []Key{ReleaseAccept}, []Key{ReleaseAccept}},
		{time.Minute, []Key{Accept}, []Key{Accept, CancelHold}},
		{-time.Second, nil, []Key{CancelHold}},
	} {
		now = now.Add(step.after)
		if got := clock.check(step.keys, now); !slices.Equal(got, step.want) {
			t.Errorf("after %v: got %v, want %v", step.after, got, step.want)
		}
	}
}
