package openapi

import (
	"encoding/json"
	"reflect"
	"testing"
)

type sharedBase struct {
	ID string `json:"id"`
}

type sharedA struct {
	sharedBase
	A string `json:"a"`
}

type sharedB struct {
	sharedBase
	B string `json:"b"`
}

type taggedID struct {
	ID string `json:"id"`
}

func TestJSONFields_CollisionMatchesEncodingJSON(t *testing.T) {
	embed := func(name string, rt reflect.Type) reflect.StructField {
		return reflect.StructField{Name: name, Type: rt, Anonymous: true}
	}
	a, b := embed("SharedA", reflect.TypeFor[sharedA]()), embed("SharedB", reflect.TypeFor[sharedB]())
	id := reflect.StructField{Name: "ID", Type: reflect.TypeFor[int](), Tag: `json:"id"`}

	// go vet がタグの重複を止めるので、型は reflect で組む
	for name, fields := range map[string][]reflect.StructField{
		"同じ深さの二経路":     {a, b},
		"外側が優先":        {a, b, id},
		"浅い埋め込みが優先":    {a, b, embed("TaggedID", reflect.TypeFor[taggedID]())},
		"衝突しない 1 つの経路": {a},
	} {
		rt := reflect.StructOf(fields)
		encoded, err := json.Marshal(reflect.New(rt).Interface())
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]any{}
		if err := json.Unmarshal(encoded, &want); err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, f := range jsonFields(rt) {
			if got[f.name] {
				t.Errorf("%s: %q が 2 回出た", name, f.name)
			}
			got[f.name] = true
			if _, ok := want[f.name]; !ok {
				t.Errorf("%s: JSON に出ない %q が出た", name, f.name)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: got %v, JSON = %s", name, got, encoded)
		}
	}
}
