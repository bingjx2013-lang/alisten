package kugou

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
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/golang-lru/v2/expirable"
)

const (
	requestTimeout = 30 * time.Second
	downloadTimeout = 10 * time.Minute
	bodyLimit = 8 << 20
	cacheSize = 512
	cacheTTL = 20 * time.Minute
	userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"
)

type Client struct {
	cacheMu sync.Mutex
	api *http.Client
	download *http.Client
	cache *expirable.LRU[string, any]
	observe func(source, op string, elapsed time.Duration, err error)
	logger *slog.Logger
}

func New(upstream *http.Client, observe func(source, op string, elapsed time.Duration, err error), logger *slog.Logger) *Client {
	api := *upstream
	api.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !allowedAudioURL(req.URL) {
			return errors.New("酷狗接口重定向目标不在允许的域名范围内")
		}
		return nil
	}
	download := *upstream
	download.Timeout = downloadTimeout
	download.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if !allowedAudioURL(req.URL) {
			return errors.New("酷狗音频跳转目标不在允许的域名范围内")
		}
		return nil
	}
	return &Client{
		api: &api,
		download: &download,
		cache: expirable.NewLRU[string, any](cacheSize, nil, cacheTTL),
		observe: observe,
		logger: logger,
	}
}

func cached[T any](c *Client, key string, fetch func() (T, error)) (T, error) {
	c.cacheMu.Lock()
	value, ok := c.cache.Get(key)
	c.cacheMu.Unlock()
	if ok {
		return value.(T), nil
	}
	fetched, err := fetch()
	if err == nil {
		c.cacheMu.Lock()
		c.cache.Add(key, fetched)
		c.cacheMu.Unlock()
	}
	return fetched, err
}

func (c *Client) get(ctx context.Context, op, endpoint string, query url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	target := endpoint
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return errors.New("酷狗请求地址无效")
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://www.kugou.com/")
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	start := time.Now()
	resp, err := c.api.Do(req)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			err = fmt.Errorf("酷狗接口返回 HTTP %d", resp.StatusCode)
		} else {
			var raw []byte
			raw, err = io.ReadAll(io.LimitReader(resp.Body, bodyLimit+1))
			if err == nil && len(raw) > bodyLimit {
				err = errors.New("酷狗响应超过大小上限")
			}
			if err == nil {
				raw = unwrapJSONP(raw)
				err = json.NewDecoder(bytes.NewReader(raw)).Decode(out)
			}
		}
	} else {
		err = fmt.Errorf("请求 %s：%w", req.URL.Host, err)
	}
	if c.observe != nil {
		c.observe("kugou", op, time.Since(start), err)
	}
	return err
}

func unwrapJSONP(raw []byte) []byte {
	text := strings.TrimSpace(string(raw))
	text = strings.TrimPrefix(text, "<!--KG_TAG_RES_START-->")
	text = strings.TrimSuffix(text, "<!--KG_TAG_RES_END-->")
	text = strings.TrimSpace(text)
	if i := strings.IndexByte(text, '('); i >= 0 {
		if j := strings.LastIndex(text, ")"); j > i {
			text = text[i+1:j]
		}
	}
	return []byte(strings.TrimSpace(text))
}

func (c *Client) downloadAudio(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !allowedAudioURL(u) {
		return nil, errors.New("酷狗没有返回有效的音频地址")
	}
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		cancel()
		return nil, errors.New("酷狗音频地址无效")
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://www.kugou.com/")
	resp, err := c.download.Do(req)
	if err != nil {
		cancel()
		return nil, safeDownloadError("酷狗音频", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("下载酷狗音频：HTTP %d", resp.StatusCode)
	}
	return &audio{ReadCloser: resp.Body, cancel: cancel}, nil
}

func allowedAudioURL(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port != "" && port != "443" { return false }
	return host == "kugou.com" || strings.HasSuffix(host, ".kugou.com")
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

func safeDownloadError(label string, err error) error {
	var requestErr *url.Error
	if errors.As(err, &requestErr) {
		host := ""
		if parsed, parseErr := url.Parse(requestErr.URL); parseErr == nil {
			host = parsed.Host
		}
		if host != "" {
			return fmt.Errorf("下载%s时请求 %s 失败：%w", label, host, requestErr.Err)
		}
		return fmt.Errorf("下载%s时网络请求失败：%w", label, requestErr.Err)
	}
	return fmt.Errorf("下载%s时网络请求失败：%w", label, err)
}
