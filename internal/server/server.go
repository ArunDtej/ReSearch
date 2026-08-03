package server

import (
	"ReSearch/internal/config"
	"ReSearch/internal/database"
	"log"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
)

var (
	cfg *config.Config
)

func Start(c *config.Config) {
	cfg = c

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

	app := fiber.New(fiber.Config{
		AppName: "ReSearch API Service",
	})

	app.Use(logger.New())
	app.Use(recover.New())

	app.Get("/health", func(c *fiber.Ctx) error {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"status": "ok",
		})
	})

	addr := ":" + cfg.Port
	log.Printf("🚀 API Server starting on %s", addr)
	if err := app.Listen(addr); err != nil {
		log.Fatalf("Server failed to run: %v", err)
	}
}
