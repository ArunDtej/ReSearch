package common

import (
	"fmt"
	"math/rand"
	"net/url"
	"strings"

	"github.com/cespare/xxhash/v2"
	"golang.org/x/net/publicsuffix"
)

// A -> B
type BackLink struct {
	A string
	B string
}

type PageData struct {
	Title           string `json:"title,omitempty"`
	MetaDescription string `json:"meta_description,omitempty"`
	URL             string `json:"url,omitempty"`
	H1              string `json:"h1,omitempty"`
	LastModified    string `json:"last_modified,omitempty"`
	CrawlTimestamp  int64  `json:"crawl_timestamp"`
	CleanedText     string `json:"cleaned_text,omitempty"`
}

func SourceFilter(url string) bool {
	domain, err := GetDomain(url)
	if err != nil {
		return false
	}
	for _, u := range DomainSet {
		if u == domain {
			return true
		}
	}
	return false
}

func RandomUserAgent() string {
	return UserAgents[rand.Intn(len(UserAgents))]
}

func GetDomain(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}

	host := u.Hostname()
	if host == "" {
		return "", fmt.Errorf("invalid host in URL: %s", rawURL)
	}

	// Use publicsuffix library to get the eSLD
	eTLDPlusOne, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		// Fallback: manually strip to last 2 parts
		parts := strings.Split(host, ".")
		if len(parts) >= 2 {
			return strings.Join(parts[len(parts)-2:], "."), nil
		}
		return host, nil
	}

	return eTLDPlusOne, nil
}

func CleanURL(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("empty url")
	}

	raw = strings.TrimSpace(raw)

	// Reject non-http schemes
	if strings.HasPrefix(raw, "javascript:") ||
		strings.HasPrefix(raw, "mailto:") ||
		strings.HasPrefix(raw, "tel:") ||
		strings.HasPrefix(raw, "data:") {
		return "", fmt.Errorf("unsupported scheme")
	}

	// Add scheme if missing
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "https://" + raw
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}

	if parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid url")
	}

	// Lowercase scheme + host
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	parsed.Host = strings.ToLower(parsed.Host)

	// Remove fragment + query
	parsed.Fragment = ""
	parsed.RawQuery = ""

	// Clean path multiple slashes
	path := strings.Trim(parsed.Path, "/")
	if path != "" {
		parts := strings.Split(path, "/")
		filtered := make([]string, 0, len(parts))
		for _, p := range parts {
			if p != "" {
				filtered = append(filtered, p)
			}
		}
		parsed.Path = "/" + strings.Join(filtered, "/")
	} else {
		parsed.Path = ""
	}

	return parsed.String(), nil
}

// HashURLXX64 computes a deterministic 64-bit xxHash for a given URL.
func HashURLXX64(url string) string {
	sum := xxhash.Sum64([]byte(url))
	return fmt.Sprintf("%016x", sum) // 16 hex chars (zero-padded)
}
