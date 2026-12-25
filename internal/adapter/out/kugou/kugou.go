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
	searchAPI = "https://msearchcdn.kugou.com/api/v3/search/song"
	detailAPI = "https://wwwapi.kugou.com/yy/index.php"
	maxSearchResults = 600
)

var (
	_ port.Source = (*Client)(nil)
	_ port.PlayURLs = (*Client)(nil)
)

type searchResponse struct {
	Status int `json:"status"`
	ErrCode int `json:"errcode"`
	Error string `json:"error"`
	Data struct {
		Total int64 `json:"total"`
		Info []searchSong `json:"info"`
	} `json:"data"`
}

type searchSong struct {
	Hash string `json:"hash"`
	AlbumID string `json:"album_id"`
	Name string `json:"songname"`
	Artist string `json:"singername"`
	Album string `json:"album_name"`
	Duration int64 `json:"duration"`
	Privilege int64 `json:"privilege"`
	PayType int64 `json:"pay_type"`
	PayType320 int64 `json:"pay_type_320"`
	PayTypeSQ int64 `json:"pay_type_sq"`
}

type detailResponse struct {
	Status int `json:"status"`
	ErrCode int `json:"err_code"`
	Data detailData `json:"data"`
}

type detailData struct {
	Hash string `json:"hash"`
	SongName string `json:"song_name"`
	AudioName string `json:"audio_name"`
	Author string `json:"author_name"`
	Album string `json:"album_name"`
	AlbumID string `json:"album_id"`
	Image string `json:"img"`
	DurationMS int64 `json:"timelength"`
	Lyric string `json:"lyrics"`
	PlayURL string `json:"play_url"`
	BackupURL string `json:"play_backup_url"`
	Privilege int64 `json:"privilege"`
	FreePart int64 `json:"is_free_part"`
}

func (c *Client) SearchTracks(ctx context.Context, keyword string, page, size int64) ([]port.Song, int64, error) {
	if page < 1 || size < 1 || size > 100 {
		return nil, 0, errors.New("酷狗搜索分页参数无效")
	}
	if page-1 > (maxSearchResults-1)/size {
		return nil, 0, nil
	}
	return cached(c, fmt.Sprintf("search:%d:%d:%s", page, size, keyword), func() (searchPage, error) {
		var response searchResponse
		query := url.Values{
			"plat": {"0"},
			"version": {"9108"},
			"keyword": {keyword},
			"tagtype": {"全部"},
			"pagesize": {strconv.FormatInt(size, 10)},
			"page": {strconv.FormatInt(page, 10)},
		}
		if err := c.get(ctx, "search_tracks", searchAPI, query, &response); err != nil {
			return searchPage{}, err
		}
		if response.ErrCode != 0 || response.Status != 1 {
			return searchPage{}, fmt.Errorf("酷狗搜索返回错误码 %d", response.ErrCode)
		}
		total := min(max(response.Data.Total, 0), maxSearchResults)
		out := make([]port.Song, 0, len(response.Data.Info))
		for _, item := range response.Data.Info {
			if item.Hash == "" || !isFree(item) {
				continue
			}
			out = append(out, toSong(item))
		}
		if total == 0 && page == 1 {
			total = int64(len(out))
		}
		return searchPage{items: out, total: total}, nil
	})
}

func (c *Client) SearchPlaylists(context.Context, string, int64, int64) ([]port.Playlist, int64, error) {
	// 当前公开搜索接口只提供歌曲搜索；不伪造歌单结果。
	return []port.Playlist{}, 0, nil
}

type searchPage struct {
	items []port.Song
	total int64
}

func isFree(item searchSong) bool {
	return item.Privilege == 0 && item.PayType == 0 && item.PayType320 == 0 && item.PayTypeSQ == 0
}

func toSong(item searchSong) port.Song {
	id := encodeID(item.Hash, item.AlbumID)
	return port.Song{
		Track: track.Track{Source: track.Kugou, ID: id},
		Meta: track.Meta{
			Title: clean(item.Name),
			Artist: clean(item.Artist),
			Album: clean(item.Album),
			PageURL: track.KugouPageURL(item.Hash),
			Duration: max(0, time.Duration(item.Duration)*time.Second),
		},
	}
}

func encodeID(hash, albumID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(hash + "\n" + albumID))
}

func decodeID(id string) (string, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err == nil {
		hash, album, ok := strings.Cut(string(raw), "\n")
		if ok && hash != "" {
			return hash, album, nil
		}
	}
	// 兼容只存 Hash 的导入曲目。
	if id != "" && !strings.ContainsAny(id, "/?#") {
		return id, "", nil
	}
	return "", "", errors.New("酷狗曲目 ID 格式无效")
}

func (c *Client) details(ctx context.Context, id string) (detailData, error) {
	hash, albumID, err := decodeID(id)
	if err != nil {
		return detailData{}, err
	}
	return cached(c, "detail:"+id, func() (detailData, error) {
		query := url.Values{
			"r": {"play/getdata"},
			"callback": {"alisten"},
			"mid": {"1"},
			"appid": {"1014"},
			"platid": {"4"},
			"hash": {hash},
			"album_id": {albumID},
		}
		var response detailResponse
		if err := c.get(ctx, "track_detail", detailAPI, query, &response); err != nil {
			return detailData{}, err
		}
		if response.ErrCode != 0 || response.Status != 1 || response.Data.Hash == "" {
			return detailData{}, &port.RejectedError{Err: errors.New("酷狗中没有这首歌，或歌曲已下架")}
		}
		return response.Data, nil
	})
}

func (c *Client) TrackMeta(ctx context.Context, id string) (track.Meta, error) {
	d, err := c.details(ctx, id)
	if err != nil {
		return track.Meta{}, err
	}
	title := clean(d.SongName)
	artist := clean(d.Author)
	if title == "" || artist == "" {
		name := clean(d.AudioName)
		if left, right, ok := strings.Cut(name, " - "); ok {
			if artist == "" { artist = left }
			if title == "" { title = right }
		}
	}
	image := strings.Replace(d.Image, "http://", "https://", 1)
	hash, _, _ := decodeID(id)
	return track.Meta{
		Title: title,
		Artist: artist,
		Album: clean(d.Album),
		CoverURL: image,
		PageURL: track.KugouPageURL(hash),
		Duration: max(0, time.Duration(d.DurationMS)*time.Millisecond),
	}, nil
}

func (c *Client) PlayURL(ctx context.Context, id string) (string, error) {
	d, err := c.details(ctx, id)
	if err != nil {
		return "", err
	}
	if d.Privilege != 0 || d.FreePart != 0 {
		return "", &port.RejectedError{Err: errors.New("这首酷狗歌曲仅提供试听或需要付费权限，不能作为完整曲目播放")}
	}
	for _, candidate := range []string{d.PlayURL, d.BackupURL} {
		if candidate == "" { continue }
		u, err := url.Parse(candidate)
		if err == nil && allowedAudioURL(u) { return candidate, nil }
	}
	return "", &port.RejectedError{Err: errors.New("酷狗没有提供这首歌的完整播放地址")}
}

func (c *Client) Resolve(ctx context.Context, id string) (port.Resolved, error) {
	meta, err := c.TrackMeta(ctx, id)
	if err != nil {
		return port.Resolved{}, err
	}
	d, err := c.details(ctx, id)
	if err != nil {
		return port.Resolved{}, err
	}
	if d.FreePart != 0 || d.Privilege != 0 {
		return port.Resolved{}, &port.RejectedError{Err: errors.New("这首酷狗歌曲仅提供试听或需要付费权限，不能作为完整曲目播放")}
	}
	audioURL, err := c.PlayURL(ctx, id)
	if err != nil {
		return port.Resolved{}, err
	}
	audio, err := c.downloadAudio(ctx, audioURL)
	if err != nil {
		return port.Resolved{}, err
	}
	return port.Resolved{Meta: meta, Lyric: clean(d.Lyric), Audio: audio}, nil
}

func clean(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	return strings.ReplaceAll(s, "\x00", "")
}

func validHash(hash string) bool {
	if hash == "" { return false }
	_, err := strconv.ParseUint(hash[:min(len(hash), 8)], 16, 32)
	return err == nil
}
