package crawler

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"

	// "math/rand"
	"strings"
	"time"

	"ReSearch/common"

	"github.com/PuerkitoBio/goquery"
	"github.com/andelf/go-curl"

	// curl "github.com/andelf/go-curl"
	"golang.org/x/net/html"
	"golang.org/x/net/http2"

	"crypto/tls"
	"encoding/json"
	"net"
	"regexp"

	"net/http"

	"net/url"

	utls "github.com/refraction-networking/utls"
)

// PageMetadata same as before
type PageMetadata struct {
	URL              string   `json:"url"`
	Title            string   `json:"title,omitempty"`
	MetaDescription  string   `json:"meta_description,omitempty"`
	CanonicalURL     string   `json:"canonical_url,omitempty"`
	Lang             string   `json:"lang,omitempty"`
	H1               string   `json:"h1,omitempty"`
	ContentType      string   `json:"content_type,omitempty"`
	LastModified     string   `json:"last_modified,omitempty"`
	Server           string   `json:"server,omitempty"`
	IsProtected      bool     `json:"is_protected"`
	ProtectionReason string   `json:"protection_reason,omitempty"`
	CrawlTimestamp   int64    `json:"crawl_timestamp"`
	CleanedText      string   `json:"cleaned_text,omitempty"`
	Links            []string `json:"links,omitempty"`
}

func CrawlPageCurl(targetURL string) (*PageMetadata, error) {
	easy := curl.EasyInit()
	if easy == nil {
		return nil, fmt.Errorf("failed to init curl easy")
	}
	defer easy.Cleanup()

	var bodyBuf bytes.Buffer
	var headersBuf bytes.Buffer

	// Callbacks
	easy.Setopt(curl.OPT_WRITEFUNCTION, func(ptr []byte, userdata interface{}) bool {
		_, _ = bodyBuf.Write(ptr)
		return true
	})
	easy.Setopt(curl.OPT_HEADERFUNCTION, func(ptr []byte, userdata interface{}) bool {
		_, _ = headersBuf.Write(ptr)
		return true
	})

	// Request config
	easy.Setopt(curl.OPT_URL, targetURL)
	easy.Setopt(curl.OPT_FOLLOWLOCATION, 1)
	easy.Setopt(curl.OPT_MAXREDIRS, 10)
	easy.Setopt(curl.OPT_TIMEOUT, 30)
	easy.Setopt(curl.OPT_CONNECTTIMEOUT, 10)
	easy.Setopt(curl.OPT_USERAGENT, "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120 Safari/537.36")
	easy.Setopt(curl.OPT_ENCODING, "gzip, deflate, br")
	easy.Setopt(curl.OPT_HTTPHEADER, []string{
		"Accept: text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language: en-US,en;q=0.9",
		"Connection: keep-alive",
	})
	easy.Setopt(curl.OPT_HTTP_VERSION, 4)

	// Perform the request
	if err := easy.Perform(); err != nil {
		return &PageMetadata{
			URL:              targetURL,
			IsProtected:      true,
			ProtectionReason: fmt.Sprintf("curl error: %v", err),
			CrawlTimestamp:   time.Now().Unix(),
		}, nil
	}

	// Parse response headers
	headerMap := make(map[string]string)
	for _, line := range strings.Split(headersBuf.String(), "\r\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(strings.ToUpper(line), "HTTP/") {
			headerMap["Status"] = line
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 {
			k := strings.ToLower(strings.TrimSpace(parts[0]))
			v := strings.TrimSpace(parts[1])
			headerMap[k] = v
		}
	}

	// Get status code
	statusCode := 200
	if v, err := easy.Getinfo(curl.INFO_RESPONSE_CODE); err == nil {
		statusCode = int(v.(int))
	}

	// ✅ Only process body if status code == 200
	if statusCode != 200 {
		return &PageMetadata{
			URL:              targetURL,
			IsProtected:      true,
			ProtectionReason: fmt.Sprintf("HTTP %d", statusCode),
			CrawlTimestamp:   time.Now().Unix(),
		}, nil
	}

	// ✅ Decompress gzip if needed
	bodyBytes := bodyBuf.Bytes()
	if ce, ok := headerMap["content-encoding"]; ok && strings.Contains(strings.ToLower(ce), "gzip") {
		gr, err := gzip.NewReader(bytes.NewReader(bodyBytes))
		if err == nil {
			if decompressed, err := io.ReadAll(gr); err == nil {
				bodyBytes = decompressed
			}
			_ = gr.Close()
		}
	}

	bodyStr := string(bodyBytes)
	if !strings.Contains(strings.ToLower(bodyStr), "<html") {
		return &PageMetadata{
			URL:              targetURL,
			IsProtected:      true,
			ProtectionReason: "non-html or blocked response",
			CrawlTimestamp:   time.Now().Unix(),
		}, nil
	}

	// ✅ Process only now (after 200 OK confirmed)
	cleanReader := removeInvisibleNodes(strings.NewReader(bodyStr))
	doc, err := goquery.NewDocumentFromReader(cleanReader)
	if err != nil {
		return nil, fmt.Errorf("html parse error: %v", err)
	}

	title := strings.TrimSpace(doc.Find("title").Text())
	metaDesc, _ := doc.Find("meta[name='description']").Attr("content")
	canonical, _ := doc.Find("link[rel='canonical']").Attr("href")
	lang, _ := doc.Find("html").Attr("lang")
	h1 := strings.TrimSpace(doc.Find("h1").First().Text())
	lastModified := headerMap["last-modified"]
	server := headerMap["server"]

	// Extract visible text and links
	text := extractCleanText(doc)
	var links []string
	doc.Find("a[href]").Each(func(i int, s *goquery.Selection) {
		href, _ := s.Attr("href")
		href = strings.TrimSpace(href)
		if strings.HasPrefix(href, "http") {
			cleaned_url, _ := common.CleanURL(href)
			if cleaned_url != "" {
				if common.SourceFilter(cleaned_url) {
					links = append(links, cleaned_url)
				}
			}
		}
	})

	meta := &PageMetadata{
		URL:             targetURL,
		Title:           title,
		MetaDescription: metaDesc,
		CanonicalURL:    canonical,
		Lang:            lang,
		H1:              h1,
		ContentType:     headerMap["content-type"],
		LastModified:    lastModified,
		Server:          server,
		CleanedText:     text,
		Links:           links,
		IsProtected:     false,
		CrawlTimestamp:  time.Now().Unix(),
	}

	return meta, nil
}

func CrawlPageTLS(targetURL string) (*PageMetadata, error) {

	_, err := url.Parse(targetURL)

	if err != nil {

		return nil, fmt.Errorf("invalid URL: %v", err)

	}

	// Custom DialTLS for uTLS (fresh conn + handshake per request, fixes RST)

	dialTLS := func(network, addr string, cfg *tls.Config) (net.Conn, error) {

		conn, err := net.DialTimeout(network, addr, 10*time.Second)

		if err != nil {

			return nil, err

		}

		// ✅ FIX: Create *utls.Config and copy from standard *tls.Config

		uTLSConfig := &utls.Config{

			ServerName: cfg.ServerName, // e.g., "www.youtube.com"

			InsecureSkipVerify: cfg.InsecureSkipVerify,

			// Copy more if needed: RootCAs, NextProtos (for HTTP/2 ALPN)

		}

		// uTLS with Auto (latest Chrome ~140, Nov 2025)

		uconn := utls.UClient(conn, uTLSConfig, utls.HelloChrome_Auto)

		if err := uconn.Handshake(); err != nil {

			conn.Close()

			return nil, fmt.Errorf("uTLS handshake failed: %v", err)

		}

		return uconn, nil

	}

	// HTTP/2 transport with uTLS dialer + no reuse (prevents RST)

	h2Transport := &http2.Transport{

		AllowHTTP: true,

		DialTLS: dialTLS,

		DisableCompression: false, // For gzip/br

	}

	client := &http.Client{

		Transport: h2Transport,

		Timeout: 30 * time.Second,

		CheckRedirect: func(req *http.Request, via []*http.Request) error {

			if len(via) >= 10 {

				return http.ErrUseLastResponse

			}

			return nil

		},
	}

	// Request with 2025 Chrome headers (UA 140+, full Client Hints)

	req, err := http.NewRequestWithContext(context.Background(), "GET", targetURL, nil)

	if err != nil {

		return nil, err

	}

	req.Header = http.Header{

		"User-Agent": {"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"},

		"Accept": {"text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8"},

		"Accept-Language": {"en-US,en;q=0.9"},

		"Accept-Encoding": {"gzip, deflate, br"},

		"Connection": {"keep-alive"},

		"Sec-CH-UA": {`"Google Chrome";v="140", "Chromium";v="140", "Not;A=Brand";v="99"`},

		"Sec-CH-UA-Mobile": {"?0"},

		"Sec-CH-UA-Platform": {`"Windows"`},

		"Sec-CH-UA-Platform-Version": {`"10.0.0"`},

		"DNT": {"1"},

		"Upgrade-Insecure-Requests": {"1"},

		"Sec-Fetch-Dest": {"document"},

		"Sec-Fetch-Mode": {"navigate"},

		"Sec-Fetch-Site": {"none"},

		"Sec-Fetch-User": {"?1"},
	}

	resp, err := client.Do(req)

	if err != nil {

		return &PageMetadata{

			URL: targetURL,

			IsProtected: true,

			ProtectionReason: fmt.Sprintf("request failed: %v", err),

			CrawlTimestamp: time.Now().Unix(),
		}, nil

	}

	defer resp.Body.Close()

	if resp.StatusCode != 200 {

		return &PageMetadata{

			URL: targetURL,

			IsProtected: true,

			ProtectionReason: fmt.Sprintf("HTTP %d", resp.StatusCode),

			CrawlTimestamp: time.Now().Unix(),
		}, nil

	}

	// Read body + decompress gzip (like your code)

	bodyBytes, err := io.ReadAll(resp.Body)

	if err != nil {

		return nil, fmt.Errorf("body read error: %v", err)

	}

	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Encoding")), "gzip") {

		gr, err := gzip.NewReader(bytes.NewReader(bodyBytes))

		if err == nil {

			if decompressed, err := io.ReadAll(gr); err == nil {

				bodyBytes = decompressed

			}

			_ = gr.Close()

		}

	}

	bodyStr := string(bodyBytes)

	if !strings.Contains(strings.ToLower(bodyStr), "<html") {

		return &PageMetadata{

			URL: targetURL,

			IsProtected: true,

			ProtectionReason: "non-html or blocked response",

			CrawlTimestamp: time.Now().Unix(),
		}, nil

	}

	// Your exact parsing (unchanged)

	cleanReader := removeInvisibleNodes(strings.NewReader(bodyStr))

	doc, err := goquery.NewDocumentFromReader(cleanReader)

	if err != nil {

		return nil, fmt.Errorf("html parse error: %v", err)

	}

	title := strings.TrimSpace(doc.Find("title").Text())

	metaDesc, _ := doc.Find("meta[name='description']").Attr("content")

	canonical, _ := doc.Find("link[rel='canonical']").Attr("href")

	lang, _ := doc.Find("html").Attr("lang")

	h1 := strings.TrimSpace(doc.Find("h1").First().Text())

	headerMap := make(map[string]string)

	for k, vs := range resp.Header {

		if len(vs) > 0 {

			headerMap[strings.ToLower(k)] = vs[0]

		}

	}

	lastModified := headerMap["last-modified"]

	server := headerMap["server"]

	contentType := headerMap["content-type"]

	text := extractCleanText(doc)

	var links []string

	doc.Find("a[href]").Each(func(i int, s *goquery.Selection) {

		href, _ := s.Attr("href")

		href = strings.TrimSpace(href)

		if strings.HasPrefix(href, "http") {

			cleaned_url, _ := common.CleanURL(href)

			if cleaned_url != "" && common.SourceFilter(cleaned_url) {

				links = append(links, cleaned_url)

			}

		}

	})

	return &PageMetadata{

		URL: targetURL,

		Title: title,

		MetaDescription: metaDesc,

		CanonicalURL: canonical,

		Lang: lang,

		H1: h1,

		ContentType: contentType,

		LastModified: lastModified,

		Server: server,

		CleanedText: text,

		Links: links,

		IsProtected: false,

		CrawlTimestamp: time.Now().Unix(),
	}, nil

}

func MultiCrawl(targetURL string) (*PageMetadata, error) {
	data, err := CrawlPageTLS(targetURL)

	if err != nil || (data.IsProtected) {
		if err != nil {
			fmt.Printf("Error with utls: %s\n", err.Error())
		}
		// fmt.Printf("⚠️ Data is protected or error, falling back to curl: %s\n", targetURL)

		return CrawlPageCurl(targetURL)
	}
	return data, err
}

// removeInvisibleNodes removes <script>, <style>, <noscript> and comments.
func removeInvisibleNodes(r io.Reader) io.Reader {
	doc, err := html.Parse(r)
	if err != nil {
		return r // fallback to original
	}

	var cleaner func(*html.Node)
	cleaner = func(n *html.Node) {
		if n == nil {
			return
		}
		var next *html.Node
		for c := n.FirstChild; c != nil; c = next {
			next = c.NextSibling
			if c.Type == html.ElementNode &&
				(c.Data == "script" || c.Data == "style" || c.Data == "noscript") {
				n.RemoveChild(c)
			} else if c.Type == html.CommentNode {
				n.RemoveChild(c)
			} else {
				cleaner(c)
			}
		}
	}
	cleaner(doc)

	var buf bytes.Buffer
	html.Render(&buf, doc)
	return &buf
}

// Extract clean, human-readable text like the Rust version
func extractCleanText(doc *goquery.Document) string {
	skipTags := map[string]bool{
		"script":   true,
		"style":    true,
		"noscript": true,
		"iframe":   true,
		"canvas":   true,
		"svg":      true,
		"meta":     true,
		"link":     true,
		"button":   true,
		"input":    true,
		"form":     true,
		"nav":      true,
		"footer":   true,
		"header":   true,
		"aside":    true,
		"menu":     true,
		"dialog":   true,
	}

	selectors := []string{"p", "article", "section", "main", "div", "span", "li"}
	var builder strings.Builder

	for _, sel := range selectors {
		doc.Find(sel).Each(func(i int, s *goquery.Selection) {
			// Skip if element or any ancestor is a skip tag
			if skipTags[s.Nodes[0].Data] {
				return
			}

			insideSkip := false
			s.Parents().EachWithBreak(func(_ int, p *goquery.Selection) bool {
				if skipTags[p.Nodes[0].Data] {
					insideSkip = true
					return false
				}
				return true
			})
			if insideSkip {
				return
			}

			// Extract visible text
			text := strings.TrimSpace(s.Text())
			if text == "" {
				return
			}
			// Filter junk (CSS, JS, layout placeholders)
			if strings.HasPrefix(text, "{") || strings.HasSuffix(text, "}") ||
				strings.Contains(text, "var(") ||
				strings.Contains(text, ":") && !strings.Contains(text, "://") ||
				strings.Contains(text, ";") {
				return
			}

			// Ignore repetitive boilerplate terms
			lower := strings.ToLower(text)
			if strings.Contains(lower, "privacy policy") ||
				strings.Contains(lower, "terms of service") ||
				strings.Contains(lower, "about") && len(text) < 60 ||
				strings.Contains(lower, "copyright") ||
				strings.Contains(lower, "login") ||
				strings.Contains(lower, "sign up") ||
				strings.Contains(lower, "developers") ||
				strings.Contains(lower, "contact us") {
				return
			}

			builder.WriteString(text)
			builder.WriteRune(' ')
		})
	}

	// Clean up
	cleaned := strings.Join(strings.Fields(builder.String()), " ")
	if len(cleaned) > 8000 {
		cleaned = cleaned[:8000]
	}
	return CleanSpecialChars(cleaned)
}

// CleanSpecialChars removes escaped unicode like \u003c, HTML entities (&amp;), and excessive whitespace.
func CleanSpecialChars(input string) string {
	if input == "" {
		return ""
	}

	// 1️⃣ Decode common HTML entities (&amp;, &lt;, etc.)
	cleaned := html.UnescapeString(input)

	// 2️⃣ Decode Unicode escape sequences like \u003c → "<"
	var unescaped string
	err := json.Unmarshal([]byte(`"`+cleaned+`"`), &unescaped)
	if err == nil {
		cleaned = unescaped
	}

	// 3️⃣ Remove non-printable control characters
	reControl := regexp.MustCompile(`[\x00-\x1F\x7F]+`)
	cleaned = reControl.ReplaceAllString(cleaned, " ")

	// 4️⃣ Normalize whitespace
	cleaned = strings.Join(strings.Fields(cleaned), " ")

	// 5️⃣ Remove excessive punctuation artifacts
	rePunct := regexp.MustCompile(`\s*([,:;.!?])\s*`)
	cleaned = rePunct.ReplaceAllString(cleaned, "$1 ")

	// 6️⃣ Trim any extra spaces
	cleaned = strings.TrimSpace(cleaned)

	// 7️⃣ Fix redundant HTML fragments
	cleaned = strings.ReplaceAll(cleaned, " \u0000", "")
	cleaned = strings.ReplaceAll(cleaned, "  ", " ")

	return cleaned
}
