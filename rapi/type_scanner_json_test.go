package rapi_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/rabee-inc/go-pkg/rapi"
)

type scannerBase struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type scannerMiddle struct {
	scannerBase
	Middle string `json:"middle"`
}

type scannerOuter struct {
	scannerMiddle
	ID string `json:"id"`
}

type scannerNode struct {
	Children []*scannerNode          `json:"children"`
	ByName   map[string]*scannerNode `json:"by_name,omitempty"`
	Hidden   string                  `json:"-"`
	NoTag    string
	callback func()
}

type scannerSiblingA struct {
	X int `json:"x"`
}

type scannerSiblingB struct {
	X string `json:"x"`
}

type scannerCycleA struct {
	*scannerCycleB
	A string `json:"a"`
}

type scannerCycleB struct {
	*scannerCycleA
	B string `json:"b"`
}

type scannerStatus string

func scanExport(value any) map[string]*rapi.TypeStructure {
	ts := rapi.NewTypeScanner().DisableStructField().AddStructTagName("json", "form")
	ts.Scan(value)
	return ts.Export()
}

func TestTypeScanner_RecursiveStruct(t *testing.T) {
	types := scanExport(scannerNode{})
	b, err := json.Marshal(types)
	if err != nil {
		t.Fatal(err)
	}

	fields := types["rapi_test.scannerNode"].Fields
	if len(fields) != 2 {
		t.Fatalf("fields = %s", b)
	}
	if f := fields["children"]; f.Kind != rapi.TypeKindArray || f.ElemType.Name != "rapi_test.scannerNode" || f.ElemType.Fields != nil {
		t.Errorf("children = %+v", f)
	}
	if f := fields["by_name"]; f.Kind != rapi.TypeKindMap || f.KeyType.Kind != rapi.TypeKindString || !f.OmitEmpty {
		t.Errorf("by_name = %+v", f)
	}
}

func TestTypeScanner_EmbeddedFieldsFollowEncodingJSON(t *testing.T) {
	// map の走査順で結果が変わらないことを見るため繰り返す
	for i := 0; i < 50; i++ {
		fields := scanExport(scannerOuter{})["rapi_test.scannerOuter"].Fields
		if fields["id"].Kind != rapi.TypeKindString {
			t.Fatalf("外側の id が埋め込み側で上書きされた: kind = %s", fields["id"].Kind)
		}
		if fields["name"] == nil || fields["middle"] == nil {
			t.Fatalf("多段の埋め込みが展開されていない: %v", fields)
		}
	}
}

// newStruct は、go vet が止めるタグの組み合わせを持つ struct を作る
func newStruct(fields ...reflect.StructField) any {
	return reflect.New(reflect.StructOf(fields)).Elem().Interface()
}

func TestTypeScanner_SiblingCollisionIsDeterministic(t *testing.T) {
	siblings := newStruct(
		reflect.StructField{Name: "ScannerSiblingB", Type: reflect.TypeFor[scannerSiblingB](), Anonymous: true},
		reflect.StructField{Name: "ScannerSiblingA", Type: reflect.TypeFor[scannerSiblingA](), Anonymous: true},
	)
	want := scanExport(siblings)["__unnamed__.0"].Fields["x"].Kind
	for range 50 {
		if got := scanExport(siblings)["__unnamed__.0"].Fields["x"].Kind; got != want {
			t.Fatalf("同じ型から違う結果が出た: %s, %s", want, got)
		}
	}
}

func TestTypeScanner_TaggedUnexportedFieldIsKept(t *testing.T) {
	value := newStruct(reflect.StructField{Name: "hidden", PkgPath: "rapi_test", Type: reflect.TypeFor[string](), Tag: `json:"hidden"`})
	if scanExport(value)["__unnamed__.0"].Fields["hidden"] == nil {
		t.Error("タグ付きの非公開フィールドが定義から消えた")
	}
}

func TestTypeScanner_MutuallyEmbedded(t *testing.T) {
	fields := scanExport(scannerCycleA{})["rapi_test.scannerCycleA"].Fields
	if fields["a"] == nil || fields["b"] == nil {
		t.Errorf("fields = %v", fields)
	}
}

func TestTypeScanner_UnnamedStruct(t *testing.T) {
	types := scanExport(struct {
		A struct {
			X int `json:"x"`
		} `json:"a"`
		B struct {
			Y int `json:"y"`
		} `json:"b"`
	}{})
	if len(types) != 3 {
		t.Fatalf("len = %d", len(types))
	}
	for name := range types {
		if strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }) {
			t.Errorf("制御文字を含む名前: %q", name)
		}
	}
}

func TestTypeScanner_StructFieldEnabledSkipsUnexported(t *testing.T) {
	ts := rapi.NewTypeScanner()
	ts.Scan(scannerNode{})
	fields := ts.Export()["rapi_test.scannerNode"].Fields
	if fields["NoTag"] == nil {
		t.Error("公開フィールドが無い")
	}
	if fields["callback"] != nil {
		t.Error("非公開フィールドが含まれている")
	}
}

func TestTypeScanner_Union(t *testing.T) {
	ts := rapi.NewTypeScanner()
	if ts.ScanUnion(nil) != nil {
		t.Error("空の値で nil にならない")
	}
	ts.ScanUnion([]any{scannerStatus("a"), scannerStatus("b")})
	u := ts.ExportUnion()["rapi_test.scannerStatus"]
	if u == nil || u.Kind != rapi.TypeKindString || len(u.Values) != 2 {
		t.Errorf("union = %+v", u)
	}
}
