package openapi

import (
	"encoding"
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type direction int

const (
	forResponse direction = iota
	forRequest
)

// typeKey は components/schemas の 1 項目。
// 必須かどうかの決まりがリクエスト (validate タグ) とレスポンス (omitempty) で違うので、向きごとに分ける
type typeKey struct {
	rt  reflect.Type
	dir direction
}

type schemaBuilder struct {
	source *source
	enums  map[reflect.Type][]any
	// 参照される名前付きの型を、見つけた順に並べたもの
	order []typeKey
	names map[typeKey]string
}

func newSchemaBuilder(src *source, enums [][]any) *schemaBuilder {
	b := &schemaBuilder{
		source: src,
		enums:  map[reflect.Type][]any{},
		names:  map[typeKey]string{},
	}
	for _, values := range enums {
		if len(values) == 0 {
			continue
		}
		if rt := reflect.TypeOf(values[0]); rt.PkgPath() != "" {
			b.enums[rt] = values
		}
	}
	return b
}

var (
	timeType          = reflect.TypeFor[time.Time]()
	jsonMarshalerType = reflect.TypeFor[json.Marshaler]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
)

func implements(rt, iface reflect.Type) bool {
	return rt.Implements(iface) || reflect.PointerTo(rt).Implements(iface)
}

func deref(rt reflect.Type) reflect.Type {
	for rt.Kind() == reflect.Pointer {
		rt = rt.Elem()
	}
	return rt
}

// opaque は、フィールドや要素から JSON の形を決められない型なら、代わりに使う schema を返す
func opaque(rt reflect.Type) *schema {
	if rt == timeType {
		return &schema{Type: "string", Format: "date-time"}
	}
	if rt.Kind() == reflect.Interface {
		return &schema{}
	}
	if implements(rt, jsonMarshalerType) {
		switch rt.Kind() {
		case reflect.Struct:
			// json タグがあれば、MarshalJSON は変換を挟むだけで形はタグのとおりとみなす
			if hasJSONTag(rt) {
				return nil
			}
			return &schema{}
		case reflect.Slice:
			if rt.Elem().Kind() == reflect.Uint8 {
				return &schema{}
			}
			return nil
		case reflect.Array, reflect.Map:
			return nil
		}
		return &schema{}
	}
	if implements(rt, textMarshalerType) {
		return &schema{Type: "string"}
	}
	if rt.Kind() == reflect.Slice && rt.Elem().Kind() == reflect.Uint8 {
		return &schema{Type: "string", Format: "byte"}
	}
	return nil
}

func hasJSONTag(rt reflect.Type) bool {
	for f := range rt.Fields() {
		if _, ok := f.Tag.Lookup("json"); ok {
			return true
		}
	}
	return false
}

// collect は rt から参照される名前付きの型を登録する
func (b *schemaBuilder) collect(rt reflect.Type, dir direction) {
	rt = deref(rt)
	if _, ok := b.enums[rt]; ok {
		b.register(typeKey{rt, forResponse})
		return
	}
	if opaque(rt) != nil {
		return
	}
	switch rt.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		b.collect(rt.Elem(), dir)
	case reflect.Struct:
		if rt.Name() != "" && !b.register(typeKey{rt, dir}) {
			return
		}
		b.collectFields(jsonFields(rt), dir)
	}
}

func (b *schemaBuilder) collectFields(fields []jsonField, dir direction) {
	for _, f := range fields {
		b.collect(f.Type, dir)
	}
}

func (b *schemaBuilder) register(k typeKey) bool {
	if _, ok := b.names[k]; ok {
		return false
	}
	b.names[k] = ""
	b.order = append(b.order, k)
	return true
}

var invalidNameChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func sanitizeName(s string) string {
	return strings.Trim(invalidNameChars.ReplaceAllString(s, "_"), "_")
}

// assignNames は collect で集めた型に、重ならない名前を付ける
func (b *schemaBuilder) assignNames() {
	suffix := func(k typeKey) string {
		if _, both := b.names[typeKey{k.rt, forResponse}]; k.dir == forRequest && both {
			return "Input"
		}
		return ""
	}
	names := uniqueNames(b.order, func(k typeKey, level int) string {
		return qualifiedName(k.rt.PkgPath(), typeName(k.rt), level) + suffix(k)
	})
	for k, name := range names {
		b.names[k] = name
	}
}

var packagePathInName = regexp.MustCompile(`[^\[\],]*/`)

// typeName は型引数に含まれるパッケージのパスを省いた型名を返す
func typeName(rt reflect.Type) string {
	return packagePathInName.ReplaceAllString(rt.Name(), "")
}

func qualifiedName(pkgPath, name string, level int) string {
	switch level {
	case 0:
		return sanitizeName(name)
	case 1:
		return sanitizeName(pkgPath[strings.LastIndex(pkgPath, "/")+1:] + "." + name)
	case 2:
		return sanitizeName(pkgPath + "." + name)
	}
	return sanitizeName(pkgPath + "." + name + "_" + strconv.Itoa(level))
}

// uniqueNames は名前が重なったものだけ、重ならなくなるまで level を上げて名前を付ける
func uniqueNames[K comparable](keys []K, nameOf func(k K, level int) string) map[K]string {
	levels := map[K]int{}
	for {
		byName := map[string][]K{}
		for _, k := range keys {
			name := nameOf(k, levels[k])
			byName[name] = append(byName[name], k)
		}
		if len(byName) == len(keys) {
			names := map[K]string{}
			for name, ks := range byName {
				names[ks[0]] = name
			}
			return names
		}
		for _, ks := range byName {
			if len(ks) == 1 {
				continue
			}
			for i, k := range ks {
				if levels[k] < 2 || i > 0 {
					levels[k]++
				}
			}
		}
	}
}

func (b *schemaBuilder) components() (*orderedMap[*schema], error) {
	keys := slices.Clone(b.order)
	slices.SortFunc(keys, func(x, y typeKey) int {
		return strings.Compare(b.names[x], b.names[y])
	})
	schemas := &orderedMap[*schema]{}
	for _, k := range keys {
		s, err := b.component(k)
		if err != nil {
			return nil, err
		}
		schemas.set(b.names[k], s)
	}
	return schemas, nil
}

func (b *schemaBuilder) component(k typeKey) (*schema, error) {
	name, _, _ := strings.Cut(k.rt.Name(), "[")
	comment, err := b.source.typeComment(k.rt.PkgPath(), name)
	if err != nil {
		return nil, err
	}
	var s *schema
	if values, ok := b.enums[k.rt]; ok {
		s = primitive(k.rt)
		s.Enum = values
	} else if s, err = b.object(k.rt, jsonFields(k.rt), k.dir); err != nil {
		return nil, err
	}
	s.Description = comment
	return s, nil
}

// object は fields を properties に持つ schema を作る
func (b *schemaBuilder) object(rt reflect.Type, fields []jsonField, dir direction) (*schema, error) {
	s := &schema{Type: "object"}
	for _, f := range fields {
		comments, err := b.source.fieldComments(f.owner)
		if err != nil {
			return nil, err
		}
		rules := parseValidate(f.Tag.Get("validate"))
		fs, err := b.schema(f.Type, dir)
		if err != nil {
			return nil, err
		}
		if f.quoted {
			fs = &schema{Type: "string"}
		}
		if dir == forRequest {
			fs = applyRules(fs, deref(f.Type), rules)
		}
		fs = annotate(fs, comments[f.Name])
		if dir == forResponse && f.Type.Kind() == reflect.Pointer && !f.omitEmpty {
			fs = b.nullable(fs, deref(f.Type))
		}

		if s.Properties == nil {
			s.Properties = &orderedMap[*schema]{}
		}
		s.Properties.set(f.name, fs)
		required := !f.omitEmpty
		if dir == forRequest {
			required = rules.required
		}
		if required && !f.viaPointer {
			s.Required = append(s.Required, f.name)
		}
	}
	return s, nil
}

// wrapRef は $ref の schema を allOf で包む。
// OpenAPI 3.0 では、$ref と並べて書いた項目が無視されるため
func wrapRef(s *schema) *schema {
	if s.Ref == "" {
		return s
	}
	return &schema{AllOf: []*schema{s}}
}

func annotate(s *schema, description string) *schema {
	if description == "" {
		return s
	}
	s = wrapRef(s)
	s.Description = description
	return s
}

func (b *schemaBuilder) nullable(s *schema, rt reflect.Type) *schema {
	s = wrapRef(s)
	// nullable は type と一緒に書かないと効かない
	if s.AllOf != nil {
		s.Type = "object"
		if _, ok := b.enums[rt]; ok {
			s.Type = primitive(rt).Type
		}
	}
	// type を決めない schema は、もともと null を許す
	s.Nullable = s.Type != ""
	return s
}

func (b *schemaBuilder) schema(rt reflect.Type, dir direction) (*schema, error) {
	rt = deref(rt)
	if _, ok := b.enums[rt]; ok {
		return b.ref(typeKey{rt, forResponse}), nil
	}
	if s := opaque(rt); s != nil {
		return s, nil
	}
	switch rt.Kind() {
	case reflect.Struct:
		if _, ok := b.names[typeKey{rt, dir}]; ok {
			return b.ref(typeKey{rt, dir}), nil
		}
		return b.object(rt, jsonFields(rt), dir)
	case reflect.Map:
		elem, err := b.schema(rt.Elem(), dir)
		if err != nil {
			return nil, err
		}
		return &schema{Type: "object", AdditionalProperties: elem}, nil
	case reflect.Slice, reflect.Array:
		elem, err := b.schema(rt.Elem(), dir)
		if err != nil {
			return nil, err
		}
		return &schema{Type: "array", Items: elem}, nil
	}
	return primitive(rt), nil
}

func (b *schemaBuilder) ref(k typeKey) *schema {
	return &schema{Ref: "#/components/schemas/" + b.names[k]}
}

func primitive(rt reflect.Type) *schema {
	switch rt.Kind() {
	case reflect.String:
		return &schema{Type: "string"}
	case reflect.Bool:
		return &schema{Type: "boolean"}
	case reflect.Int64, reflect.Uint64:
		return &schema{Type: "integer", Format: "int64"}
	case reflect.Int32:
		return &schema{Type: "integer", Format: "int32"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32:
		return &schema{Type: "integer"}
	case reflect.Float32:
		return &schema{Type: "number", Format: "float"}
	case reflect.Float64:
		return &schema{Type: "number", Format: "double"}
	}
	return &schema{}
}

// jsonField は encoding/json が 1 つのキーとして扱うフィールド
type jsonField struct {
	reflect.StructField
	name      string
	omitEmpty bool
	quoted    bool
	// フィールドを宣言している struct。埋め込みのときは外側の struct と違う
	owner  reflect.Type
	tagged bool
	// 外側の struct からの経路。同じ型を 2 つの経路で埋め込んだときの区別に使う
	path []int
	// nil になりうる埋め込みの中にあり、JSON に出ないことがある
	viaPointer bool
}

// jsonFields は encoding/json と同じ決まり (埋め込みの展開・同名の優先順位) でフィールドを宣言順に返す
func jsonFields(rt reflect.Type) []jsonField {
	var all []jsonField
	visiting := map[reflect.Type]bool{}

	var walk func(rt reflect.Type, path []int, viaPointer bool)
	walk = func(rt reflect.Type, path []int, viaPointer bool) {
		if visiting[rt] {
			return
		}
		visiting[rt] = true
		defer delete(visiting, rt)

		for f := range rt.Fields() {
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if !f.IsExported() && (!f.Anonymous || ft.Kind() != reflect.Struct) {
				continue
			}
			name, options, _ := strings.Cut(tag, ",")
			if f.Anonymous && name == "" && ft.Kind() == reflect.Struct {
				walk(ft, append(slices.Clone(path), f.Index...), viaPointer || f.Type.Kind() == reflect.Pointer)
				continue
			}
			opts := strings.Split(options, ",")
			jf := jsonField{
				StructField: f,
				name:        name,
				omitEmpty:   slices.Contains(opts, "omitempty") || slices.Contains(opts, "omitzero"),
				quoted:      slices.Contains(opts, "string"),
				owner:       rt,
				tagged:      name != "",
				path:        append(slices.Clone(path), f.Index...),
				viaPointer:  viaPointer,
			}
			if name == "" {
				jf.name = f.Name
			}
			all = append(all, jf)
		}
	}
	walk(rt, nil, false)

	return slices.DeleteFunc(slices.Clone(all), func(f jsonField) bool {
		for _, other := range all {
			if other.name != f.name || slices.Equal(other.path, f.path) {
				continue
			}
			if len(other.path) < len(f.path) || (len(other.path) == len(f.path) && (other.tagged || !f.tagged)) {
				return true
			}
		}
		return false
	})
}

// validateRules は validate タグのうち、OpenAPI で表せるもの
type validateRules struct {
	required bool
	own      []validateRule
	// dive 以降の、要素に対する決まり
	elem []validateRule
}

type validateRule struct {
	name  string
	param string
}

func parseValidate(tag string) validateRules {
	var rules validateRules
	target := &rules.own
	for _, part := range strings.Split(tag, ",") {
		name, param, _ := strings.Cut(part, "=")
		switch {
		case name == "":
		case name == "dive":
			target = &rules.elem
		case name == "required" && target == &rules.own:
			rules.required = true
		default:
			*target = append(*target, validateRule{name, param})
		}
	}
	return rules
}

func applyRules(s *schema, rt reflect.Type, rules validateRules) *schema {
	if len(rules.elem) > 0 && s.Items != nil {
		s.Items = applyRuleList(s.Items, deref(rt.Elem()), rules.elem)
	}
	return applyRuleList(s, rt, rules.own)
}

func applyRuleList(s *schema, rt reflect.Type, rules []validateRule) *schema {
	if s.Ref != "" {
		return s
	}
	for _, r := range rules {
		switch r.name {
		case "email":
			s.Format = "email"
		case "url", "uri":
			s.Format = "uri"
		case "oneof":
			s.Enum = oneOfValues(rt, r.param)
		case "min", "gte":
			applyLimit(s, rt, r.param, true, false)
		case "max", "lte":
			applyLimit(s, rt, r.param, false, false)
		case "gt":
			applyLimit(s, rt, r.param, true, true)
		case "lt":
			applyLimit(s, rt, r.param, false, true)
		case "len":
			if !isNumber(rt) {
				applyLimit(s, rt, r.param, true, false)
				applyLimit(s, rt, r.param, false, false)
			}
		}
	}
	return s
}

func oneOfValues(rt reflect.Type, param string) []any {
	values := []any{}
	for _, v := range strings.Fields(param) {
		if isNumber(rt) {
			n, ok := parseNumber(v)
			if !ok {
				return nil
			}
			values = append(values, n)
			continue
		}
		values = append(values, v)
	}
	return values
}

func isNumber(rt reflect.Type) bool {
	return rt.Kind() >= reflect.Int && rt.Kind() <= reflect.Float64
}

func parseNumber(s string) (any, bool) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, true
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		return n, true
	}
	return nil, false
}

// applyLimit は上限か下限を付ける。validator は、数値なら値を、文字列なら文字数を、配列と map なら要素数を比べる
func applyLimit(s *schema, rt reflect.Type, param string, lower, exclusive bool) {
	if isNumber(rt) {
		n, ok := parseNumber(param)
		if !ok {
			return
		}
		if lower {
			s.Minimum, s.ExclusiveMinimum = n, exclusive
		} else {
			s.Maximum, s.ExclusiveMaximum = n, exclusive
		}
		return
	}

	n, err := strconv.Atoi(param)
	if err != nil {
		return
	}
	if exclusive && lower {
		n++
	} else if exclusive {
		n--
	}
	var min, max **int
	switch rt.Kind() {
	case reflect.String:
		min, max = &s.MinLength, &s.MaxLength
	case reflect.Slice, reflect.Array:
		min, max = &s.MinItems, &s.MaxItems
	case reflect.Map:
		min, max = &s.MinProperties, &s.MaxProperties
	default:
		return
	}
	if lower {
		*min = &n
	} else {
		*max = &n
	}
}
