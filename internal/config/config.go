package config

import (
	"os"
	"strconv"
)

type Config struct {
	// General
	Port string

	// Kvrocks
	KVHost     string
	KVPort     string
	KVPassword string
	KVDB       int

	// Postgres
	DBHost     string
	DBPort     string
	DBUser     string
	DBPassword string
	DBName     string
	DBSSLMode  string

	// Manticore
	ManticoreHost string
	ManticorePort string
}

func LoadConfig() *Config {
	return &Config{
		Port: getEnv("PORT", "8080"),

		// Kvrocks
		KVHost:     getEnv("KVROCKS_HOST", "localhost"),
		KVPort:     getEnv("KVROCKS_PORT", "6666"),
		KVPassword: getEnv("KVROCKS_PASSWORD", "cosine_secret"),
		KVDB:       mustAtoi(getEnv("KVROCKS_DB", "0")),

		// Postgres
		DBHost:     getEnv("DB_HOST", "localhost"),
		DBPort:     getEnv("DB_PORT", "5432"),
		DBUser:     getEnv("DB_USER", "postgres"),
		DBPassword: getEnv("DB_PASSWORD", "postgres"),
		DBName:     getEnv("DB_NAME", "cosine_db"),
		DBSSLMode:  getEnv("DB_SSLMODE", "disable"),

		// Manticore
		ManticoreHost: getEnv("MANTICORE_HOST", "localhost"),
		ManticorePort: getEnv("MANTICORE_PORT", "9306"),
	}
}

func getEnv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func mustAtoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
