package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// The playback clock used to wait for the whole second after its text rounded up.
func TestPlaybackClockRefreshesAtRoundingBoundary(t *testing.T) {
	a := newTestApp()
	out := audio.NewPlayer(&silence{})
	defer out.Close()
	a.pl.Attach(out)

	var start time.Time
	tt := ui.NewTester(func(c *ui.Context) {
		if start.IsZero() {
			start = c.Now()
		}
		out.Seek(10400*time.Millisecond + c.Now().Sub(start))
		a.tickTimes(c)
		ui.Text(c, clock(a.pl.Position()))
	}, 320, 120)

	if !tt.HasText("0:10") {
		t.Fatal("clock did not start at 0:10")
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("0:11") {
		t.Fatal("clock did not advance to 0:11 after passing 10.5 seconds")
	}
}
