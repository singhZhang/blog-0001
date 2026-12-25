// Package ingest 从公开网页采集正文，并整理成博客文章可用的 Markdown。
package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Page 是一次采集得到的原始页面。
type Page struct {
	URL         string
	HTML        string
	ContentType string
}

// Parsed 是从页面抽出的标题与 Markdown 正文。
type Parsed struct {
	Title     string
	Content   string
	SourceURL string
}

// Fetcher 下载指定 URL 的页面内容。
type Fetcher interface {
	Fetch(ctx context.Context, rawURL string) (Page, error)
}

var (
	// ErrInvalidURL 表示地址不是可采集的公开 http(s) URL。
	ErrInvalidURL = errors.New("invalid url")
	// ErrBlocked 表示目标解析到了内网或本机地址。
	ErrBlocked = errors.New("blocked url")
	// ErrFetch 表示下载页面失败。
	ErrFetch = errors.New("fetch failed")
	// ErrEmptyContent 表示页面没有可用正文。
	ErrEmptyContent = errors.New("empty content")
)

// ValidateURL 检查并规范化用户提交的地址。只接受公开的 http/https URL。
func ValidateURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("%w: 缺少 url", ErrInvalidURL)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: 无法解析", ErrInvalidURL)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("%w: 只支持 http 或 https", ErrInvalidURL)
	}
	if parsed.Host == "" || parsed.User != nil {
		return nil, fmt.Errorf("%w: 缺少主机名", ErrInvalidURL)
	}
	host := parsed.Hostname()
	if host == "" {
		return nil, fmt.Errorf("%w: 缺少主机名", ErrInvalidURL)
	}
	lower := strings.ToLower(host)
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") || strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") {
		return nil, fmt.Errorf("%w: 不允许采集本机或内网地址", ErrInvalidURL)
	}
	if ip := net.ParseIP(host); ip != nil && !IsPublicIP(ip) {
		return nil, fmt.Errorf("%w: 不允许采集本机或内网地址", ErrInvalidURL)
	}
	parsed.Fragment = ""
	return parsed, nil
}

// IsPublicIP 判断地址是否可作为采集目标。回环、内网、链路本地和未指定地址都会被拒绝。
func IsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		// 100.64.0.0/10 是运营商级 NAT，不能当作公网页面来源。
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return false
		}
	}
	return true
}

// SlugFromURL 用 URL 生成稳定且符合博客 slug 规则的标识。
func SlugFromURL(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return "ingest-" + hex.EncodeToString(sum[:8])
}
