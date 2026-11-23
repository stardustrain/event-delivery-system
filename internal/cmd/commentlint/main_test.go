package main

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func countByPath(vs []Violation, name string) int {
	n := 0
	for _, v := range vs {
		if filepath.Base(v.Path) == name {
			n++
		}
	}
	return n
}

func TestScanLineComment(t *testing.T) {
	vs := scan("x.go", []byte("package p\n// an ordinary line comment\nvar a = 1\n"))
	if len(vs) != 1 {
		t.Fatalf("got %d violations, want 1", len(vs))
	}
	if vs[0].Line != 2 {
		t.Fatalf("line = %d, want 2", vs[0].Line)
	}
}

func TestScanBlockComment(t *testing.T) {
	vs := scan("x.go", []byte("package p\n/* a block comment */\nvar a = 1\n"))
	if len(vs) != 1 {
		t.Fatalf("got %d violations, want 1", len(vs))
	}
	if vs[0].Line != 2 {
		t.Fatalf("line = %d, want 2", vs[0].Line)
	}
}

func TestScanEmptyBlock(t *testing.T) {
	vs := scan("x.go", []byte("package p\nvar X = 1 /**/\n"))
	if len(vs) != 1 {
		t.Fatalf("got %d violations, want 1", len(vs))
	}
	if vs[0].Line != 2 {
		t.Fatalf("line = %d, want 2", vs[0].Line)
	}
}

func TestScanShortBlock(t *testing.T) {
	vs := scan("x.go", []byte("package p\nvar X = 1 /*x*/\n"))
	if len(vs) != 1 {
		t.Fatalf("got %d violations, want 1", len(vs))
	}
	if vs[0].Line != 2 {
		t.Fatalf("line = %d, want 2", vs[0].Line)
	}
}

func TestScanMultilineBlockStartLine(t *testing.T) {
	vs := scan("x.go", []byte("package p\n/* line1\nline2\nline3 */\nvar a = 1\n"))
	if len(vs) != 1 {
		t.Fatalf("got %d violations, want 1", len(vs))
	}
	if vs[0].Line != 2 {
		t.Fatalf("start line = %d, want 2", vs[0].Line)
	}
}

func TestScanDirective(t *testing.T) {
	src := "package p\n//go:build ignore\n//go:embed data.txt\n//go:generate do\n//nolint\nvar a = 1\n"
	vs := scan("x.go", []byte(src))
	if len(vs) != 4 {
		t.Fatalf("got %d violations, want 4", len(vs))
	}
}

func TestScanLineTagDoesNotSpoofLocation(t *testing.T) {
	src := "package p\n//line 9:1\nvar a = 1 // trailing\n"
	vs := scan("x.go", []byte(src))
	if len(vs) != 2 {
		t.Fatalf("got %d violations, want 2", len(vs))
	}
	if vs[0].Line != 2 || vs[1].Line != 3 {
		t.Fatalf("lines = %d,%d, want physical 2,3 (//line must not spoof)", vs[0].Line, vs[1].Line)
	}
}

func TestScanCommentLikeStringsPass(t *testing.T) {
	src := "package p\n" +
		"var a = \"// not a comment in a string\"\n" +
		"var b = \"/* also fine */\"\n" +
		"var c = `raw string with // and /* inside`\n" +
		"var d = 'x'\n"
	vs := scan("x.go", []byte(src))
	if len(vs) != 0 {
		t.Fatalf("comment-like strings must pass, got %v", vs)
	}
}

func TestWalkSkipsGitMetadata(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "ok.go", "package p\nvar a = 1\n")
	write(t, dir, "ok_test.go", "package p\n// should still be scanned\nfunc T(){}\n")
	write(t, dir, "skip.md", "# // not go\n")
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	write(t, gitDir, "config", "// git metadata must be ignored\n")
	vs, err := Walk(dir)
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if got := countByPath(vs, "ok.go"); got != 0 {
		t.Fatalf("ok.go should be clean, got %d", got)
	}
	if got := countByPath(vs, "ok_test.go"); got != 1 {
		t.Fatalf("ok_test.go should report 1 comment, got %d", got)
	}
	if got := countByPath(vs, ".git/config"); got != 0 {
		t.Fatalf(".git must be ignored, got %d", got)
	}
}

func TestWalkScansVendorAndNested(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "top.go", "package p\nvar a = 1\n")
	ne := filepath.Join(dir, "vendor", "dep")
	if err := os.MkdirAll(ne, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	write(t, ne, "dep.go", "package dep\n// vendor comment\nvar a = 1\n")
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	write(t, sub, "nested_test.go", "package sub\n// nested test comment\nfunc T(){}\n")
	vs, err := Walk(dir)
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if got := countByPath(vs, "dep.go"); got != 1 {
		t.Fatalf("vendor/dep.go should be scanned, got %d", got)
	}
	if got := countByPath(vs, "nested_test.go"); got != 1 {
		t.Fatalf("nested test should be scanned, got %d", got)
	}
}

func TestWalkFindsComments(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "bad.go", "package p\n// bad\nvar a = 1\n")
	vs, err := Walk(dir)
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if len(vs) != 1 {
		t.Fatalf("got %d violations, want 1", len(vs))
	}
}
