package background

import (
	"ReSearch/common"
)

func InsertPageIntoQueue(page common.PageData) {
	if page.URL!="" && (page.CleanedText!="" || page.H1 != "" || page.Title != "" || page.MetaDescription !=""){
	crawledData.PageDataMu.Lock()
	crawledData.PageDataQueue = append(crawledData.PageDataQueue, page)
	crawledData.PageDataMu.Unlock()
	}
}

func InsertPageScoresIntoQueue(pageScores []common.BackLink) {
	crawledData.PageScoreMu.Lock()
	for _, sc := range pageScores {
		crawledData.PageScore[sc.A+"->"+sc.B] = sc
	}
	crawledData.PageScoreMu.Unlock()
}

func InsertDomainScoresIntoQueue(domainScores []common.BackLink) {
	crawledData.DomainScoreMu.Lock()
	for _, sc := range domainScores {
		crawledData.DomainScore[sc.A+"->"+sc.B] = sc
	}
	crawledData.DomainScoreMu.Unlock()
}

func InsertSeenUrlsIntoQueue(seenUrls []string) {
	crawledData.SeenUrlsMu.Lock()
	for _, key := range seenUrls {
		crawledData.SeenUrls[key] = struct{}{}
	}
	crawledData.SeenUrlsMu.Unlock()
}

func IsPageScorePresent(pageScores []string) []bool {
	results := make([]bool, len(pageScores))

	crawledData.PageScoreMu.RLock()
	for i, page := range pageScores {
		_, exists := crawledData.PageScore[page]
		results[i] = exists
	}
	crawledData.PageScoreMu.RUnlock()

	return results
}

func IsDomainScorePresent(domainScores []string) []bool {
	results := make([]bool, len(domainScores))

	crawledData.DomainScoreMu.RLock()
	for i, page := range domainScores {
		_, exists := crawledData.DomainScore[page]
		results[i] = exists
	}
	crawledData.DomainScoreMu.RUnlock()

	return results
}

func IsSeenUrls(seenUrls []string) []bool {
	results := make([]bool, len(seenUrls))

	crawledData.SeenUrlsMu.RLock()
	for i, page := range seenUrls {
		_, exists := crawledData.SeenUrls[page]
		results[i] = exists
	}
	crawledData.SeenUrlsMu.RUnlock()

	return results
}
