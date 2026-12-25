package kugou

import (
	"encoding/json"
	"net/url"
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
