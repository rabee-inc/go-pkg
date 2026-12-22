package openapi_test

import (
	"encoding/json"
	"flag"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/rabee-inc/go-pkg/rapi"
	"github.com/rabee-inc/go-pkg/rapi/openapi"
	"github.com/rabee-inc/go-pkg/rapi/openapi/internal/edge"
	"github.com/rabee-inc/go-pkg/rapi/openapi/internal/example"
	"github.com/rabee-inc/go-pkg/rapi/openapi/internal/example/model"
	"go.yaml.in/yaml/v3"
)

var update = flag.Bool("update", false, "testdata の期待値を書き換える")

func config() *openapi.Config {
	return &openapi.Config{
		Title:         "Example API",
		Servers:       []openapi.Server{{URL: "http://localhost:8080/manager", Description: "local"}},
		PathPrefix:    "/manager",
		Enums:         [][]any{{}, {model.TeamStatusActive, model.TeamStatusDeleted}},
		AssignHeaders: map[string]openapi.Header{"language": {Name: "X-Language", Description: "言語"}},
	}
}

func generate(t *testing.T, r rapi.Router, c *openapi.Config) (*openapi.Document, string) {
	t.Helper()
	doc, err := openapi.Generate(r, c)
	if err != nil {
		t.Fatal(err)
	}
	b, err := doc.YAML()
	if err != nil {
		t.Fatal(err)
	}
	return doc, string(b)
}

func TestGenerate_Golden(t *testing.T) {
	const golden = "testdata/example.yaml"
	doc, got := generate(t, example.NewRouter(), config())
	if *update {
		if err := doc.WriteFile(golden); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("期待値と違う。意図した変更なら go test ./rapi/openapi -update で書き換える\n%s", got)
	}
	if want := []string{"POST /manager/teams/{team_id:[a-z]{2,}}/archive (github.com/rabee-inc/go-pkg/rapi/openapi/internal/example/handler.(*Team).Archive)"}; !slices.Equal(doc.MissingSummaries, want) {
		t.Errorf("MissingSummaries = %v", doc.MissingSummaries)
	}
}

func TestGenerate_WithoutPrefix(t *testing.T) {
	c := config()
	c.PathPrefix = ""
	_, got := generate(t, example.NewRouter(), c)

	var spec struct {
		Paths map[string]map[string]struct {
			Summary  string
			Security []map[string][]string
		}
	}
	if err := yaml.Unmarshal([]byte(got), &spec); err != nil {
		t.Fatal(err)
	}
	ping := spec.Paths["/ping"]["get"]
	if ping.Summary != "疎通を確認する" || ping.Security != nil {
		t.Errorf("/ping = %+v", ping)
	}
	if _, ok := spec.Paths["/manager/teams"]["post"]; !ok {
		t.Errorf("/manager/teams が無い: %v", spec.Paths)
	}
}

type parsedSchema struct {
	Required   []string
	Properties map[string]any
}

type parsedContent struct {
	Content map[string]struct{ Schema parsedSchema }
}

type parsedOperation struct {
	Tags        []string
	Summary     string
	RequestBody *parsedContent `yaml:"requestBody"`
	Responses   map[string]parsedContent
}

func parse(t *testing.T, r rapi.Router, c *openapi.Config) (*openapi.Document, map[string]map[string]parsedOperation) {
	t.Helper()
	doc, text := generate(t, r, c)
	var spec struct {
		Paths map[string]map[string]parsedOperation
	}
	if err := yaml.Unmarshal([]byte(text), &spec); err != nil {
		t.Fatal(err)
	}
	return doc, spec.Paths
}

func generateError(t *testing.T, r rapi.Router, c *openapi.Config, contains ...string) {
	t.Helper()
	_, err := openapi.Generate(r, c)
	if err == nil {
		t.Fatal("エラーにならなかった")
	}
	for _, s := range contains {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("エラーに %q が無い: %v", s, err)
		}
	}
}

func TestGenerate_NoRoutes(t *testing.T) {
	c := config()
	c.PathPrefix = "/man"
	generateError(t, example.NewRouter(), c, "/man")

	generateError(t, struct{ rapi.Router }{example.NewRouter()}, config())
}

func TestGenerate_PrefixItselfIsRoot(t *testing.T) {
	r := rapi.NewRouter()
	r.Route("/manager", func(r rapi.Router) {
		r.Get("/", edge.Element[struct{}, struct{}]())
	})
	_, paths := parse(t, r, config())
	if _, ok := paths["/"]["get"]; !ok || len(paths) != 1 {
		t.Errorf("paths = %v", paths)
	}
}

func TestGenerate_ConnectIsSkipped(t *testing.T) {
	r := rapi.NewRouter()
	r.Connect("/x", edge.Element[struct{}, struct{}]())
	r.Get("/y", edge.Element[struct{}, struct{}]())
	_, paths := parse(t, r, &openapi.Config{})
	if _, ok := paths["/x"]; ok || len(paths) != 1 {
		t.Errorf("paths = %v", paths)
	}
}

func TestGenerate_SharedWrapperIsNotHandler(t *testing.T) {
	var s edge.Service = edge.Implementation{}
	r := rapi.NewRouter()
	r.Put("/direct", edge.Wrap(s.Update))
	r.Put("/closure", edge.WrapNamed(s.Update))
	doc, paths := parse(t, r, &openapi.Config{})

	if op := paths["/direct"]["put"]; op.Summary != "更新する" || op.Tags != nil {
		t.Errorf("/direct = %+v", op)
	}
	if op := paths["/closure"]["put"]; op.Summary != "" {
		t.Errorf("/closure = %+v", op)
	}
	if len(doc.MissingSummaries) != 1 || !strings.Contains(doc.MissingSummaries[0], "/closure") {
		t.Errorf("MissingSummaries = %v", doc.MissingSummaries)
	}
}

func TestGenerate_AmbiguousServiceMethodIsMissing(t *testing.T) {
	h := &edge.Handler{S: edge.Implementation{}}
	r := rapi.NewRouter()
	r.Delete("/x", h.DeleteWithAudit())
	doc, paths := parse(t, r, &openapi.Config{})
	if op := paths["/x"]["delete"]; op.Summary != "" || len(doc.MissingSummaries) != 1 {
		t.Errorf("summary = %q, MissingSummaries = %v", op.Summary, doc.MissingSummaries)
	}
}

func TestGenerate_DuplicatePath(t *testing.T) {
	r := rapi.NewRouter()
	r.Get("/items/{id:[0-9]+}", edge.Element[struct{}, struct{}]())
	r.Get("/items/{id:[a-z]+}", edge.Element[struct{}, struct{}]())
	generateError(t, r, &openapi.Config{}, "/items/{id:[0-9]+}", "/items/{id:[a-z]+}")
}

func TestGenerate_RequestBody(t *testing.T) {
	r := rapi.NewRouter()
	r.Post("/input/{id}", edge.Element[edge.Input, struct{}]())
	r.Post("/empty", edge.Element[struct{}, struct{}]())
	_, paths := parse(t, r, &openapi.Config{})

	body := paths["/input/{id}"]["post"].RequestBody
	if body == nil {
		t.Fatal("requestBody が無い")
	}
	properties := body.Content["application/json"].Schema.Properties
	if _, ok := properties["name"]; !ok || len(properties) != 1 {
		t.Errorf("url・assign タグの項目を除いた name だけになっていない: %v", properties)
	}
	if body := paths["/empty"]["post"].RequestBody; body != nil {
		t.Errorf("項目の無い Input に requestBody がある: %+v", body)
	}
}

func jsonKeys(t *testing.T, value any) map[string]any {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]any{}
	if err := json.Unmarshal(b, &keys); err != nil {
		t.Fatal(err)
	}
	return keys
}

func TestGenerate_EmbeddedFieldsMatchEncodingJSON(t *testing.T) {
	r := rapi.NewRouter()
	r.Get("/x", edge.Element[struct{}, edge.Output]())
	_, paths := parse(t, r, &openapi.Config{})
	schema := paths["/x"]["get"].Responses["200"].Content["application/json"].Schema

	filled := jsonKeys(t, edge.Output{Details: &edge.Details{}})
	for name := range schema.Properties {
		if _, ok := filled[name]; !ok {
			t.Errorf("JSON に出ない %q が properties にある", name)
		}
	}
	if len(schema.Properties) != len(filled) {
		t.Errorf("properties = %v, JSON = %v", schema.Properties, filled)
	}
	zero := jsonKeys(t, edge.Output{})
	for _, name := range schema.Required {
		if _, ok := zero[name]; !ok {
			t.Errorf("埋め込みが nil のとき JSON に出ない %q が required にある", name)
		}
	}
	if len(schema.Required) != len(zero) {
		t.Errorf("required = %v, JSON = %v", schema.Required, zero)
	}
}

func TestGenerate_Deterministic(t *testing.T) {
	r := rapi.NewRouter()
	r.Get("/{a}/{b}", edge.Element[edge.BoxInput, struct{}]())
	c := &openapi.Config{Enums: [][]any{{edge.Box[string]("a")}, {edge.Box[[]string]("b")}}}
	_, want := generate(t, r, c)
	for range 50 {
		if _, got := generate(t, r, c); got != want {
			t.Fatalf("同じ Router から違う yaml が出た\n%s\n---\n%s", want, got)
		}
	}
}

func TestGenerate_SourceNotFound(t *testing.T) {
	c := config()
	c.Dir = t.TempDir()
	if _, err := openapi.Generate(example.NewRouter(), c); err == nil {
		t.Error("ソースが見つからないのに、説明の無い定義がエラーなしで出来た")
	}
}
