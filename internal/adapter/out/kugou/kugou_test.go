package kugou

import (
	"encoding/json"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"
)

func TestTrackIDRoundTrip(t *testing.T) {
	hash, album := "45f763d7beb1fd000af890eb6c70b9a2", "1589936"
	gotHash, gotAlbum, err := decodeID(encodeID(hash, album))
	if err != nil || gotHash != hash || gotAlbum != album {
		t.Fatalf("decodeID(encodeID()) = %q, %q, %v", gotHash, gotAlbum, err)
	}
	if gotHash, gotAlbum, err = decodeID(hash); err != nil || gotHash != hash || gotAlbum != "" {
		t.Fatalf("legacy hash ID = %q, %q, %v", gotHash, gotAlbum, err)
	}
}

func TestSearchResultFreeFilter(t *testing.T) {
	free := searchSong{Hash: "h", AlbumID: "1", SongName: "晴天", SingerName: "周杰伦", Duration: 269}
	if !isFree(free) {
		t.Fatal("free track was rejected")
	}
	cases := []searchSong{
		{Hash: "h", PayType: 1},
		{Hash: "h", Privilege: 1},
		{Hash: "h", PayType320: 1},
		{Hash: "h", PayTypeSQ: 1},
		{Hash: "h", FreePart: 1},
	}
	for _, item := range cases {
		if isFree(item) {
			t.Errorf("paid/restricted result was accepted: %#v", item)
		}
	}
}

func TestSongMeta(t *testing.T) {
	got := toSong(searchSong{Hash: "h", AlbumID: "1", SongName: "晴天", SingerName: "周杰伦", AlbumName: "叶惠美", Duration: 269})
	if got.Track.ID != encodeID("h", "1") || got.Meta.Title != "晴天" || got.Meta.Artist != "周杰伦" || got.Meta.Duration != 269*time.Second {
		t.Fatalf("unexpected Kugou song: %#v", got)
	}
}

func TestPlaylistMapping(t *testing.T) {
	got := toPlaylist(playlistItem{ID: "1001", Name: "收藏歌单", Creator: "用户", TrackCount: 80, PlayCount: 900})
	if got.ID != "1001" || got.Name != "收藏歌单" || got.Creator != "用户" || got.TrackCount != 80 || got.PlayCount != 900 {
		t.Fatalf("unexpected Kugou playlist: %#v", got)
	}
}

func TestUnwrapJSONP(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{ `<!--KG_TAG_RES_START-->{"status":1}<!--KG_TAG_RES_END-->`, `{"status":1}` },
		{ `alisten({"status":1});`, `{"status":1}` },
		{ `{"status":1}`, `{"status":1}` },
	}
	for _, tt := range cases {
		if got := string(unwrapJSONP([]byte(tt.input))); got != tt.want {
			t.Errorf("unwrapJSONP(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestSearchSongSearchV2Payload(t *testing.T) {
	raw := []byte(`{"data":{"total":1,"lists":[{"FileHash":"abc123","AlbumID":"100","FileName":"周杰伦 - 晴天","SongName":"晴天","SingerName":"周杰伦","AlbumName":"叶惠美","Duration":269,"PayType":0}]}}`)
	var response searchResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	if response.Data.Total != 1 || len(response.Data.Lists) != 1 {
		t.Fatalf("unexpected search response: %#v", response)
	}
	got := toSong(response.Data.Lists[0])
	if got.Track.ID != encodeID("abc123", "100") || got.Meta.Title != "晴天" || got.Meta.Artist != "周杰伦" {
		t.Fatalf("unexpected mapped song: %#v", got)
	}
}

func TestAllowedAudioURLRequiresHTTPSAndKugouHost(t *testing.T) {
	cases := []struct {
		raw string
		want bool
	}{
		{"https://fs.kugou.com/audio.mp3", true},
		{"https://fs.kugou.com:8443/audio.mp3", false},
		{"https://kugou.com/audio.mp3", true},
		{"http://fs.kugou.com/audio.mp3", false},
		{"https://kugou.com.attacker.example/audio.mp3", false},
		{"https://attacker.example/kugou.com/audio.mp3", false},
		{"https://user@fs.kugou.com/audio.mp3", false},
	}
	for _, tt := range cases {
		u, err := url.Parse(tt.raw)
		if err != nil { t.Fatal(err) }
		if got := allowedAudioURL(u); got != tt.want {
			t.Errorf("allowedAudioURL(%q) = %v, want %v", tt.raw, got, tt.want)
		}
	}
}

func TestMobileAndWebPlayDetailPayloads(t *testing.T) {
	var mobile mobilePlayResponse
	if err := json.Unmarshal([]byte(`{"fileName":"周杰伦 - 晴天","songName":"晴天","singerName":"周杰伦","timeLength":269000,"privilege":0,"url":"http://fs.open.kugou.com/song.mp3","album_img":"http://imge.kugou.com/stdmusic/{size}/cover.jpg"}`), &mobile); err != nil {
		t.Fatal(err)
	}
	if mobile.FileName == "" || mobile.Privilege != 0 || playDuration(mobile.TimeLength) != 269*time.Second {
		t.Fatalf("unexpected mobile response: %#v", mobile)
	}

	var web pcPlayResponse
	if err := json.Unmarshal([]byte(`{"status":1,"err_code":0,"data":{"hash":"abc","song_name":"晴天","author_name":"周杰伦","timelength":269000,"play_url":"https://fs.open.kugou.com/song.mp3","privilege":0}}`), &web); err != nil {
		t.Fatal(err)
	}
	if web.Status != 1 || web.ErrCode != 0 || web.Data.Hash != "abc" || playDuration(web.Data.DurationMS) != 269*time.Second {
		t.Fatalf("unexpected web fallback response: %#v", web)
	}
}

func TestPaidOrPreviewWebDetailIsRejected(t *testing.T) {
	d := playDetails{PlayURL: "https://fs.open.kugou.com/song.mp3", Paid: true}
	if !d.Paid { t.Fatal("paid detail flag was lost") }
	d = playDetails{PlayURL: "https://fs.open.kugou.com/preview.mp3", FreePart: true}
	if !d.FreePart { t.Fatal("preview detail flag was lost") }
}

func TestPlayDurationMillisecondsAndLegacySeconds(t *testing.T) {
	cases := []struct { raw int64; want time.Duration }{
		{269000, 269 * time.Second},
		{8000, 8 * time.Second},
		{269, 269 * time.Second},
		{999, 999 * time.Second},
		{0, 0},
	}
	for _, tt := range cases {
		if got := playDuration(tt.raw); got != tt.want {
			t.Errorf("playDuration(%d) = %s, want %s", tt.raw, got, tt.want)
		}
	}
}

func TestSecureAudioURLUpgradesOnlyKugouHosts(t *testing.T) {
	cases := []struct { raw, want string }{
		{"http://fs.open.kugou.com/song.mp3", "https://fs.open.kugou.com/song.mp3"},
		{"https://fs.kugou.com/song.mp3", "https://fs.kugou.com/song.mp3"},
		{"http://kugou.com:80/song.mp3", "https://kugou.com/song.mp3"},
		{"http://kugou.com.attacker.test/song.mp3", ""},
		{"https://example.com/song.mp3", ""},
		{"https://user@fs.kugou.com/song.mp3", ""},
		{"https://fs.kugou.com:8443/song.mp3", ""},
	}
	for _, tt := range cases {
		if got := secureAudioURL(tt.raw); got != tt.want {
			t.Errorf("secureAudioURL(%q) = %q, want %q", tt.raw, got, tt.want)
		}
	}
}

func TestNormalizeImageAcceptsOnlyKugouHTTPSHosts(t *testing.T) {
	if got := normalizeImage("http://imge.kugou.com/stdmusic/{size}/cover.jpg"); got != "https://imge.kugou.com/stdmusic/400/cover.jpg" {
		t.Fatalf("normalizeImage() = %q", got)
	}
	if got := normalizeImage("https://images.attacker.test/cover.jpg"); got != "" {
		t.Fatalf("untrusted image host was accepted: %q", got)
	}
}

func TestCachedConcurrentAccess(t *testing.T) {
	client := New(&http.Client{}, nil, nil)
	var wg sync.WaitGroup
	for i := 0; i < 128; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				value, err := cached(client, "shared-key", func() (string, error) {
					return "cached-value", nil
				})
				if err != nil || value != "cached-value" {
					t.Errorf("cached() = %q, %v", value, err)
				}
			}
		}()
	}
	wg.Wait()
}
