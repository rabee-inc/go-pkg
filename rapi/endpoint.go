package rapi

import (
	"reflect"
	"runtime"
	"strings"
)

type AuthType int

const (
	AuthNone AuthType = iota
	AuthRequired
	AuthOptional
)

// Endpoint は登録済みの 1 エンドポイントの、型と実装元の情報
type Endpoint struct {
	Method     string
	Path       string
	Auth       AuthType
	InputType  reflect.Type
	OutputType reflect.Type
	// RouterElement を作った関数。例: "example.com/app/handler.(*Team).Create"。分からなければ空
	HandlerName string
	// HandlerName が書かれているファイル。-trimpath でビルドすると絶対パスにならない
	HandlerFile string
	// NewHandlerMethod に渡された関数。例: "example.com/app/service.Team.Create"。nil なら空
	ServiceName string
}

// GetEndpoints は登録済みのエンドポイントを登録順に返す
func GetEndpoints(r Router) []*Endpoint {
	impl, ok := r.(*router)
	if !ok {
		return nil
	}
	endpoints := []*Endpoint{}
	impl.eachElement(func(r *router, fullPath string) {
		if r.path == "/" && fullPath != "/" {
			// Route("/a") の中の Get("/") は /a と /a/ の両方で呼べる
			fullPath = strings.TrimSuffix(fullPath, "/")
		}
		e := &Endpoint{
			Method:     r.method,
			Path:       strings.ReplaceAll(fullPath, "//", "/"),
			Auth:       r.auth,
			InputType:  reflect.TypeOf(r.element.GetEmptyInput()),
			OutputType: reflect.TypeOf(r.element.GetEmptyOutput()),
		}
		if s, ok := r.element.(interface{ source() elementSource }); ok {
			source := s.source()
			e.ServiceName = source.serviceName
			e.HandlerName, e.HandlerFile = source.handler(r.registeredFrom)
		}
		endpoints = append(endpoints, e)
	})
	return endpoints
}

type elementSource struct {
	callers     []uintptr
	serviceName string
}

// handler は、ルートを登録した関数 registeredFrom から直接呼ばれた関数を返す。
// 途中に挟まる共通のラッパー (NewHandlerMethod を包む関数) を、ハンドラーと取り違えないため。
func (s elementSource) handler(registeredFrom string) (name string, file string) {
	var prev runtime.Frame
	frames := runtime.CallersFrames(s.callers)
	for {
		frame, more := frames.Next()
		if frame.Function == registeredFrom {
			break
		}
		prev = frame
		if !more {
			return "", ""
		}
	}
	// 型引数を持つ関数は共通のラッパーで、ルートごとの関数ではない
	if strings.HasSuffix(prev.Function, "[...]") || isRapiFunc(prev.Function) {
		return "", ""
	}
	return prev.Function, prev.File
}

const maxCallerDepth = 32

func callerPCs() []uintptr {
	pcs := make([]uintptr, maxCallerDepth)
	return pcs[:runtime.Callers(2, pcs)]
}

func callerOutsideRapi() string {
	frames := runtime.CallersFrames(callerPCs())
	for {
		frame, more := frames.Next()
		if !isRapiFunc(frame.Function) {
			return frame.Function
		}
		if !more {
			return ""
		}
	}
}

var rapiFuncPrefix = reflect.TypeOf(router{}).PkgPath() + "."

func isRapiFunc(name string) bool {
	return strings.HasPrefix(name, rapiFuncPrefix)
}

func funcName(f any) string {
	v := reflect.ValueOf(f)
	if v.Kind() != reflect.Func || v.IsNil() {
		return ""
	}
	fn := runtime.FuncForPC(v.Pointer())
	if fn == nil {
		return ""
	}
	return strings.TrimSuffix(fn.Name(), "-fm")
}
