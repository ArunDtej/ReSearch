package main

import (
	"ReSearch/internal/config"
	"ReSearch/internal/server"
	"log"
)

func main() {
	log.Println("Starting ReSearch API Service...")
	cfg := config.LoadConfig()
	server.Start(cfg)
}
