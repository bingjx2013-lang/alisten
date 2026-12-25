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
	pcPlayAPI = "https://wwwapi.kugou.com/yy/index.php"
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
	FreePart int64 `json:"is_free_part"`
	Privilege int64 `json:"privilege"`
	Image string `json:"Image"`
	ImageURL string `json:"imgurl"`
	ImageLower string `json:"img"`
}

type mobilePlayResponse struct {
	FileName string `json:"fileName"`
	SongName string `json:"songName"`
	SingerName string `json:"singerName"`
	AlbumName string `json:"album_name"`
	AlbumNameCamel string `json:"albumName"`
	TimeLength int64 `json:"timeLength"`
	PayType int64 `json:"pay_type"`
	Privilege int64 `json:"privilege"`
	FreePart int64 `json:"is_free_part"`
	URL string `json:"url"`
	BitRate int64 `json:"bitRate"`
	FileSize int64 `json:"fileSize"`
	AlbumImage string `json:"album_img"`
	ImageURL string `json:"imgUrl"`
	Status int `json:"status"`
	ErrCode int `json:"errcode"`
}

type pcPlayResponse struct {
	Status int `json:"status"`
	ErrCode int `json:"err_code"`
	Data struct {
		Hash string `json:"hash"`
		SongName string `json:"song_name"`
		AudioName string `json:"audio_name"`
		Author string `json:"author_name"`
		Album string `json:"album_name"`
		Image string `json:"img"`
		DurationMS int64 `json:"timelength"`
		Lyric string `json:"lyrics"`
		PlayURL string `json:"play_url"`
		BackupURL string `json:"play_backup_url"`
		Privilege int64 `json:"privilege"`
		FreePart int64 `json:"is_free_part"`
	} `json:"data"`
}

type playDetails struct {
	Title string
	Artist string
	Album string
	Image string
	Duration time.Duration
	Lyric string
	PlayURL string
	BackupURL string
	Paid bool
	FreePart bool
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
	raw = strings.ReplaceAll(strings.TrimSpace(raw), "{size}", "400")
	raw = strings.Replace(raw, "http://", "https://", 1)
	if strings.HasPrefix(raw, "//") { raw = "https:" + raw }
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil { return "" }
	host := strings.ToLower(u.Hostname())
	if host != "kugou.com" && !strings.HasSuffix(host, ".kugou.com") { return "" }
	return u.String()
}

func secureAudioURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") { return "" }
	host := strings.ToLower(u.Hostname())
	if host != "kugou.com" && !strings.HasSuffix(host, ".kugou.com") { return "" }
	if port := u.Port(); port != "" && port != "80" && port != "443" { return "" }
	u.Scheme = "https"
	if u.Port() == "80" { u.Host = u.Hostname() }
	return u.String()
}

func splitFilename(value string) (artist, title string) {
	value = clean(value)
	left, right, ok := strings.Cut(value, " - ")
	if !ok { return "", value }
	return clean(left), clean(right)
}

func isFree(item searchSong) bool {
	return songPayType(item) == 0 && item.PayType320 == 0 && item.PayTypeSQ == 0 && item.FreePart == 0 && songHash(item) != ""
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
			if isFree(item) {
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

func playDuration(value int64) time.Duration {
	if value <= 0 { return 0 }
	// 现代移动端接口返回毫秒；兼容旧版接口返回秒的情况。
	if value >= 1_000 { return time.Duration(value) * time.Millisecond }
	return time.Duration(value) * time.Second
}

func (c *Client) playDetails(ctx context.Context, id string) (playDetails, error) {
	hash, albumID, err := decodeID(id)
	if err != nil { return playDetails{}, err }
	return cached(c, "play:"+hash+":"+albumID, func() (playDetails, error) {
		query := url.Values{"cmd": {"playInfo"}, "hash": {hash}}
		var mobile mobilePlayResponse
		mobileErr := c.get(ctx, "track_detail_mobile", playAPI, query, &mobile)
		mobileName := clean(mobile.FileName)
		d := playDetails{
			Title: clean(mobile.SongName),
			Artist: clean(mobile.SingerName),
			Album: clean(first(mobile.AlbumName, mobile.AlbumNameCamel)),
			Image: normalizeImage(first(mobile.AlbumImage, mobile.ImageURL)),
			Duration: playDuration(mobile.TimeLength),
			PlayURL: mobile.URL,
			Paid: mobile.PayType != 0 || mobile.Privilege != 0,
			FreePart: mobile.FreePart != 0,
		}
		if d.Title == "" || d.Artist == "" {
			artist, title := splitFilename(mobileName)
			if d.Artist == "" { d.Artist = artist }
			if d.Title == "" { d.Title = title }
		}
		if mobileErr == nil && mobileName != "" {
			if d.Paid || d.FreePart { return d, nil }
			if d.PlayURL != "" { return d, nil }
		}

		// 移动端接口偶尔返回空地址或触发风控时，尝试酷狗公开网页详情接口。
		var pc pcPlayResponse
		pcQuery := url.Values{
			"r": {"play/getdata"},
			"callback": {"alisten"},
			"mid": {"1"},
			"appid": {"1014"},
			"platid": {"4"},
			"hash": {hash},
			"album_id": {albumID},
		}
		pcErr := c.get(ctx, "track_detail_web_fallback", pcPlayAPI, pcQuery, &pc)
		if pcErr == nil && pc.Status == 1 && pc.ErrCode == 0 && pc.Data.Hash != "" {
			name := clean(pc.Data.AudioName)
			artist := clean(first(pc.Data.Author))
			title := clean(first(pc.Data.SongName))
			if artist == "" || title == "" {
				fileArtist, fileTitle := splitFilename(name)
				if artist == "" { artist = fileArtist }
				if title == "" { title = fileTitle }
			}
			return playDetails{
				Title: first(title, d.Title),
				Artist: first(artist, d.Artist),
				Album: first(clean(pc.Data.Album), d.Album),
				Image: first(normalizeImage(pc.Data.Image), d.Image),
				Duration: func() time.Duration {
					if pc.Data.DurationMS > 0 { return playDuration(pc.Data.DurationMS) }
					return d.Duration
				}(),
				Lyric: clean(pc.Data.Lyric),
				PlayURL: pc.Data.PlayURL,
				BackupURL: pc.Data.BackupURL,
				Paid: pc.Data.Privilege != 0,
				FreePart: pc.Data.FreePart != 0,
			}, nil
		}
		if mobileErr == nil && mobileName != "" {
			return d, nil
		}
		if pcErr != nil {
			return playDetails{}, fmt.Errorf("酷狗移动端与网页端详情接口均不可用：移动端：%v；网页端：%w", mobileErr, pcErr)
		}
		return playDetails{}, &port.RejectedError{Err: errors.New("酷狗中没有这首歌，或歌曲已下架")}
	})
}

func detailMeta(d playDetails, id string) track.Meta {
	return track.Meta{
		Title: d.Title,
		Artist: d.Artist,
		Album: d.Album,
		CoverURL: d.Image,
		PageURL: func() string { hash, _, _ := decodeID(id); return track.KugouPageURL(hash) }(),
		Duration: d.Duration,
	}
}

func (c *Client) TrackMeta(ctx context.Context, id string) (track.Meta, error) {
	d, err := c.playDetails(ctx, id)
	if err != nil { return track.Meta{}, err }
	return detailMeta(d, id), nil
}

func (c *Client) PlayURL(ctx context.Context, id string) (string, error) {
	d, err := c.playDetails(ctx, id)
	if err != nil { return "", err }
	if d.Paid || d.FreePart {
		return "", &port.RejectedError{Err: errors.New("这首酷狗歌曲属于付费或试听内容，不能作为完整曲目播放")}
	}
	for _, candidate := range []string{d.PlayURL, d.BackupURL} {
		if candidate == "" { continue }
		secure := secureAudioURL(candidate)
		u, err := url.Parse(secure)
		if err == nil && allowedAudioURL(u) { return secure, nil }
	}
	return "", &port.RejectedError{Err: errors.New("酷狗没有向当前访问提供有效的完整播放地址")}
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
	d, err := c.playDetails(ctx, id)
	if err != nil { return port.Resolved{}, err }
	meta := detailMeta(d, id)
	if d.Paid || d.FreePart {
		return port.Resolved{}, &port.RejectedError{Err: errors.New("这首酷狗歌曲属于付费或试听内容，不能作为完整曲目播放")}
	}
	var audioURL string
	for _, candidate := range []string{d.PlayURL, d.BackupURL} {
		if candidate == "" { continue }
		secure := secureAudioURL(candidate)
		u, parseErr := url.Parse(secure)
		if parseErr == nil && allowedAudioURL(u) { audioURL = secure; break }
	}
	if audioURL == "" {
		return port.Resolved{}, &port.RejectedError{Err: errors.New("酷狗没有向当前访问提供有效的完整播放地址")}
	}
	audio, err := c.downloadAudio(ctx, audioURL)
	if err != nil { return port.Resolved{}, err }
	lyric := d.Lyric
	if strings.TrimSpace(lyric) == "" {
		lyric, err = c.lyrics(ctx, id)
		if err != nil && c.logger != nil {
			c.logger.Debug("获取酷狗歌词失败", "error", err)
		}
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
