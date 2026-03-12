package main

import (
	"context"
	"fmt"
	"os"

	"github.com/paulsmith/attractor/internal/llm"
	"github.com/paulsmith/attractor/internal/llm/anthropic"
)

func main() {
	apiKey := os.Getenv("ANTHROPIC_API_KEY")
	if apiKey == "" {
		fmt.Fprintln(os.Stderr, "ANTHROPIC_API_KEY not set")
		os.Exit(1)
	}

	client := llm.NewClient(
		llm.WithProvider("anthropic", anthropic.New(apiKey)),
		llm.WithDefaultProvider("anthropic"),
	)

	fmt.Println("--- Streaming test ---")
	for event := range client.Stream(context.Background(), &llm.Request{
		Model:    "claude-sonnet-4-6",
		Messages: []llm.Message{llm.UserMsg("Say hello in exactly one sentence.")},
	}) {
		switch event.Type {
		case llm.EventTextDelta:
			fmt.Print(event.Delta)
		case llm.EventFinish:
			fmt.Printf("\n\n--- Done: %d input, %d output tokens ---\n",
				event.Usage.InputTokens, event.Usage.OutputTokens)
		case llm.EventError:
			fmt.Fprintf(os.Stderr, "\nError: %v\n", event.Error)
			os.Exit(1)
		}
	}

	fmt.Println("\n--- Complete test ---")
	resp, err := client.Complete(context.Background(), &llm.Request{
		Model:    "claude-sonnet-4-6",
		Messages: []llm.Message{llm.UserMsg("What is 2+2? Answer with just the number.")},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Response: %s\n", resp.Text())
	fmt.Printf("Usage: %d input, %d output tokens\n", resp.Usage.InputTokens, resp.Usage.OutputTokens)
}
