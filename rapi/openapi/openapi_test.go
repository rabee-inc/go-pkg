package openapi_test

import (
	"flag"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/rabee-inc/go-pkg/rapi"
	"github.com/rabee-inc/go-pkg/rapi/openapi"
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

func TestGenerate_PrefixMatchesWholeSegment(t *testing.T) {
	c := config()
	c.PathPrefix = "/man"
	_, got := generate(t, example.NewRouter(), c)
	if strings.Contains(got, "ager/teams") {
		t.Errorf("/man が /manager に一致した\n%s", got)
	}
}

func TestGenerate_SourceNotFound(t *testing.T) {
	c := config()
	c.Dir = t.TempDir()
	if _, err := openapi.Generate(example.NewRouter(), c); err == nil {
		t.Error("ソースが見つからないのに、説明の無い定義がエラーなしで出来た")
	}
}
