package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEnvironmentContext(t *testing.T) {
	ctx := buildEnvironmentContext("/tmp/project", "claude-sonnet-4-20250514")
	if !strings.Contains(ctx, "Working directory: /tmp/project") {
		t.Fatal("missing working directory")
	}
	if !strings.Contains(ctx, "Platform: "+runtime.GOOS) {
		t.Fatalf("missing platform, got: %s", ctx)
	}
	if !strings.Contains(ctx, "Model: claude-sonnet-4-20250514") {
		t.Fatal("missing model")
	}
	if !strings.Contains(ctx, "Today's date:") {
		t.Fatal("missing date")
	}
}

func TestDiscoverProjectDocsEmpty(t *testing.T) {
	dir := t.TempDir()
	docs := discoverProjectDocs(dir)
	if docs != "" {
		t.Fatalf("expected empty docs for dir with no CLAUDE.md, got %q", docs)
	}
}

func TestDiscoverProjectDocsCLAUDEmd(t *testing.T) {
	dir := t.TempDir()
	content := "# Project Instructions\nDo good work."
	os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(content), 0644)

	docs := discoverProjectDocs(dir)
	if !strings.Contains(docs, "Do good work") {
		t.Fatalf("expected CLAUDE.md content, got %q", docs)
	}
	if !strings.Contains(docs, "CLAUDE.md") {
		t.Fatal("expected source path header")
	}
}

func TestDiscoverProjectDocsAGENTSmd(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("agent rules"), 0644)

	docs := discoverProjectDocs(dir)
	if !strings.Contains(docs, "agent rules") {
		t.Fatalf("expected AGENTS.md content, got %q", docs)
	}
}

func TestDiscoverProjectDocsSubdirectory(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "src", "pkg")
	os.MkdirAll(sub, 0755)

	os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("root instructions"), 0644)
	os.WriteFile(filepath.Join(sub, "CLAUDE.md"), []byte("pkg instructions"), 0644)

	docs := discoverProjectDocs(sub)
	if !strings.Contains(docs, "root instructions") {
		t.Fatal("missing root CLAUDE.md")
	}
	if !strings.Contains(docs, "pkg instructions") {
		t.Fatal("missing subdirectory CLAUDE.md")
	}
	rootIdx := strings.Index(docs, "root instructions")
	subIdx := strings.Index(docs, "pkg instructions")
	if rootIdx > subIdx {
		t.Fatal("root should appear before subdirectory")
	}
}

func TestDiscoverProjectDocsBudget(t *testing.T) {
	dir := t.TempDir()
	bigContent := strings.Repeat("x", 40000)
	os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(bigContent), 0644)

	docs := discoverProjectDocs(dir)
	if !strings.Contains(docs, "[Project instructions truncated at 32KB]") {
		t.Fatal("missing truncation marker")
	}
	if len(docs) > 33000 {
		t.Fatalf("docs too long after budget: %d", len(docs))
	}
}

func TestBuildSystemPrompt(t *testing.T) {
	dir := t.TempDir()
	prompt := buildSystemPrompt(dir, "claude-sonnet-4-20250514", "user suffix")
	if !strings.Contains(prompt, "Working directory:") {
		t.Fatal("missing environment context")
	}
	if !strings.Contains(prompt, "user suffix") {
		t.Fatal("missing user suffix")
	}
}
