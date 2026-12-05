package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"rtk-hackaton/logistics/internal/runtime"
)

func main() {
	deps, err := runtime.Open()
	if err != nil {
		log.Fatal(err)
	}
	defer deps.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Print("logistics-worker started")
	deps.Queue.Run(ctx, deps.Service.Process)
}
