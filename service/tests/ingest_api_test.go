package tests

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/singhZhang/blog-0001/service/internal/api"
	"github.com/singhZhang/blog-0001/service/internal/article"
	"github.com/singhZhang/blog-0001/service/internal/category"
	"github.com/singhZhang/blog-0001/service/internal/ingest"
)

type stubFetcher struct {
	page ingest.Page
	err  error
	got  string
}

func (s *stubFetcher) Fetch(ctx context.Context, rawURL string) (ingest.Page, error) {
	s.got = rawURL
	if s.err != nil {
		return ingest.Page{}, s.err
	}
	return s.page, nil
}

func ingestHTML() string {
	return `<html><body><article><h1>采集来的文章</h1><p>这是一段足够形成摘要的正文内容，用来确认服务会把网页写成博客文章。</p></article></body></html>`
}

func TestIngestRequiresAdmin(t *testing.T) {
	store := &stubStore{}
	h := api.New(store, &stubCategories{rows: []category.Category{{Name: "Golang", Description: "Go"}}}, "secret", discardLogger()).Handler(nil)

	res, body := doJSON(t, h, http.MethodPost, "/api/admin/ingest", `{"url":"https://example.com/a"}`, nil)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d, 期望 401, 响应: %s", res.StatusCode, body)
	}
	if store.created.Title != "" {
		t.Fatal("未授权请求不应写入文章")
	}
}

func TestIngestCreatesArticle(t *testing.T) {
	store := &stubStore{}
	fetcher := &stubFetcher{page: ingest.Page{URL: "https://example.com/go", HTML: ingestHTML()}}
	svc := api.New(store, &stubCategories{rows: []category.Category{{Name: "Golang", Description: "Go"}}}, "secret", discardLogger())
	svc.SetPageFetcher(fetcher)
	h := svc.Handler(nil)

	res, body := doJSON(t, h, http.MethodPost, "/api/admin/ingest", `{"url":"https://example.com/go","category":"Golang"}`, map[string]string{
		"Authorization": "Bearer secret",
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("状态码 = %d, 期望 201, 响应: %s", res.StatusCode, body)
	}
	if fetcher.got != "https://example.com/go" {
		t.Fatalf("采集 URL = %q", fetcher.got)
	}

	var created article.Article
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatalf("解析创建结果: %v", err)
	}
	if created.Title != "采集来的文章" {
		t.Fatalf("Title = %q", created.Title)
	}
	if created.Category != "Golang" {
		t.Fatalf("Category = %q", created.Category)
	}
	if created.Slug == "" || created.Content == "" {
		t.Fatalf("应返回 slug 与正文: %+v", created)
	}
	if store.created.Title != "采集来的文章" {
		t.Fatalf("存储写入不符: %+v", store.created)
	}
}

func TestIngestUsesFirstCategoryWhenOmitted(t *testing.T) {
	store := &stubStore{}
	fetcher := &stubFetcher{page: ingest.Page{URL: "https://example.com/go", HTML: ingestHTML()}}
	svc := api.New(store, &stubCategories{rows: []category.Category{
		{Name: "AI", Description: "模型"},
		{Name: "Golang", Description: "Go"},
	}}, "secret", discardLogger())
	svc.SetPageFetcher(fetcher)

	res, body := doJSON(t, svc.Handler(nil), http.MethodPost, "/api/admin/ingest", `{"url":"https://example.com/go"}`, map[string]string{
		"Authorization": "Bearer secret",
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("状态码 = %d, 期望 201, 响应: %s", res.StatusCode, body)
	}
	if store.created.Category != "AI" {
		t.Fatalf("未指定分类时应使用列表第一项, 实际 %q", store.created.Category)
	}
}

func TestIngestRejectsInvalidURL(t *testing.T) {
	svc := api.New(&stubStore{}, &stubCategories{rows: []category.Category{{Name: "Golang", Description: "Go"}}}, "secret", discardLogger())
	svc.SetPageFetcher(&stubFetcher{page: ingest.Page{HTML: ingestHTML()}})

	res, body := doJSON(t, svc.Handler(nil), http.MethodPost, "/api/admin/ingest", `{"url":"javascript:alert(1)"}`, map[string]string{
		"Authorization": "Bearer secret",
	})
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 400, 响应: %s", res.StatusCode, body)
	}
	if code := errorCode(t, body); code != "invalid_url" {
		t.Fatalf("错误码 = %q, 期望 invalid_url", code)
	}
}

func TestIngestUsesSubmittedHTMLWithoutFetch(t *testing.T) {
	store := &stubStore{}
	fetcher := &stubFetcher{err: errors.New("should not fetch")}
	svc := api.New(store, &stubCategories{rows: []category.Category{{Name: "Agent", Description: "Agent"}}}, "secret", discardLogger())
	svc.SetPageFetcher(fetcher)

	payload := `{"url":"https://juejin.cn/post/7711658681004703759","category":"Agent","html":` + jsonEscape(ingestHTML()) + `}`
	res, body := doJSON(t, svc.Handler(nil), http.MethodPost, "/api/admin/ingest", payload, map[string]string{
		"Authorization": "Bearer secret",
	})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("状态码 = %d, 期望 201, 响应: %s", res.StatusCode, body)
	}
	if fetcher.got != "" {
		t.Fatalf("提交了页面 HTML 时不应再抓取远端, 实际请求了 %q", fetcher.got)
	}
	if store.created.Title != "采集来的文章" {
		t.Fatalf("应解析提交的 HTML, 实际: %+v", store.created)
	}
}

func jsonEscape(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func TestIngestFetchError(t *testing.T) {
	svc := api.New(&stubStore{}, &stubCategories{rows: []category.Category{{Name: "Golang", Description: "Go"}}}, "secret", discardLogger())
	svc.SetPageFetcher(&stubFetcher{err: errors.New("dial timeout")})

	res, body := doJSON(t, svc.Handler(nil), http.MethodPost, "/api/admin/ingest", `{"url":"https://example.com/go"}`, map[string]string{
		"Authorization": "Bearer secret",
	})
	if res.StatusCode != http.StatusBadGateway {
		t.Fatalf("状态码 = %d, 期望 502, 响应: %s", res.StatusCode, body)
	}
	if !strings.Contains(body, "fetch_failed") {
		t.Fatalf("响应应包含 fetch_failed: %s", body)
	}
}
