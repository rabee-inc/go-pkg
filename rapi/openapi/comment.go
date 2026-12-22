package openapi

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"maps"
	"net/url"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

// source は Go のソースから、関数・型・フィールドのコメントを引く
type source struct {
	// go list を実行するディレクトリ
	dir      string
	dirs     map[string]string
	packages map[string]*sourcePackage
}

type sourcePackage struct {
	path  string
	types map[string]*sourceType
	// キーは "関数名" か "型名.メソッド名"
	funcs map[string]*sourceFunc
}

type sourceType struct {
	doc  *ast.CommentGroup
	expr ast.Expr
	file *ast.File
}

type sourceFunc struct {
	decl *ast.FuncDecl
	file *ast.File
}

func newSource(dir string) *source {
	return &source{
		dir:      dir,
		dirs:     map[string]string{},
		packages: map[string]*sourcePackage{},
	}
}

func (s *source) pkg(pkgPath string) (*sourcePackage, error) {
	if p, ok := s.packages[pkgPath]; ok {
		return p, nil
	}
	dir, err := s.packageDir(pkgPath)
	if err != nil {
		return nil, err
	}
	p, err := parsePackage(pkgPath, dir)
	if err != nil {
		return nil, err
	}
	s.packages[pkgPath] = p
	return p, nil
}

func (s *source) packageDir(pkgPath string) (string, error) {
	if dir, ok := s.dirs[pkgPath]; ok {
		return dir, nil
	}
	cmd := exec.Command("go", "list", "-f", "{{.Dir}}", "--", pkgPath)
	cmd.Dir = s.dir
	out, err := cmd.Output()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(e.Stderr)))
		}
		return "", fmt.Errorf("openapi: %s のソースが見つからない (go.mod のあるディレクトリの中で実行する): %w", pkgPath, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func parsePackage(pkgPath, dir string) (*sourcePackage, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	p := &sourcePackage{
		path:  pkgPath,
		types: map[string]*sourceType{},
		funcs: map[string]*sourceFunc{},
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		if ok, err := build.Default.MatchFile(dir, filepath.Base(name)); err != nil || !ok {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		p.add(file)
	}
	return p, nil
}

func (p *sourcePackage) add(file *ast.File) {
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			name := decl.Name.Name
			if decl.Recv != nil && len(decl.Recv.List) == 1 {
				name = typeExprName(decl.Recv.List[0].Type) + "." + name
			}
			p.funcs[name] = &sourceFunc{decl: decl, file: file}
		case *ast.GenDecl:
			for _, sp := range decl.Specs {
				ts, ok := sp.(*ast.TypeSpec)
				if !ok {
					continue
				}
				doc := ts.Doc
				if doc == nil && !decl.Lparen.IsValid() {
					doc = decl.Doc
				}
				if doc == nil {
					doc = ts.Comment
				}
				p.types[ts.Name.Name] = &sourceType{doc: doc, expr: ts.Type, file: file}
			}
		}
	}
}

// typeExprName は *T や T[K] から T を取り出す
func typeExprName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return typeExprName(e.X)
	case *ast.IndexExpr:
		return typeExprName(e.X)
	case *ast.IndexListExpr:
		return typeExprName(e.X)
	case *ast.ParenExpr:
		return typeExprName(e.X)
	}
	return ""
}

// funcRef は runtime が返す関数名を分解したもの
type funcRef struct {
	pkgPath  string
	receiver string
	name     string
}

// parseFuncName は "example.com/app/service.(*Team).Create" を分解する。無名関数なら false
func parseFuncName(s string) (funcRef, bool) {
	slash := strings.LastIndex(s, "/") + 1
	dot := strings.Index(s[slash:], ".")
	if s == "" || dot < 0 {
		return funcRef{}, false
	}
	pkgPath, err := url.PathUnescape(s[:slash+dot])
	if err != nil {
		return funcRef{}, false
	}
	parts := strings.Split(s[slash+dot+1:], ".")
	switch len(parts) {
	case 1:
		return funcRef{pkgPath: pkgPath, name: parts[0]}, true
	case 2:
		if strings.HasPrefix(parts[1], "func") && strings.TrimLeft(parts[1][len("func"):], "0123456789") == "" {
			return funcRef{}, false
		}
		return funcRef{pkgPath: pkgPath, receiver: strings.Trim(parts[0], "(*)"), name: parts[1]}, true
	}
	return funcRef{}, false
}

// methodComment は関数かメソッドのコメントを返す。型が interface なら、その宣言の中のコメントを返す
func (s *source) methodComment(ref funcRef) (string, error) {
	p, err := s.pkg(ref.pkgPath)
	if err != nil {
		return "", err
	}
	if ref.receiver == "" {
		if f, ok := p.funcs[ref.name]; ok {
			return cleanComment(ref.name, f.decl.Doc), nil
		}
		return "", nil
	}
	if f, ok := p.funcs[ref.receiver+"."+ref.name]; ok {
		return cleanComment(ref.name, f.decl.Doc), nil
	}
	t, ok := p.types[ref.receiver]
	if !ok {
		return "", nil
	}
	it, ok := t.expr.(*ast.InterfaceType)
	if !ok {
		return "", nil
	}
	for _, m := range it.Methods.List {
		for _, name := range m.Names {
			if name.Name == ref.name {
				return cleanComment(ref.name, m.Doc, m.Comment), nil
			}
		}
	}
	for _, m := range it.Methods.List {
		if len(m.Names) > 0 {
			continue
		}
		embedded, ok := p.resolveType(m.Type, t.file)
		if !ok {
			continue
		}
		embedded.name = ref.name
		if c, err := s.methodComment(embedded); c != "" || err != nil {
			return c, err
		}
	}
	return "", nil
}

// resolveType は型を表す式から、その型が宣言されているパッケージと型名を求める
func (p *sourcePackage) resolveType(expr ast.Expr, file *ast.File) (funcRef, bool) {
	switch e := expr.(type) {
	case *ast.StarExpr:
		return p.resolveType(e.X, file)
	case *ast.Ident:
		if _, ok := p.types[e.Name]; ok {
			return funcRef{pkgPath: p.path, receiver: e.Name}, true
		}
	case *ast.SelectorExpr:
		x, ok := e.X.(*ast.Ident)
		if !ok {
			return funcRef{}, false
		}
		for _, im := range file.Imports {
			importPath := strings.Trim(im.Path.Value, `"`)
			name := path.Base(importPath)
			if im.Name != nil {
				name = im.Name.Name
			}
			if name == x.Name {
				return funcRef{pkgPath: importPath, receiver: e.Sel.Name}, true
			}
		}
	}
	return funcRef{}, false
}

// passedMethod は、ハンドラーが呼び出さずに値として渡しているメソッドを返す。
// 例: return NewEmptyOutputHandlerMethod(h.sTeam.Delete) の h.sTeam.Delete。
// 2 つ以上あるときは、どれがルートの処理か決められないので false を返す
func (s *source) passedMethod(handler funcRef) (funcRef, bool, error) {
	if handler.receiver == "" {
		return funcRef{}, false, nil
	}
	p, err := s.pkg(handler.pkgPath)
	if err != nil {
		return funcRef{}, false, err
	}
	f, ok := p.funcs[handler.receiver+"."+handler.name]
	if !ok || f.decl.Body == nil || len(f.decl.Recv.List[0].Names) == 0 {
		return funcRef{}, false, nil
	}
	t, ok := p.types[handler.receiver]
	if !ok {
		return funcRef{}, false, nil
	}
	st, ok := t.expr.(*ast.StructType)
	if !ok {
		return funcRef{}, false, nil
	}

	receiverName := f.decl.Recv.List[0].Names[0].Name
	found := map[funcRef]bool{}
	ast.Inspect(f.decl.Body, func(n ast.Node) bool {
		call, isCall := n.(*ast.CallExpr)
		if !isCall {
			return true
		}
		for _, arg := range call.Args {
			method, isSelector := arg.(*ast.SelectorExpr)
			if !isSelector {
				continue
			}
			field, isSelector := method.X.(*ast.SelectorExpr)
			if !isSelector {
				continue
			}
			if x, isIdent := field.X.(*ast.Ident); !isIdent || x.Name != receiverName {
				continue
			}
			for _, sf := range st.Fields.List {
				if !hasName(sf, field.Sel.Name) {
					continue
				}
				if ref, ok := p.resolveType(sf.Type, t.file); ok {
					ref.name = method.Sel.Name
					found[ref] = true
				}
			}
		}
		return true
	})
	refs := slices.Collect(maps.Keys(found))
	if len(refs) != 1 {
		return funcRef{}, false, nil
	}
	return refs[0], true, nil
}

// isWrapper は、関数を引数に取る関数なら true を返す。
// そういう関数は複数のルートで使う共通のラッパーで、コメントはルートの説明ではない
func (s *source) isWrapper(ref funcRef) (bool, error) {
	p, err := s.pkg(ref.pkgPath)
	if err != nil {
		return false, err
	}
	name := ref.name
	if ref.receiver != "" {
		name = ref.receiver + "." + ref.name
	}
	f, ok := p.funcs[name]
	if !ok {
		return false, nil
	}
	for _, param := range f.decl.Type.Params.List {
		if isFunc, err := s.isFuncType(p, param.Type, f.file); isFunc || err != nil {
			return isFunc, err
		}
	}
	return false, nil
}

func (s *source) isFuncType(p *sourcePackage, expr ast.Expr, file *ast.File) (bool, error) {
	if _, ok := expr.(*ast.FuncType); ok {
		return true, nil
	}
	ref, ok := p.resolveType(expr, file)
	if !ok {
		return false, nil
	}
	declared, err := s.pkg(ref.pkgPath)
	if err != nil {
		return false, err
	}
	t, ok := declared.types[ref.receiver]
	if !ok {
		return false, nil
	}
	_, ok = t.expr.(*ast.FuncType)
	return ok, nil
}

func hasName(f *ast.Field, name string) bool {
	for _, n := range f.Names {
		if n.Name == name {
			return true
		}
	}
	return len(f.Names) == 0 && embeddedName(f.Type) == name
}

func embeddedName(expr ast.Expr) string {
	if s, ok := expr.(*ast.StarExpr); ok {
		expr = s.X
	}
	if s, ok := expr.(*ast.SelectorExpr); ok {
		return s.Sel.Name
	}
	return typeExprName(expr)
}

// typeComment は名前付きの型のコメントを返す
func (s *source) typeComment(pkgPath, name string) (string, error) {
	p, err := s.pkg(pkgPath)
	if err != nil {
		return "", err
	}
	if t, ok := p.types[name]; ok {
		return cleanComment(name, t.doc), nil
	}
	return "", nil
}

// fieldComments は struct のフィールド名ごとのコメントを返す
func (s *source) fieldComments(rt reflect.Type) (map[string]string, error) {
	if rt.Name() == "" || rt.PkgPath() == "" {
		return nil, nil
	}
	p, err := s.pkg(rt.PkgPath())
	if err != nil {
		return nil, err
	}
	name, _, _ := strings.Cut(rt.Name(), "[")
	t, ok := p.types[name]
	if !ok {
		return nil, nil
	}
	st, ok := t.expr.(*ast.StructType)
	if !ok {
		return nil, nil
	}
	comments := map[string]string{}
	for _, f := range st.Fields.List {
		for _, n := range f.Names {
			// 上の行のコメントは複数のフィールドをまとめる見出しのことがあるので、行末のコメントを優先する
			comments[n.Name] = cleanComment(n.Name, f.Comment, f.Doc)
		}
	}
	return comments, nil
}

// cleanComment は最初に見つかったコメントの本文を返す。
// Go の慣習で先頭に付く名前 ("Name は"・"Name ...") は取り除く
func cleanComment(name string, groups ...*ast.CommentGroup) string {
	for _, g := range groups {
		text := strings.TrimSpace(g.Text())
		// ManagerList の上の "// Manager" のように、名前の先頭と同じ語だけのコメントは見出しで、説明ではない
		if strings.HasPrefix(name, text) {
			continue
		}
		rest, ok := strings.CutPrefix(text, name)
		if !ok {
			return text
		}
		for _, sep := range []string{" ... ", " は", "は", ": ", " - ", " "} {
			if body, ok := strings.CutPrefix(rest, sep); ok {
				return strings.TrimLeft(body, " 、")
			}
		}
		return text
	}
	return ""
}

// splitSummary はコメントを 1 行目とそれ以降に分ける
func splitSummary(comment string) (summary, description string) {
	summary, description, _ = strings.Cut(comment, "\n")
	return strings.TrimSpace(summary), strings.TrimSpace(description)
}
