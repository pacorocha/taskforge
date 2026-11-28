package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Connect(ctx context.Context, connStr string) (*pgxpool.Pool, error) {
	fmt.Println("Connecting to database")
	return pgxpool.New(ctx, connStr)
}
