package ingest

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

const (
	maxPageBytes = 2 << 20
	fetchTimeout = 20 * time.Second
	maxRedirects = 5
)

// FetcherOptions 控制采集器的网络策略。生产环境保持 AllowPrivate 为 false。
type FetcherOptions struct {
	AllowPrivate bool
}

// HTTPFetcher 用带 SSRF 防护的 HTTP 客户端下载页面。
type HTTPFetcher struct {
	client       *http.Client
	allowPrivate bool
}

// NewHTTPFetcher 创建采集器。AllowPrivate 仅用于测试本地页面。
func NewHTTPFetcher(opts FetcherOptions) *HTTPFetcher {
	f := &HTTPFetcher{allowPrivate: opts.AllowPrivate}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return f.dial(ctx, network, addr)
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          8,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	f.client = &http.Client{
		Timeout:   fetchTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("%w: 重定向次数过多", ErrFetch)
			}
			if f.allowPrivate {
				return nil
			}
			if _, err := ValidateURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
	return f
}

// Fetch 下载页面并把正文解码成 UTF-8 HTML。
func (f *HTTPFetcher) Fetch(ctx context.Context, rawURL string) (Page, error) {
	target := strings.TrimSpace(rawURL)
	if f.allowPrivate {
		if _, err := parseHTTPURL(target); err != nil {
			return Page{}, err
		}
	} else if _, err := ValidateURL(target); err != nil {
		return Page{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return Page{}, fmt.Errorf("%w: %s", ErrFetch, err)
	}
	req.Header.Set("User-Agent", "blog-0001-ingest/1.0")
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.1")

	res, err := f.client.Do(req)
	if err != nil {
		return Page{}, fmt.Errorf("%w: %s", ErrFetch, err)
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return Page{}, fmt.Errorf("%w: 页面返回 %d", ErrFetch, res.StatusCode)
	}

	limited := io.LimitReader(res.Body, maxPageBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return Page{}, fmt.Errorf("%w: 读取页面失败", ErrFetch)
	}
	if len(raw) > maxPageBytes {
		return Page{}, fmt.Errorf("%w: 页面超过 2 MiB", ErrFetch)
	}

	contentType := res.Header.Get("Content-Type")
	if contentType != "" && !isHTMLContentType(contentType) {
		return Page{}, fmt.Errorf("%w: 目标不是 HTML 页面", ErrFetch)
	}

	utf8Body, err := decodeHTML(raw, contentType)
	if err != nil {
		return Page{}, fmt.Errorf("%w: 无法解码页面编码", ErrFetch)
	}

	finalURL := target
	if res.Request != nil && res.Request.URL != nil {
		finalURL = res.Request.URL.String()
	}
	return Page{URL: finalURL, HTML: utf8Body, ContentType: contentType}, nil
}

func (f *HTTPFetcher) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if f.allowPrivate {
		dialer := net.Dialer{Timeout: 10 * time.Second}
		return dialer.DialContext(ctx, network, addr)
	}

	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("%w: 无法解析主机", ErrBlocked)
	}
	var public net.IP
	for _, item := range ips {
		if !IsPublicIP(item.IP) {
			return nil, fmt.Errorf("%w: 目标解析到内网地址", ErrBlocked)
		}
		if public == nil {
			public = item.IP
		}
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	return dialer.DialContext(ctx, network, net.JoinHostPort(public.String(), port))
}

func parseHTTPURL(raw string) (string, error) {
	if _, err := ValidateURL(raw); err == nil {
		return raw, nil
	}
	// 测试采集器允许本机地址，但仍拒绝非 http(s) 协议。
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw, nil
	}
	return "", fmt.Errorf("%w: 只支持 http 或 https", ErrInvalidURL)
}

func isHTMLContentType(value string) bool {
	value = strings.ToLower(value)
	return strings.Contains(value, "text/html") || strings.Contains(value, "application/xhtml") || strings.Contains(value, "text/plain")
}

func decodeHTML(raw []byte, contentType string) (string, error) {
	reader, err := charset.NewReader(strings.NewReader(string(raw)), contentType)
	if err != nil {
		return string(raw), nil
	}
	decoded, err := io.ReadAll(reader)
	if err != nil {
		return "", err
	}
	return string(decoded), nil
}
