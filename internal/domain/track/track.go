package track

import (
	"net/url"
	"strings"
	"time"
)

type Source string

const (
	NetEase  Source = "netease"
	QQ       Source = "qq"
	Link     Source = "link"
	Bilibili Source = "bilibili"
	Kugou    Source = "kugou"
	Soda     Source = "soda"
)

type Track struct {
	Source Source
	ID     string
}

// LinkID 是链接作为曲目 ID 的写法，对象存储中的对象键也由 LinkID 得出。LinkID 只把 scheme 和主机名中的 ASCII 字母转成小写，
// 其余字节一律不变，因为片段、查询参数的顺序、端口和百分号编码都可能有意义。非 ASCII 字符不转小写，因为国际化域名的大小写映射
// 与 Unicode 的不同。link 必须是经过协议校验的链接。
func LinkID(link string) string {
	scheme, rest, _ := strings.Cut(link, "://")
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	return asciiLower(scheme) + "://" + asciiLower(rest[:end]) + rest[end:]
}

func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

func NetEasePageURL(id string) string {
	return "https://music.163.com/#/song?id=" + url.QueryEscape(id)
}

func QQPageURL(id string) string {
	return "https://y.qq.com/n/ryqq/songDetail/" + url.PathEscape(id)
}

func KugouPageURL(hash string) string {
	return "https://www.kugou.com/song/#hash=" + url.QueryEscape(hash)
}

func SodaPageURL(id string) string {
	return "https://music.douyin.com/qishui/share/track?track_id=" + url.QueryEscape(id)
}

// SodaTrackIDFromURL 只接受汽水音乐公开歌曲分享页，不把任意 douyin.com 链接冒充成汽水歌曲。
// SodaShareURL 识别汽水歌曲落地页及 qishui.douyin.com 的分享短链。
func SodaShareURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" { return false }
	host := strings.ToLower(u.Hostname())
	if host != "music.douyin.com" && host != "qishui.douyin.com" { return false }
	if id, ok := SodaTrackIDFromURL(raw); ok && id != "" { return true }
	if host == "qishui.douyin.com" {
		path := strings.TrimSuffix(u.Path, "/")
		if strings.HasPrefix(path, "/s/") {
			token := strings.TrimPrefix(path, "/s/")
			if token != "" && !strings.Contains(token, "/") {
				for _, r := range token {
					if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
						return false
					}
				}
				return true
			}
		}
	}
	return false
}

func SodaTrackIDFromURL(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" { return "", false }
	host := strings.ToLower(u.Hostname())
	if host != "music.douyin.com" && host != "qishui.douyin.com" { return "", false }
	if u.Path != "/qishui/share/track" { return "", false }
	id := u.Query().Get("track_id")
	if id == "" { return "", false }
	for _, r := range id { if r < '0' || r > '9' { return "", false } }
	return id, true
}

type Meta struct {
	Title    string
	Artist   string
	Album    string
	CoverURL string
	// 链接曲目的封面在对象存储中。CoverKey 只存对象键，对外的地址由 serve 拼接，这样公开地址改变之后，已保存的曲目和条目仍然有效。
	CoverKey ObjectKey
	PageURL  string
	Duration time.Duration
}

// 对象键不是地址，拼上对象存储的公开地址之后才能交给浏览器。
type ObjectKey string

type Prepared struct {
	Duration time.Duration
	Gain     float64
	Lyric    string
	// 逐字歌词，YRC 语法：[行起始ms,行时长ms](字起始ms,字时长ms,0)字…，绝对毫秒，无头部标签行。可为空。
	LyricWords string
	// 翻译歌词，行级 LRC，时间戳与 Lyric/LyricWords 的行起点对应（允许毫秒级偏差）。可为空。
	LyricTrans string
}
