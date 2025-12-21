package crawler

import (
	"ReSearch/background"
	"ReSearch/common"
	"ReSearch/db"
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

func Traverse() {
	workerCount := 6

	for i := 0; i < workerCount; i++ {
		go safeCrawlerThread()
	}
}

var (
	ctx           = context.Background()
	CrawlListPath = db.CrawlListPath
)

func safeCrawlerThread() {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("Recovered from panic in crawler thread:", r)
		}
	}()
	crawlerThread()
}

func crawlerThread() {
	conn := db.GetKVConnection()

	for {
		url, err := conn.RPop(ctx, CrawlListPath).Result()
		if err == redis.Nil {

			fmt.Println("🕓 Queue empty, waiting before next check...")
			db.RefillIfEmpty(conn)
			time.Sleep(10 * time.Second)
			continue
		} else if err != nil {
			fmt.Printf("❌ Redis RPOP error: %v\n", err)
			time.Sleep(5 * time.Second)
			continue
		}

		// fmt.Printf("📥 Fetched URL: %s\n", url)

		// Process the URL
		meta, err := MultiCrawl(url)

		if meta != nil && !meta.IsProtected {
			if err != nil {
				fmt.Printf("⚠️ Error crawling %s: %v\n", url, err)
			} else {
				// fmt.Printf("✅ Crawled: %s (len=%d chars)\n", meta.URL, len(meta.CleanedText))
			}

			// urls processing
			background.InsertSeenUrlsIntoQueue(meta.Links)

			// pageScore & domainScore processing
			url_domain, domain_err := common.GetDomain(meta.CanonicalURL)

			pageScores := make([]common.BackLink, 0, len(meta.Links))
			domainScores := make([]common.BackLink, 0)

			for _, j := range meta.Links {
				pageScores = append(pageScores, common.BackLink{A: meta.CanonicalURL, B: j})
				if domain_err == nil && url_domain != "" {
					domain, err := common.GetDomain(j)
					if err == nil {
						domainScores = append(domainScores, common.BackLink{A: url_domain, B: domain})
					}
				}

			}

			background.InsertPageScoresIntoQueue(pageScores)
			background.InsertDomainScoresIntoQueue(domainScores)

			// add pagedata
			pageData := &common.PageData{
				Title:           meta.Title,
				MetaDescription: meta.MetaDescription,
				URL:             meta.CanonicalURL,
				H1:              meta.H1,
				LastModified:    meta.LastModified,
				CrawlTimestamp:  meta.CrawlTimestamp,
				CleanedText:     meta.CleanedText,
			}
			background.InsertPageIntoQueue(*pageData)

			// Be polite between crawls
			time.Sleep(1 * time.Second)
		}
	}
}
