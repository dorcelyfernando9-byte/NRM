package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"nrm/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app, err := cli.NewApp()
	if err != nil {
		fmt.Fprintf(os.Stderr, "nrm: %v\n", err)
		os.Exit(1)
	}

	code := app.Execute(ctx, os.Args[1:])
	os.Exit(code)
}
