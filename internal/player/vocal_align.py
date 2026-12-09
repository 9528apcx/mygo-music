# [INPUT]: Local audio, supplied lyric words, MDX-Net and CTC acoustic models.
# [OUTPUT]: Confidence-checked word times in milliseconds, one JSON row per line.
# [POS]: Offline inference worker embedded by vocal.go.
# [PROTOCOL]: 变更时更新此头部，然后检查 CLAUDE.md
"""Align known words to the separated vocal recording."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

# IDs from the pinned MMS-300m forced-aligner vocabulary.
VOCAB = {c: i for i, c in enumerate("aienoutsrmlkdghybpwcvjzf'qx", 4)}
RATE = 16000


def match(logp, ids):
    """Viterbi over alternating blanks and transcript tokens with free outer silence."""
    n = len(ids)
    if not n or n > len(logp):
        return None
    labels = np.zeros(2 * n + 1, dtype=int)
    labels[1::2] = ids
    skip = np.zeros(len(labels), dtype=bool)
    skip[3::2] = ids[1:] != ids[:-1]
    prev = np.full(len(labels), -np.inf)
    prev[0] = 0
    back = np.zeros((len(logp), len(labels)), dtype=np.int8)
    best, finish = -np.inf, -1
    for t, frame in enumerate(logp):
        one = np.r_[-np.inf, prev[:-1]]
        two = np.where(skip, np.r_[-np.inf, -np.inf, prev[:-2]], -np.inf)
        moves = np.stack((prev, one, two))
        back[t] = moves.argmax(axis=0)
        prev = moves.max(axis=0) + frame[labels]
        prev[0] = 0
        if prev[-2] > best:
            best, finish = prev[-2], t
    if finish < 0:
        return None
    state = len(labels) - 2
    starts = np.zeros(n, dtype=int)
    ends = np.zeros(n, dtype=int)
    confidence = np.zeros(n)
    for t in range(finish, -1, -1):
        if state == 0:
            break
        if state % 2:
            i = state // 2
            starts[i] = t
            ends[i] = max(ends[i], t + 1)
            confidence[i] = max(confidence[i], np.exp(logp[t, labels[state]]))
        state -= back[t, state]
    return starts, ends, confidence


def separate(stereo, session):
    # Kim Vocal 2 uses 44.1 kHz stereo, a 7680-point periodic Hann and 1024 hop.
    fft, hop, frames = 7680, 1024, 256
    chunk = hop * (frames - 1)
    margin = fft // 2
    stride = chunk - 2 * margin
    window = np.hanning(fft + 1)[:-1].astype(np.float32)
    padded = np.pad(stereo, ((0, 0), (margin, chunk)))
    result = []
    for at in range(0, stereo.shape[1], stride):
        wave = np.pad(padded[:, at:at+chunk], ((0, 0), (margin, margin)), mode="reflect")
        blocks = np.lib.stride_tricks.sliding_window_view(wave, fft, axis=1)[:, ::hop]
        spec = np.fft.rfft(blocks * window).transpose(0, 2, 1)
        packed = np.stack((spec.real, spec.imag), axis=1).reshape(4, -1, frames)[:, :3072].astype(np.float32)
        packed[:, :3] = 0
        out = session.run(None, {"input": packed[None]})[0].reshape(2, 2, 3072, frames)
        pred = out[:, 0] + 1j * out[:, 1]
        samples = np.fft.irfft(pred.transpose(0, 2, 1), n=fft) * window
        mono = samples.mean(axis=0)
        signal = np.zeros(wave.shape[1])
        norm = np.zeros_like(signal)
        for j, frame in enumerate(mono):
            a = j*hop
            signal[a:a+fft] += frame
            norm[a:a+fft] += window**2
        core = slice(2*margin, 2*margin+stride)
        result.append(signal[core] / norm[core])
    return np.concatenate(result)[:stereo.shape[1]]


def acoustic_starts(times, clip, lo):
    """Refine delayed CTC emissions at a clear quiet-to-voiced transition."""
    hop = RATE // 200
    frames = clip[:len(clip)//hop*hop].reshape(-1, hop)
    energy = np.sqrt(np.mean(frames**2, axis=1))
    for i, pair in enumerate(times):
        if pair[1] == pair[0]:
            continue
        center = int((pair[0] - lo*1000)/5)
        left = max(0, center-40)
        if i:
            left = max(left, int(np.ceil((times[i-1][1]-lo*1000)/5)))
        peak = energy[max(left, center-3):center+7]
        if center-left < 5 or not len(peak) or peak.max() < 0.001:
            continue
        quiet = energy[left:center] < peak.max()*0.075
        gaps = np.flatnonzero(quiet[:-2] & quiet[1:-1] & quiet[2:])
        if len(gaps):
            attack = left + gaps[-1] + 3
            if center-attack >= 2:
                pair[0] = round(lo*1000 + attack*5)


def run():
    req = json.load(sys.stdin)
    model, audio, cache = map(Path, sys.argv[1:4])
    rows = req["lines"]
    key = hashlib.sha256(json.dumps(rows).encode() + sys.argv[4].encode())
    with audio.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            key.update(chunk)
    cachefile = cache / ("ctc-" + key.hexdigest() + ".json")
    try:
        cached = json.loads(cachefile.read_text())
    except (OSError, ValueError):
        cached = None
    if isinstance(cached, list):
        for result in cached:
            print(json.dumps(result), flush=True)
        return

    if sys.argv[6] != "analyze":
        return

    global np
    import numpy as np
    import onnxruntime as ort
    from uroman import Uroman

    opts = ort.SessionOptions()
    opts.intra_op_num_threads = 1
    opts.inter_op_num_threads = 1
    opts.enable_cpu_mem_arena = False
    opts.enable_mem_pattern = False
    opts.add_session_config_entry("session.intra_op.allow_spinning", "0")
    opts.log_severity_level = 3
    session = None
    english_path = model.with_name("english.onnx")
    english = None
    roman = Uroman()
    separator = ort.InferenceSession(str(model.with_name("vocals.onnx")), opts, providers=["CPUExecutionProvider"])
    results = []
    focus = max((i for i, r in enumerate(rows) if r["At"] <= req["position"]), default=0)
    for i in [*range(focus, len(rows)), *range(focus)]:
        row = rows[i]
        if not row["Words"]:
            continue
        at = row["At"] / 1e9
        next_at = rows[i+1]["At"] / 1e9 if i+1 < len(rows) else min(at+25, max(at+6, row["End"]/1e9+2))
        lo = max(0, at - 2.5)
        hi = min(at+25, next_at+1.5)
        raw = subprocess.run([sys.argv[5], "-nostdin", "-v", "error", "-protocol_whitelist", "file,pipe",
                              "-format_whitelist", "mp3,wav,flac,ogg,mov,aac", "-ss", str(lo), "-i", str(audio),
                              "-t", str(hi-lo), "-ac", "2", "-ar", "44100", "-f", "f32le", "-"],
                             capture_output=True, check=True, creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0)).stdout
        if len(raw) < 8*44100//5:
            continue
        vocals = separate(np.frombuffer(raw, dtype="<f4").reshape(-1, 2).T, separator)
        clip = np.interp(np.arange(0, len(vocals), 44100/RATE), np.arange(len(vocals)), vocals).astype(np.float32)
        if len(clip) < RATE//5:
            continue
        tokens = [re.sub("[^a-z']", "", roman.romanize_string(w["Text"]).lower().replace("’", "'")) for w in row["Words"]]
        if not any(tokens):
            continue
        use_english = english_path.is_file() and all(re.fullmatch(r"[A-Za-z'’.,!?() -]*", w["Text"]) for w in row["Words"])
        vocab = VOCAB
        if use_english:
            if english is None:
                english = ort.InferenceSession(str(english_path), opts, providers=["CPUExecutionProvider"])
            vocab = {c: i for i, c in enumerate("|etaonihsrdlumwcfgypbvk'xjqz", 4)}
        ids, spans = [], []
        for token in tokens:
            if token and ids and use_english:
                ids.append(vocab["|"])
            start = len(ids)
            ids.extend(vocab[c] for c in token)
            spans.append((start, len(ids)))
        ids = np.array(ids)
        x = (clip - clip.mean()) / np.sqrt(clip.var()+1e-7)
        if not use_english and session is None:
            session = ort.InferenceSession(str(model), opts, providers=["CPUExecutionProvider"])
        encoder = english if use_english else session
        logits = encoder.run(None, {"input_values": x[None, :]})[0][0]
        logp = logits - np.logaddexp.reduce(logits, axis=1, keepdims=True)
        aligned = match(logp, ids)
        if aligned is None:
            continue
        starts, ends, conf = aligned
        # Require evidence for the transcript beyond a few prominent syllables.
        letters = np.concatenate([conf[a:b] for a,b in spans if a<b])
        if np.mean(letters) < 0.12 or np.mean(letters > 0.10) < 0.34:
            continue
        times = []
        for a,b in spans:
            if a < b:
                start = lo + (starts[a]*320+200)/RATE
                end = lo + (ends[b-1]*320+200)/RATE
            else:
                start = end = times[-1][1]/1000 if times else lo + (starts[0]*320+200)/RATE
            times.append([round(start*1000), round(end*1000)])
        if times[-1][1]-times[0][0] >= 20*len(letters):
            acoustic_starts(times, clip, lo)
            result = {"index": i, "times": times}
            results.append(result)
            print(json.dumps(result), flush=True)
    cache.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(mode="w", dir=cache, delete=False) as f:
        json.dump(results, f)
    os.replace(f.name, cachefile)


if __name__ == "__main__":
    run()
