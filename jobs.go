package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const maxParallel = 2

type job struct {
	ID       string  `json:"id"`
	URL      string  `json:"url"`
	Quality  string  `json:"quality"`
	Status   string  `json:"status"` // queued, downloading, done, error, canceled
	Pct      float64 `json:"pct"`
	Speed    float64 `json:"speed"`
	ETA      float64 `json:"eta"`
	Phase    string  `json:"phase"`
	Title    string  `json:"title"`
	Thumb    string  `json:"thumb"`
	Duration float64 `json:"duration"`
	File     string  `json:"file"`
	Size     int64   `json:"size"`
	Error    string  `json:"error"`
	Path     string  `json:"path,omitempty"`
	cmd      *exec.Cmd
	log      string
}

type jobs struct {
	mu    sync.Mutex
	m     map[string]*job
	slots chan struct{}
	store string
	t     *tools
	dir   func() string
}

func newJobs(store string, t *tools, dir func() string) *jobs {
	j := &jobs{m: map[string]*job{}, slots: make(chan struct{}, maxParallel), store: store, t: t, dir: dir}
	if b, err := os.ReadFile(store); err == nil {
		var list []*job
		if json.Unmarshal(b, &list) == nil {
			for _, x := range list {
				j.m[x.ID] = x
			}
		}
	}
	return j
}

// save는 다 받은 영상의 위치만 남겨요. 프로그램을 껐다 켜도 파일을 찾을 수 있어요. mu를 잡고 불러요.
func (s *jobs) save() {
	list := []*job{}
	for _, x := range s.m {
		if x.Status == "done" {
			list = append(list, x)
		}
	}
	if b, err := json.Marshal(list); err == nil && os.WriteFile(s.store+".tmp", b, 0o644) == nil {
		os.Rename(s.store+".tmp", s.store)
	}
}

func (s *jobs) list() []job {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []job{}
	for _, x := range s.m {
		c := *x
		c.Path = ""
		out = append(out, c)
	}
	return out
}

func (s *jobs) active() int {
	n := 0
	for _, x := range s.list() {
		if x.Status == "queued" || x.Status == "downloading" {
			n++
		}
	}
	return n
}

func (s *jobs) filePath(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if x := s.m[id]; x != nil && x.Status == "done" {
		return x.Path
	}
	return ""
}

func (s *jobs) start(id, link, quality string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if x := s.m[id]; x != nil && (x.Status == "queued" || x.Status == "downloading") {
		return
	}
	x := &job{ID: id, URL: link, Quality: quality, Status: "queued"}
	s.m[id] = x
	go s.run(x)
}

func (s *jobs) cancel(id string) {
	s.mu.Lock()
	x := s.m[id]
	if x == nil || (x.Status != "queued" && x.Status != "downloading") {
		s.mu.Unlock()
		return
	}
	x.Status = "canceled"
	cmd := x.cmd
	s.mu.Unlock()
	if cmd != nil {
		killTree(cmd)
	}
}

func (s *jobs) cancelAll() {
	for _, x := range s.list() {
		s.cancel(x.ID)
	}
}

func ytArgs(link, quality, dir, bin, deno string) []string {
	a := []string{
		"--ignore-config", "--no-playlist", "--no-simulate", "--newline", "--progress", "--progress-delta", "0.3",
		"--encoding", "utf-8", "--no-colors", "--windows-filenames", "--no-mtime", "--retries", "5",
		"--ffmpeg-location", bin,
		"--print", "before_dl:@M%(.{title,thumbnail,duration})j",
		"--print", "after_move:@F%(filepath)s",
		"--progress-template", "download:@P%(progress.downloaded_bytes)s|%(progress.total_bytes)s|%(progress.total_bytes_estimate)s|%(progress.speed)s|%(progress.eta)s|%(info.vcodec)s|%(info.acodec)s",
		"--progress-template", "postprocess:@X%(progress.postprocessor)s",
		"-o", filepath.Join(strings.ReplaceAll(dir, "%", "%%"), "%(title).80s [%(id)s]%(height& {}p|)s.%(ext)s"),
	}
	if deno != "" {
		a = append(a, "--js-runtimes", "deno:"+deno)
	}
	switch quality {
	case "audio":
		a = append(a, "-f", "ba/b", "-x", "--audio-format", "mp3", "--audio-quality", "2")
	case "1080", "720", "480":
		a = append(a, "-f", "bv*+ba/b", "-S", "res:"+quality+",vcodec:h264,acodec:aac", "--merge-output-format", "mp4", "--remux-video", "mp4")
	default:
		a = append(a, "-f", "bv*+ba/b", "-S", "res,fps,vcodec:h264,acodec:aac", "--merge-output-format", "mp4", "--remux-video", "mp4")
	}
	return append(a, "--", link)
}

func (s *jobs) run(x *job) {
	s.slots <- struct{}{}
	defer func() { <-s.slots }()
	s.t.use.RLock()
	defer s.t.use.RUnlock()

	fail := func(msg string) {
		s.mu.Lock()
		if x.Status != "canceled" {
			x.Status, x.Error = "error", msg
		}
		s.mu.Unlock()
	}
	dir := s.dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail("저장 폴더를 만들 수 없어요. 설정에서 다른 폴더를 골라 주세요.")
		return
	}
	deno := ""
	if s.t.has("deno") {
		deno = s.t.path("deno")
	}
	cmd := exec.Command(s.t.path("yt-dlp"), ytArgs(x.URL, x.Quality, dir, filepath.Dir(s.t.path("ffmpeg")), deno)...)
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")
	prepareCmd(cmd)
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw

	s.mu.Lock()
	if x.Status == "canceled" {
		s.mu.Unlock()
		return
	}
	if err := cmd.Start(); err != nil {
		s.mu.Unlock()
		fail("다운로드 도구를 실행하지 못했어요. 백신이 막았는지 확인해 주세요.")
		return
	}
	x.cmd, x.Status, x.Phase = cmd, "downloading", "영상 정보를 보는 중"
	s.mu.Unlock()

	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		sc.Buffer(nil, 4<<20)
		for sc.Scan() {
			s.mu.Lock()
			x.line(strings.TrimSpace(sc.Text()))
			s.mu.Unlock()
		}
		io.Copy(io.Discard, pr)
	}()
	err := cmd.Wait()
	pw.Close()
	<-done

	s.mu.Lock()
	defer s.mu.Unlock()
	x.cmd = nil
	if x.Status == "canceled" {
		return
	}
	st, serr := os.Stat(x.Path)
	if err != nil || x.Path == "" || serr != nil {
		x.Status, x.Error = "error", friendly(x.log)
		return
	}
	x.Status, x.Pct, x.Phase, x.File, x.Size = "done", 100, "", filepath.Base(x.Path), st.Size()
	s.save()
}

// line은 yt-dlp가 내보낸 한 줄을 읽어 진행 상황에 반영해요.
func (x *job) line(l string) {
	switch {
	case strings.HasPrefix(l, "@M"):
		var m struct {
			Title     string  `json:"title"`
			Thumbnail string  `json:"thumbnail"`
			Duration  float64 `json:"duration"`
		}
		if json.Unmarshal([]byte(l[2:]), &m) == nil {
			x.Title, x.Thumb, x.Duration = m.Title, m.Thumbnail, m.Duration
		}
	case strings.HasPrefix(l, "@F"):
		x.Path = l[2:]
	case strings.HasPrefix(l, "@X"):
		x.Pct, x.Speed, x.ETA, x.Phase = max(x.Pct, 98), 0, 0, "마무리하는 중"
	case strings.HasPrefix(l, "@P"):
		f := strings.Split(l[2:], "|")
		if len(f) != 7 {
			return
		}
		num := func(i int) float64 { v, _ := strconv.ParseFloat(f[i], 64); return v }
		total := num(1)
		if total == 0 {
			total = num(2)
		}
		x.Speed, x.ETA, x.Phase = num(3), num(4), "받는 중"
		if total > 0 {
			p := min(num(0)/total, 1)
			// 영상과 소리를 따로 받는 경우 영상을 0~88%, 소리를 88~98%로 보여 줘요.
			switch {
			case f[6] == "none":
				p *= 88
			case f[5] == "none" && x.Quality != "audio":
				p = 88 + p*10
			default:
				p *= 98
			}
			x.Pct = max(x.Pct, p)
		}
	case strings.HasPrefix(l, "ERROR:"):
		x.log = l
	}
}

// friendly는 영어 오류를 쉬운 안내로 바꿔요.
func friendly(log string) string {
	l := strings.ToLower(log)
	has := func(ss ...string) bool {
		for _, s := range ss {
			if strings.Contains(l, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("private video", "members-only", "join this channel"):
		return "비공개이거나 회원 전용 영상이라 받을 수 없어요."
	case has("confirm your age", "age-restricted"):
		return "나이 제한이 걸린 영상이라 받을 수 없어요."
	case has("not a bot", "http error 429"):
		return "사이트가 잠시 요청을 막았어요. 조금 뒤에 다시 시도해 주세요."
	case has("drm"):
		return "복사 방지가 걸린 영상이라 받을 수 없어요."
	case has("no video formats", "unsupported url", "there is no video"):
		return "이 주소에는 영상이 없어요. 사진 핀이면 받을 수 없어요."
	case has("no space left", "errno 28"):
		return "저장 공간이 부족해요."
	case has("permission denied", "errno 13"):
		return "저장 폴더에 쓸 수 없어요. 설정에서 다른 폴더를 골라 주세요."
	case has("live event will begin", "premieres in"):
		return "아직 시작하지 않은 영상이에요."
	case has("video unavailable", "not available", "removed", "http error 404"):
		return "지워졌거나 이 지역에서 볼 수 없는 영상이에요."
	case has("getaddrinfo", "timed out", "unable to connect", "connection", "name resolution"):
		return "인터넷 연결이 끊겼어요. 확인하고 다시 시도해 주세요."
	case log == "":
		return "영상을 받지 못했어요. 다시 시도해 주세요."
	}
	if r := []rune(log); len(r) > 200 {
		log = string(r[:200])
	}
	return "영상을 받지 못했어요. " + strings.TrimPrefix(log, "ERROR: ")
}
