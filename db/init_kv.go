package db

import (
	"ReSearch/common"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

var (
	RefillLockKey = "crawler:refill_lock"
)

// ensureBloomFilter ensures all required Bloom filters exist.
func ensureBloomFilter(rdb *redis.Client) {
	// BF.RESERVE <key> <error_rate> <capacity>
	cmds := []struct {
		key       string
		errorRate float64
		capacity  int
	}{
		{CrawlSeenFilter, 0.01, 1_000_000_000},
		{PageScoreFilter, 0.01, 1_000_000_000},
		{DomainScoreFilter, 0.01, 100_000_000},
	}

	for _, c := range cmds {
		err := rdb.Do(ctx, "BF.RESERVE", c.key, c.errorRate, c.capacity).Err()
		if err != nil && err.Error() != "ERR item exists" {
			// Some Redis Bloom implementations return "ERR item exists"
			fmt.Printf("Error creating Bloom filter %s: %v\n", c.key, err)
		}
	}

	expireSeconds := 60 * 60 * 24 * 31
	err := rdb.Expire(ctx, CrawlSeenFilter, time.Duration(expireSeconds)*time.Second).Err()
	if err != nil {
		fmt.Printf("Error setting expiry: %v\n", err)
	}

	fmt.Println("Creating KV Filters")
}

// refillIfEmpty checks the crawl list once, refills if empty, then returns.
func RefillIfEmpty(rdb *redis.Client) {
	// Check queue length
	length, err := rdb.LLen(ctx, CrawlListPath).Result()
	if err != nil {
		fmt.Printf("Redis LLEN error: %v\n", err)
		return
	}

	if length == 0 {
		// Try acquiring the refill lock (SETNX)
		gotLock, err := rdb.SetNX(ctx, RefillLockKey, 1, 30*time.Second).Result()
		if err != nil {
			fmt.Printf("Error acquiring lock: %v\n", err)
			return
		}

		if gotLock {
			fmt.Println("⚙️ Acquired lock — refilling from DOMAINS_SET...")

			// Push each domain into crawl list
			for _, domain := range common.DomainSet {
				fullURL := fmt.Sprintf("https://%s", domain)
				if err := rdb.LPush(ctx, CrawlListPath, fullURL).Err(); err != nil {
					fmt.Printf("LPUSH error for %s: %v\n", domain, err)
				}
			}

			fmt.Printf("✅ Refilled %d domains into crawl list\n", len(common.DomainSet))

			// Release lock
			if err := rdb.Del(ctx, RefillLockKey).Err(); err != nil {
				fmt.Printf("Error releasing lock: %v\n", err)
			}
		} else {
			fmt.Println("🕓 Another thread is already refilling, skipping...")
		}
	} else {
		fmt.Printf("🕓 Queue not empty (len=%d)\n", length)
	}
}
