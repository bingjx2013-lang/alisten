package kugou

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dihemoe/alisten/internal/app/port"
	"github.com/dihemoe/alisten/internal/domain/track"
)

const (
	searchAPI = "https://songsearch.kugou.com/song_search_v2"
	cdnAPI = "https://mobilecdn.kugou.com/api/v3"
	playAPI = "https://m.kugou.com/app/i/getSongInfo.php"
	lyricSearchAPI = "https://krcs.kugou.com/search"
	lyricDownloadAPI = "https://lyrics.kugou.com/download"
	maxSearchResults = 600
	playlistPageSize = 100
	maxPlaylistPages = 10
)

var (
	_ port.PlaylistSource = (*Client)(nil)
	_ port.PlayURLs = (*Client)(nil)
)

type searchResponse struct {
	Data struct {
		Total int64 `json:"total"`
		Lists []searchSong `json:"lists"`
		Info []searchSong `json:"info"`
	} `json:"data"`
}

type searchSong struct {
	Hash string `json:"FileHash"`
	HashLower string `json:"hash"`
	AlbumID string `json:"AlbumID"`
	AlbumIDLower string `json:"album_id"`
	SongName string `json:"SongName"`
	SongNameLower string `json:"songname"`
	SingerName string `json:"SingerName"`
	SingerNameLower string `json:"singername"`
	AlbumName string `json:"AlbumName"`
	AlbumNameLower string `json:"album_name"`
	FileName string `json:"FileName"`
	FileNameLower string `json:"filename"`
	Duration int64 `json:"Duration"`
	DurationLower int64 `json:"duration"`
	PayType int64 `json:"PayType"`
	PayTypeLower int64 `json:"pay_type"`
	PayType320 int64 `json:"pay_type_320"`
	PayTypeSQ int64 `json:"pay_type_sq"`
	Privilege int64 `json:"privilege"`
	Image string `json:"Image"`
	ImageURL string `json:"imgurl"`
	ImageLower string `json:"img"`
}

type playResponse struct {
	FileName string `json:"fileName"`
	TimeLength int64 `json:"timeLength"`
	PayType int64 `json:"pay_type"`
	URL string `json:"url"`
	BitRate int64 `json:"bitRate"`
	FileSize int64 `json:"fileSize"`
	AlbumName string `json:"album_name"`
	AlbumImage string `json:"album_img"`
}

type playlistResponse struct {
	Data struct {
		Total int64 `json:"total"`
		Info []playlistItem `json:"info"`
	} `json:"data"`
}

type playlistItem struct {
	ID string `json:"specialid"`
	Name string `json:"specialname"`
	Cover string `json:"imgurl"`
	Creator string `json:"nickname"`
	TrackCount int64 `json:"songcount"`
	PlayCount int64 `json:"playcount"`
}

type playlistInfoResponse struct {
	Data playlistItem `json:"data"`
}

type playlistTracksResponse struct {
	Data struct {
		Total int64 `json:"total"`
		Info []searchSong `json:"info"`
	} `json:"data"`
}

type lyricSearchResponse struct {
	Status int `json:"status"`
	Candidates []struct {
		ID string `json:"id"`
		AccessKey string `json:"accesskey"`
	} `json:"candidates"`
}

type lyricDownloadResponse struct {
	Status int `json:"status"`
	Content string `json:"content"`
}

type searchPage struct {
	items []port.Song
	total int64
}

func first(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func songHash(item searchSong) string {
	return first(item.Hash, item.HashLower)
}

func songAlbumID(item searchSong) string {
	return first(item.AlbumID, item.AlbumIDLower)
}

func songName(item searchSong) string {
	return clean(first(item.SongName, item.SongNameLower))
}

func songArtist(item searchSong) string {
	return clean(first(item.SingerName, item.SingerNameLower))
}

func songAlbum(item searchSong) string {
	return clean(first(item.AlbumName, item.AlbumNameLower))
}

func songDuration(item searchSong) int64 {
	if item.Duration != 0 { return item.Duration }
	return item.DurationLower
}

func songPayType(item searchSong) int64 {
	if item.PayType != 0 { return item.PayType }
	if item.PayTypeLower != 0 { return item.PayTypeLower }
	return item.Privilege
}

func songCover(item searchSong) string {
	return normalizeImage(first(item.Image, item.ImageURL, item.ImageLower))
}

func normalizeImage(raw string) string {
	raw = strings.ReplaceAll(strings.TrimSpace(raw), "{size}", "240")
	return strings.Replace(raw, "http://", "https://", 1)
}

func splitFilename(value string) (artist, title string) {
	value = clean(value)
	left, right, ok := strings.Cut(value, " - ")
	if !ok { return "", value }
	return clean(left), clean(right)
}

func isFree(item searchSong) bool {
	return songPayType(item) == 0 && item.PayType320 == 0 && item.PayTypeSQ == 0 && songHash(item) != ""
}

func toSong(item searchSong) port.Song {
	hash := songHash(item)
	artist, title := songArtist(item), songName(item)
	if title == "" || artist == "" {
		fromFileArtist, fromFileTitle := splitFilename(first(item.FileName, item.FileNameLower))
		if title == "" { title = fromFileTitle }
		if artist == "" { artist = fromFileArtist }
	}
	return port.Song{
		Track: track.Track{Source: track.Kugou, ID: encodeID(hash, songAlbumID(item))},
		Meta: track.Meta{
			Title: title,
			Artist: artist,
			Album: songAlbum(item),
			CoverURL: songCover(item),
			PageURL: track.KugouPageURL(hash),
			Duration: max(0, time.Duration(songDuration(item))*time.Second),
		},
	}
}

func (c *Client) SearchTracks(ctx context.Context, keyword string, page, size int64) ([]port.Song, int64, error) {
	if page < 1 || size < 1 || size > 100 {
		return nil, 0, errors.New("酷狗搜索分页参数无效")
	}
	if page-1 > (maxSearchResults-1)/size { return nil, 0, nil }
	result, err := cached(c, fmt.Sprintf("search:%d:%d:%s", page, size, keyword), func() (searchPage, error) {
		query := url.Values{
			"keyword": {keyword},
			"page": {strconv.FormatInt(page, 10)},
			"pagesize": {strconv.FormatInt(size, 10)},
			"platform": {"WebFilter"},
			"userid": {"-1"},
			"clientver": {"2000"},
			"iscorrection": {"1"},
			"privilege_filter": {"0"},
			"filter": {"10"},
			"area_code": {"1"},
			"token": {""},
			"appid": {"1014"},
		}
		var response searchResponse
		if err := c.get(ctx, "search_tracks", searchAPI, query, &response); err != nil {
			return searchPage{}, err
		}
		raw := response.Data.Lists
		if len(raw) == 0 { raw = response.Data.Info }
		total := min(max(response.Data.Total, 0), maxSearchResults)
		out := make([]port.Song, 0, len(raw))
		for _, item := range raw {
			if !isFree(item) { continue }
			out = append(out, toSong(item))
		}
		if total == 0 && page == 1 { total = int64(len(out)) }
		return searchPage{items: out, total: total}, nil
	})
	return result.items, result.total, err
}

func (c *Client) SearchPlaylists(ctx context.Context, keyword string, page, size int64) ([]port.Playlist, int64, error) {
	if page < 1 || size < 1 || size > 100 {
		return nil, 0, errors.New("酷狗歌单搜索分页参数无效")
	}
	if page-1 > (maxSearchResults-1)/size { return nil, 0, nil }
	type result struct { items []port.Playlist; total int64 }
	value, err := cached(c, fmt.Sprintf("playlist-search:%d:%d:%s", page, size, keyword), func() (result, error) {
		query := url.Values{
			"keyword": {keyword},
			"page": {strconv.FormatInt(page, 10)},
			"pagesize": {strconv.FormatInt(size, 10)},
			"format": {"json"},
			"plat": {"0"},
		}
		var response playlistResponse
		if err := c.get(ctx, "search_playlists", cdnAPI+"/search/special", query, &response); err != nil {
			return result{}, err
		}
		items := make([]port.Playlist, 0, len(response.Data.Info))
		for _, item := range response.Data.Info {
			if item.ID == "" { continue }
			items = append(items, toPlaylist(item))
		}
		return result{items: items, total: max(0, response.Data.Total)}, nil
	})
	return value.items, value.total, err
}

func toPlaylist(item playlistItem) port.Playlist {
	return port.Playlist{
		ID: item.ID,
		Name: clean(item.Name),
		CoverURL: normalizeImage(item.Cover),
		Creator: clean(item.Creator),
		TrackCount: max(0, item.TrackCount),
		PlayCount: max(0, item.PlayCount),
	}
}

func (c *Client) playlistInfo(ctx context.Context, id string) (playlistItem, error) {
	query := url.Values{"specialid": {id}, "format": {"json"}}
	var response playlistInfoResponse
	if err := c.get(ctx, "playlist_info", cdnAPI+"/special/info", query, &response); err != nil {
		return playlistItem{}, err
	}
	if response.Data.ID == "" { return playlistItem{}, errors.New("酷狗歌单不存在或已下架") }
	return response.Data, nil
}

func (c *Client) PlaylistTracks(ctx context.Context, playlistID string) ([]port.Song, error) {
	info, infoErr := c.playlistInfo(ctx, playlistID)
	var result []port.Song
	for page := int64(1); page <= maxPlaylistPages; page++ {
		query := url.Values{
			"specialid": {playlistID},
			"page": {strconv.FormatInt(page, 10)},
			"pagesize": {strconv.Itoa(playlistPageSize)},
			"format": {"json"},
		}
		var response playlistTracksResponse
		if err := c.get(ctx, "playlist_tracks", cdnAPI+"/special/song", query, &response); err != nil {
			return nil, fmt.Errorf("酷狗歌单第 %d 页读取失败：%w", page, err)
		}
		for _, item := range response.Data.Info {
			if item.Hash != "" || item.HashLower != "" {
				result = append(result, toSong(item))
			}
		}
		total := response.Data.Total
		if total == 0 && infoErr == nil { total = info.TrackCount }
		if len(response.Data.Info) < playlistPageSize || (total > 0 && int64(len(result)) >= min(total, 1000)) {
			break
		}
	}
	return result, nil
}

func (c *Client) playDetails(ctx context.Context, id string) (playResponse, error) {
	hash, _, err := decodeID(id)
	if err != nil { return playResponse{}, err }
	return cached(c, "play:"+hash, func() (playResponse, error) {
		query := url.Values{"cmd": {"playInfo"}, "hash": {hash}}
		var response playResponse
		if err := c.get(ctx, "track_detail", playAPI, query, &response); err != nil {
			return playResponse{}, err
		}
		if response.FileName == "" {
			return playResponse{}, &port.RejectedError{Err: errors.New("酷狗中没有这首歌，或歌曲已下架")}
		}
		return response, nil
	})
}

func (c *Client) TrackMeta(ctx context.Context, id string) (track.Meta, error) {
	d, err := c.playDetails(ctx, id)
	if err != nil { return track.Meta{}, err }
	artist, title := splitFilename(d.FileName)
	hash, _, _ := decodeID(id)
	return track.Meta{
		Title: title,
		Artist: artist,
		Album: clean(d.AlbumName),
		CoverURL: normalizeImage(d.AlbumImage),
		PageURL: track.KugouPageURL(hash),
		Duration: max(0, time.Duration(d.TimeLength)*time.Second),
	}, nil
}

func (c *Client) PlayURL(ctx context.Context, id string) (string, error) {
	d, err := c.playDetails(ctx, id)
	if err != nil { return "", err }
	if d.PayType != 0 || d.URL == "" {
		return "", &port.RejectedError{Err: errors.New("酷狗未向当前访问提供这首歌曲的公开完整播放地址")}
	}
	u, err := url.Parse(d.URL)
	if err != nil || !allowedAudioURL(u) {
		return "", &port.RejectedError{Err: errors.New("酷狗没有提供有效的完整播放地址")}
	}
	return d.URL, nil
}

func (c *Client) lyrics(ctx context.Context, id string) (string, error) {
	hash, _, err := decodeID(id)
	if err != nil { return "", err }
	query := url.Values{
		"ver": {"1"}, "man": {"yes"}, "client": {"mobi"},
		"keyword": {""}, "duration": {""}, "hash": {hash},
	}
	var search lyricSearchResponse
	if err := c.get(ctx, "lyric_search", lyricSearchAPI, query, &search); err != nil {
		return "", err
	}
	if len(search.Candidates) == 0 {
		return "", errors.New("酷狗没有找到这首歌的歌词")
	}
	candidate := search.Candidates[0]
	downloadQuery := url.Values{
		"ver": {"1"}, "client": {"pc"}, "id": {candidate.ID},
		"accesskey": {candidate.AccessKey}, "fmt": {"lrc"}, "charset": {"utf8"},
	}
	var downloaded lyricDownloadResponse
	if err := c.get(ctx, "lyric_download", lyricDownloadAPI, downloadQuery, &downloaded); err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(downloaded.Content)
	if err != nil { return "", errors.New("酷狗返回的歌词编码无效") }
	text := strings.TrimSpace(clean(string(raw)))
	if text == "" { return "", errors.New("酷狗返回了空歌词") }
	return text, nil
}

func (c *Client) Resolve(ctx context.Context, id string) (port.Resolved, error) {
	meta, err := c.TrackMeta(ctx, id)
	if err != nil { return port.Resolved{}, err }
	audioURL, err := c.PlayURL(ctx, id)
	if err != nil { return port.Resolved{}, err }
	audio, err := c.downloadAudio(ctx, audioURL)
	if err != nil { return port.Resolved{}, err }
	lyric, lyricErr := c.lyrics(ctx, id)
	if lyricErr != nil && c.logger != nil {
		c.logger.Debug("获取酷狗歌词失败", "error", lyricErr)
	}
	return port.Resolved{Meta: meta, Lyric: lyric, Audio: audio}, nil
}

func encodeID(hash, albumID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(hash + "\n" + albumID))
}

func decodeID(id string) (string, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err == nil {
		hash, album, ok := strings.Cut(string(raw), "\n")
		if ok && hash != "" { return hash, album, nil }
	}
	if id != "" && !strings.ContainsAny(id, "/?#") { return id, "", nil }
	return "", "", errors.New("酷狗曲目 ID 格式无效")
}

func clean(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	return strings.ReplaceAll(s, "\x00", "")
}
