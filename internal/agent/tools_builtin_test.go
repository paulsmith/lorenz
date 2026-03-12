package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadFileBasic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0644)

	args, _ := json.Marshal(map[string]any{"file_path": path})
	result, err := toolReadFile(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "1 | line1") {
		t.Fatalf("expected line-numbered output, got: %s", result)
	}
	if !strings.Contains(result, "2 | line2") {
		t.Fatalf("missing line 2, got: %s", result)
	}
}

func TestReadFileWithOffset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	lines := "line1\nline2\nline3\nline4\nline5\n"
	os.WriteFile(path, []byte(lines), 0644)

	args, _ := json.Marshal(map[string]any{"file_path": path, "offset": 3, "limit": 2})
	result, err := toolReadFile(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "3 | line3") {
		t.Fatalf("expected line 3, got: %s", result)
	}
	if strings.Contains(result, "5 | line5") {
		t.Fatal("should not include line 5 with limit=2")
	}
}

func TestReadFileNotFound(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"file_path": filepath.Join(dir, "nope.txt")})
	_, err := toolReadFile(context.Background(), args, dir)
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestWriteFileCreatesParentDirs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "deep", "file.txt")
	args, _ := json.Marshal(map[string]any{"file_path": path, "content": "hello"})
	result, err := toolWriteFile(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "5 bytes") {
		t.Fatalf("unexpected result: %s", result)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "hello" {
		t.Fatalf("file content: %q", data)
	}
}

func TestEditFileReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	os.WriteFile(path, []byte("func main() {\n\tfmt.Println(\"hello\")\n}\n"), 0644)

	args, _ := json.Marshal(map[string]any{
		"file_path":  path,
		"old_string": "fmt.Println(\"hello\")",
		"new_string": "fmt.Println(\"world\")",
	})
	result, err := toolEditFile(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "1 replacement") {
		t.Fatalf("unexpected result: %s", result)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "world") {
		t.Fatalf("edit not applied: %s", data)
	}
}

func TestEditFileNotFound(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{
		"file_path":  filepath.Join(dir, "nope.go"),
		"old_string": "x",
		"new_string": "y",
	})
	_, err := toolEditFile(context.Background(), args, dir)
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestEditFileOldStringNotFound(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	os.WriteFile(path, []byte("existing content"), 0644)

	args, _ := json.Marshal(map[string]any{
		"file_path":  path,
		"old_string": "nonexistent",
		"new_string": "replacement",
	})
	_, err := toolEditFile(context.Background(), args, dir)
	if err == nil {
		t.Fatal("expected error when old_string not found")
	}
}

func TestEditFileAmbiguousMatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	os.WriteFile(path, []byte("foo bar foo"), 0644)

	args, _ := json.Marshal(map[string]any{
		"file_path":  path,
		"old_string": "foo",
		"new_string": "baz",
	})
	_, err := toolEditFile(context.Background(), args, dir)
	if err == nil {
		t.Fatal("expected error for ambiguous match (2 occurrences, replace_all=false)")
	}
}

func TestEditFileReplaceAll(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	os.WriteFile(path, []byte("foo bar foo"), 0644)

	args, _ := json.Marshal(map[string]any{
		"file_path":   path,
		"old_string":  "foo",
		"new_string":  "baz",
		"replace_all": true,
	})
	result, err := toolEditFile(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "2 replacement") {
		t.Fatalf("expected 2 replacements, got: %s", result)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "baz bar baz" {
		t.Fatalf("got: %q", data)
	}
}

func TestShellBasic(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"command": "echo hello"})
	result, err := toolShell(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "hello") {
		t.Fatalf("expected 'hello' in output, got: %s", result)
	}
	if !strings.Contains(result, "exit code: 0") {
		t.Fatalf("expected exit code 0, got: %s", result)
	}
}

func TestShellNonZeroExit(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"command": "exit 42"})
	result, err := toolShell(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected Go error: %v", err)
	}
	if !strings.Contains(result, "exit code: 42") {
		t.Fatalf("expected exit code 42, got: %s", result)
	}
}

func TestShellTimeout(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"command": "sleep 60", "timeout_ms": 500})
	result, err := toolShell(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected Go error: %v", err)
	}
	if !strings.Contains(result, "timed out") {
		t.Fatalf("expected timeout message, got: %s", result)
	}
}

func TestShellStdinClosed(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"command": "read -t 1 line", "timeout_ms": 3000})
	result, err := toolShell(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected Go error: %v", err)
	}
	if !strings.Contains(result, "exit code:") {
		t.Fatalf("expected exit code, got: %s", result)
	}
}

func TestGrepBasic(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello world\nfoo bar\nhello again"), 0644)

	args, _ := json.Marshal(map[string]any{"pattern": "hello", "path": dir})
	result, err := toolGrep(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "hello world") {
		t.Fatalf("expected match, got: %s", result)
	}
	if strings.Contains(result, "foo bar") {
		t.Fatal("should not match non-matching line")
	}
}

func TestGrepCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("Hello World\nfoo"), 0644)

	args, _ := json.Marshal(map[string]any{"pattern": "hello", "path": dir, "case_insensitive": true})
	result, err := toolGrep(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "Hello World") {
		t.Fatalf("case-insensitive match failed, got: %s", result)
	}
}

func TestGrepNoMatch(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("nothing here"), 0644)

	args, _ := json.Marshal(map[string]any{"pattern": "zzzzz", "path": dir})
	result, err := toolGrep(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "No matches found." {
		t.Fatalf("expected no matches message, got: %s", result)
	}
}

func TestGlobBasic(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main"), 0644)
	os.WriteFile(filepath.Join(dir, "util.go"), []byte("package main"), 0644)
	os.WriteFile(filepath.Join(dir, "readme.md"), []byte("# Readme"), 0644)

	args, _ := json.Marshal(map[string]any{"pattern": "*.go", "path": dir})
	result, err := toolGlob(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "main.go") || !strings.Contains(result, "util.go") {
		t.Fatalf("expected .go files, got: %s", result)
	}
	if strings.Contains(result, "readme.md") {
		t.Fatal("should not match .md files")
	}
}

func TestGlobNoMatch(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"pattern": "*.xyz", "path": dir})
	result, err := toolGlob(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "No matches found." {
		t.Fatalf("expected no matches, got: %s", result)
	}
}

func TestRegisterBuiltinTools(t *testing.T) {
	reg := newToolRegistry()
	registerBuiltinTools(reg)

	expected := []string{"read_file", "write_file", "edit_file", "shell", "grep", "glob"}
	for _, name := range expected {
		if reg.get(name) == nil {
			t.Errorf("built-in tool %q not registered", name)
		}
	}
	defs := reg.definitions()
	if len(defs) < len(expected) {
		t.Fatalf("got %d definitions, want at least %d", len(defs), len(expected))
	}
}
