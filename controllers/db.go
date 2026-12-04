package controllers

import (
	"context"
	"log"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

var conn *pgxpool.Pool

func Conn() (string, error) {
	if err := godotenv.Load(); err != nil {
		log.Println("Warning: .env file not found")
	}
	pool, err := pgxpool.New(context.Background(), os.Getenv("DATABASE_URL"))
	if err != nil {
		return "Failed to connect to the database", err
	}
	if err := pool.Ping(context.Background()); err != nil {
		pool.Close()
		return "Failed to ping the database", err
	}
	conn = pool
	return "Database connected successfully", nil
}
