package background

import (
	"ReSearch/common"
	"ReSearch/db"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

var (
	ctx = context.Background()
)

type CrawledDataObject struct {
	PageDataMu    sync.RWMutex
	PageScoreMu   sync.RWMutex
	DomainScoreMu sync.RWMutex
	SeenUrlsMu    sync.RWMutex

	PageDataQueue []common.PageData
	PageScore     map[string]common.BackLink
	DomainScore   map[string]common.BackLink
	SeenUrls      map[string]struct{}
}

var crawledData = &CrawledDataObject{
	PageDataQueue: make([]common.PageData, 0),
	PageScore:     make(map[string]common.BackLink),
	DomainScore:   make(map[string]common.BackLink),
	SeenUrls:      make(map[string]struct{}),
}

func InitScheduler() {
	duration := time.Second * 15
	go schedule(ingestSites, duration)
	go schedule(addSiteScore, duration)
	go schedule(addDomainScore, duration)
	go schedule(addSeenUrls, duration)
}

func schedule(job func(), interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		<-ticker.C
		safeJob(job)
	}
}

func safeJob(job func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("Recovered from panic in background job:", r)
		}
	}()
	job()
}

func ingestSites() {
	fmt.Println("🟢 ingestSites running at", time.Now())

	// --- 1. Lock + copy + clear the queue ---
	crawledData.PageDataMu.Lock()
	batch := make([]common.PageData, len(crawledData.PageDataQueue))
	copy(batch, crawledData.PageDataQueue)

	// Clear queue after copying
	crawledData.PageDataQueue = crawledData.PageDataQueue[:0]
	crawledData.PageDataMu.Unlock()

	if len(batch) == 0 {
		fmt.Println("⚪ No new pages to ingest.")
		return
	}

	// --- 2. Build NDJSON payload ---
	var buf bytes.Buffer
	for _, item := range batch {
		b, err := json.Marshal(item)
		if err != nil {
			fmt.Println("❌ JSON marshal error:", err)
			continue
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}

	// --- 3. Send NDJSON to QuickWit ---
	req, err := http.NewRequest(
		"POST",
		"http://127.0.0.1:7280/api/v1/pages/ingest",
		&buf,
	)
	if err != nil {
		fmt.Println("❌ Error creating ingest request:", err)
		return
	}
	req.Header.Set("Content-Type", "application/x-ndjson")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Println("❌ QuickWit ingest error:", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		fmt.Println("❌ QuickWit ingest failed with status:", resp.Status)
		return
	}

	fmt.Printf("✅ Successfully ingested %d pages into QuickWit\n", len(batch))
}

func addDomainScore() {
	// batch data
	crawledData.DomainScoreMu.Lock()
	batch := make(map[string]common.BackLink, len(crawledData.DomainScore))
	for k, v := range crawledData.DomainScore {
		batch[k] = v
	}
	crawledData.DomainScore = make(map[string]common.BackLink)
	crawledData.DomainScoreMu.Unlock()

	if len(batch) > 0 {

		// scan in bloom filter and remove duplicates
		bloomFilter := db.DomainScoreFilter
		conn := db.GetKVConnection()
		keys := make([]string, 0, len(batch))

		cmd := []interface{}{"BF.MEXISTS", bloomFilter}
		for _, sc := range batch {
			key := sc.A + "->" + sc.B
			keys = append(keys, key)
			cmd = append(cmd, key)
		}

		res, err := conn.Do(ctx, cmd...).Slice()

		if err != nil {
			fmt.Println("❌ BF.MEXISTS error:", err)
			return
		}

		// Collect missing items
		missingKeys := make([]string, 0, len(res))
		domainScores := make(map[string]uint16)

		for idx, raw := range res {
			exists, err := toBool(raw)
			if err != nil {
				fmt.Println("⚠️ BF.MEXISTS type error:", err, "value:", raw)
				continue
			}
			if !exists {
				mk := keys[idx]
				missingKeys = append(missingKeys, mk)

				domain := batch[mk].B
				domainScores[domain]++
			}
		}

		if len(missingKeys) > 0 {

			// domain score updation
			domainScoreKeyBasePath := db.DomainScore
			// key path = domainScoreKeyBasePath + ":" + domain
			pipe := conn.Pipeline()

			for domain, score := range domainScores {
				redisKey := domainScoreKeyBasePath + ":" + domain
				pipe.IncrBy(ctx, redisKey, int64(score))
			}

			_, err = pipe.Exec(ctx)
			if err != nil {
				fmt.Println("❌ Domain score, Redis pipeline INCRBY error:", err)
			}

			args := make([]interface{}, 0, 2+len(missingKeys))
			args = append(args, "BF.MADD", bloomFilter)

			for _, v := range missingKeys {
				args = append(args, v)
			}

			_, err = conn.Do(ctx, args...).Result()

			if err != nil {
				fmt.Println("❌ Domain Score 2, Redis pipeline INCRBY error:", err)
			}
		}
	}

}

func addSiteScore() {
	// batch data
	crawledData.PageScoreMu.Lock()
	batch := make(map[string]common.BackLink, len(crawledData.PageScore))
	for k, v := range crawledData.PageScore {
		batch[k] = v
	}
	crawledData.PageScore = make(map[string]common.BackLink)
	crawledData.PageScoreMu.Unlock()

	if len(batch) > 0 {

		// scan in bloom filter and remove duplicates
		bloomFilter := db.PageScoreFilter
		conn := db.GetKVConnection()
		keys := make([]string, 0, len(batch))

		cmd := []interface{}{"BF.MEXISTS", bloomFilter}
		for _, sc := range batch {
			key := sc.A + "->" + sc.B
			keys = append(keys, key)
			cmd = append(cmd, key)
		}

		res, err := conn.Do(ctx, cmd...).Slice()

		if err != nil {
			fmt.Println("❌ BF.MEXISTS error:", err)
			return
		}

		// Collect missing items
		missingKeys := make([]string, 0, len(res))
		pageScores := make(map[string]uint16)

		for idx, raw := range res {
			exists, err := toBool(raw)
			if err != nil {
				fmt.Println("⚠️ BF.MEXISTS type error:", err, "value:", raw)
				continue
			}
			if !exists {
				mk := keys[idx]
				missingKeys = append(missingKeys, mk)

				page := batch[mk].B
				pageScores[page]++
			}
		}

		if len(missingKeys) > 0 {

			// domain score updation
			pageScoreKeyBasePath := db.UrlScore
			pipe := conn.Pipeline()

			for page, score := range pageScores {
				redisKey := pageScoreKeyBasePath + ":" + page
				pipe.IncrBy(ctx, redisKey, int64(score))
			}

			_, err = pipe.Exec(ctx)
			if err != nil {
				fmt.Println("❌ Site Score, Redis pipeline INCRBY error:", err)
			}

			args := make([]interface{}, 0, 2+len(missingKeys))
			args = append(args, "BF.MADD", bloomFilter)

			for _, v := range missingKeys {
				args = append(args, v)
			}

			_, err = conn.Do(ctx, args...).Result()

			if err != nil {
				fmt.Println("❌ Site Score2, Redis pipeline INCRBY error:", err)
			}
		}
	}

}

func addSeenUrls() {
	fmt.Println("🟢 addSeenUrls running at", time.Now())

	// --- 1. Lock + copy + clear the SeenUrls map ---
	crawledData.SeenUrlsMu.Lock()
	batch := make(map[string]struct{}, len(crawledData.SeenUrls))
	for k, v := range crawledData.SeenUrls {
		batch[k] = v
	}
	crawledData.SeenUrls = make(map[string]struct{}) // Clear the map
	crawledData.SeenUrlsMu.Unlock()

	if len(batch) > 0 {

		conn := db.GetKVConnection()
		bloomFilter := db.CrawlSeenFilter

		// Prepare BF.MEXISTS command
		keysToCheck := make([]string, 0, len(batch))
		for url := range batch {
			keysToCheck = append(keysToCheck, url)
		}

		// Redis command for BF.MEXISTS
		cmdArgs := make([]interface{}, 0, 2+len(keysToCheck))
		cmdArgs = append(cmdArgs, "BF.MEXISTS", bloomFilter)
		for _, key := range keysToCheck {
			cmdArgs = append(cmdArgs, key)
		}

		res, err := conn.Do(ctx, cmdArgs...).Slice()
		if err != nil {
			fmt.Println("❌ BF.MEXISTS error for SeenUrls:", err)
			return
		}

		missingUrls := make([]string, 0)
		for idx, raw := range res {
			exists, err := toBool(raw)
			if err != nil {
				fmt.Println("⚠️ BF.MEXISTS type error for SeenUrls:", err, "value:", raw)
				continue
			}
			if !exists {
				missingUrls = append(missingUrls, keysToCheck[idx])
			}
		}

		if len(missingUrls) == 0 {
			fmt.Println("⚪ All seen URLs already in crawl bloom filter.")
			return
		}

		// Add missing URLs to Redis CrawlListPath and Bloom Filter
		pipe := conn.Pipeline()

		// LPUSH to CrawlListPath
		for _, url := range missingUrls {
			pipe.LPush(ctx, db.CrawlListPath, url)
		}

		// BF.MADD to CrawlFilter
		bfAddArgs := make([]interface{}, 0, 2+len(missingUrls))
		bfAddArgs = append(bfAddArgs, "BF.MADD", bloomFilter)
		for _, url := range missingUrls {
			bfAddArgs = append(bfAddArgs, url)
		}
		pipe.Do(ctx, bfAddArgs...)

		_, err = pipe.Exec(ctx)
		if err != nil {
			fmt.Println("❌ Redis pipeline error for adding SeenUrls:", err)
			return
		}

		fmt.Printf("✅ Successfully added %d new URLs to crawl queue and bloom filter.\n", len(missingUrls))
	}
}

func toBool(raw interface{}) (bool, error) {
	switch v := raw.(type) {
	case int64:
		return v == 1, nil
	case []byte:
		return string(v) == "1", nil
	case string:
		return v == "1", nil
	default:
		return false, fmt.Errorf("unsupported BF.MEXISTS type: %T", raw)
	}
}
