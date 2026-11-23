package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"example.com/event-delivery-system/internal/adapter/memory"
	"example.com/event-delivery-system/internal/app"
)

func run(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: example <status>")
	}

	switch args[0] {
	case "status":
		svc := app.New(memory.New(map[string]string{"status": "ready"}))
		out, err := svc.Lookup(ctx, "status")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, out)
		return err
	default:
		return fmt.Errorf("unknown command: %q", args[0])
	}
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
