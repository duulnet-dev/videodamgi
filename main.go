// 영상담기 PC 프로그램: 웹앱 화면을 열고, 화면이 부탁한 유튜브·핀터레스트 영상을 이 PC에 내려받아요.
package main

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	version = "1.0.0"
	addr    = "127.0.0.1:17817"
	webSite = "https://duulnet-dev.github.io"
)

//go:embed docs/index.html docs/app.css docs/app.js docs/sw.js docs/manifest.webmanifest docs/icons
var webFiles embed.FS

var jobID = regexp.MustCompile(`^[A-Za-z0-9_-]{4,40}$`)

type app struct {
	mu     sync.Mutex
	folder string
	conf   string
	t      *tools
	j      *jobs
	quit   func()
}

func (a *app) dir() string { a.mu.Lock(); defer a.mu.Unlock(); return a.folder }

func newApp(data, folder string) *app {
	os.MkdirAll(data, 0o755)
	a := &app{folder: folder, conf: filepath.Join(data, "folder.txt"), t: &tools{dir: filepath.Join(data, "bin")}, quit: func() { os.Exit(0) }}
	if b, err := os.ReadFile(a.conf); err == nil && len(b) > 0 {
		a.folder = string(b)
	}
	a.j = newJobs(filepath.Join(data, "done.json"), a.t, a.dir)
	return a
}

// guard는 다른 웹사이트가 이 프로그램을 몰래 쓰지 못하게 막아요.
func guard(next http.Handler) http.Handler {
	own := map[string]bool{"http://" + addr: true, webSite: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
			h.Set("Vary", "Origin")
			origin := r.Header.Get("Origin")
			site := r.Header.Get("Sec-Fetch-Site")
			if (origin != "" && !own[origin]) || (origin == "" && (r.Method != http.MethodGet || (site != "same-origin" && site != "none"))) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			if origin == webSite {
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Access-Control-Allow-Methods", "GET, POST")
				h.Set("Access-Control-Allow-Headers", "Content-Type")
				h.Set("Access-Control-Allow-Private-Network", "true")
				h.Set("Access-Control-Max-Age", "600")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if r.Method == http.MethodPost && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				http.Error(w, "json only", http.StatusUnsupportedMediaType)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func refuse(w http.ResponseWriter, msg string) { reply(w, 400, map[string]string{"error": msg}) }

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	web, _ := fs.Sub(webFiles, "docs")
	static := http.FileServer(http.FS(web))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".webmanifest") {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		if strings.HasSuffix(r.URL.Path, ".js") {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}
		w.Header().Set("Cache-Control", "no-cache")
		static.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]any{"app": "videodamgi", "version": version, "folder": a.dir(), "tools": a.t.snapshot(), "jobs": a.j.list()})
	})
	body := func(w http.ResponseWriter, r *http.Request) (b struct{ ID, URL, Quality, Folder string }, ok bool) {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&b) != nil {
			refuse(w, "요청을 읽지 못했어요.")
			return b, false
		}
		return b, true
	}
	mux.HandleFunc("POST /api/start", func(w http.ResponseWriter, r *http.Request) {
		b, ok := body(w, r)
		if !ok {
			return
		}
		if !jobID.MatchString(b.ID) {
			refuse(w, "요청을 읽지 못했어요.")
			return
		}
		if a.t.snapshot()["ready"] != true {
			refuse(w, "아직 준비 중이에요. 잠시만 기다려 주세요.")
			return
		}
		link, err := normalizeLink(b.URL)
		if err != nil {
			refuse(w, err.Error())
			return
		}
		a.j.start(b.ID, link, b.Quality)
		reply(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/cancel", func(w http.ResponseWriter, r *http.Request) {
		if b, ok := body(w, r); ok {
			a.j.cancel(b.ID)
			reply(w, 200, map[string]bool{"ok": true})
		}
	})
	mux.HandleFunc("POST /api/prepare", func(w http.ResponseWriter, r *http.Request) {
		go a.t.prepare()
		reply(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/folder", func(w http.ResponseWriter, r *http.Request) {
		b, ok := body(w, r)
		if !ok {
			return
		}
		p := filepath.Clean(strings.Trim(strings.TrimSpace(b.Folder), `"`))
		// 네트워크 주소(\\서버)는 받지 않아요.
		if !filepath.IsAbs(p) || strings.HasPrefix(p, `\\`) || os.MkdirAll(p, 0o755) != nil {
			refuse(w, `폴더를 쓸 수 없어요. D:\영상 처럼 전체 위치를 적어 주세요.`)
			return
		}
		a.mu.Lock()
		a.folder = p
		a.mu.Unlock()
		os.WriteFile(a.conf, []byte(p), 0o644)
		reply(w, 200, map[string]string{"folder": p})
	})
	mux.HandleFunc("POST /api/open", func(w http.ResponseWriter, r *http.Request) {
		b, ok := body(w, r)
		if !ok {
			return
		}
		if b.ID == "" {
			os.MkdirAll(a.dir(), 0o755)
			openFolder(a.dir(), "")
		} else if p := a.j.filePath(b.ID); p == "" {
			refuse(w, "이 PC에서 받은 영상이 아니에요.")
			return
		} else if _, err := os.Stat(p); err != nil {
			refuse(w, "파일이 없어요. 옮겼거나 지운 것 같아요.")
			return
		} else {
			openFolder(filepath.Dir(p), p)
		}
		reply(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /api/file/{id}", func(w http.ResponseWriter, r *http.Request) {
		p := a.j.filePath(r.PathValue("id"))
		if p == "" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("save") != "" {
			w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filepath.Base(p)))
		}
		http.ServeFile(w, r, p)
	})
	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]bool{"ok": true})
		go func() { time.Sleep(300 * time.Millisecond); a.j.cancelAll(); a.quit() }()
	})
	return guard(mux)
}

func main() {
	home, _ := os.UserHomeDir()
	data, err := os.UserCacheDir()
	if err != nil {
		data = home
	}
	a := newApp(filepath.Join(data, "VideoDamgi"), filepath.Join(downloadsDir(home), "영상담기"))
	ln, err := net.Listen("tcp", addr)
	if err != nil { // 이미 켜져 있으면 화면만 열어요
		openBrowser("http://" + addr + "/")
		return
	}
	go func() {
		for {
			a.t.prepare()
			time.Sleep(6 * time.Hour)
		}
	}()
	if os.Getenv("VIDEODAMGI_NO_BROWSER") == "" {
		openBrowser("http://" + addr + "/")
	}
	(&http.Server{Handler: a.routes(), ReadHeaderTimeout: 10 * time.Second}).Serve(ln)
}
