package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/paulsmith/attractor/internal/agent"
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

	workDir, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "getwd: %v\n", err)
		os.Exit(1)
	}

	sess := agent.New(client, workDir, agent.SessionConfig{
		Model: agent.ModelSonnet,
	})

	fmt.Printf("Agent REPL (model: %s, workdir: %s)\n", agent.ModelSonnet, workDir)
	fmt.Println("Type a message and press Enter. Ctrl-D to quit.")
	fmt.Println()

	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("> ")
		if !scanner.Scan() {
			break
		}
		input := strings.TrimSpace(scanner.Text())
		if input == "" {
			continue
		}

		sess.Submit(input)
		drainEvents(sess)
		fmt.Println()
	}

	sess.Close()
	fmt.Println()
}

func drainEvents(sess *agent.Session) {
	for ev := range sess.Events() {
		switch ev.Kind {
		case agent.EventAssistantTextDelta:
			fmt.Print(ev.Data.Text)
		case agent.EventToolCallStart:
			fmt.Printf("\n[tool: %s]\n", ev.Data.ToolName)
		case agent.EventToolCallEnd:
			if ev.Data.ToolError != "" {
				fmt.Printf("[error: %s]\n", ev.Data.ToolError)
			}
		case agent.EventError:
			fmt.Fprintf(os.Stderr, "\nerror: %s\n", ev.Data.Text)
		case agent.EventSessionEnd:
			fmt.Println()
			return
		}
	}
}
