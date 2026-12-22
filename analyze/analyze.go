// Package analyze extracts an intelligence graph from Go packages.
//
// The analyzer loads packages with go/packages and uses go/types information
// for declarations. It emits package, symbol and type nodes with source spans,
// and declares and imports edges. Missing packages and load errors are reported
// in the result as explicit partial-analysis errors rather than skipped.
package analyze

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"math"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/packages"

	"github.com/concertalis/contracts"
	"github.com/concertalis/intelligence"
)

// Request is one Go package analysis.
type Request struct {
	// Dir is the module directory. An empty Dir means the current directory.
	Dir string
	// Patterns are go/packages patterns. Empty Patterns means "./...".
	Patterns []string
	// BuildTags are the build tags of the analysis target.
	BuildTags []string
	// Tests loads test packages and emits test nodes and references.
	Tests bool
}

// PackageError is one explicit partial-analysis error.
type PackageError struct {
	Package  string
	Position string
	Message  string
}

// Error renders the package, position and message.
func (e *PackageError) Error() string {
	parts := make([]string, 0, 4)
	parts = append(parts, "analyze")
	if e.Package != "" {
		parts = append(parts, e.Package)
	}
	if e.Position != "" {
		parts = append(parts, e.Position)
	}
	if e.Message != "" {
		parts = append(parts, e.Message)
	}
	return strings.Join(parts, ": ")
}

// Result is a partial analysis: the graph and any explicit errors.
type Result struct {
	Graph  intelligence.Graph
	Errors []error
}

// Complete reports whether every package analyzed without an error.
func (r Result) Complete() bool { return len(r.Errors) == 0 }

// Analyze loads the requested packages under req.Dir and returns their graph.
//
// A package that cannot be loaded or type-checked is reported in Result.Errors
// while the packages that did load still produce nodes and edges. The returned
// error is reserved for a failed request or load invocation.
func Analyze(req Request) (Result, error) {
	dir := req.Dir
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return Result{}, fmt.Errorf("analyze: dir %q: %w", dir, err)
	}
	patterns := req.Patterns
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	for _, pattern := range patterns {
		if strings.TrimSpace(pattern) == "" {
			return Result{}, errors.New("analyze: pattern is empty")
		}
	}
	tags := slices.Clone(req.BuildTags)
	slices.Sort(tags)
	tags = slices.Compact(tags)

	fset := token.NewFileSet()
	mode := packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
		packages.NeedImports | packages.NeedTypes | packages.NeedTypesInfo |
		packages.NeedSyntax | packages.NeedModule
	if req.Tests {
		mode |= packages.NeedForTest
	}
	cfg := &packages.Config{
		Mode:  mode,
		Dir:   absDir,
		Fset:  fset,
		Tests: req.Tests,
	}
	if len(tags) > 0 {
		cfg.BuildFlags = []string{"-tags=" + strings.Join(tags, ",")}
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return Result{}, fmt.Errorf("analyze: load packages: %w", err)
	}
	return build(absDir, fset, pkgs, req.Tests)
}

//nolint:govet // fieldalignment: builder is a short-lived per-run value
type builder struct {
	dir    string
	fset   *token.FileSet
	tests  bool
	nodes  map[string]intelligence.Node
	edges  map[string]intelligence.Edge
	errors map[string]*PackageError
}

func build(dir string, fset *token.FileSet, pkgs []*packages.Package, tests bool) (Result, error) {
	b := &builder{
		dir:    dir,
		fset:   fset,
		tests:  tests,
		nodes:  make(map[string]intelligence.Node),
		edges:  make(map[string]intelligence.Edge),
		errors: make(map[string]*PackageError),
	}

	visited := make(map[string]struct{})
	loaded := make(map[string]*packages.Package)
	var testPkgs []*packages.Package
	if tests {
		testMainPaths := make(map[string]struct{})
		for _, pkg := range pkgs {
			if pkg != nil && pkg.ForTest != "" {
				testMainPaths[pkg.ForTest+".test"] = struct{}{}
			}
		}
		for _, pkg := range pkgs {
			if pkg == nil {
				continue
			}
			b.collectErrors(pkg, visited)
			if pkg.PkgPath == "" {
				continue
			}
			if len(pkg.Syntax) == 0 && len(pkg.GoFiles) == 0 && len(pkg.CompiledGoFiles) == 0 {
				continue
			}
			if pkg.ForTest != "" {
				testPkgs = append(testPkgs, pkg)
				continue
			}
			if _, isTestMain := testMainPaths[pkg.PkgPath]; isTestMain && pkg.Name == "main" {
				continue
			}
			loaded[pkg.PkgPath] = pkg
		}
	} else {
		for _, pkg := range pkgs {
			if pkg == nil {
				continue
			}
			b.collectErrors(pkg, visited)
			if pkg.PkgPath == "" {
				continue
			}
			if len(pkg.Syntax) > 0 || len(pkg.GoFiles) > 0 || len(pkg.CompiledGoFiles) > 0 {
				loaded[pkg.PkgPath] = pkg
			}
		}
	}

	paths := make([]string, 0, len(loaded))
	for pkgPath := range loaded {
		paths = append(paths, pkgPath)
	}
	slices.Sort(paths)

	// Add every loaded package node first so a local import finds the package
	// node with its source span already in place.
	for _, pkgPath := range paths {
		pkg := loaded[pkgPath]
		name := pkg.Name
		if pkg.Types != nil && pkg.Types.Name() != "" {
			name = pkg.Types.Name()
		}
		b.addNode(intelligence.Node{
			ID:            packageID(pkgPath),
			Kind:          intelligence.NodePackage,
			Name:          name,
			SchemaVersion: intelligence.SchemaVersion(),
			SourceSpan:    b.packageSpan(pkg),
			ModuleVersion: moduleVersion(pkg),
		})
	}

	for _, pkgPath := range paths {
		b.analyzePackage(loaded[pkgPath])
	}
	if tests {
		slices.SortFunc(testPkgs, func(left, right *packages.Package) int {
			if c := strings.Compare(left.PkgPath, right.PkgPath); c != 0 {
				return c
			}
			return strings.Compare(left.ID, right.ID)
		})
		for _, pkg := range testPkgs {
			b.analyzeTestPackage(pkg)
		}
	}

	nodes := make([]intelligence.Node, 0, len(b.nodes))
	for _, node := range b.nodes {
		nodes = append(nodes, node)
	}
	slices.SortFunc(nodes, func(a, b intelligence.Node) int {
		if c := strings.Compare(a.ID, b.ID); c != 0 {
			return c
		}
		if c := strings.Compare(string(a.Kind), string(b.Kind)); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	edges := make([]intelligence.Edge, 0, len(b.edges))
	for _, edge := range b.edges {
		edges = append(edges, edge)
	}
	slices.SortFunc(edges, func(a, b intelligence.Edge) int {
		if c := strings.Compare(a.From, b.From); c != 0 {
			return c
		}
		if c := strings.Compare(string(a.Kind), string(b.Kind)); c != 0 {
			return c
		}
		if c := strings.Compare(a.To, b.To); c != 0 {
			return c
		}
		if a.Confidence != b.Confidence {
			if a.Confidence < b.Confidence {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Evidence, b.Evidence)
	})
	errs := make([]error, 0, len(b.errors))
	for _, pkgErr := range b.errors {
		errs = append(errs, pkgErr)
	}
	slices.SortFunc(errs, func(a, b error) int {
		return strings.Compare(a.Error(), b.Error())
	})

	graph := intelligence.Graph{Nodes: nodes, Edges: edges}
	if problems := graph.Validate(); problems != nil {
		return Result{}, fmt.Errorf("analyze: graph is invalid: %w", problems)
	}
	return Result{Graph: graph, Errors: errs}, nil
}

func (b *builder) collectErrors(pkg *packages.Package, visited map[string]struct{}) {
	key := pkg.PkgPath
	if b.tests && pkg.ID != "" {
		key = pkg.ID
	}
	if key == "" {
		key = pkg.ID
	}
	if key == "" {
		key = "unknown"
	}
	if _, ok := visited[key]; ok {
		return
	}
	visited[key] = struct{}{}
	label := pkg.PkgPath
	if label == "" {
		label = pkg.ID
	}
	for _, pkgErr := range pkg.Errors {
		err := &PackageError{Package: label, Position: pkgErr.Pos, Message: pkgErr.Msg}
		if _, exists := b.errors[err.Error()]; !exists {
			b.errors[err.Error()] = err
		}
	}
	importPaths := make([]string, 0, len(pkg.Imports))
	for importPath := range pkg.Imports {
		importPaths = append(importPaths, importPath)
	}
	slices.Sort(importPaths)
	for _, importPath := range importPaths {
		b.collectErrors(pkg.Imports[importPath], visited)
	}
}

func (b *builder) analyzePackage(pkg *packages.Package) {
	pkgPath := pkg.PkgPath
	if pkgPath == "" {
		return
	}
	files := make([]*ast.File, 0, len(pkg.Syntax))
	for _, file := range pkg.Syntax {
		if b.isTestFile(file) {
			continue
		}
		files = append(files, file)
	}
	b.sortFiles(files)
	for _, file := range files {
		for _, imp := range file.Imports {
			b.analyzeImport(pkg, imp)
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				b.analyzeGenDecl(pkg, d)
			case *ast.FuncDecl:
				b.analyzeFuncDecl(pkg, d)
			}
		}
	}
}

type testImport struct {
	targetID string
	evidence string
}

func (b *builder) analyzeTestPackage(pkg *packages.Package) {
	testPkgPath := pkg.PkgPath
	if testPkgPath == "" || pkg.ForTest == "" {
		return
	}
	declaringPkgPath := basePackagePath(pkg.ForTest)
	if declaringPkgPath == "" {
		return
	}
	if _, ok := b.nodes[packageID(declaringPkgPath)]; !ok {
		b.addNode(intelligence.Node{
			ID:            packageID(declaringPkgPath),
			Kind:          intelligence.NodePackage,
			Name:          path.Base(declaringPkgPath),
			SchemaVersion: intelligence.SchemaVersion(),
		})
	}

	var files []*ast.File
	for _, file := range pkg.Syntax {
		if b.isTestFile(file) {
			files = append(files, file)
		}
	}
	b.sortFiles(files)
	imports := b.analyzeTestImports(pkg, files)

	var testIDs []string
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name == nil {
				continue
			}
			name := fn.Name.Name
			if !isTestFunction(name) {
				continue
			}
			if pkg.TypesInfo != nil && pkg.TypesInfo.Defs[fn.Name] == nil {
				continue
			}
			span := b.span(fn.Pos(), fn.End())
			id := "test:" + testPkgPath + "." + name
			b.addNode(intelligence.Node{
				ID:            id,
				Kind:          intelligence.NodeTest,
				Name:          name,
				SchemaVersion: intelligence.SchemaVersion(),
				SourceSpan:    span,
				ModuleVersion: moduleVersion(pkg),
			})
			b.addDeclaresEdge(declaringPkgPath, id, "test", name, span)
			testIDs = append(testIDs, id)
		}
	}
	for _, testID := range testIDs {
		for _, imp := range imports {
			b.addEdge(intelligence.Edge{
				From:       testID,
				Kind:       intelligence.EdgeReferences,
				To:         imp.targetID,
				Confidence: intelligence.VerifiedStatic,
				Evidence:   imp.evidence,
			})
		}
	}
}

func (b *builder) analyzeTestImports(pkg *packages.Package, files []*ast.File) []testImport {
	imports := make([]testImport, 0)
	seen := make(map[string]struct{})
	for _, file := range files {
		for _, imp := range file.Imports {
			if imp.Path == nil {
				continue
			}
			importPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil || importPath == "" {
				continue
			}
			importPkg := pkg.Imports[importPath]
			if importPkg == nil || len(importPkg.Errors) > 0 {
				continue
			}
			targetID := packageID(importPath)
			if _, ok := b.nodes[targetID]; !ok {
				name := importPkg.Name
				if name == "" {
					name = path.Base(importPath)
				}
				b.addNode(intelligence.Node{
					ID:            targetID,
					Kind:          intelligence.NodePackage,
					Name:          name,
					SchemaVersion: intelligence.SchemaVersion(),
					SourceSpan:    b.importPackageSpan(importPkg),
				})
			}
			if _, ok := seen[targetID]; ok {
				continue
			}
			pos := b.fset.PositionFor(imp.Path.Pos(), false)
			evidence := fmt.Sprintf("%s:%d imports %q", b.displayFile(pos.Filename), pos.Line, importPath)
			seen[targetID] = struct{}{}
			imports = append(imports, testImport{targetID: targetID, evidence: evidence})
		}
	}
	return imports
}

func (b *builder) isTestFile(file *ast.File) bool {
	if file == nil {
		return false
	}
	name := b.fset.PositionFor(file.FileStart, false).Filename
	return strings.HasSuffix(name, "_test.go")
}

func (b *builder) sortFiles(files []*ast.File) {
	slices.SortFunc(files, func(left, right *ast.File) int {
		leftFile := b.fset.PositionFor(left.FileStart, false).Filename
		rightFile := b.fset.PositionFor(right.FileStart, false).Filename
		if c := strings.Compare(leftFile, rightFile); c != 0 {
			return c
		}
		switch {
		case left.FileStart < right.FileStart:
			return -1
		case left.FileStart > right.FileStart:
			return 1
		default:
			return 0
		}
	})
}

func isTestFunction(name string) bool {
	if name == "" || name == "_" || name == "TestMain" {
		return false
	}
	for _, prefix := range [...]string{"Test", "Benchmark", "Fuzz", "Example"} {
		if isTestName(name, prefix) {
			return true
		}
	}
	return false
}

func isTestName(name, prefix string) bool {
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	if len(name) == len(prefix) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(name[len(prefix):])
	return !unicode.IsLower(r)
}

func basePackagePath(pkgPath string) string {
	if base, _, ok := strings.Cut(pkgPath, " ["); ok {
		return base
	}
	return pkgPath
}

func (b *builder) analyzeImport(pkg *packages.Package, imp *ast.ImportSpec) {
	if imp.Path == nil {
		return
	}
	importPath, err := strconv.Unquote(imp.Path.Value)
	if err != nil || importPath == "" {
		return
	}
	importPkg := pkg.Imports[importPath]
	if importPkg == nil {
		return
	}
	if len(importPkg.Errors) > 0 {
		return
	}
	targetID := packageID(importPath)
	if _, ok := b.nodes[targetID]; !ok {
		name := importPkg.Name
		if name == "" {
			name = path.Base(importPath)
		}
		b.addNode(intelligence.Node{
			ID:            targetID,
			Kind:          intelligence.NodePackage,
			Name:          name,
			SchemaVersion: intelligence.SchemaVersion(),
			SourceSpan:    b.importPackageSpan(importPkg),
		})
	}
	pos := b.fset.PositionFor(imp.Path.Pos(), false)
	evidence := fmt.Sprintf("%s:%d imports %q", b.displayFile(pos.Filename), pos.Line, importPath)
	b.addEdge(intelligence.Edge{
		From:       packageID(pkg.PkgPath),
		Kind:       intelligence.EdgeImports,
		To:         targetID,
		Confidence: intelligence.VerifiedStatic,
		Evidence:   evidence,
	})
}

func (b *builder) importPackageSpan(pkg *packages.Package) contracts.SourceSpan {
	if pkg == nil || len(pkg.Syntax) == 0 {
		return contracts.SourceSpan{}
	}
	return b.packageSpan(pkg)
}

func (b *builder) analyzeGenDecl(pkg *packages.Package, decl *ast.GenDecl) {
	switch decl.Tok {
	case token.TYPE:
		for _, spec := range decl.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			b.analyzeTypeSpec(pkg, typeSpec)
		}
	case token.VAR, token.CONST:
		for _, spec := range decl.Specs {
			valueSpec, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			b.analyzeValueSpec(pkg, valueSpec)
		}
	case token.IMPORT, token.ILLEGAL:
	}
}

func (b *builder) analyzeTypeSpec(pkg *packages.Package, spec *ast.TypeSpec) {
	if spec.Name == nil || spec.Name.Name == "" || spec.Name.Name == "_" {
		return
	}
	if pkg.TypesInfo != nil && pkg.TypesInfo.Defs[spec.Name] == nil {
		return
	}
	span := b.span(spec.Pos(), spec.End())
	id := "type:" + pkg.PkgPath + "." + spec.Name.Name
	b.addNode(intelligence.Node{
		ID:            id,
		Kind:          intelligence.NodeType,
		Name:          spec.Name.Name,
		SchemaVersion: intelligence.SchemaVersion(),
		SourceSpan:    span,
		ModuleVersion: moduleVersion(pkg),
	})
	b.addDeclaresEdge(pkg.PkgPath, id, "type", spec.Name.Name, span)
}

func (b *builder) analyzeValueSpec(pkg *packages.Package, spec *ast.ValueSpec) {
	for _, name := range spec.Names {
		if name == nil || name.Name == "" || name.Name == "_" {
			continue
		}
		if pkg.TypesInfo != nil && pkg.TypesInfo.Defs[name] == nil {
			continue
		}
		span := b.span(spec.Pos(), spec.End())
		id := "symbol:" + pkg.PkgPath + "." + name.Name
		b.addNode(intelligence.Node{
			ID:            id,
			Kind:          intelligence.NodeSymbol,
			Name:          name.Name,
			SchemaVersion: intelligence.SchemaVersion(),
			SourceSpan:    span,
			ModuleVersion: moduleVersion(pkg),
		})
		b.addDeclaresEdge(pkg.PkgPath, id, "symbol", name.Name, span)
	}
}

func (b *builder) analyzeFuncDecl(pkg *packages.Package, decl *ast.FuncDecl) {
	if decl.Name == nil || decl.Name.Name == "" || decl.Name.Name == "_" {
		return
	}
	if pkg.TypesInfo != nil && pkg.TypesInfo.Defs[decl.Name] == nil {
		return
	}
	symbolName := decl.Name.Name
	if decl.Recv != nil && len(decl.Recv.List) > 0 {
		recvName := ""
		if pkg.TypesInfo != nil {
			if obj := pkg.TypesInfo.Defs[decl.Name]; obj != nil {
				if fn, ok := obj.(*types.Func); ok {
					recvName = receiverName(fn.Type())
				}
			}
		}
		if recvName == "" {
			recvName = astReceiverName(decl.Recv.List[0].Type)
		}
		if recvName != "" {
			symbolName = recvName + "." + decl.Name.Name
		}
	}
	span := b.span(decl.Pos(), decl.End())
	id := "symbol:" + pkg.PkgPath + "." + symbolName
	b.addNode(intelligence.Node{
		ID:            id,
		Kind:          intelligence.NodeSymbol,
		Name:          symbolName,
		SchemaVersion: intelligence.SchemaVersion(),
		SourceSpan:    span,
		ModuleVersion: moduleVersion(pkg),
	})
	b.addDeclaresEdge(pkg.PkgPath, id, "symbol", symbolName, span)
}

func (b *builder) addDeclaresEdge(
	pkgPath, targetID, what, name string,
	span contracts.SourceSpan,
) {
	evidence := fmt.Sprintf("%s:%d declares %s %s", span.File, span.StartLine, what, name)
	b.addEdge(intelligence.Edge{
		From:       packageID(pkgPath),
		Kind:       intelligence.EdgeDeclares,
		To:         targetID,
		Confidence: intelligence.VerifiedStatic,
		Evidence:   evidence,
	})
}

func (b *builder) packageSpan(pkg *packages.Package) contracts.SourceSpan {
	if pkg == nil || len(pkg.Syntax) == 0 {
		return contracts.SourceSpan{}
	}
	files := slices.Clone(pkg.Syntax)
	slices.SortFunc(files, func(left, right *ast.File) int {
		leftFile := b.fset.PositionFor(left.FileStart, false).Filename
		rightFile := b.fset.PositionFor(right.FileStart, false).Filename
		return strings.Compare(leftFile, rightFile)
	})
	first := files[0]
	start := first.Package
	if !start.IsValid() {
		start = first.Pos()
	}
	end := first.Name.End()
	if !end.IsValid() {
		end = first.End()
	}
	return b.span(start, end)
}

func (b *builder) span(start, end token.Pos) contracts.SourceSpan {
	if !start.IsValid() {
		return contracts.SourceSpan{}
	}
	startPos := b.fset.PositionFor(start, false)
	endPos := b.fset.PositionFor(end, false)
	if startPos.Filename == "" {
		return contracts.SourceSpan{}
	}
	if !end.IsValid() {
		endPos = startPos
	}
	return contracts.SourceSpan{
		File:        b.displayFile(startPos.Filename),
		StartLine:   toUint32(startPos.Line),
		StartColumn: toUint32(startPos.Column),
		EndLine:     toUint32(endPos.Line),
		EndColumn:   toUint32(endPos.Column),
	}
}

func (b *builder) displayFile(filename string) string {
	if filename == "" {
		return ""
	}
	rel, err := filepath.Rel(b.dir, filename)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(filename)
}

func (b *builder) addNode(node intelligence.Node) {
	if _, ok := b.nodes[node.ID]; !ok {
		b.nodes[node.ID] = node
	}
}

func (b *builder) addEdge(edge intelligence.Edge) {
	key := edge.From + "\x00" + string(edge.Kind) + "\x00" + edge.To
	if _, ok := b.edges[key]; !ok {
		b.edges[key] = edge
	}
}

func packageID(pkgPath string) string {
	return intelligence.NodePackage.IDPrefix() + ":" + pkgPath
}

func moduleVersion(pkg *packages.Package) string {
	if pkg == nil || pkg.Module == nil {
		return ""
	}
	return pkg.Module.Version
}

func receiverName(t types.Type) string {
	if t == nil {
		return ""
	}
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem())
	}
	if named, ok := t.(*types.Named); ok && named.Obj() != nil {
		return named.Obj().Name()
	}
	return ""
}

func astReceiverName(expr ast.Expr) string {
	for {
		switch e := expr.(type) {
		case *ast.StarExpr:
			expr = e.X
		case *ast.ParenExpr:
			expr = e.X
		case *ast.IndexExpr:
			expr = e.X
		case *ast.IndexListExpr:
			expr = e.X
		case *ast.Ident:
			return e.Name
		default:
			return ""
		}
	}
}

func toUint32(value int) uint32 {
	if value <= 0 || value > math.MaxUint32 {
		return 0
	}
	return uint32(value)
}
