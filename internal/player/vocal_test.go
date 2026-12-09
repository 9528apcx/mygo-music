package player

import (
	"mygo-music/internal/lyrics"
	"testing"
	"time"
)

// A new row can refine a native timestamp without mutating the source or changing neighboring rows.
func TestVocalRowRefinesNativeTimes(t *testing.T) {
	lines := []lyrics.Line{{At: time.Second, Text: "one", Timed: true, Words: []lyrics.Word{{Text: "one", Start: time.Second, End: 2 * time.Second}}}, {At: 3 * time.Second}}
	got := applyVocalRow(lines, vocalRow{Index: 0, Times: [][2]int64{{850, 1800}}})
	if got == nil || got[0].At != 850*time.Millisecond || got[0].Words[0].Start != got[0].At || lines[0].Words[0].Start != time.Second {
		t.Fatal(got)
	}
	for _, times := range [][][2]int64{nil, {{3000, 4000}}, {{850, 800}}, {{-1, 800}}} {
		if applyVocalRow(lines, vocalRow{Index: 0, Times: times}) != nil {
			t.Fatalf("accepted invalid times %v", times)
		}
	}
}
