package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/singhZhang/blog-0001/service/internal/article"
	"github.com/singhZhang/blog-0001/service/internal/ingest"
)

type ingestRequest struct {
	URL      string `json:"url"`
	Category string `json:"category"`
	HTML     string `json:"html"`
}

// handleIngest 采集公开网页，解析正文后写成一篇博客文章。
func (a *API) handleIngest(w http.ResponseWriter, r *http.Request) {
	var input ingestRequest
	if !decodeJSON(w, r, &input) {
		return
	}

	parsedURL, err := ingest.ValidateURL(input.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_url", "请提交可公开访问的 http 或 https 地址。")
		return
	}
	page, err := a.pageForIngest(r, parsedURL.String(), input.HTML)
	if err != nil {
		if errors.Is(err, ingest.ErrInvalidURL) || errors.Is(err, ingest.ErrBlocked) {
			writeError(w, http.StatusBadRequest, "invalid_url", "请提交可公开访问的 http 或 https 地址。")
			return
		}
		a.logger.Error("采集页面失败", "url", parsedURL.String(), "error", err)
		writeError(w, http.StatusBadGateway, "fetch_failed", fetchFailedMessage(err))
		return
	}

	parsed, err := ingest.ParsePage(page)
	if err != nil {
		writeError(w, http.StatusBadRequest, "empty_content", "页面没有可写成文章的正文。")
		return
	}

	categoryName, err := a.resolveIngestCategory(r, input.Category)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_article", err.Error())
		return
	}

	slug, err := a.uniqueIngestSlug(r, parsed.SourceURL)
	if err != nil {
		a.serverError(w, r, err)
		return
	}

	created, err := a.articles.Create(r.Context(), article.Article{
		Slug:        slug,
		Title:       parsed.Title,
		PublishedAt: time.Now().Format("2006-01-02"),
		Category:    categoryName,
		Tags:        ingestTags(parsed.SourceURL),
		Content:     parsed.Content,
	})
	if err != nil {
		a.writeArticleError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (a *API) pageForIngest(r *http.Request, rawURL, html string) (ingest.Page, error) {
	html = strings.TrimSpace(html)
	if html != "" {
		return ingest.Page{URL: rawURL, HTML: html, ContentType: "text/html; charset=utf-8"}, nil
	}
	if a.fetcher == nil {
		return ingest.Page{}, fmt.Errorf("%w: 采集功能未启用", ingest.ErrFetch)
	}
	page, err := a.fetcher.Fetch(r.Context(), rawURL)
	if err != nil {
		return ingest.Page{}, err
	}
	if page.URL == "" {
		page.URL = rawURL
	}
	return page, nil
}

func fetchFailedMessage(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "页面返回 404"):
		return "目标网页返回 404，服务器打不开这篇文章。"
	case strings.Contains(msg, "页面返回 403"):
		return "目标网页拒绝了服务器访问。"
	case strings.Contains(msg, "超时") || strings.Contains(msg, "timeout"):
		return "采集超时，请稍后重试。"
	default:
		return "无法采集该网页，请稍后重试或换一个地址。"
	}
}

func (a *API) resolveIngestCategory(r *http.Request, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	rows, err := a.categories.List(r.Context())
	if err != nil {
		return "", err
	}
	if requested != "" {
		for _, row := range rows {
			if row.Name == requested {
				return requested, nil
			}
		}
		return "", fmt.Errorf("分类 %q 不存在，请先创建主题", requested)
	}
	if len(rows) == 0 {
		return "", fmt.Errorf("还没有主题，请先在后台创建分类")
	}
	return rows[0].Name, nil
}

func (a *API) uniqueIngestSlug(r *http.Request, sourceURL string) (string, error) {
	base := ingest.SlugFromURL(sourceURL)
	slug := base
	for i := 2; i < 50; i++ {
		_, err := a.articles.GetBySlug(r.Context(), slug)
		if errors.Is(err, article.ErrNotFound) {
			return slug, nil
		}
		if err != nil {
			return "", err
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return "", fmt.Errorf("无法生成唯一 slug")
}

func ingestTags(sourceURL string) []string {
	parsed, err := url.Parse(sourceURL)
	if err != nil {
		return []string{"ingest"}
	}
	host := strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
	if host == "" {
		return []string{"ingest"}
	}
	return []string{"ingest", host}
}
