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
	out.Seek(10400 * time.Millisecond)
	a.syncPlayer()

	var start time.Time
	tt := ui.NewTester(func() {
		c := ui.Current()
		start = c.Now()
		a.watchPlaybackClock()
		ui.Text(func() string {
			return clock(a.ps.pos.Get())
		})
	}, 320, 120)

	if !tt.HasText("0:10") {
		t.Fatal("clock did not start at 0:10")
	}
	out.Seek(10400*time.Millisecond + 200*time.Millisecond)
	_ = start
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("0:11") {
		t.Fatal("clock did not advance to 0:11 after passing 10.5 seconds")
	}
}
