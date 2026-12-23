# 영상담기
유튜브·핀터레스트 영상 다운로드 웹앱. `docs/`가 화면(PWA), Go 코드가 PC 프로그램(127.0.0.1:17817)이에요.

- 시험: `go test ./...`
- 윈도우용 만들기: `GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui -s -w" -o docs/videodamgi.exe .`
- 화면을 고치면 `docs/sw.js`의 VERSION을 올리고 exe도 다시 만들어요.
- `docs/`가 https://duulnet-dev.github.io/videodamgi/ 로 열려요(GitHub Pages). 다른 주소에서는 PC 프로그램과 드라이브 연결이 막혀요.
- yt-dlp, deno, ffmpeg는 처음 실행할 때 공식 GitHub 배포본에서 받아 %LOCALAPPDATA%\VideoDamgi\bin 에 둬요.
