// Package openapi は rapi の Router に登録されたルートから OpenAPI 3.0 の定義を作る。
//
// 型はリフレクションで、説明は Go のソースのコメントから読む。
// ソースと go コマンドが要るので、デプロイ先ではなく開発環境か CI で実行する。
package openapi

import (
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/rabee-inc/go-pkg/rapi"
)

type Config struct {
	Title       string
	Description string
	// 省略すると "1.0.0"
	Version string
	Servers []Server
	// 指定すると、この配下のルートだけを出力し、パスからはこの部分を取り除く。例: "/manager"
	PathPrefix string
	// 認証方式の名前。省略すると "FirebaseAuth"
	SecuritySchemeName        string
	SecuritySchemeDescription string
	// 選択肢として出力する定数。型ごとに値を並べる。codegen が生成する GetConstIDs() をそのまま渡せる
	Enums [][]any
	// assign タグの値と、その値の元になるリクエストヘッダー。例: {"language": {Name: "X-Language"}}
	AssignHeaders map[string]Header
	// go.mod のあるディレクトリか、その中のディレクトリ。省略すると実行時のディレクトリ
	Dir string
}

type Server struct {
	URL         string `yaml:"url"`
	Description string `yaml:"description,omitempty"`
}

type Header struct {
	Name        string
	Description string
}

// Generate は r に登録されたルートから OpenAPI の定義を作る。
// 出力するルートが 1 つも無いときと、OpenAPI では区別できないルートがあるときはエラーにする
func Generate(r rapi.Router, c *Config) (*Document, error) {
	src := newSource(c.Dir)
	g := &generator{
		config:  c,
		source:  src,
		schemas: newSchemaBuilder(src, c.Enums),
	}
	return g.generate(rapi.GetEndpoints(r))
}

type generator struct {
	config  *Config
	source  *source
	schemas *schemaBuilder
}

// route は出力する 1 エンドポイント
type route struct {
	*rapi.Endpoint
	path string
	// Input のフィールドを、値の入る場所ごとに分けたもの
	pathParams  []reflect.StructField
	queryParams []reflect.StructField
	headers     []Header
	bodyFields  []jsonField
	handler     funcRef
	hasHandler  bool
}

func (g *generator) generate(endpoints []*rapi.Endpoint) (*Document, error) {
	routes, err := g.routes(endpoints)
	if err != nil {
		return nil, err
	}
	if len(routes) == 0 {
		return nil, fmt.Errorf("openapi: 出力するルートが無い (PathPrefix: %q)。Router は rapi.NewRouter() で作ったものをそのまま渡す", g.config.PathPrefix)
	}
	for _, rt := range routes {
		g.schemas.collectFields(rt.bodyFields, forRequest)
		for _, f := range rt.queryParams {
			g.schemas.collect(f.Type, forRequest)
		}
		for _, f := range rt.pathParams {
			g.schemas.collect(f.Type, forRequest)
		}
		if rt.OutputType != nil {
			g.collectOutput(rt.OutputType)
		}
	}
	g.schemas.assignNames()

	version := g.config.Version
	if version == "" {
		version = "1.0.0"
	}
	doc := &Document{spec: &spec{
		OpenAPI: "3.0.3",
		Info:    info{Title: g.config.Title, Description: g.config.Description, Version: version},
		Servers: g.config.Servers,
		Paths:   &orderedMap[*orderedMap[*operation]]{},
	}}

	tagNames, err := g.addTags(doc.spec, routes)
	if err != nil {
		return nil, err
	}
	registered := map[string]string{}
	for _, rt := range routes {
		key := rt.Method + " " + rt.path
		if other, ok := registered[key]; ok {
			return nil, fmt.Errorf("openapi: %s の %s と %s は、OpenAPI では同じパスになる", rt.Method, other, rt.Path)
		}
		registered[key] = rt.Path
		op, err := g.operation(rt)
		if err != nil {
			return nil, err
		}
		if name, ok := tagNames[rt.handler.tagKey()]; ok && rt.hasHandler {
			op.Tags = []string{name}
		}
		if op.Summary == "" {
			doc.MissingSummaries = append(doc.MissingSummaries, fmt.Sprintf("%s %s (%s)", rt.Method, rt.Path, rt.HandlerName))
		}
		item, ok := doc.spec.Paths.get(rt.path)
		if !ok {
			item = &orderedMap[*operation]{}
			doc.spec.Paths.set(rt.path, item)
		}
		item.set(strings.ToLower(rt.Method), op)
	}

	if doc.spec.Components, err = g.components(routes); err != nil {
		return nil, err
	}
	return doc, nil
}

func (g *generator) routes(endpoints []*rapi.Endpoint) ([]*route, error) {
	prefix := strings.TrimSuffix(g.config.PathPrefix, "/")
	routes := []*route{}
	for _, e := range endpoints {
		p, ok := strings.CutPrefix(e.Path, prefix)
		if !ok || (p != "" && p[0] != '/') || e.Method == http.MethodConnect {
			continue
		}
		if p == "" {
			p = "/"
		}
		rt := &route{Endpoint: e, path: chiParam.ReplaceAllString(p, "{$1}")}
		g.classifyInput(rt)
		if rt.handler, rt.hasHandler = parseFuncName(e.HandlerName); rt.hasHandler && filepath.IsAbs(e.HandlerFile) {
			g.source.dirs[rt.handler.pkgPath] = filepath.Dir(e.HandlerFile)
		}
		if rt.hasHandler {
			wrapper, err := g.source.isWrapper(rt.handler)
			if err != nil {
				return nil, err
			}
			rt.hasHandler = !wrapper
		}
		routes = append(routes, rt)
	}
	return routes, nil
}

// chiParam は {name} と {name:正規表現}
var chiParam = regexp.MustCompile(`\{([^{}:]+)(?::(?:[^{}]|\{[^{}]*\})*)?\}`)

func hasQueryInput(method string) bool {
	return method == http.MethodGet || method == http.MethodDelete || method == http.MethodHead
}

func (g *generator) classifyInput(rt *route) {
	if rt.InputType == nil || rt.InputType.Kind() != reflect.Struct {
		return
	}
	for f := range rt.InputType.Fields() {
		if f.Tag.Get("url") != "" {
			rt.pathParams = append(rt.pathParams, f)
		}
		if h, ok := g.config.AssignHeaders[f.Tag.Get("assign")]; ok {
			rt.headers = append(rt.headers, h)
		}
		if f.Tag.Get("form") != "" && hasQueryInput(rt.Method) {
			rt.queryParams = append(rt.queryParams, f)
		}
	}
	if !hasQueryInput(rt.Method) {
		rt.bodyFields = slices.DeleteFunc(jsonFields(rt.InputType), func(f jsonField) bool {
			// url と assign の値はサーバーが入れるので、JSON で送っても使われない
			return !f.tagged || f.Tag.Get("url") != "" || f.Tag.Get("assign") != ""
		})
	}
}

// collectOutput は一番外側の型を除いて登録する。一番外側はその場に展開するため
func (g *generator) collectOutput(rt reflect.Type) {
	if rt = deref(rt); rt.Kind() == reflect.Struct && opaque(rt) == nil {
		g.schemas.collectFields(jsonFields(rt), forResponse)
		return
	}
	g.schemas.collect(rt, forResponse)
}

func (g *generator) operation(rt *route) (*operation, error) {
	op := &operation{Responses: &orderedMap[*response]{}}

	comment, err := g.comment(rt)
	if err != nil {
		return nil, err
	}
	op.Summary, op.Description = splitSummary(comment)

	switch rt.Auth {
	case rapi.AuthRequired:
		op.Security = []map[string][]string{{g.securitySchemeName(): {}}}
	case rapi.AuthOptional:
		op.Security = []map[string][]string{{}, {g.securitySchemeName(): {}}}
	}

	if op.Parameters, err = g.parameters(rt); err != nil {
		return nil, err
	}
	if op.RequestBody, err = g.requestBody(rt); err != nil {
		return nil, err
	}

	res := &response{Description: "OK"}
	if rt.OutputType != nil {
		s, err := g.schemas.schema(rt.OutputType, forResponse)
		if err != nil {
			return nil, err
		}
		// 空の struct を返すハンドラーは、出力とは別のものを描画することがあるので、形を決めつけない
		if s.Type != "object" || s.Properties != nil || s.AdditionalProperties != nil {
			res.Content = jsonContent(s)
		}
	}
	op.Responses.set("200", res)
	return op, nil
}

// comment はエンドポイントの説明を返す。ハンドラーのコメントが無ければ、ハンドラーに渡した関数のコメントを使う
func (g *generator) comment(rt *route) (string, error) {
	if rt.hasHandler {
		if c, err := g.source.methodComment(rt.handler); c != "" || err != nil {
			return c, err
		}
	}
	if ref, ok := parseFuncName(rt.ServiceName); ok {
		return g.source.methodComment(ref)
	}
	if !rt.hasHandler {
		return "", nil
	}
	ref, ok, err := g.source.passedMethod(rt.handler)
	if !ok || err != nil {
		return "", err
	}
	return g.source.methodComment(ref)
}

func (g *generator) parameters(rt *route) ([]*parameter, error) {
	params := []*parameter{}
	add := func(f reflect.StructField, name, in string) error {
		comments, err := g.source.fieldComments(rt.InputType)
		if err != nil {
			return err
		}
		s, err := g.schemas.schema(f.Type, forRequest)
		if err != nil {
			return err
		}
		rules := parseValidate(f.Tag.Get("validate"))
		params = append(params, &parameter{
			Name:        name,
			In:          in,
			Required:    in == "path" || rules.required,
			Description: comments[f.Name],
			Schema:      applyRules(s, deref(f.Type), rules),
		})
		return nil
	}

	for _, m := range chiParam.FindAllStringSubmatch(rt.path, -1) {
		name := m[1]
		if i := slices.IndexFunc(rt.pathParams, func(f reflect.StructField) bool { return f.Tag.Get("url") == name }); i >= 0 {
			if err := add(rt.pathParams[i], name, "path"); err != nil {
				return nil, err
			}
			continue
		}
		// middleware だけが使うパスパラメーターは Input に現れない
		params = append(params, &parameter{Name: name, In: "path", Required: true, Schema: &schema{Type: "string"}})
	}
	for _, h := range rt.headers {
		params = append(params, &parameter{Name: h.Name, In: "header", Description: h.Description, Schema: &schema{Type: "string"}})
	}
	for _, f := range rt.queryParams {
		name := f.Tag.Get("form")
		if f.Type.Kind() == reflect.Slice {
			// parameter.GetForms は配列を name[]=a&name[]=b の形で受け取る
			name += "[]"
		}
		if err := add(f, name, "query"); err != nil {
			return nil, err
		}
	}
	return params, nil
}

func (g *generator) requestBody(rt *route) (*requestBody, error) {
	// 項目の無い struct は、Input を使わないハンドラーの印とみなす
	if hasQueryInput(rt.Method) || rt.InputType == nil || rt.InputType.Kind() != reflect.Struct || rt.InputType.NumField() == 0 {
		return nil, nil
	}
	// Input に url や assign の項目しか無くても、空の JSON {} を送る必要がある (parameter.GetJSON は空のボディをエラーにする)
	s, err := g.schemas.object(rt.InputType, rt.bodyFields, forRequest)
	if err != nil {
		return nil, err
	}
	return &requestBody{Required: true, Content: jsonContent(s)}, nil
}

func (g *generator) securitySchemeName() string {
	if g.config.SecuritySchemeName != "" {
		return g.config.SecuritySchemeName
	}
	return "FirebaseAuth"
}

func (g *generator) components(routes []*route) (*components, error) {
	schemas, err := g.schemas.components()
	if err != nil {
		return nil, err
	}
	c := &components{}
	if len(schemas.keys) > 0 {
		c.Schemas = schemas
	}
	if slices.ContainsFunc(routes, func(rt *route) bool { return rt.Auth != rapi.AuthNone }) {
		c.SecuritySchemes = &orderedMap[*securityScheme]{}
		c.SecuritySchemes.set(g.securitySchemeName(), &securityScheme{
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT",
			Description:  g.config.SecuritySchemeDescription,
		})
	}
	if c.Schemas == nil && c.SecuritySchemes == nil {
		return nil, nil
	}
	return c, nil
}

// tagKey はタグの単位になる、ハンドラーの型を表す
func (f funcRef) tagKey() funcRef {
	return funcRef{pkgPath: f.pkgPath, receiver: f.receiver}
}

// addTags はハンドラーの型ごとにタグを作る
func (g *generator) addTags(s *spec, routes []*route) (map[funcRef]string, error) {
	var keys []funcRef
	for _, rt := range routes {
		key := rt.handler.tagKey()
		if rt.hasHandler && key.receiver != "" && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	names := uniqueNames(keys, func(k funcRef, level int) string {
		return qualifiedName(k.pkgPath, k.receiver, level)
	})
	for _, k := range keys {
		comment, err := g.source.typeComment(k.pkgPath, k.receiver)
		if err != nil {
			return nil, err
		}
		s.Tags = append(s.Tags, tag{Name: names[k], Description: comment})
	}
	return names, nil
}
