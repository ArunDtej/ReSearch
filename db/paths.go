package db

// Key paths
// cl -> crawl_list
// ps -> page_score
// ds -> domain_score
var CrawlListPath = "cl" // to be crawled lpush rpop
var UrlScore = "ps"      // Track url backlink score
var DomainScore = "ds"   // Track domain backlink score

// Filters
var CrawlSeenFilter = "crawl_seen"     // Track recently crawled
var PageScoreFilter = "url_score"      // Track URL backlink score
var DomainScoreFilter = "domain_score" // Track Domain backlink score
