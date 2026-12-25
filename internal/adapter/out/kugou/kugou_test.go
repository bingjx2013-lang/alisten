package kugou

import (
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
	free := searchSong{Hash:"h", AlbumID:"1", Name:"晴天", Artist:"周杰伦", Duration:269}
	if !isFree(free) { t.Fatal("free track was rejected") }
	cases := []searchSong{
		{Hash:"h", PayType:1},
		{Hash:"h", Privilege:1},
		{Hash:"h", PayType320:1},
		{Hash:"h", PayTypeSQ:1},
	}
	for _, item := range cases {
		if isFree(item) { t.Errorf("paid/restricted result was accepted: %#v", item) }
	}
}

func TestSongMeta(t *testing.T) {
	got := toSong(searchSong{Hash:"h", AlbumID:"1", Name:"晴天", Artist:"周杰伦", Album:"叶惠美", Duration:269})
	if got.Track.ID != encodeID("h","1") || got.Meta.Title != "晴天" || got.Meta.Artist != "周杰伦" || got.Meta.Duration != 269*time.Second {
		t.Fatalf("unexpected Kugou song: %#v", got)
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
