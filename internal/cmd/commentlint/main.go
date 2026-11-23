package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go/scanner"
	"go/token"
)

type Violation struct {
	Path string
	Line int
	Col  int
	Text string
}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	if err := run(root, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root string, out io.Writer) error {
	violations, err := Walk(root)
	if err != nil {
		return err
	}
	if len(violations) == 0 {
		return nil
	}
	for _, v := range violations {
		if _, err := fmt.Fprintf(out, "%s:%d:%d: %s\n", v.Path, v.Line, v.Col, v.Text); err != nil {
			return err
		}
	}
	return fmt.Errorf("%d comment(s) found", len(violations))
}

func Walk(root string) ([]Violation, error) {
	var violations []Violation
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		violations = append(violations, scan(path, data)...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(violations, func(i, j int) bool {
		if violations[i].Path != violations[j].Path {
			return violations[i].Path < violations[j].Path
		}
		if violations[i].Line != violations[j].Line {
			return violations[i].Line < violations[j].Line
		}
		return violations[i].Col < violations[j].Col
	})
	return violations, nil
}

func scan(path string, data []byte) []Violation {
	fset := token.NewFileSet()
	file := fset.AddFile(path, -1, len(data))

	var s scanner.Scanner
	s.Init(file, data, nil, scanner.ScanComments)

	var out []Violation
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok != token.COMMENT {
			continue
		}
		p := file.PositionFor(pos, false)
		kind := "block comment"
		if len(lit) >= 2 && lit[0] == '/' && lit[1] == '/' {
			kind = "line comment"
		}
		out = append(out, Violation{Path: path, Line: p.Line, Col: p.Column, Text: kind})
	}
	return out
}
