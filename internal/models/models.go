package models

type PageData struct {
	Title           string `json:"title"`
	MetaDescription string `json:"meta_description"`
	URL             string `json:"url"`
	H1              string `json:"h1"`
	LastModified    string `json:"last_modified,omitempty"`
	CrawlTimestamp  int64  `json:"crawl_timestamp"`
	CleanedText     string `json:"cleaned_text"`
}

type BackLink struct {
	A string
	B string
}

type PageLink struct {
	Page       int
	IsEllipsis bool
}
