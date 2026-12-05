package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"rtk-hackaton/inventory-api/internal/httpapi"
	"rtk-hackaton/inventory-api/internal/inventory"
)

func main() {
	address := os.Getenv("HTTP_ADDR")
	if address == "" {
		address = ":8080"
	}

	service := inventory.NewService(inventory.NewStore())
	server := &http.Server{
		Addr:              address,
		Handler:           httpapi.NewHandler(service),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("inventory-api listening on %s", address)
	log.Fatal(server.ListenAndServe())
}
