// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Limits for comments in Go code.
const (
	maxCommentLines = 3
	maxCommentCols  = 80
)

var header = []string{
	"// SPDX-License-Identifier: AGPL-3.0-or-later",
	"// Copyright (C) ",
}

// holder is the copyright holder that the header must name.
const holder = "Tymoteusz Stępień <t.stepien@fireside.sh>"

// skipDirs are not project code.
var skipDirs = map[string]bool{".git": true, "third_party": true, "bin": true}

func checkCode(root string) ([]string, error) {
	var problems []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && skipDirs[entry.Name()] {
			return filepath.SkipDir
		}
		check := checkerOf(path)
		if entry.IsDir() || check == nil {
			return nil
		}
		fileProblems, err := check(path)
		problems = append(problems, fileProblems...)
		return err
	})
	return problems, err
}

// checkerOf returns the check for a file, or nil if it has none.
func checkerOf(path string) func(string) ([]string, error) {
	switch {
	case strings.HasSuffix(path, ".go"):
		return checkFile
	case strings.HasSuffix(filepath.ToSlash(filepath.Dir(path)), workflowDir):
		return checkWorkflow
	}
	return nil
}

func checkFile(path string) ([]string, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	problems := checkHeader(path, string(src))
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	problems = append(problems, checkNames(fset, file)...)
	if !strings.HasSuffix(path, "_test.go") {
		problems = append(problems, checkLoops(fset, file)...)
	}
	lines := strings.Split(string(src), "\n")
	for _, group := range file.Comments {
		problems = append(problems, checkGroup(fset, group, lines)...)
	}
	return problems, nil
}

func checkHeader(path, src string) []string {
	lines := strings.SplitN(src, "\n", len(header)+1)
	for i, want := range header {
		if i >= len(lines) || !strings.HasPrefix(lines[i], want) {
			return []string{fmt.Sprintf("%s:%d: missing license header %q", path, i+1, want)}
		}
	}
	if !strings.HasSuffix(lines[len(header)-1], " "+holder) {
		return []string{fmt.Sprintf("%s:%d: copyright must name %s", path, len(header), holder)}
	}
	return nil
}

func checkGroup(fset *token.FileSet, group *ast.CommentGroup, lines []string) []string {
	var problems []string
	start := fset.Position(group.Pos())
	end := fset.Position(group.End())
	if isHeader(group) {
		return nil
	}
	if count := end.Line - start.Line + 1; count > maxCommentLines {
		problems = append(problems, fmt.Sprintf(
			"%s:%d: comment has %d lines, max %d", start.Filename, start.Line, count, maxCommentLines))
	}
	for line := start.Line; line <= end.Line; line++ {
		if cols := utf8.RuneCountInString(expandTabs(lines[line-1])); cols > maxCommentCols {
			problems = append(problems, fmt.Sprintf(
				"%s:%d: comment line has %d columns, max %d", start.Filename, line, cols, maxCommentCols))
		}
	}
	return problems
}

func isHeader(group *ast.CommentGroup) bool {
	return len(group.List) > 0 && strings.HasPrefix(group.List[0].Text, header[0])
}

// expandTabs counts a tab as 4 columns, like gofmt output in most editors.
func expandTabs(text string) string { return strings.ReplaceAll(text, "\t", "    ") }
