package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizeLink(t *testing.T) {
	good := map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&list=PLabc&t=10": "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ?si=xyz":                         "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		" https://m.youtube.com/shorts/dQw4w9WgXcQ ":                  "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://music.youtube.com/watch?v=dQw4w9WgXcQ":               "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://kr.pinterest.com/pin/664281013778109217/":            "https://www.pinterest.com/pin/664281013778109217/",
		"https://www.pinterest.co.kr/pin/some-title--12345/sent/":     "https://www.pinterest.com/pin/12345/",
	}
	for in, want := range good {
		if got, err := normalizeLink(in); err != nil || got != want {
			t.Errorf("%q → %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "--exec=calc", "file:///etc/passwd", "https://example.com/watch?v=dQw4w9WgXcQ",
		"https://youtube.com.evil.com/watch?v=dQw4w9WgXcQ", "https://pinterest.evil.com/pin/1/", "https://www.youtube.com/@channel",
		"https://www.youtube.com/playlist?list=PLabc", "https://www.pinterest.com/user/board/"} {
		if got, err := normalizeLink(in); err == nil {
			t.Errorf("%q가 통과했어요: %q", in, got)
		}
	}
}

func TestGuard(t *testing.T) {
	h := newApp(t.TempDir(), t.TempDir()).routes()
	try := func(method, host, origin, site, ctype string) int {
		r := httptest.NewRequest(method, "/api/status", strings.NewReader("{}"))
		if method == "POST" {
			r = httptest.NewRequest(method, "/api/cancel", strings.NewReader("{}"))
		}
		r.Host = host
		for k, v := range map[string]string{"Origin": origin, "Sec-Fetch-Site": site, "Content-Type": ctype} {
			if v != "" {
				r.Header.Set(k, v)
			}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	js := "application/json"
	for _, c := range []struct {
		name string
		got  int
		want int
	}{
		{"내 화면", try("GET", addr, "", "same-origin", ""), 200},
		{"웹앱 주소", try("POST", addr, webSite, "cross-site", js), 200},
		{"웹앱 사전 확인", try("OPTIONS", addr, webSite, "cross-site", ""), 204},
		{"다른 사이트", try("POST", addr, "https://evil.com", "cross-site", js), 403},
		{"다른 사이트 그림 태그", try("GET", addr, "", "cross-site", ""), 403},
		{"주소 바꿔치기", try("GET", "evil.com:17817", "", "same-origin", ""), 403},
		{"json 아닌 POST", try("POST", addr, webSite, "cross-site", "text/plain"), 415},
	} {
		if c.got != c.want {
			t.Errorf("%s: %d (원하는 값 %d)", c.name, c.got, c.want)
		}
	}
}

func TestProgress(t *testing.T) {
	x := &job{Quality: "best"}
	x.line(`@M{"title":"제목","thumbnail":"https://i/x.jpg","duration":12.5}`)
	x.line("@P50|100|NA|1000|3|avc1|none")
	if x.Title != "제목" || x.Pct != 44 || x.Speed != 1000 {
		t.Fatalf("%+v", x)
	}
	x.line("@P50|NA|100|NA|NA|none|mp4a")
	if x.Pct != 93 {
		t.Fatalf("소리 진행률 %v", x.Pct)
	}
}

func TestFriendly(t *testing.T) {
	if s := friendly("ERROR: [Pinterest] 1: No video formats found!"); !strings.Contains(s, "영상이 없어요") {
		t.Fatal(s)
	}
}
