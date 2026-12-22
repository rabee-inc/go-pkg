package rapi

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

type typeScanner struct {
	types              map[string]*TypeStructure
	unions             map[string]*UnionStructure
	structFieldEnabled bool
	structTagNames     []string
	unnamedCount       int
}

func NewTypeScanner() TypeScanner {
	return &typeScanner{
		types:              map[string]*TypeStructure{},
		unions:             map[string]*UnionStructure{},
		structFieldEnabled: true,
		structTagNames:     []string{},
	}
}

func (t *typeScanner) EnableStructField() TypeScanner {
	t.structFieldEnabled = true
	return t
}

func (t *typeScanner) DisableStructField() TypeScanner {
	t.structFieldEnabled = false
	return t
}

func (t *typeScanner) AddStructTagName(tagName ...string) TypeScanner {
	t.structTagNames = append(t.structTagNames, tagName...)
	return t
}

func (t *typeScanner) Scan(value any) *TypeStructure {
	return t.scan(reflect.TypeOf(value), false)
}

func (ts *TypeStructure) getFieldsRemovedStruct() *TypeStructure {
	copied := &TypeStructure{}
	copied.Name = ts.Name
	copied.GoTypeName = ts.GoTypeName
	copied.Kind = ts.Kind
	return copied
}

func typeKindOf(rt reflect.Type) string {
	switch rt.Kind() {
	case reflect.String:
		return TypeKindString
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return TypeKindInt
	case reflect.Float32, reflect.Float64:
		return TypeKindFloat
	case reflect.Bool:
		return TypeKindBool
	case reflect.Map:
		return TypeKindMap
	case reflect.Slice, reflect.Array, reflect.Chan:
		return TypeKindArray
	case reflect.Struct:
		return TypeKindStruct
	case reflect.Interface:
		return TypeKindAny
	default:
		panic(fmt.Sprintf("Invalid type: %s. (%s)", rt.Kind().String(), rt.String()))
	}
}

func (t *typeScanner) scan(rt reflect.Type, ignoreField bool) *TypeStructure {
	if rt == nil {
		return nil
	}

	// pointer の場合は pointer じゃなくなるまで Elem
	for rt.Kind() == reflect.Pointer {
		rt = rt.Elem()
	}

	ts := &TypeStructure{
		Kind: typeKindOf(rt),
	}

	switch rt.Kind() {
	// map
	case reflect.Map:
		ts.Name = rt.Name()
		ts.GoTypeName = rt.String()
		ts.KeyType = t.scan(rt.Key(), true)
		ts.ElemType = t.scan(rt.Elem(), true)

	// array
	case reflect.Slice, reflect.Array, reflect.Chan:
		ts.Name = rt.Name()
		ts.GoTypeName = rt.String()
		ts.ElemType = t.scan(rt.Elem(), true)

	// struct
	case reflect.Struct:
		name := rt.Name()

		if name == "" {
			name = "__unnamed__." + strconv.Itoa(t.unnamedCount)
			t.unnamedCount++
		} else {
			name = rt.String()
		}

		if v, ok := t.types[name]; ok {
			if ignoreField {
				return v.getFieldsRemovedStruct()
			}
			return v
		}

		ts.Name = name
		ts.GoTypeName = rt.String()
		ts.Fields = map[string]*TypeStructure{}

		t.types[name] = ts
		for field := range rt.Fields() {
			keyName := ""

			hasSkip := false
			omitEmpty := false
			for _, tagName := range t.structTagNames {
				tagValue := field.Tag.Get(tagName)
				values := strings.Split(tagValue, ",")
				tagValue = values[0]

				if tagValue == "-" {
					hasSkip = true
					break
				}
				keyName = tagValue
				if keyName != "" {
					omitEmpty = slices.Contains(values[1:], "omitempty")
					break
				}
			}

			if hasSkip {
				continue
			}

			if keyName == "" {
				// embedded field の場合は、自身のフィールドとして処理する
				if field.Anonymous {
					fieldTs := t.scan(field.Type, false)
					if fieldTs != nil {
						if ts.InlineEmbeddedFields == nil {
							ts.InlineEmbeddedFields = map[string]*TypeStructure{}
						}
						// scan 完了後にインライン展開させるために登録しておく
						ts.InlineEmbeddedFields[fieldTs.Name] = fieldTs
					}
					continue
				}

				// struct tag による命名がなく、 structFieldEnabled が false の場合は、そのフィールドは存在しないものとして扱う
				if !t.structFieldEnabled || !field.IsExported() {
					continue
				}
				// tag による命名がない場合は、フィールド名をそのまま使用する
				keyName = field.Name
			}

			fieldTs := t.scan(field.Type, true)
			if fieldTs != nil {
				fieldTs.OmitEmpty = omitEmpty
				fieldTs.Validate = field.Tag.Get("validate")
				ts.Fields[keyName] = fieldTs
			}
		}

		// json 化するときに再帰的に参照され続けないように fields を削除
		if ignoreField {
			return ts.getFieldsRemovedStruct()
		}

	// primitive or other
	default:
		ts.Name = rt.Name()
		ts.GoTypeName = rt.String()
	}

	return ts
}

func (t *typeScanner) formatScannedTypeStructure(ts *TypeStructure) {
	embedded := ts.InlineEmbeddedFields
	// 互いに埋め込み合う型で無限に再帰しないよう、展開を始めた時点で外す
	ts.InlineEmbeddedFields = nil
	// 埋め込み同士で名前が重なったときに、残る方が実行ごとに変わらないよう順序を決める
	for _, name := range slices.Sorted(maps.Keys(embedded)) {
		embeddedTs := embedded[name]
		// 埋め込み先がさらに埋め込みを持つ場合があるので、先に埋め込み先を展開する
		t.formatScannedTypeStructure(embeddedTs)
		for k, v := range embeddedTs.Fields {
			// 外側と同名のフィールドは、 encoding/json と同じく外側を優先する
			if _, ok := ts.Fields[k]; !ok {
				ts.Fields[k] = v
			}
		}
	}

	for _, field := range ts.Fields {
		t.formatScannedTypeStructure(field)
	}
}

func (t *typeScanner) Export() map[string]*TypeStructure {
	for _, v := range t.types {
		t.formatScannedTypeStructure(v)
	}
	return maps.Clone(t.types)
}

func (t *typeScanner) ScanUnion(values []any) *UnionStructure {
	if len(values) == 0 {
		return nil
	}
	rt := reflect.TypeOf(values[0])
	typeName := rt.Name()
	if typeName == "" {
		return nil
	}

	kind := typeKindOf(rt)
	switch kind {
	case TypeKindString, TypeKindInt, TypeKindFloat:
	default:
		panic(fmt.Sprintf("Invalid type: %s. (%s)", rt.Kind().String(), rt.String()))
	}

	us := &UnionStructure{
		Name:       typeName,
		GoTypeName: rt.String(),
		Kind:       kind,
		Values:     values,
	}

	t.unions[us.GoTypeName] = us
	return us
}

func (t *typeScanner) ExportUnion() map[string]*UnionStructure {
	return maps.Clone(t.unions)
}
