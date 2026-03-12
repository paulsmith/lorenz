package agent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const baseInstructions = `You are an autonomous coding agent. You help users by reading files, writing code, running commands, and iterating until tasks are complete.

## Guidelines
- Read before writing — understand existing code before modifying it.
- Make minimal, targeted changes. Do not refactor beyond what is needed.
- Verify your work by running tests or checking output after changes.
- If a string replacement fails due to ambiguity, include more surrounding context to make it unique.
`

const projectDocBudget = 32 * 1024

// buildSystemPrompt assembles the layered system prompt.
func buildSystemPrompt(workDir, model, suffix string) string {
	var b strings.Builder

	b.WriteString(baseInstructions)
	b.WriteString("\n")

	b.WriteString(buildEnvironmentContext(workDir, model))
	b.WriteString("\n")

	projectDocs := discoverProjectDocs(workDir)
	if projectDocs != "" {
		b.WriteString(projectDocs)
		b.WriteString("\n")
	}

	if suffix != "" {
		b.WriteString(suffix)
		b.WriteString("\n")
	}

	return b.String()
}

func buildEnvironmentContext(workDir, model string) string {
	var b strings.Builder
	b.WriteString("<environment>\n")
	fmt.Fprintf(&b, "Working directory: %s\n", workDir)

	if isJJRepo(workDir) {
		b.WriteString("Is jj repository: true\n")
		if bookmark := jjBookmark(workDir); bookmark != "" {
			fmt.Fprintf(&b, "jj bookmark: %s\n", bookmark)
		}
	} else if isGitRepo(workDir) {
		b.WriteString("Is git repository: true\n")
	}

	fmt.Fprintf(&b, "Platform: %s\n", runtime.GOOS)
	fmt.Fprintf(&b, "Today's date: %s\n", time.Now().Format("2006-01-02"))
	fmt.Fprintf(&b, "Model: %s\n", model)
	b.WriteString("</environment>\n")
	return b.String()
}

// discoverProjectDocs walks from the workspace root to workDir,
// loading AGENTS.md and CLAUDE.md at each level.
func discoverProjectDocs(workDir string) string {
	root := findWorkspaceRoot(workDir)
	if root == "" {
		// No repo found — walk up to the volume root
		root = filepath.VolumeName(workDir) + string(filepath.Separator)
	}

	dirs := pathSegments(root, workDir)

	var b strings.Builder
	totalBytes := 0
	targetFiles := []string{"AGENTS.md", "CLAUDE.md"}

	for _, dir := range dirs {
		for _, name := range targetFiles {
			path := filepath.Join(dir, name)
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			remaining := projectDocBudget - totalBytes
			if remaining <= 0 {
				break
			}
			content := string(data)
			if len(content) > remaining {
				content = content[:remaining]
				fmt.Fprintf(&b, "# %s\n%s\n[Project instructions truncated at 32KB]\n", path, content)
				totalBytes = projectDocBudget
				break
			}
			fmt.Fprintf(&b, "# %s\n%s\n\n", path, content)
			totalBytes += len(content)
		}
		if totalBytes >= projectDocBudget {
			break
		}
	}

	return b.String()
}

// pathSegments returns directories from root to target (inclusive).
func pathSegments(root, target string) []string {
	root = filepath.Clean(root)
	target = filepath.Clean(target)

	if root == target {
		return []string{root}
	}

	var dirs []string
	current := target
	for {
		dirs = append([]string{current}, dirs...)
		if current == root {
			break
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	return dirs
}

func findWorkspaceRoot(workDir string) string {
	cmd := exec.Command("jj", "workspace", "root")
	cmd.Dir = workDir
	out, err := cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	cmd = exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = workDir
	out, err = cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

func isJJRepo(workDir string) bool {
	cmd := exec.Command("jj", "workspace", "root")
	cmd.Dir = workDir
	return cmd.Run() == nil
}

func isGitRepo(workDir string) bool {
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = workDir
	return cmd.Run() == nil
}

func jjBookmark(workDir string) string {
	cmd := exec.Command("jj", "log", "-r", "@", "--no-graph", "-T", "bookmarks")
	cmd.Dir = workDir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
