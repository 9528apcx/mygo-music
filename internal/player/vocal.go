// [INPUT]: Playback audio, lyric rows and installed local CTC models.
// [OUTPUT]: Validated word boundaries for the current recording.
// [POS]: Connects the background decoder to the lyric revision shown by both views.
// [PROTOCOL]: 变更时更新此头部，然后检查 CLAUDE.md
package player

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"time"

	"mygo-music/internal/lyrics"
)

//go:embed vocal_align.py
var vocalWorker string

// Retain the existing recording+lyrics cache namespace while changing scheduling.
const vocalCacheVersion = "eb5c31f4f622f984841bf6850380bdc471d0b58374f634544bb93207cf5b736b"

type vocalRow struct {
	Index int        `json:"index"`
	Times [][2]int64 `json:"times"`
}

// The caller retains the completed download until inference finishes. A memory-only
// download needs a seekable file for the independent vocal decoder.
func vocalAudioPath(dl *download) (string, func(), error) {
	dl.mu.Lock()
	if !dl.done || dl.err != nil {
		dl.mu.Unlock()
		return "", nil, io.ErrUnexpectedEOF
	}
	if dl.file != nil {
		path := dl.file.Name()
		dl.mu.Unlock()
		return path, func() {}, nil
	}
	data := dl.data
	dl.mu.Unlock()
	f, err := os.CreateTemp("", "mygo-vocal-*")
	if err != nil {
		return "", nil, err
	}
	remove := func() { _ = os.Remove(f.Name()) }
	_, err = f.Write(data)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		remove()
		return "", nil, err
	}
	return f.Name(), remove, nil
}

func runVocalAlignment(ctx context.Context, model, path, cache string, lines []lyrics.Line, focus time.Duration, publish func(vocalRow)) {
	python := "python3"
	if runtime.GOOS == "windows" {
		python = "pythonw.exe"
	}
	interpreter, err := exec.LookPath(python)
	if err != nil {
		return
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return
	}
	rows := slices.Clone(lines)
	for i := range rows {
		if lyrics.IsCredit(rows[i].Text) {
			rows[i].Words = nil
		}
	}
	request, err := json.Marshal(map[string]any{"lines": rows, "position": focus})
	if err != nil {
		return
	}
	cmd := exec.CommandContext(ctx, interpreter, "-I", "-X", "utf8", "-c", vocalWorker, model, path, cache, vocalCacheVersion, ffmpeg)
	cmd.Stdin = bytes.NewReader(request)
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		var row vocalRow
		if json.Unmarshal(scanner.Bytes(), &row) == nil && ctx.Err() == nil {
			publish(row)
		}
	}
	_ = cmd.Wait()
}

func applyVocalRow(lines []lyrics.Line, row vocalRow) []lyrics.Line {
	out := slices.Clone(lines)
	if !applyVocalRowInPlace(out, row) {
		return nil
	}
	return out
}

func applyVocalRowInPlace(lines []lyrics.Line, row vocalRow) bool {
	i := row.Index
	if i < 0 || i >= len(lines) || len(row.Times) == 0 || len(row.Times) != len(lines[i].Words) {
		return false
	}
	words := slices.Clone(lines[i].Words)
	for j, pair := range row.Times {
		if pair[0] < 0 || pair[1] < pair[0] || pair[1] > 24*60*60*1000 || j > 0 && pair[0] < row.Times[j-1][1] {
			return false
		}
		words[j].Start = time.Duration(pair[0]) * time.Millisecond
		words[j].End = time.Duration(pair[1]) * time.Millisecond
	}
	at := words[0].Start
	if i > 0 && at <= lines[i-1].At || i+1 < len(lines) && at >= lines[i+1].At {
		return false
	}
	lines[i].At, lines[i].End, lines[i].Words, lines[i].Timed = at, words[len(words)-1].End, words, true
	return true
}
