package evenwebgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	maxBodyBytes         = 2 * 1024 * 1024
	maxArticleTextRunes  = 12000
	defaultListLimit     = 15
	maxListLimit         = 30
	defaultSearchLimit   = 10
	maxSearchLimit       = 20
)

// Config stores per-user connection settings for a DKST-Even-Web-Gateway instance.
type Config struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey,omitempty"`
}

// NormalizeConfig trims fields and ensures BaseURL has an http(s) scheme when non-empty.
func NormalizeConfig(cfg Config) Config {
	cfg.BaseURL = NormalizeBaseURL(cfg.BaseURL)
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	return cfg
}

// NormalizeBaseURL normalizes host:port or URL inputs to http(s)://... without trailing slash.
func NormalizeBaseURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	return strings.TrimRight(s, "/")
}

// IsConfigured reports whether the config is enabled and has a valid-looking URL.
func (c Config) IsConfigured() bool {
	return c.Enabled && NormalizeBaseURL(c.BaseURL) != ""
}

// HealthStatus represents the response from GET /api/health.
type HealthStatus struct {
	OK        bool   `json:"ok"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	SiteCount int    `json:"siteCount"`
}

type Site struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	URL          string `json:"url"`
	Kind         string `json:"kind"`
	Enabled      bool   `json:"enabled"`
	ArticleCount int    `json:"articleCount"`
	UnreadCount  int    `json:"unreadCount"`
	LastFetched  string `json:"lastFetchedAt"`
}

type ArticleSummary struct {
	ID           int64  `json:"id"`
	SiteID       int64  `json:"siteId"`
	SiteName     string `json:"siteName"`
	Title        string `json:"title"`
	AITitle      string `json:"aiTitle"`
	URL          string `json:"url"`
	Author       string `json:"author"`
	PublishedAt  string `json:"publishedAt"`
	FetchedAt    string `json:"fetchedAt"`
	Summary      string `json:"summary"`
	HasContent   bool   `json:"hasContent"`
	HasAIContent bool   `json:"hasAiContent"`
	IsRead       bool   `json:"isRead"`
}

type ArticleDetail struct {
	ID          int64  `json:"id"`
	SiteID      int64  `json:"siteId"`
	SiteName    string `json:"siteName"`
	Title       string `json:"title"`
	AITitle     string `json:"aiTitle"`
	URL         string `json:"url"`
	Author      string `json:"author"`
	PublishedAt string `json:"publishedAt"`
	FetchedAt   string `json:"fetchedAt"`
	Summary     string `json:"summary"`
	ContentText string `json:"contentText"`
	AIContent   string `json:"aiContent"`
	IsRead      bool   `json:"isRead"`
}

// Client communicates with a DKST-Even-Web-Gateway REST API server.
type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

func NewClient(cfg Config) (*Client, error) {
	norm := NormalizeConfig(cfg)
	if norm.BaseURL == "" {
		return nil, errors.New("Even Web Gateway URL is not configured")
	}
	u, err := url.Parse(norm.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, fmt.Errorf("invalid Even Web Gateway URL: %q", cfg.BaseURL)
	}
	return &Client{
		baseURL: norm.BaseURL,
		apiKey:  norm.APIKey,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}, nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, out any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request to Even Web Gateway failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return fmt.Errorf("read Even Web Gateway response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errPayload struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &errPayload) == nil && strings.TrimSpace(errPayload.Error) != "" {
			return fmt.Errorf("Even Web Gateway HTTP %d: %s", resp.StatusCode, errPayload.Error)
		}
		return fmt.Errorf("Even Web Gateway HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode Even Web Gateway JSON: %w", err)
		}
	}
	return nil
}

func (c *Client) Health(ctx context.Context) (HealthStatus, error) {
	var st HealthStatus
	if err := c.doJSON(ctx, http.MethodGet, "/api/health", nil, &st); err != nil {
		return HealthStatus{}, err
	}
	return st, nil
}

func (c *Client) ListSites(ctx context.Context) ([]Site, error) {
	var resp struct {
		Sites []Site `json:"sites"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/sites", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Sites, nil
}

func (c *Client) ListSiteArticles(ctx context.Context, siteID int64, limit int, offset int) (Site, []ArticleSummary, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	path := fmt.Sprintf("/api/sites/%d/articles", siteID)
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var resp struct {
		Site     Site             `json:"site"`
		Articles []ArticleSummary `json:"articles"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return Site{}, nil, err
	}
	return resp.Site, resp.Articles, nil
}

func (c *Client) ListAggregatedArticles(ctx context.Context, readFilter string, hours int, limit int, offset int) ([]ArticleSummary, int, error) {
	q := url.Values{}
	if rf := strings.ToLower(strings.TrimSpace(readFilter)); rf != "" {
		q.Set("read", rf)
	}
	if hours > 0 {
		q.Set("hours", strconv.Itoa(hours))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	path := "/api/articles"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var resp struct {
		Articles []ArticleSummary `json:"articles"`
		Total    int              `json:"total"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, 0, err
	}
	return resp.Articles, resp.Total, nil
}

func (c *Client) SearchArticles(ctx context.Context, query string, siteID int64, readFilter string, limit int) ([]ArticleSummary, int, error) {
	q := url.Values{}
	q.Set("q", strings.TrimSpace(query))
	if siteID > 0 {
		q.Set("site_id", strconv.FormatInt(siteID, 10))
	}
	if rf := strings.ToLower(strings.TrimSpace(readFilter)); rf != "" {
		q.Set("read", rf)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var resp struct {
		Articles []ArticleSummary `json:"articles"`
		Total    int              `json:"total"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/articles/search?"+q.Encode(), nil, &resp); err != nil {
		return nil, 0, err
	}
	return resp.Articles, resp.Total, nil
}

func (c *Client) GetArticle(ctx context.Context, articleID int64, collectionID int64) (ArticleDetail, error) {
	path := fmt.Sprintf("/api/articles/%d", articleID)
	if collectionID > 0 {
		path += fmt.Sprintf("?collection_id=%d", collectionID)
	}
	var resp struct {
		Article ArticleDetail `json:"article"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return ArticleDetail{}, err
	}
	return resp.Article, nil
}

func (c *Client) MarkArticleRead(ctx context.Context, articleID int64, read bool) error {
	path := fmt.Sprintf("/api/articles/%d/read", articleID)
	return c.doJSON(ctx, http.MethodPost, path, map[string]bool{"read": read}, nil)
}

func (c *Client) RefreshSite(ctx context.Context, siteID int64) (Site, int, error) {
	path := fmt.Sprintf("/api/sites/%d/refresh", siteID)
	var resp struct {
		Site     Site             `json:"site"`
		Articles []ArticleSummary `json:"articles"`
	}
	if err := c.doJSON(ctx, http.MethodPost, path, nil, &resp); err != nil {
		return Site{}, 0, err
	}
	return resp.Site, len(resp.Articles), nil
}

// ConfigProvider retrieves a user's Even Web Gateway configuration.
type ConfigProvider func(userID string) (Config, bool)

// Manager implements toolruntime.EvenWebGatewayAccess using per-user configs.
type Manager struct {
	getConfig ConfigProvider
}

func NewManager(provider ConfigProvider) *Manager {
	return &Manager{getConfig: provider}
}

func (m *Manager) Allowed(userID string) bool {
	if m == nil || m.getConfig == nil {
		return false
	}
	cfg, ok := m.getConfig(userID)
	return ok && cfg.IsConfigured()
}

func (m *Manager) Execute(ctx context.Context, userID, toolName string, rawArgs json.RawMessage) (string, error) {
	if m == nil || m.getConfig == nil {
		return "", errors.New("Even Web Gateway is not configured")
	}
	cfg, ok := m.getConfig(userID)
	if !ok || !cfg.IsConfigured() {
		return "", errors.New("Even Web Gateway is disabled or URL is not configured for this account")
	}
	client, err := NewClient(cfg)
	if err != nil {
		return "", err
	}

	switch toolName {
	case "even_web_list_sites":
		sites, err := client.ListSites(ctx)
		if err != nil {
			return "", err
		}
		if len(sites) == 0 {
			return "No enabled sites or collections found in Even Web Gateway.", nil
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("Even Web Gateway sources (%d):\n", len(sites)))
		for _, s := range sites {
			kindLabel := s.Kind
			if kindLabel == "" {
				kindLabel = "site"
			}
			sb.WriteString(fmt.Sprintf("- [id=%d] %s (kind=%s, articles=%d, unread=%d)\n", s.ID, s.Name, kindLabel, s.ArticleCount, s.UnreadCount))
		}
		return strings.TrimSpace(sb.String()), nil

	case "even_web_list_articles":
		var args struct {
			SiteID     int64  `json:"site_id"`
			ReadFilter string `json:"read_filter"`
			Hours      int    `json:"hours"`
			Limit      int    `json:"limit"`
			Offset     int    `json:"offset"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		limit := clampInt(args.Limit, defaultListLimit, 1, maxListLimit)
		if args.Offset < 0 {
			args.Offset = 0
		}
		if args.SiteID > 0 {
			site, articles, err := client.ListSiteArticles(ctx, args.SiteID, limit, args.Offset)
			if err != nil {
				return "", err
			}
			header := fmt.Sprintf("Articles from %s [site_id=%d, kind=%s] (%d shown):", site.Name, site.ID, site.Kind, len(articles))
			return formatArticleSummaries(header, articles), nil
		}
		readFilter := strings.ToLower(strings.TrimSpace(args.ReadFilter))
		if readFilter == "" {
			readFilter = "unread"
		}
		articles, total, err := client.ListAggregatedArticles(ctx, readFilter, args.Hours, limit, args.Offset)
		if err != nil {
			return "", err
		}
		header := fmt.Sprintf("Even Web Gateway articles (filter=%s, shown=%d of %d):", readFilter, len(articles), total)
		return formatArticleSummaries(header, articles), nil

	case "even_web_search_articles":
		var args struct {
			Query      string `json:"query"`
			SiteID     int64  `json:"site_id"`
			ReadFilter string `json:"read_filter"`
			Limit      int    `json:"limit"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "", err
		}
		args.Query = strings.TrimSpace(args.Query)
		if args.Query == "" {
			return "", errors.New("query is required")
		}
		limit := clampInt(args.Limit, defaultSearchLimit, 1, maxSearchLimit)
		articles, total, err := client.SearchArticles(ctx, args.Query, args.SiteID, args.ReadFilter, limit)
		if err != nil {
			return "", err
		}
		header := fmt.Sprintf("Search results for %q (shown=%d of %d):", args.Query, len(articles), total)
		return formatArticleSummaries(header, articles), nil

	case "even_web_get_article":
		var args struct {
			ArticleID    int64 `json:"article_id"`
			CollectionID int64 `json:"collection_id"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "", err
		}
		if args.ArticleID <= 0 {
			return "", errors.New("article_id must be a positive integer")
		}
		art, err := client.GetArticle(ctx, args.ArticleID, args.CollectionID)
		if err != nil {
			return "", err
		}
		return formatArticleDetail(art), nil

	case "even_web_mark_read":
		var args struct {
			ArticleID int64 `json:"article_id"`
			Read      *bool `json:"read"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "", err
		}
		if args.ArticleID <= 0 {
			return "", errors.New("article_id must be a positive integer")
		}
		readVal := true
		if args.Read != nil {
			readVal = *args.Read
		}
		if err := client.MarkArticleRead(ctx, args.ArticleID, readVal); err != nil {
			return "", err
		}
		if readVal {
			return fmt.Sprintf("Marked article [article_id=%d] as read.", args.ArticleID), nil
		}
		return fmt.Sprintf("Marked article [article_id=%d] as unread.", args.ArticleID), nil

	case "even_web_refresh_site":
		var args struct {
			SiteID int64 `json:"site_id"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "", err
		}
		if args.SiteID <= 0 {
			return "", errors.New("site_id must be a positive integer")
		}
		site, count, err := client.RefreshSite(ctx, args.SiteID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Refreshed %s [site_id=%d]: %d articles available (%d unread).", site.Name, site.ID, count, site.UnreadCount), nil

	default:
		return "", fmt.Errorf("unknown Even Web Gateway tool: %s", toolName)
	}
}

func formatArticleSummaries(header string, articles []ArticleSummary) string {
	if len(articles) == 0 {
		return header + "\n(no matching articles)"
	}
	var sb strings.Builder
	sb.WriteString(header + "\n")
	for i, a := range articles {
		title := strings.TrimSpace(a.Title)
		if strings.TrimSpace(a.AITitle) != "" && strings.TrimSpace(a.AITitle) != title {
			title = fmt.Sprintf("%s (original: %s)", strings.TrimSpace(a.AITitle), title)
		}
		status := "unread"
		if a.IsRead {
			status = "read"
		}
		meta := []string{fmt.Sprintf("article_id=%d", a.ID)}
		if a.SiteName != "" {
			meta = append(meta, a.SiteName)
		}
		meta = append(meta, status)
		if ts := strings.TrimSpace(a.FetchedAt); ts != "" {
			meta = append(meta, "fetched="+ts)
		} else if ts := strings.TrimSpace(a.PublishedAt); ts != "" {
			meta = append(meta, ts)
		}
		sb.WriteString(fmt.Sprintf("%d. %s [%s]\n", i+1, title, strings.Join(meta, " | ")))
		if summary := truncateRunes(strings.TrimSpace(a.Summary), 180); summary != "" {
			sb.WriteString("   " + summary + "\n")
		}
	}
	return strings.TrimSpace(sb.String())
}

func formatArticleDetail(a ArticleDetail) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Article [article_id=%d]\n", a.ID))
	sb.WriteString(fmt.Sprintf("Title: %s\n", a.Title))
	if strings.TrimSpace(a.AITitle) != "" && strings.TrimSpace(a.AITitle) != strings.TrimSpace(a.Title) {
		sb.WriteString(fmt.Sprintf("AI Title: %s\n", strings.TrimSpace(a.AITitle)))
	}
	if a.SiteName != "" {
		sb.WriteString(fmt.Sprintf("Site: %s (site_id=%d)\n", a.SiteName, a.SiteID))
	}
	if a.URL != "" {
		sb.WriteString(fmt.Sprintf("URL: %s\n", a.URL))
	}
	if a.PublishedAt != "" {
		sb.WriteString(fmt.Sprintf("Published: %s\n", a.PublishedAt))
	}
	if a.FetchedAt != "" {
		sb.WriteString(fmt.Sprintf("Fetched: %s\n", a.FetchedAt))
	}
	sb.WriteString(fmt.Sprintf("Read: %v\n", a.IsRead))
	if strings.TrimSpace(a.AIContent) != "" {
		sb.WriteString("\n--- AI Processed Content ---\n")
		sb.WriteString(truncateRunes(strings.TrimSpace(a.AIContent), maxArticleTextRunes))
		sb.WriteString("\n")
	}
	body := strings.TrimSpace(a.ContentText)
	if body == "" {
		body = strings.TrimSpace(a.Summary)
	}
	if body != "" {
		sb.WriteString("\n--- Content ---\n")
		sb.WriteString(truncateRunes(body, maxArticleTextRunes))
	}
	return strings.TrimSpace(sb.String())
}

func clampInt(v, fallback, minVal, maxVal int) int {
	if v <= 0 {
		return fallback
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func truncateRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "\n...(truncated)"
}
