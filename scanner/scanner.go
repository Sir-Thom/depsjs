package scanner

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Sir-Thom/depdetector/deprecations"
	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
)

type Finding struct {
	File       string                `json:"file"`
	Line       int                   `json:"line"`
	Column     int                   `json:"column,omitempty"`
	Pattern    string                `json:"pattern"`
	Message    string                `json:"message"`
	Severity   deprecations.Severity `json:"severity"`
	Suggestion string                `json:"suggestion,omitempty"`
}

type ParseError struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

type ScanResult struct {
	Findings    []Finding    `json:"findings"`
	ParseErrors []ParseError `json:"parse_errors,omitempty"`
}

// WalkDir returns all JavaScript/TypeScript files, respecting ignore patterns.
func WalkDir(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == "node_modules" || strings.HasPrefix(name, ".") || name == "dist" || name == "build" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".js" || ext == ".jsx" || ext == ".ts" || ext == ".tsx" || ext == ".mjs" || ext == ".cjs" {
			files = append(files, path)
		}
		return nil
	})
	return files, err
}

// ScanFiles concurrently scans multiple files.
func ScanFiles(files []string, rules []*deprecations.Rule, workers int) ScanResult {
	var wg sync.WaitGroup
	findingsCh := make(chan Finding, 100)
	errorsCh := make(chan ParseError, 100)
	fileCh := make(chan string, len(files))

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for file := range fileCh {
				findings, errs := ScanFile(file, rules)
				for _, f := range findings {
					findingsCh <- f
				}
				for _, e := range errs {
					errorsCh <- e
				}
			}
		}()
	}

	for _, f := range files {
		fileCh <- f
	}
	close(fileCh)
	wg.Wait()
	close(findingsCh)
	close(errorsCh)

	var result ScanResult
	for f := range findingsCh {
		result.Findings = append(result.Findings, f)
	}
	for e := range errorsCh {
		result.ParseErrors = append(result.ParseErrors, e)
	}
	return result
}

// ScanFile parses a file and returns deprecation findings and parse errors.
func ScanFile(path string, rules []*deprecations.Rule) ([]Finding, []ParseError) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, []ParseError{{File: path, Message: err.Error()}}
	}

	program, err := parser.ParseFile(nil, path, string(data), 0)
	if err != nil {
		return nil, []ParseError{{File: path, Message: err.Error()}}
	}

	// Build import/require map for scope resolution
	scope := NewScope(nil)
	extractImportsAndRequires(program, scope)

	var findings []Finding

	// Walk AST with scope tracking
	walkAST(program, scope, func(n ast.Node, currentScope *Scope) bool {
		switch node := n.(type) {
		case *ast.CallExpression:
			handleCallExpression(node, currentScope, program, path, &findings, rules)
		case *ast.DotExpression:
			handleDotExpression(node, currentScope, program, path, &findings, rules)
		}
		return true
	})

	return findings, nil
}

func handleCallExpression(call *ast.CallExpression, scope *Scope, program *ast.Program, file string, findings *[]Finding, rules []*deprecations.Rule) {
	switch callee := call.Callee.(type) {
	case *ast.DotExpression:
		fullPath := resolveDotExpression(callee, scope)
		if fullPath != "" {
			checkRule(fullPath, callee, program, file, findings, rules)
		}
	case *ast.Identifier:
		if resolved := scope.Resolve(string(callee.Name)); resolved != "" {
			checkRule(resolved, callee, program, file, findings, rules)
		}
	}
}

func handleDotExpression(dot *ast.DotExpression, scope *Scope, program *ast.Program, file string, findings *[]Finding, rules []*deprecations.Rule) {
	fullPath := resolveDotExpression(dot, scope)
	if fullPath != "" {
		checkRule(fullPath, dot, program, file, findings, rules)
	}
}

func checkRule(pattern string, node ast.Node, program *ast.Program, file string, findings *[]Finding, rules []*deprecations.Rule) {
	for _, rule := range rules {
		if pattern == rule.Pattern {
			pos := program.File.Position(int(node.Idx0()))
			*findings = append(*findings, Finding{
				File:       file,
				Line:       pos.Line,
				Column:     pos.Column,
				Pattern:    rule.Pattern,
				Message:    rule.Message,
				Severity:   rule.Severity,
				Suggestion: extractSuggestion(rule.Message),
			})
			break
		}
	}
}

func resolveDotExpression(dot *ast.DotExpression, scope *Scope) string {
	left := flattenExpressionWithScope(dot.Left, scope)
	if left == "" {
		return ""
	}
	return left + "." + string(dot.Identifier.Name)
}

func flattenExpressionWithScope(expr ast.Expression, scope *Scope) string {
	switch x := expr.(type) {
	case *ast.Identifier:
		name := string(x.Name)
		if resolved := scope.Resolve(name); resolved != "" {
			return resolved
		}
		return name
	case *ast.DotExpression:
		left := flattenExpressionWithScope(x.Left, scope)
		if left == "" {
			return ""
		}
		return left + "." + string(x.Identifier.Name)
	default:
		return ""
	}
}

func extractSuggestion(msg string) string {
	if idx := strings.Index(msg, "Use "); idx != -1 {
		end := strings.IndexAny(msg[idx:], ".!;")
		if end != -1 {
			return strings.TrimSpace(msg[idx : idx+end])
		}
		return msg[idx:]
	}
	return ""
}

// ------------------- Scope Tracking -------------------

type Scope struct {
	parent  *Scope
	aliases map[string]string // identifier -> full API path (e.g., "exists" -> "fs.exists")
	modules map[string]string // alias -> module name (e.g., "fs" -> "fs")
}

func NewScope(parent *Scope) *Scope {
	return &Scope{
		parent:  parent,
		aliases: make(map[string]string),
		modules: make(map[string]string),
	}
}

func (s *Scope) DeclareModule(alias, module string) {
	s.modules[alias] = module
}

func (s *Scope) DeclareAlias(alias, fullPath string) {
	s.aliases[alias] = fullPath
}

func (s *Scope) Resolve(ident string) string {
	if val, ok := s.aliases[ident]; ok {
		return val
	}
	if mod, ok := s.modules[ident]; ok {
		return mod
	}
	if s.parent != nil {
		return s.parent.Resolve(ident)
	}
	return ""
}

// extractImportsAndRequires populates the scope with require/import mappings.
func extractImportsAndRequires(program *ast.Program, scope *Scope) {
	walkAST(program, scope, func(n ast.Node, _ *Scope) bool {
		if decl, ok := n.(*ast.VariableDeclaration); ok {
			for _, declItem := range decl.List {
				if call, ok := declItem.Initializer.(*ast.CallExpression); ok {
					if ident, ok := call.Callee.(*ast.Identifier); ok && string(ident.Name) == "require" {
						if len(call.ArgumentList) == 1 {
							if lit, ok := call.ArgumentList[0].(*ast.StringLiteral); ok {
								module := strings.Trim(string(lit.Literal), `"'`)
								mod := strings.TrimPrefix(module, "node:")
								if target, ok := declItem.Target.(*ast.Identifier); ok {
									scope.DeclareModule(string(target.Name), mod)
								} else if pattern, ok := declItem.Target.(*ast.ObjectPattern); ok {
									for _, prop := range pattern.Properties {
										// Handle shorthand property: { exists }
										if short, ok := prop.(*ast.PropertyShort); ok {
											key := string(short.Name.Name)
											scope.DeclareAlias(key, mod+"."+key)
										}
										// Handle keyed property: { exists: localName }
										if keyed, ok := prop.(*ast.PropertyKeyed); ok {
											if id, ok := keyed.Value.(*ast.Identifier); ok {
												key := string(id.Name)
												scope.DeclareAlias(key, mod+"."+key)
											}
										}
									}
								}
							}
						}
					}
				}
			}
		}
		return true
	})
}

// walkAST is a custom AST walker that maintains scope hierarchy.
func walkAST(node ast.Node, scope *Scope, fn func(ast.Node, *Scope) bool) {
	if node == nil || !fn(node, scope) {
		return
	}

	switch n := node.(type) {
	case *ast.Program:
		for _, stmt := range n.Body {
			walkAST(stmt, scope, fn)
		}
	case *ast.BlockStatement:
		childScope := NewScope(scope)
		for _, stmt := range n.List {
			walkAST(stmt, childScope, fn)
		}
	case *ast.FunctionDeclaration:
		if n.Function != nil {
			funcScope := NewScope(scope)
			walkAST(n.Function, funcScope, fn)
		}
	case *ast.FunctionLiteral:
		funcScope := NewScope(scope)
		if n.Body != nil {
			walkAST(n.Body, funcScope, fn)
		}
	case *ast.ExpressionStatement:
		walkAST(n.Expression, scope, fn)
	case *ast.CallExpression:
		walkAST(n.Callee, scope, fn)
		for _, arg := range n.ArgumentList {
			walkAST(arg, scope, fn)
		}
	case *ast.DotExpression:
		walkAST(n.Left, scope, fn)
	case *ast.AssignExpression:
		walkAST(n.Left, scope, fn)
		walkAST(n.Right, scope, fn)
	case *ast.IfStatement:
		walkAST(n.Test, scope, fn)
		walkAST(n.Consequent, scope, fn)
		if n.Alternate != nil {
			walkAST(n.Alternate, scope, fn)
		}
	case *ast.ReturnStatement:
		if n.Argument != nil {
			walkAST(n.Argument, scope, fn)
		}
	case *ast.VariableDeclaration:
		for _, decl := range n.List {
			walkAST(decl.Initializer, scope, fn)
		}
	case *ast.ForStatement:
		if n.Initializer != nil {
			walkAST(n.Initializer, scope, fn)
		}
		if n.Test != nil {
			walkAST(n.Test, scope, fn)
		}
		if n.Update != nil {
			walkAST(n.Update, scope, fn)
		}
		walkAST(n.Body, scope, fn)
	case *ast.ArrayLiteral:
		for _, val := range n.Value {
			walkAST(val, scope, fn)
		}
	case *ast.ObjectLiteral:
		for _, prop := range n.Value {
			walkAST(prop, scope, fn)
		}
		// Additional node types can be added as needed.
	}
}
