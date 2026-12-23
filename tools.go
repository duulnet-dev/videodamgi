package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	ytBase     = "https://github.com/yt-dlp/yt-dlp/releases/latest/download/"
	denoURL    = "https://github.com/denoland/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip"
	ffmpegBase = "https://github.com/yt-dlp/FFmpeg-Builds/releases/download/latest/"
	ffmpegZip  = "ffmpeg-master-latest-win64-gpl-shared.zip"
)

var hex64 = regexp.MustCompile(`(?i)\b[0-9a-f]{64}\b`)

// tools는 영상을 받는 데 쓰는 공개 도구(yt-dlp, deno, ffmpeg)를 준비하고 새 버전을 챙겨요.
type tools struct {
	dir   string
	mu    sync.Mutex
	ready bool
	busy  bool
	step  string
	pct   int
	err   string
	use   sync.RWMutex // 내려받는 동안에는 yt-dlp를 바꾸지 않아요
}

func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func (t *tools) path(name string) string {
	if runtime.GOOS != "windows" { // 개발·시험용: 설치된 도구를 써요
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return filepath.Join(t.dir, exe(name))
}

func (t *tools) has(name string) bool { _, err := os.Stat(t.path(name)); return err == nil }

func (t *tools) set(step string, pct int) {
	t.mu.Lock()
	t.step, t.pct = step, pct
	t.mu.Unlock()
}

func (t *tools) snapshot() map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	return map[string]any{"ready": t.ready, "busy": t.busy, "step": t.step, "pct": t.pct, "error": t.err}
}

// prepare는 없는 도구를 받고, 하루에 한 번 yt-dlp 새 버전을 확인해요.
func (t *tools) prepare() {
	t.mu.Lock()
	if t.busy {
		t.mu.Unlock()
		return
	}
	t.busy, t.err = true, ""
	t.mu.Unlock()
	err := t.install()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.busy, t.step = false, ""
	t.ready = t.has("yt-dlp") && t.has("ffmpeg") && (runtime.GOOS != "windows" || t.has("deno"))
	if err != nil && !t.ready {
		t.err = "준비물을 받지 못했어요. 인터넷 연결을 확인하고 다시 시도해 주세요. (" + err.Error() + ")"
	}
}

func (t *tools) install() error {
	if err := os.MkdirAll(t.dir, 0o755); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		return nil
	}
	if err := t.updateYtDlp(); err != nil {
		return err
	}
	if !t.has("deno") {
		sum, err := fetchText(denoURL + ".sha256sum")
		if err != nil {
			return err
		}
		if err := t.fetchZip(denoURL, hex64.FindString(sum), "유튜브 해석 도구 받는 중 (2/3)", func(n string) bool { return n == "deno.exe" }); err != nil {
			return err
		}
	}
	if !t.has("ffmpeg") {
		sums, err := fetchText(ffmpegBase + "checksums.sha256")
		if err != nil {
			return err
		}
		return t.fetchZip(ffmpegBase+ffmpegZip, sumFor(sums, ffmpegZip), "영상 합치기 도구 받는 중 (3/3)", func(n string) bool {
			return strings.HasSuffix(n, ".dll") || n == "ffprobe.exe" || n == "ffmpeg.exe"
		})
	}
	return nil
}

func (t *tools) updateYtDlp() error {
	stamp := filepath.Join(t.dir, "checked")
	if st, err := os.Stat(stamp); err == nil && t.has("yt-dlp") && time.Since(st.ModTime()) < 24*time.Hour {
		return nil
	}
	sums, err := fetchText(ytBase + "SHA2-256SUMS")
	if err != nil {
		return err
	}
	want := sumFor(sums, "yt-dlp.exe")
	dst := t.path("yt-dlp")
	if have, _ := fileSum(dst); want == "" || !strings.EqualFold(have, want) {
		tmp, err := t.download(ytBase+"yt-dlp.exe", want, "다운로드 도구 받는 중 (1/3)")
		if err != nil {
			return err
		}
		defer os.Remove(tmp)
		t.use.Lock()
		err = os.Rename(tmp, dst)
		t.use.Unlock()
		if err != nil {
			return err
		}
	}
	return os.WriteFile(stamp, nil, 0o644)
}

func (t *tools) fetchZip(url, want, label string, keep func(string) bool) error {
	tmp, err := t.download(url, want, label)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	return unzip(tmp, t.dir, keep)
}

// unzip은 고른 파일만 폴더 구조 없이 풀어요. ffmpeg.exe는 맨 끝에 놓아서 중간에 끊기면 다시 받게 해요.
func unzip(src, dir string, keep func(string) bool) error {
	z, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer z.Close()
	var last *zip.File
	one := func(f *zip.File, name string) error {
		in, err := f.Open()
		if err != nil {
			return err
		}
		defer in.Close()
		part := filepath.Join(dir, name+".part")
		out, err := os.Create(part)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(part)
			return err
		}
		return os.Rename(part, filepath.Join(dir, name))
	}
	for _, f := range z.File {
		name := f.Name[strings.LastIndexAny(f.Name, `/\`)+1:]
		if f.FileInfo().IsDir() || !keep(name) {
			continue
		}
		if name == "ffmpeg.exe" {
			last = f
			continue
		}
		if err := one(f, name); err != nil {
			return err
		}
	}
	if last != nil {
		return one(last, "ffmpeg.exe")
	}
	return nil
}

func (t *tools) download(url, want, label string) (string, error) {
	if len(want) != 64 {
		return "", fmt.Errorf("확인 값을 찾지 못했어요")
	}
	t.set(label, 0)
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("응답 %d", resp.StatusCode)
	}
	f, err := os.CreateTemp(t.dir, "get-*.part")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	var got int64
	_, err = io.Copy(io.MultiWriter(f, h, writerFunc(func(p []byte) {
		got += int64(len(p))
		if resp.ContentLength > 0 {
			t.set(label, int(got*100/resp.ContentLength))
		}
	})), resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want) {
		err = fmt.Errorf("받은 파일이 원본과 달라요")
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

type writerFunc func([]byte)

func (w writerFunc) Write(p []byte) (int, error) { w(p); return len(p), nil }

func sumFor(sums, name string) string {
	for _, line := range strings.Split(sums, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return f[0]
		}
	}
	return ""
}

func fetchText(url string) (string, error) {
	c := &http.Client{Timeout: 30 * time.Second}
	resp, err := c.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("응답 %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return string(b), err
}

func fileSum(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
