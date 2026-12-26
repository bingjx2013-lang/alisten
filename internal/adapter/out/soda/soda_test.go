package soda

import (
	"net/url"
	"testing"
	"time"
)

func TestParseRouterData(t *testing.T) {
	page := []byte(`window._ROUTER_DATA = {"loaderData":{"track_page":{"audioWithLyricsOption":{"url":"https://lf3-music-tos.bytecdntp.com/sample.m4a","duration":180000,"offsetDuration":180000,"lyrics":{"sentences":[{"startMs":1250,"words":[{"text":"你好"}]}]}}}},"track":{"trackInfo":{"id":"123456","name":"测试歌曲","duration":"180000","artists":[{"name":"测试歌手"}],"album":{"name":"测试专辑","url_cover":{"urls":["https://p3-music.byteimg.com"],"uri":"cover","template_prefix":"c5"}}}}};`)
	root, err := parseRouterData(page)
	if err != nil { t.Fatal(err) }
	loader := objectAt(root, "loaderData")
	trackPage := objectAt(loader, "track_page")
	option := objectAt(trackPage, "audioWithLyricsOption")
	if stringValue(option["url"]) == "" || parseDuration(option["duration"]) != 3*time.Minute {
		t.Fatalf("unexpected audio option: %#v", option)
	}
	lyrics := objectAt(option, "lyrics")
	if got := makeLRC(lyrics["sentences"]); got != "[00:01.250]你好\n" {
		t.Fatalf("LRC = %q", got)
	}
}

func TestPlayableRejectsPreview(t *testing.T) {
	full := pageData{audioURL:"https://lf3-music-tos.bytecdntp.com/a.m4a", fullDuration:3*time.Minute, streamDuration:30*time.Second}
	if err := playable(full); err == nil { t.Fatal("preview was accepted as a full track") }
	full.streamDuration = full.fullDuration
	if err := playable(full); err != nil { t.Fatalf("full audio rejected: %v", err) }
	full.vipOnly = true
	if err := playable(full); err == nil { t.Fatal("VIP-only track was accepted") }
}

func TestAllowedAudioURL(t *testing.T) {
	for _, raw := range []string{
		"https://lf3-music-tos.bytecdntp.com/a.m4a",
		"https://cdn.douyin.com/a.mp3",
	} {
		u, err := url.Parse(raw)
		if err != nil || !allowedAudioURL(u) { t.Errorf("expected allowed URL %q", raw) }
	}
	u, _ := url.Parse("http://127.0.0.1/private")
	if allowedAudioURL(u) { t.Error("non-HTTPS/private URL accepted") }
}
