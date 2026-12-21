// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"fmt"
	"go/ast"
	"go/token"
)

// checkLoops finds a loop that appends but has no range and no counter.
// A mutant can make such a loop endless, and it then fills the memory.
func checkLoops(fset *token.FileSet, file *ast.File) []string {
	var problems []string
	ast.Inspect(file, func(node ast.Node) bool {
		loop, ok := node.(*ast.ForStmt)
		if ok && (loop.Init == nil || loop.Post == nil) && appends(loop.Body) {
			problems = append(problems, fmt.Sprintf("%s: loop appends without range or counter, "+
				"so it can grow without end. Use range, or init; condition; post", fset.Position(loop.For)))
		}
		return true
	})
	return problems
}

// appends reports if the block calls append.
func appends(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			name, named := call.Fun.(*ast.Ident)
			found = found || named && name.Name == "append"
		}
		return !found
	})
	return found
}
