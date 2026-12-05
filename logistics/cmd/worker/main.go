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
	done := make(chan struct{})
	go func() {
		defer close(done)
		deps.Queue.RunFailures(ctx, deps.Service.Fail)
	}()
	deps.Queue.Run(ctx, deps.Service.Process)
	<-done
}
