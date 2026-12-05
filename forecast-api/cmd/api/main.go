package main

import (
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
	_ "time/tzdata"

	"rtk-hackaton/forecast-api/internal/platform"
)

func main() {
	path := env("FORECAST_HISTORY_FILE", "/data/history.json")
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		log.Fatal(err)
	}
	store, err := platform.OpenStore(path)
	if err != nil {
		log.Fatal(err)
	}
	zone, err := time.LoadLocation(env("FORECAST_TIME_ZONE", "Europe/Moscow"))
	if err != nil {
		log.Fatal(err)
	}
	api := platform.API{
		Inventory: platform.InventoryClient{
			BaseURL: env("INVENTORY_URL", "http://inventory-api:8080"),
			HTTP:    &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		},
		History: store,
		Now:     func() time.Time { return time.Now().In(zone) },
	}
	server := http.Server{
		Addr:              env("HTTP_ADDR", ":8080"),
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       12 * time.Second,
		WriteTimeout:      12 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("forecast-api listening on %s", server.Addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
