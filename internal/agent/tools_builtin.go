package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/paulsmith/attractor/internal/llm"
)

// Default timeouts for shell commands.
const (
	defaultCommandTimeout = 10 * time.Second
	maxCommandTimeout     = 10 * time.Minute
)

// toolReadFile reads a file and returns line-numbered content.
func toolReadFile(_ context.Context, args json.RawMessage, workDir string) (string, error) {
	var p struct {
		FilePath string `json:"file_path"`
		Offset   int    `json:"offset"`
		Limit    int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if p.Limit == 0 {
		p.Limit = 2000
	}
	path := resolvePath(p.FilePath, workDir)

	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}

	lines := strings.Split(string(data), "\n")
	// Remove trailing empty line from final newline
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	start := 0
	if p.Offset > 0 {
		start = p.Offset - 1
	}
	if start > len(lines) {
		start = len(lines)
	}
	end := start + p.Limit
	if end > len(lines) {
		end = len(lines)
	}

	var b strings.Builder
	for i := start; i < end; i++ {
		fmt.Fprintf(&b, "%d | %s\n", i+1, lines[i])
	}
	return b.String(), nil
}

// toolWriteFile writes content to a file, creating parent dirs as needed.
func toolWriteFile(_ context.Context, args json.RawMessage, workDir string) (string, error) {
	var p struct {
		FilePath string `json:"file_path"`
		Content  string `json:"content"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	path := resolvePath(p.FilePath, workDir)

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(p.Content), 0644); err != nil {
		return "", err
	}
	return fmt.Sprintf("Wrote %d bytes to %s", len(p.Content), p.FilePath), nil
}

// toolEditFile replaces exact string matches in a file.
func toolEditFile(_ context.Context, args json.RawMessage, workDir string) (string, error) {
	var p struct {
		FilePath   string `json:"file_path"`
		OldString  string `json:"old_string"`
		NewString  string `json:"new_string"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	path := resolvePath(p.FilePath, workDir)

	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	content := string(data)

	count := strings.Count(content, p.OldString)
	if count == 0 {
		return "", fmt.Errorf("old_string not found in %s", p.FilePath)
	}
	if count > 1 && !p.ReplaceAll {
		return "", fmt.Errorf("old_string matches %d times in %s (use replace_all=true or provide more context)", count, p.FilePath)
	}

	var newContent string
	if p.ReplaceAll {
		newContent = strings.ReplaceAll(content, p.OldString, p.NewString)
	} else {
		newContent = strings.Replace(content, p.OldString, p.NewString, 1)
		count = 1
	}

	if err := os.WriteFile(path, []byte(newContent), 0644); err != nil {
		return "", err
	}
	s := "s"
	if count == 1 {
		s = ""
	}
	return fmt.Sprintf("%d replacement%s made in %s", count, s, p.FilePath), nil
}

// toolShell executes a shell command with timeout and process group management.
func toolShell(ctx context.Context, args json.RawMessage, workDir string) (string, error) {
	var p struct {
		Command     string `json:"command"`
		TimeoutMs   int    `json:"timeout_ms"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}

	timeout := defaultCommandTimeout
	if p.TimeoutMs > 0 {
		timeout = time.Duration(p.TimeoutMs) * time.Millisecond
		if timeout > maxCommandTimeout {
			timeout = maxCommandTimeout
		}
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", p.Command)
	cmd.Dir = workDir
	cmd.Env = filterEnvVars()
	cmd.Stdin = nil // /dev/null — prevents hanging on interactive input
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	start := time.Now()
	output, err := cmd.CombinedOutput()
	duration := time.Since(start)

	var result strings.Builder
	if len(output) > 0 {
		result.Write(output)
		if output[len(output)-1] != '\n' {
			result.WriteByte('\n')
		}
	}

	exitCode := 0
	timedOut := ctx.Err() != nil

	if timedOut {
		if cmd.Process != nil {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		fmt.Fprintf(&result, "[ERROR: Command timed out after %dms. Partial output is shown above. You can retry with a longer timeout by setting the timeout_ms parameter.]\n", timeout.Milliseconds())
	} else if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}
	}

	fmt.Fprintf(&result, "exit code: %d | duration: %dms", exitCode, duration.Milliseconds())
	if timedOut {
		result.WriteString(" | timed out")
	}

	return result.String(), nil
}

// toolGrep searches files by regex pattern.
func toolGrep(_ context.Context, args json.RawMessage, workDir string) (string, error) {
	var p struct {
		Pattern         string `json:"pattern"`
		Path            string `json:"path"`
		GlobFilter      string `json:"glob_filter"`
		CaseInsensitive bool   `json:"case_insensitive"`
		MaxResults      int    `json:"max_results"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if p.MaxResults == 0 {
		p.MaxResults = 100
	}
	searchPath := p.Path
	if searchPath == "" {
		searchPath = workDir
	}
	if !filepath.IsAbs(searchPath) {
		searchPath = filepath.Join(workDir, searchPath)
	}

	pattern := p.Pattern
	if p.CaseInsensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("invalid regex: %w", err)
	}

	var matches []string
	filepath.WalkDir(searchPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if len(matches) >= p.MaxResults {
			return fs.SkipAll
		}
		if p.GlobFilter != "" {
			matched, _ := filepath.Match(p.GlobFilter, d.Name())
			if !matched {
				return nil
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		relPath, _ := filepath.Rel(workDir, path)
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			if re.MatchString(line) {
				matches = append(matches, fmt.Sprintf("%s:%d: %s", relPath, i+1, line))
				if len(matches) >= p.MaxResults {
					return fs.SkipAll
				}
			}
		}
		return nil
	})

	if len(matches) == 0 {
		return "No matches found.", nil
	}
	return strings.Join(matches, "\n"), nil
}

// toolGlob finds files by glob pattern, sorted by mtime descending.
func toolGlob(_ context.Context, args json.RawMessage, workDir string) (string, error) {
	var p struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	searchPath := p.Path
	if searchPath == "" {
		searchPath = workDir
	}
	if !filepath.IsAbs(searchPath) {
		searchPath = filepath.Join(workDir, searchPath)
	}

	type fileEntry struct {
		path  string
		mtime time.Time
	}
	var entries []fileEntry

	filepath.WalkDir(searchPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		matched, _ := filepath.Match(p.Pattern, d.Name())
		if !matched {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		relPath, _ := filepath.Rel(workDir, path)
		entries = append(entries, fileEntry{path: relPath, mtime: info.ModTime()})
		return nil
	})

	if len(entries) == 0 {
		return "No matches found.", nil
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].mtime.After(entries[j].mtime)
	})

	var result strings.Builder
	for _, e := range entries {
		fmt.Fprintln(&result, e.path)
	}
	return strings.TrimSpace(result.String()), nil
}

// registerBuiltinTools registers all built-in tools on the registry.
func registerBuiltinTools(reg *toolRegistry) {
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "read_file",
			Description: "Read a file and return its contents with line numbers.",
			Parameters:  json.RawMessage(`{"type":"object","required":["file_path"],"properties":{"file_path":{"type":"string","description":"Path to the file to read"},"offset":{"type":"integer","description":"Line number to start reading from (1-based)"},"limit":{"type":"integer","description":"Maximum number of lines to read (default: 2000)"}}}`),
		},
		executor: toolReadFile,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "write_file",
			Description: "Write content to a file, creating parent directories as needed.",
			Parameters:  json.RawMessage(`{"type":"object","required":["file_path","content"],"properties":{"file_path":{"type":"string","description":"Path to write to"},"content":{"type":"string","description":"Content to write"}}}`),
		},
		executor: toolWriteFile,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "edit_file",
			Description: "Replace an exact string match in a file. old_string must match exactly and uniquely (or use replace_all).",
			Parameters:  json.RawMessage(`{"type":"object","required":["file_path","old_string","new_string"],"properties":{"file_path":{"type":"string","description":"Path to the file"},"old_string":{"type":"string","description":"Exact string to find"},"new_string":{"type":"string","description":"Replacement string"},"replace_all":{"type":"boolean","description":"Replace all occurrences (default: false)"}}}`),
		},
		executor: toolEditFile,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "shell",
			Description: "Execute a shell command. Stdin is closed; interactive commands will fail.",
			Parameters:  json.RawMessage(`{"type":"object","required":["command"],"properties":{"command":{"type":"string","description":"Shell command to execute"},"timeout_ms":{"type":"integer","description":"Timeout in milliseconds (default: 10000, max: 600000)"},"description":{"type":"string","description":"Brief description of what the command does"}}}`),
		},
		executor: toolShell,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "grep",
			Description: "Search file contents by regex pattern.",
			Parameters:  json.RawMessage(`{"type":"object","required":["pattern"],"properties":{"pattern":{"type":"string","description":"Regex pattern to search for"},"path":{"type":"string","description":"Directory or file to search (default: working directory)"},"glob_filter":{"type":"string","description":"Only search files matching this glob"},"case_insensitive":{"type":"boolean","description":"Case-insensitive search (default: false)"},"max_results":{"type":"integer","description":"Maximum results (default: 100)"}}}`),
		},
		executor: toolGrep,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "glob",
			Description: "Find files matching a glob pattern, sorted by modification time (newest first).",
			Parameters:  json.RawMessage(`{"type":"object","required":["pattern"],"properties":{"pattern":{"type":"string","description":"Glob pattern to match"},"path":{"type":"string","description":"Directory to search (default: working directory)"}}}`),
		},
		executor: toolGlob,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "spawn_agent",
			Description: "Spawn a subagent for a scoped task. The subagent runs autonomously with its own conversation.",
			Parameters:  json.RawMessage(`{"type":"object","required":["task"],"properties":{"task":{"type":"string","description":"Task description for the subagent"},"working_dir":{"type":"string","description":"Working directory (default: parent's)"},"model":{"type":"string","description":"Model override"},"reasoning_effort":{"type":"string","description":"Reasoning effort: low, medium, high"},"max_turns":{"type":"integer","description":"Maximum turns for the subagent"}}}`),
		},
		executor: nil, // dispatched specially via session
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "send_input",
			Description: "Send a follow-up message to a running subagent.",
			Parameters:  json.RawMessage(`{"type":"object","required":["agent_id","message"],"properties":{"agent_id":{"type":"string","description":"ID of the subagent"},"message":{"type":"string","description":"Message to send"}}}`),
		},
		executor: nil,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "wait",
			Description: "Wait for a subagent to complete and return its output.",
			Parameters:  json.RawMessage(`{"type":"object","required":["agent_id"],"properties":{"agent_id":{"type":"string","description":"ID of the subagent to wait for"}}}`),
		},
		executor: nil,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "close_agent",
			Description: "Terminate a running subagent.",
			Parameters:  json.RawMessage(`{"type":"object","required":["agent_id"],"properties":{"agent_id":{"type":"string","description":"ID of the subagent to close"}}}`),
		},
		executor: nil,
	})
}

func resolvePath(path, workDir string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(workDir, path)
}

// filterEnvVars returns environment variables with sensitive values removed.
func filterEnvVars() []string {
	sensitivePatterns := []string{"_API_KEY", "_SECRET", "_TOKEN", "_PASSWORD", "_CREDENTIAL"}
	safeVars := map[string]bool{
		"PATH": true, "HOME": true, "USER": true, "SHELL": true,
		"LANG": true, "TERM": true, "TMPDIR": true,
		"GOPATH": true, "GOROOT": true, "CARGO_HOME": true, "NVM_DIR": true,
	}

	var filtered []string
	for _, env := range os.Environ() {
		name, _, _ := strings.Cut(env, "=")
		upper := strings.ToUpper(name)

		if safeVars[name] {
			filtered = append(filtered, env)
			continue
		}

		sensitive := false
		for _, pattern := range sensitivePatterns {
			if strings.Contains(upper, pattern) {
				sensitive = true
				break
			}
		}
		if !sensitive {
			filtered = append(filtered, env)
		}
	}
	return filtered
}
