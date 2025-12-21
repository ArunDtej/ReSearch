package main

import (
	"ReSearch/background"
	"ReSearch/crawler"
	"ReSearch/db"
)

func main() {
	db.InitDB()
	go background.InitScheduler()
	go crawler.Traverse()

	select {}
}
