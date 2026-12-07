package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"azpipe/internal/azuredevops"
)

func followBuild(c *azuredevops.Client, id int) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	checkCompleted := func() (bool, error) {
		state, result, err := status(c, id)
		if err != nil {
			return false, err
		}
		if !strings.EqualFold(state, "completed") {
			return false, nil
		}
		fmt.Printf("Run: %d | Status: %s | Result: %s\n", id, state, result)
		if !strings.EqualFold(result, "succeeded") {
			return true, fmt.Errorf("run completed: %s", result)
		}
		return true, nil
	}
	if done, err := checkCompleted(); done || err != nil {
		return err
	}
	fmt.Printf("Following run %d via SignalR (Ctrl+C to stop)\n", id)
	streamDone := make(chan error, 1)
	go func() {
		streamDone <- c.StreamBuild(ctx, id, func(event azuredevops.LiveLines) {
			for _, line := range event.Lines {
				fmt.Println(line)
			}
		})
	}()
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-streamDone:
			if ctx.Err() != nil {
				return nil
			}
			return err
		case <-ticker.C:
			done, err := checkCompleted()
			if err != nil {
				return err
			}
			if done {
				// Give in-flight SignalR messages a moment to reach stdout.
				select {
				case <-time.After(time.Second):
				case <-ctx.Done():
					return nil
				}
				return nil
			}
		}
	}
}
