package main

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	ytID        = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	pinPath     = regexp.MustCompile(`^/pin/(?:[^/]*--)?(\d+)(?:/|$)`)
	pinHost     = regexp.MustCompile(`^(?:[a-z0-9-]+\.)?pinterest\.(?:com|co\.kr|co\.uk|com\.au|com\.mx|[a-z]{2})$`)
	errSite     = errors.New("유튜브와 핀터레스트 영상 주소만 받을 수 있어요.")
	errPlaylist = errors.New("영상 하나의 주소를 넣어 주세요. 채널이나 재생목록은 받을 수 없어요.")
	errPin      = errors.New("핀 하나의 주소를 넣어 주세요. 보드나 검색 화면 주소는 받을 수 없어요.")
)

// extraHost는 시험할 때만 -ldflags로 채워요. 배포판에서는 늘 비어 있어요.
var extraHost = ""

// normalizeLink는 붙여넣은 주소를 확인하고 yt-dlp에 넘길 깔끔한 주소로 바꿔요.
func normalizeLink(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", errSite
	}
	if extraHost != "" && u.Host == extraHost {
		return u.String(), nil
	}
	host := strings.ToLower(u.Hostname())
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	youtube := func(id string) (string, error) {
		if !ytID.MatchString(id) {
			return "", errPlaylist
		}
		return "https://www.youtube.com/watch?v=" + id, nil
	}
	switch {
	case host == "youtu.be":
		return youtube(parts[0])
	case host == "youtube.com" || strings.HasSuffix(host, ".youtube.com") || host == "www.youtube-nocookie.com":
		if len(parts) >= 2 && (parts[0] == "shorts" || parts[0] == "live" || parts[0] == "embed" || parts[0] == "v") {
			return youtube(parts[1])
		}
		return youtube(u.Query().Get("v"))
	case host == "pin.it":
		return expandPin(u.String())
	case pinHost.MatchString(host):
		if m := pinPath.FindStringSubmatch(u.Path); m != nil {
			return "https://www.pinterest.com/pin/" + m[1] + "/", nil
		}
		return "", errPin
	}
	return "", errSite
}

// expandPin은 pin.it 짧은 주소를 따라가서 핀 번호를 찾아요. 핀터레스트 밖으로는 따라가지 않아요.
func expandPin(short string) (string, error) {
	found := ""
	stop := errors.New("stop")
	c := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		h := strings.ToLower(r.URL.Hostname())
		if h != "pin.it" && !pinHost.MatchString(h) {
			return stop
		}
		if m := pinPath.FindStringSubmatch(r.URL.Path); m != nil {
			found = m[1]
			return stop
		}
		if len(via) > 8 {
			return stop
		}
		return nil
	}}
	resp, err := c.Get(short)
	if resp != nil {
		resp.Body.Close()
	}
	if found != "" {
		return "https://www.pinterest.com/pin/" + found + "/", nil
	}
	if err != nil && !errors.Is(err, stop) {
		return "", errors.New("짧은 주소를 열지 못했어요. 인터넷 연결을 확인해 주세요.")
	}
	return "", errPin
}
