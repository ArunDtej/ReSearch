package main

import (
	"ReSearch/internal/config"
	"ReSearch/internal/database"
	"ReSearch/internal/modules/background"
	"ReSearch/internal/modules/crawler"
	"log"
)

func main() {
	log.Println("Starting ReSearch Crawler & Scheduler Service...")
	cfg := config.LoadConfig()

	// Initialize all database connections
	if err := database.ConnectKvrocks(cfg); err != nil {
		log.Fatalf("Failed to initialize Kvrocks connection: %v", err)
	}

	if err := database.ConnectPostgres(cfg); err != nil {
		log.Fatalf("Failed to initialize Postgres connection: %v", err)
	}

	if err := database.ConnectManticore(cfg); err != nil {
		log.Fatalf("Failed to initialize Manticore connection: %v", err)
	}

	go background.InitScheduler(cfg)
	go crawler.Traverse()

	select {}
}
