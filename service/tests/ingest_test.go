package tests

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/singhZhang/blog-0001/service/internal/ingest"
)

func TestValidateURL(t *testing.T) {
	t.Run("接受 https 地址", func(t *testing.T) {
		got, err := ingest.ValidateURL(" https://example.com/posts/go ")
		if err != nil {
			t.Fatalf("ValidateURL 返回错误: %v", err)
		}
		if got.String() != "https://example.com/posts/go" {
			t.Fatalf("规范化结果 = %q", got.String())
		}
	})

	for _, raw := range []string{
		"",
		"example.com/a",
		"ftp://example.com/a",
		"javascript:alert(1)",
		"file:///etc/passwd",
		"http://localhost/admin",
		"http://127.0.0.1/",
		"http://192.168.1.8/secret",
		"http://10.0.0.2/",
		"http://[::1]/",
		"http://169.254.169.254/latest/meta-data",
	} {
		t.Run("拒绝 "+raw, func(t *testing.T) {
			if _, err := ingest.ValidateURL(raw); err == nil {
				t.Fatalf("ValidateURL(%q) 应失败", raw)
			}
		})
	}
}

func TestIsPublicIP(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		{"8.8.8.8", true},
		{"1.1.1.1", true},
		{"127.0.0.1", false},
		{"10.1.2.3", false},
		{"192.168.0.9", false},
		{"172.16.5.1", false},
		{"169.254.169.254", false},
		{"0.0.0.0", false},
		{"::1", false},
	}
	for _, tc := range cases {
		if got := ingest.IsPublicIP(net.ParseIP(tc.ip)); got != tc.want {
			t.Fatalf("IsPublicIP(%s) = %v, 期望 %v", tc.ip, got, tc.want)
		}
	}
}

func TestParsePageExtractsTitleAndMarkdown(t *testing.T) {
	html := `<!doctype html>
<html>
<head>
  <title>页面标题会被正文标题覆盖</title>
  <meta property="og:title" content="OG 标题">
  <style>body{color:red}</style>
  <script>alert(1)</script>
</head>
<body>
  <nav>导航不应进入正文</nav>
  <article>
    <h1>理解 Go 的接口</h1>
    <p>接口是一组方法签名。</p>
    <p>详见 <a href="https://go.dev/ref">官方文档</a>。</p>
    <pre><code>type Reader interface { Read() }</code></pre>
    <ul><li>隐式实现</li><li>小接口更好</li></ul>
  </article>
  <footer>页脚不应进入正文</footer>
</body>
</html>`

	got, err := ingest.ParsePage(ingest.Page{URL: "https://example.com/go-interface", HTML: html})
	if err != nil {
		t.Fatalf("ParsePage 返回错误: %v", err)
	}
	if got.Title != "理解 Go 的接口" {
		t.Fatalf("Title = %q, 期望使用正文 h1", got.Title)
	}
	if !strings.Contains(got.Content, "接口是一组方法签名。") {
		t.Fatalf("正文缺少段落: %q", got.Content)
	}
	if !strings.Contains(got.Content, "[官方文档](https://go.dev/ref)") {
		t.Fatalf("正文缺少链接转换: %q", got.Content)
	}
	if !strings.Contains(got.Content, "```") || !strings.Contains(got.Content, "type Reader interface") {
		t.Fatalf("正文缺少代码块: %q", got.Content)
	}
	if !strings.Contains(got.Content, "- 隐式实现") {
		t.Fatalf("正文缺少列表: %q", got.Content)
	}
	if strings.Contains(got.Content, "导航不应进入正文") || strings.Contains(got.Content, "页脚不应进入正文") {
		t.Fatalf("正文不应包含导航或页脚: %q", got.Content)
	}
	if !strings.Contains(got.Content, "https://example.com/go-interface") {
		t.Fatalf("正文应保留原文链接: %q", got.Content)
	}
}

func TestParsePageRejectsEmptyContent(t *testing.T) {
	_, err := ingest.ParsePage(ingest.Page{
		URL:  "https://example.com/empty",
		HTML: `<html><body><script>void 0</script></body></html>`,
	})
	if err == nil {
		t.Fatal("空页面应解析失败")
	}
}

func TestSlugFromURL(t *testing.T) {
	slug := ingest.SlugFromURL("https://example.com/posts/go")
	if slug == "" {
		t.Fatal("slug 不能为空")
	}
	if slug != ingest.SlugFromURL("https://example.com/posts/go") {
		t.Fatal("同一 URL 应得到稳定 slug")
	}
	if slug == ingest.SlugFromURL("https://example.com/posts/other") {
		t.Fatal("不同 URL 应得到不同 slug")
	}
	for _, r := range slug {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			t.Fatalf("slug %q 含非法字符", slug)
		}
	}
}

func TestHTTPFetcherReadsHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body><article><h1>本地页</h1><p>可读正文。</p></article></body></html>`))
	}))
	defer server.Close()

	fetcher := ingest.NewHTTPFetcher(ingest.FetcherOptions{AllowPrivate: true})
	page, err := fetcher.Fetch(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("Fetch 返回错误: %v", err)
	}
	if !strings.Contains(page.HTML, "可读正文") {
		t.Fatalf("HTML = %q", page.HTML)
	}
}

func TestHTTPFetcherBlocksPrivateAddress(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><body>内网</body></html>`))
	}))
	defer server.Close()

	fetcher := ingest.NewHTTPFetcher(ingest.FetcherOptions{})
	if _, err := fetcher.Fetch(context.Background(), server.URL); err == nil {
		t.Fatal("默认采集器应拒绝内网地址")
	}
}
