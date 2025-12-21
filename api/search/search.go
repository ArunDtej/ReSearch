package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	QUICKWIT_URL string
	QW_INDEX     string
	httpClient   = &http.Client{
		Timeout: 15 * time.Second,
	}
)

func Init(quickwitURL, qwIndex string) {
	QUICKWIT_URL = quickwitURL
	QW_INDEX = qwIndex
}

type SearchRequest struct {
	Query         string          `json:"query"`
	StartTime     *int64          `json:"start_timestamp,omitempty"`
	EndTime       *int64          `json:"end_timestamp,omitempty"`
	StartOffset   *int            `json:"start_offset,omitempty"`
	MaxHits       *int            `json:"max_hits,omitempty"`
	SearchField   string          `json:"search_field,omitempty"`
	SnippetFields string          `json:"snippet_fields,omitempty"`
	SortBy        string          `json:"sort_by,omitempty"`
	Format        string          `json:"format,omitempty"`
	Aggs          json.RawMessage `json:"aggs,omitempty"` // leave raw — pass through
}

func QuickwitSearch(ctx context.Context, req SearchRequest) ([]byte, int, error) {
	// If aggs present or client called via POST, use POST payload (JSON) to Quickwit
	usePost := false
	var postBody []byte

	// Check if we need to use POST (if aggs are present)
	if len(req.Aggs) > 0 {
		usePost = true
		var err error
		postBody, err = json.Marshal(req)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to marshal request: %w", err)
		}
	}

	// build GET query params if not POST
	if !usePost {
		params := url.Values{}
		params.Set("query", req.Query)
		if req.StartTime != nil {
			params.Set("start_timestamp", strconv.FormatInt(*req.StartTime, 10))
		}
		if req.EndTime != nil {
			params.Set("end_timestamp", strconv.FormatInt(*req.EndTime, 10))
		}
		if req.StartOffset != nil {
			params.Set("start_offset", strconv.Itoa(*req.StartOffset))
		}
		if req.MaxHits != nil {
			params.Set("max_hits", strconv.Itoa(*req.MaxHits))
		}
		if req.SearchField != "" {
			params.Set("search_field", req.SearchField)
		}
		if req.SnippetFields != "" {
			params.Set("snippet_fields", req.SnippetFields)
		}
		if req.SortBy != "" {
			params.Set("sort_by", req.SortBy)
		}
		if req.Format != "" {
			params.Set("format", req.Format)
		}
		urlStr := fmt.Sprintf("%s/api/v1/%s/search?%s", QUICKWIT_URL, QW_INDEX, params.Encode())
		return httpGetBody(ctx, urlStr)
	}

	// POST version
	urlStr := fmt.Sprintf("%s/api/v1/%s/search", QUICKWIT_URL, QW_INDEX)
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, "POST", urlStr, bytes.NewReader(postBody))
	if err != nil {
		return nil, 0, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return body, resp.StatusCode, nil
}

type Hit struct {
	DocID      string                 `json:"doc_id,omitempty"`
	Url        string                 `json:"url,omitempty"`
	Source     map[string]interface{} `json:"_source,omitempty"`
	Score      float64                `json:"_score,omitempty"`
	Additional map[string]interface{} `json:"additional,omitempty"`
}

func ParseQuickWitHits(body []byte) (int, []Hit, int) {
	var raw map[string]interface{}
	if err := json.Unmarshal(body, &raw); err != nil {
		return 0, nil, 0
	}

	numHits := 0
	if v, ok := raw["num_hits"].(float64); ok {
		numHits = int(v)
	}

	took := 0
	if v, ok := raw["took"].(float64); ok {
		took = int(v)
	}

	var hitsArr []interface{}
	if arr, ok := raw["hits"].([]interface{}); ok {
		hitsArr = arr
	} else if inner, ok := raw["hits"].(map[string]interface{}); ok {
		if arr, ok := inner["hits"].([]interface{}); ok {
			hitsArr = arr
			if v, ok := inner["num_hits"].(float64); ok {
				numHits = int(v)
			}
		}
	}

	results := []Hit{}
	for _, item := range hitsArr {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}

		h := Hit{
			Source:     map[string]interface{}{},
			Additional: map[string]interface{}{},
		}

		if v, ok := m["doc_id"].(string); ok {
			h.DocID = v
		}
		if v, ok := m["_score"].(float64); ok {
			h.Score = v
		}
		if v, ok := m["url"].(string); ok {
			h.Url = v
		}

		// If _source exists, use it. Otherwise, use the whole hit map as the source.
		if s, ok := m["_source"].(map[string]interface{}); ok {
			h.Source = s
		} else {
			h.Source = m
		}

		for k, v := range m {
			if k != "_source" && k != "_score" && k != "doc_id" && k != "url" {
				h.Additional[k] = v
			}
		}

		results = append(results, h)
	}

	return numHits, results, took
}

func titleFromURL(u string) string {
	parsed, err := url.Parse(u)
	if err != nil {
		return u
	}
	// Use the path, trim extension, replace separators
	p := strings.TrimSuffix(path.Base(parsed.Path), path.Ext(path.Base(parsed.Path)))
	p = strings.ReplaceAll(p, "-", " ")
	p = strings.ReplaceAll(p, "_", " ")
	// Capitalize words
	words := strings.Fields(p)
	for i, word := range words {
		if len(word) > 0 {
			runes := []rune(word)
			runes[0] = unicode.ToUpper(runes[0])
			words[i] = string(runes)
		}
	}
	title := strings.Join(words, " ")
	if title == "" {
		return parsed.Host
	}
	return title
}

func EnrichHitsWithDetails(ctx context.Context, hits []Hit) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(hits))

	for _, h := range hits {
		// Start with the source document, which contains all the fields
		templateHit := h.Source

		// Ensure "url" is present, falling back to the hit's URL
		if _, ok := templateHit["url"]; !ok {
			templateHit["url"] = h.Url
		}

		// Ensure "title" is present, generating from URL if necessary
		if title, ok := templateHit["title"].(string); !ok || title == "" {
			templateHit["title"] = titleFromURL(h.Url)
		}

		out = append(out, templateHit)
	}

	return out
}

func httpGetBody(ctx context.Context, u string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, 0, err
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	return body, resp.StatusCode, nil
}
