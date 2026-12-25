package soda

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dihemoe/alisten/internal/app/port"
	"github.com/dihemoe/alisten/internal/domain/track"
)

const (
	pageURL = "https://music.douyin.com/qishui/share/track"
	requestTimeout = 30 * time.Second
	downloadTimeout = 10 * time.Minute
	bodyLimit = 8 << 20
	userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"
)

var (
	routerDataStart = regexp.MustCompile(`_ROUTER_DATA\s*=\s*`)
	_ port.Source = (*Client)(nil)
	_ port.PlayURLs = (*Client)(nil)
)

type Client struct {
	api *http.Client
	download *http.Client
	observe func(source, op string, elapsed time.Duration, err error)
	logger *slog.Logger
}

func New(upstream *http.Client, observe func(source, op string, elapsed time.Duration, err error), logger *slog.Logger) *Client {
	api := *upstream
	api.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !allowedShareRedirect(req.URL) {
			return errors.New("汽水音乐分享链接跳转目标不在允许的域名范围内")
		}
		return nil
	}
	download := *upstream
	download.Timeout = downloadTimeout
	download.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if !allowedAudioURL(req.URL) {
			return errors.New("汽水音乐音频跳转目标不在允许的域名范围内")
		}
		return nil
	}
	return &Client{api: &api, download: &download, observe: observe, logger: logger}
}

// 汽水音乐当前公开的 PC 搜索接口要求客户端签名头；本服务不伪造签名，也不调用付费第三方搜索代理。
// 用户可通过公开分享页 track_id 点播平台公开提供的试听或完整非会员资源。
func (c *Client) SearchTracks(context.Context, string, int64, int64) ([]port.Song, int64, error) {
	return nil, 0, errors.New("汽水音乐当前没有可直接使用的公开关键词搜索接口；请粘贴汽水音乐歌曲分享链接点歌")
}

func (c *Client) SearchPlaylists(context.Context, string, int64, int64) ([]port.Playlist, int64, error) {
	return []port.Playlist{}, 0, nil
}

type pageData struct {
	meta track.Meta
	audioURL string
	lyric string
	fullDuration time.Duration
	streamDuration time.Duration
	vipOnly bool
}

func (c *Client) fetchTrack(ctx context.Context, id string) (pageData, error) {
	if id == "" || len(id) > 32 {
		return pageData{}, &port.RejectedError{Err: errors.New("汽水音乐曲目 ID 无效")}
	}
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return pageData{}, &port.RejectedError{Err: errors.New("汽水音乐曲目 ID 必须为数字")}
	}
	query := url.Values{
		"track_id": {id},
		"__loader": {"track_page"},
		"__ssrDirect": {"true"},
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL+"?"+query.Encode(), nil)
	if err != nil {
		return pageData{}, errors.New("汽水音乐分享页地址无效")
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://music.douyin.com/")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	start := time.Now()
	resp, err := c.api.Do(req)
	if err != nil {
		c.report("track_page", start, err)
		return pageData{}, fmt.Errorf("请求汽水音乐分享页：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("汽水音乐分享页返回 HTTP %d", resp.StatusCode)
		c.report("track_page", start, err)
		return pageData{}, err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, bodyLimit+1))
	if err != nil {
		c.report("track_page", start, err)
		return pageData{}, fmt.Errorf("读取汽水音乐分享页：%w", err)
	}
	if len(raw) > bodyLimit {
		err = errors.New("汽水音乐分享页超过大小上限")
		c.report("track_page", start, err)
		return pageData{}, err
	}
	root, err := parseRouterData(raw)
	if err != nil {
		c.report("track_page", start, err)
		return pageData{}, err
	}
	loader := objectAt(root, "loaderData")
	page := objectAt(loader, "track_page")
	if page == nil {
		return pageData{}, errors.New("汽水音乐分享页没有 track_page 数据")
	}
	option := objectAt(page, "audioWithLyricsOption")
	info := findObject(root, "trackInfo")
	if info == nil {
		return pageData{}, errors.New("汽水音乐分享页没有曲目元数据")
	}
	if got := stringValue(info["id"]); got != "" && got != id {
		return pageData{}, errors.New("汽水音乐分享页返回了不匹配的曲目 ID")
	}
	name := stringValue(info["name"])
	artist := artistNames(info["artists"])
	albumInfo := objectAt(info, "album")
	album := stringValue(albumInfo["name"])
	cover := coverURL(objectAt(albumInfo, "url_cover"))
	full := parseDuration(info["duration"])
	stream := parseDuration(option["offsetDuration"])
	if stream == 0 {
		stream = parseDuration(option["duration"])
	}
	if full == 0 {
		full = stream
	}
	vipOnly := boolValue(objectAt(info, "label_info")["only_vip_playable"])
	audioURL := stringValue(option["url"])
	return pageData{
		meta: track.Meta{
			Title: clean(name),
			Artist: clean(artist),
			Album: clean(album),
			CoverURL: cover,
			PageURL: track.SodaPageURL(id),
			Duration: full,
		},
		audioURL: audioURL,
		lyric: makeLRC(objectAt(objectAt(option, "lyrics"), "sentences")),
		fullDuration: full,
		streamDuration: stream,
		vipOnly: vipOnly,
	}, nil
}

func allowedShareRedirect(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil { return false }
	host := strings.ToLower(u.Hostname())
	return host == "douyin.com" || strings.HasSuffix(host, ".douyin.com")
}

// TrackIDFromLink 将汽水短分享链接跟随到官方歌曲落地页，只接受 douyin.com 域名内的 HTTPS 跳转。
func (c *Client) TrackIDFromLink(ctx context.Context, raw string) (string, error) {
	if !track.SodaShareURL(raw) {
		return "", errors.New("不是受支持的汽水音乐分享链接")
	}
	if id, ok := track.SodaTrackIDFromURL(raw); ok { return id, nil }
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil { return "", errors.New("汽水音乐分享链接无效") }
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://music.douyin.com/")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	start := time.Now()
	resp, err := c.api.Do(req)
	if err != nil {
		c.report("share_link", start, err)
		return "", fmt.Errorf("打开汽水音乐分享链接：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("汽水音乐分享链接返回 HTTP %d", resp.StatusCode)
		c.report("share_link", start, err)
		return "", err
	}
	if resp.Request == nil || resp.Request.URL == nil {
		return "", errors.New("汽水音乐分享链接没有跳转到歌曲页面")
	}
	id, ok := track.SodaTrackIDFromURL(resp.Request.URL.String())
	if !ok {
		return "", errors.New("汽水音乐分享链接未解析出歌曲 ID")
	}
	c.report("share_link", start, nil)
	return id, nil
}

func (c *Client) report(op string, start time.Time, err error) {
	if c.observe != nil {
		c.observe("soda", op, time.Since(start), err)
	}
}

func parseRouterData(raw []byte) (map[string]any, error) {
	text := string(raw)
	loc := routerDataStart.FindStringIndex(text)
	if loc == nil {
		return nil, errors.New("汽水音乐分享页没有公开的路由数据")
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(text[loc[1]:])))
	decoder.UseNumber()
	var root map[string]any
	if err := decoder.Decode(&root); err != nil {
		return nil, fmt.Errorf("解析汽水音乐分享页数据：%w", err)
	}
	return root, nil
}

func objectAt(value any, key string) map[string]any {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	child, _ := object[key].(map[string]any)
	return child
}

func findObject(value any, key string) map[string]any {
	switch node := value.(type) {
	case map[string]any:
		if child, ok := node[key].(map[string]any); ok {
			return child
		}
		for _, child := range node {
			if found := findObject(child, key); found != nil {
				return found
			}
		}
	case []any:
		for _, child := range node {
			if found := findObject(child, key); found != nil {
				return found
			}
		}
	}
	return nil
}

func stringValue(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return string(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func boolValue(value any) bool {
	v, _ := value.(bool)
	return v
}

func parseDuration(value any) time.Duration {
	raw := strings.TrimSpace(stringValue(value))
	if raw == "" {
		return 0
	}
	number, err := strconv.ParseFloat(raw, 64)
	if err != nil || number <= 0 {
		return 0
	}
	if number > 10000 {
		return time.Duration(number * float64(time.Millisecond))
	}
	return time.Duration(number * float64(time.Second))
}

func artistNames(value any) string {
	items, _ := value.([]any)
	names := make([]string, 0, len(items))
	for _, item := range items {
		if artist, ok := item.(map[string]any); ok {
			if name := strings.TrimSpace(stringValue(artist["name"])); name != "" {
				names = append(names, name)
			}
		}
	}
	return strings.Join(names, ", ")
}

func coverURL(image map[string]any) string {
	urls, _ := image["urls"].([]any)
	base := ""
	if len(urls) > 0 {
		base = stringValue(urls[0])
	}
	if base == "" {
		return ""
	}
	uri := strings.TrimSpace(stringValue(image["uri"]))
	if uri == "" {
		return base
	}
	prefix := stringValue(image["template_prefix"])
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(uri, "/") + "~" + prefix + "-crop-center:720:720.jpg"
}

func makeLRC(value any) string {
	sentences, _ := value.([]any)
	var out strings.Builder
	for _, item := range sentences {
		sentence, ok := item.(map[string]any)
		if !ok {
			continue
		}
		start := parseMillis(sentence["startMs"])
		if start < 0 {
			continue
		}
		words, _ := sentence["words"].([]any)
		var line strings.Builder
		for _, word := range words {
			if wordObject, ok := word.(map[string]any); ok {
				line.WriteString(stringValue(wordObject["text"]))
			}
		}
		text := strings.TrimSpace(line.String())
		if text == "" {
			continue
		}
		minutes := start / 60000
		seconds := start % 60000
		fmt.Fprintf(&out, "[%02d:%02d.%03d]%s\n", minutes, seconds/1000, seconds%1000, text)
	}
	return out.String()
}

func parseMillis(value any) int64 {
	n, err := strconv.ParseInt(stringValue(value), 10, 64)
	if err != nil || n < 0 {
		return -1
	}
	return n
}

func clean(value string) string {
	value = strings.ToValidUTF8(value, "\uFFFD")
	return strings.ReplaceAll(value, "\x00", "")
}

func (c *Client) TrackMeta(ctx context.Context, id string) (track.Meta, error) {
	page, err := c.fetchTrack(ctx, id)
	return page.meta, err
}

func (c *Client) PlayURL(ctx context.Context, id string) (string, error) {
	page, err := c.fetchTrack(ctx, id)
	if err != nil {
		return "", err
	}
	if err := playable(page); err != nil {
		return "", err
	}
	u, err := url.Parse(page.audioURL)
	if err != nil || !allowedAudioURL(u) {
		return "", &port.RejectedError{Err: errors.New("汽水音乐音频地址不在允许的 HTTPS 域名范围内")}
	}
	return page.audioURL, nil
}

func playable(page pageData) error {
	if page.vipOnly || page.audioURL == "" {
		return &port.RejectedError{Err: errors.New("汽水音乐没有提供当前账号可播放的完整音频")}
	}
	if page.streamDuration <= 0 { return &port.RejectedError{Err: errors.New("汽水音乐未提供可验证的完整音频时长，已阻止可能的试听片段")} }
	if page.fullDuration > 0 && page.streamDuration+2*time.Second < page.fullDuration {
		return &port.RejectedError{Err: errors.New("汽水音乐仅向未登录访问者提供试听片段，不能当作完整歌曲加入播放")}
	}
	return nil
}

func (c *Client) Resolve(ctx context.Context, id string) (port.Resolved, error) {
	page, err := c.fetchTrack(ctx, id)
	if err != nil {
		return port.Resolved{}, err
	}
	if err := playable(page); err != nil {
		return port.Resolved{}, err
	}
	audio, err := c.downloadAudio(ctx, page.audioURL)
	if err != nil {
		return port.Resolved{}, err
	}
	return port.Resolved{Meta: page.meta, Lyric: page.lyric, Audio: audio}, nil
}

func (c *Client) downloadAudio(ctx context.Context, raw string) (io.ReadCloser, error) {
	u, err := url.Parse(raw)
	if err != nil || !allowedAudioURL(u) {
		return nil, errors.New("汽水音乐没有返回有效且受信任的 HTTPS 音频地址")
	}
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		cancel()
		return nil, errors.New("汽水音乐音频地址无效")
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://music.douyin.com/")
	resp, err := c.download.Do(req)
	if err != nil {
		cancel()
		return nil, safeDownloadError(err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("下载汽水音乐音频：HTTP %d", resp.StatusCode)
	}
	return &audio{ReadCloser: resp.Body, cancel: cancel}, nil
}

func allowedAudioURL(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, suffix := range []string{"douyin.com", "bytecdntp.com", "bytecdn.cn", "byteoversea.com", "bytedance.net", "bytedance.com", "pstatp.com", "byteimg.com", "muscdn.com"} {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

type audio struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (a *audio) Close() error {
	err := a.ReadCloser.Close()
	a.cancel()
	return err
}

func safeDownloadError(err error) error {
	var requestErr *url.Error
	if errors.As(err, &requestErr) {
		host := ""
		if parsed, parseErr := url.Parse(requestErr.URL); parseErr == nil {
			host = parsed.Host
		}
		if host != "" {
			return fmt.Errorf("下载汽水音乐时请求 %s 失败：%w", host, requestErr.Err)
		}
		return fmt.Errorf("下载汽水音乐时网络请求失败：%w", requestErr.Err)
	}
	return fmt.Errorf("下载汽水音乐时网络请求失败：%w", err)
}
