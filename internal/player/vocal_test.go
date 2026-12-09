package player

import (
	"crypto/sha256"
	"fmt"
	"mygo-music/internal/lyrics"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// Normal playback reads hits and misses without importing model packages or starting inference.
func TestCachedVocalLookupNeedsNoModels(t *testing.T) {
	python, err := exec.LookPath("python")
	if err != nil {
		t.Skip("Python runtime unavailable")
	}
	dir := t.TempDir()
	audio := filepath.Join(dir, "audio.wav")
	if err := os.WriteFile(audio, []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	lookup := func() string {
		cmd := exec.Command(python, "-I", "-S", "-c", vocalWorker, "missing-model", audio, dir, vocalCacheVersion, "missing-decoder", "cached")
		cmd.Stdin = strings.NewReader(`{"lines":[],"position":0}`)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if got := lookup(); got != "" {
		t.Fatal(got)
	}
	key := sha256.Sum256([]byte("[]" + vocalCacheVersion + "audio"))
	path := filepath.Join(dir, fmt.Sprintf("ctc-%x.json", key))
	if err := os.WriteFile(path, []byte(`[{"index":1,"times":[[1,2]]}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := lookup(); got != `{"index": 1, "times": [[1, 2]]}` {
		t.Fatal(got)
	}
}
