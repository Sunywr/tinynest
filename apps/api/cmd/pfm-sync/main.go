package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"tinynest/api/internal/api"
	"tinynest/api/internal/db"
	"tinynest/api/internal/platform/config"
)

func main() {
	settings, err := config.LoadDatabase()
	if err != nil || settings.Driver != config.DriverMySQL {
		slog.Error("PFM sync requires a configured shared MySQL connection")
		os.Exit(1)
	}
	database, err := db.OpenMySQL(settings.MySQLSocket, settings.MySQLDatabase, settings.MySQLUser, settings.MySQLPassword)
	if err != nil {
		slog.Error("PFM sync could not open the database")
		os.Exit(1)
	}
	defer database.Close()
	database.SetMaxIdleConns(0)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	service := api.New(database)
	if len(os.Args) == 2 && os.Args[1] == "investments" {
		if err := service.RefreshPFMInvestments(ctx); err != nil {
			slog.Error("PFM investment refresh failed")
			os.Exit(1)
		}
		slog.Info("PFM investment refresh finished")
		return
	}
	count, err := service.RunPFMSyncBatch(ctx, 100)
	if err != nil {
		// Database errors can contain sensitive recorded values.
		slog.Error("PFM sync batch failed", "processed", count)
		os.Exit(1)
	}
	slog.Info("PFM sync batch finished", "processed", count)
}
