package database

import (
	"ReSearch/internal/config"
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var (
	redisClient *redis.Client
	PostgresDB  *gorm.DB
	ManticoreDB *sql.DB
)

func ConnectKvrocks(cfg *config.Config) error {
	redisClient = redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%s", cfg.KVHost, cfg.KVPort),
		Password: cfg.KVPassword,
		DB:       cfg.KVDB,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := redisClient.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("failed to ping kvrocks: %w", err)
	}

	log.Println("✅ Kvrocks connected successfully")
	return nil
}

func ConnectPostgres(cfg *config.Config) error {
	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		cfg.DBHost, cfg.DBPort, cfg.DBUser, cfg.DBPassword, cfg.DBName, cfg.DBSSLMode)

	var err error
	PostgresDB, err = gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		return fmt.Errorf("failed to connect to postgres: %w", err)
	}

	log.Println("✅ Postgres connected successfully")
	return nil
}

func ConnectManticore(cfg *config.Config) error {
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/", "", "", cfg.ManticoreHost, cfg.ManticorePort)

	var err error
	ManticoreDB, err = sql.Open("mysql", dsn)
	if err != nil {
		return fmt.Errorf("failed to connect to manticore: %w", err)
	}

	if err = ManticoreDB.Ping(); err != nil {
		return fmt.Errorf("failed to ping manticore: %w", err)
	}

	log.Println("✅ Manticore Search connected successfully")
	return nil
}

func GetKVConnection() *redis.Client {
	return redisClient
}
