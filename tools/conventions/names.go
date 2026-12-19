// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"fmt"
	"go/ast"
	"go/token"
)

// minNameLen is the shortest name that a declaration can use.
const minNameLen = 3

// shortNames are the only names shorter than minNameLen.
var shortNames = map[string]bool{
	"_": true, "i": true, "j": true, "ok": true,
	"id": true, "db": true, "err": true,
}

// checkNames reports declared names that are too short to understand.
func checkNames(fset *token.FileSet, file *ast.File) []string {
	var problems []string
	report := func(ident *ast.Ident) {
		if ident == nil || len(ident.Name) >= minNameLen || shortNames[ident.Name] {
			return
		}
		pos := fset.Position(ident.Pos())
		problems = append(problems, fmt.Sprintf(
			"%s:%d:%d: name %q is too short, use %d or more letters",
			pos.Filename, pos.Line, pos.Column, ident.Name, minNameLen))
	}
	ast.Inspect(file, func(node ast.Node) bool {
		for _, ident := range declared(node) {
			report(ident)
		}
		return true
	})
	return problems
}

// declared returns the names that a node declares.
func declared(node ast.Node) []*ast.Ident {
	switch decl := node.(type) {
	case *ast.AssignStmt:
		return defined(decl.Tok, decl.Lhs...)
	case *ast.RangeStmt:
		return defined(decl.Tok, decl.Key, decl.Value)
	case *ast.ValueSpec:
		return decl.Names
	case *ast.Field:
		return fieldNames(decl)
	case *ast.TypeSpec:
		return []*ast.Ident{decl.Name}
	case *ast.FuncDecl:
		return []*ast.Ident{decl.Name}
	case *ast.ImportSpec:
		return []*ast.Ident{decl.Name}
	case *ast.LabeledStmt:
		return []*ast.Ident{decl.Label}
	}
	return nil
}

// defined returns the identifiers that a := statement declares.
func defined(tok token.Token, exprs ...ast.Expr) []*ast.Ident {
	if tok != token.DEFINE {
		return nil
	}
	var idents []*ast.Ident
	for _, expr := range exprs {
		if ident, ok := expr.(*ast.Ident); ok {
			idents = append(idents, ident)
		}
	}
	return idents
}

// fieldNames allows the name t only for a *testing.T parameter.
func fieldNames(field *ast.Field) []*ast.Ident {
	if !isTestingT(field.Type) {
		return field.Names
	}
	var idents []*ast.Ident
	for _, ident := range field.Names {
		if ident.Name != "t" {
			idents = append(idents, ident)
		}
	}
	return idents
}

func isTestingT(expr ast.Expr) bool {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "testing" && sel.Sel.Name == "T"
}
