package rapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rabee-inc/go-pkg/rapi"
)

type routerInput struct {
	ID   string `url:"id"`
	Name string `json:"name" validate:"required"`
}

type routerOutput struct {
	Name string `json:"name"`
}

func newElement(called *bool) rapi.RouterElement {
	hm := rapi.NewHandlerMethod(func(ctx context.Context, param *routerInput) (*routerOutput, error) {
		if called != nil {
			*called = true
		}
		return &routerOutput{}, nil
	})
	hm.SetRenderFunc(func(ctx context.Context, w http.ResponseWriter, r *http.Request, output any) {
		w.WriteHeader(http.StatusOK)
	})
	return hm
}

func traceMiddleware(trace *[]string, name string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*trace = append(*trace, name)
			next.ServeHTTP(w, r)
		})
	}
}

func request(r http.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func mustPanic(t *testing.T, message string, f func()) {
	t.Helper()
	defer func() {
		t.Helper()
		v := recover()
		if v == nil {
			t.Fatal("panic しなかった")
		}
		if s, _ := v.(string); !strings.Contains(s, message) {
			t.Fatalf("panic の内容が違う: %v", v)
		}
	}()
	f()
}

func TestRouter_MiddlewareOrder(t *testing.T) {
	var trace []string
	r := rapi.NewRouter()
	r.Use(traceMiddleware(&trace, "use"))
	r.SetAuthMiddleware(traceMiddleware(&trace, "auth1"), traceMiddleware(&trace, "auth2"))
	r.SetOptAuthMiddleware(traceMiddleware(&trace, "opt"))
	r.Route("/a", func(r rapi.Router) {
		r.Auth().With(traceMiddleware(&trace, "with")).Get("/auth", newElement(nil))
		r.OptAuth().Get("/opt", newElement(nil))
		r.Get("/none", newElement(nil))
	})

	for path, want := range map[string]string{
		"/a/auth": "use,auth1,auth2,with",
		"/a/opt":  "use,opt",
		"/a/none": "use",
	} {
		trace = nil
		if w := request(r, http.MethodGet, path); w.Code != http.StatusOK {
			t.Errorf("%s: status = %d", path, w.Code)
		}
		if got := strings.Join(trace, ","); got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}
}

func TestRouter_AuthWithoutMiddlewarePanics(t *testing.T) {
	mustPanic(t, "SetAuthMiddleware", func() { rapi.NewRouter().Auth() })
	mustPanic(t, "SetOptAuthMiddleware", func() { rapi.NewRouter().OptAuth() })
}

func TestRouter_SetAuthMiddlewareOnSubRouterKeepsRootMiddleware(t *testing.T) {
	var trace []string
	r := rapi.NewRouter()
	r.SetAuthMiddleware(traceMiddleware(&trace, "root"))
	r.SetOptAuthMiddleware(traceMiddleware(&trace, "optroot"))
	r.Route("/sub", func(r rapi.Router) {
		r.SetAuthMiddleware(traceMiddleware(&trace, "sub"))
		r.SetOptAuthMiddleware(traceMiddleware(&trace, "optsub"))
		r.Auth().Get("/auth", newElement(nil))
		r.OptAuth().Get("/opt", newElement(nil))
	})

	request(r, http.MethodGet, "/sub/auth")
	request(r, http.MethodGet, "/sub/opt")
	if got := strings.Join(trace, ","); got != "root,sub,optroot,optsub" {
		t.Errorf("got %q", got)
	}
}

func TestRouter_RouteWithNilFunc(t *testing.T) {
	r := rapi.NewRouter()
	sub := r.Route("/sub", nil)
	sub.Get("/x", newElement(nil))

	if w := request(r, http.MethodGet, "/sub/x"); w.Code != http.StatusOK {
		t.Errorf("status = %d", w.Code)
	}
}

func TestRouter_Methods(t *testing.T) {
	r := rapi.NewRouter()
	for method, register := range map[string]func(string, rapi.RouterElement){
		http.MethodConnect: r.Connect,
		http.MethodDelete:  r.Delete,
		http.MethodGet:     r.Get,
		http.MethodHead:    r.Head,
		http.MethodOptions: r.Options,
		http.MethodPatch:   r.Patch,
		http.MethodPost:    r.Post,
		http.MethodPut:     r.Put,
		http.MethodTrace:   r.Trace,
	} {
		called := false
		register("/"+strings.ToLower(method), newElement(&called))
		request(r, method, "/"+strings.ToLower(method))
		if !called {
			t.Errorf("%s: handler が呼ばれていない", method)
		}
	}
}

func TestGetRouterDefinition(t *testing.T) {
	noop := func(next http.Handler) http.Handler { return next }
	r := rapi.NewRouter()
	r.SetAuthMiddleware(noop)
	r.SetOptAuthMiddleware(noop)
	r.Route("/items", func(r rapi.Router) {
		r.Get("/", newElement(nil))
		r.Auth().Post("/", newElement(nil))
		r.Auth().With(noop).Put("/{id}", newElement(nil))
		r.OptAuth().Delete("/{id}", newElement(nil))
		r.Auth().Route("/nested", func(r rapi.Router) {
			r.Get("/", newElement(nil))
		})
	})

	definitions, types := r.GetRouterDefinition()

	want := []struct {
		method, full, current string
		withAuth              bool
	}{
		{"GET", "/items/", "/", false},
		{"POST", "/items/", "/", true},
		{"PUT", "/items/{id}", "/{id}", true},
		{"DELETE", "/items/{id}", "/{id}", true},
		{"GET", "/items/nested/", "/", true},
	}
	if len(definitions) != len(want) {
		t.Fatalf("len = %d, want %d", len(definitions), len(want))
	}
	for i, w := range want {
		d := definitions[i]
		if d.Method != w.method || d.FullPathName != w.full || d.CurrentPathName != w.current {
			t.Errorf("%d: got %s %s (%s)", i, d.Method, d.FullPathName, d.CurrentPathName)
		}
		if d.WithAuth != w.withAuth {
			t.Errorf("%s %s: WithAuth = %v, want %v", d.Method, d.FullPathName, d.WithAuth, w.withAuth)
		}
		if d.InputTypeStructure.Name != "rapi_test.routerInput" || d.OutputTypeStructure.Name != "rapi_test.routerOutput" {
			t.Errorf("%d: input = %s, output = %s", i, d.InputTypeStructure.Name, d.OutputTypeStructure.Name)
		}
	}

	fields := types["rapi_test.routerInput"].Fields
	if len(fields) != 1 || fields["name"].Validate != "required" {
		t.Errorf("fields = %+v", fields)
	}
}

func TestGetEndpoints(t *testing.T) {
	r := rapi.NewRouter()
	r.Get("/", newElement(nil))
	r.Route("/items", func(r rapi.Router) {
		r.Get("/", newElement(nil))
		r.Get("/new/", newElement(nil))
	})
	r.Route("/slash/", func(r rapi.Router) {
		r.Get("/x", newElement(nil))
	})

	var paths []string
	for _, e := range rapi.GetEndpoints(r) {
		paths = append(paths, e.Path)
		if w := request(r, http.MethodGet, e.Path); w.Code != http.StatusOK {
			t.Errorf("%s: status = %d", e.Path, w.Code)
		}
		if e.HandlerName != "github.com/rabee-inc/go-pkg/rapi_test.newElement" {
			t.Errorf("%s: HandlerName = %q", e.Path, e.HandlerName)
		}
	}
	if got := strings.Join(paths, ","); got != "/,/items,/items/new/,/slash/x" {
		t.Errorf("paths = %s", got)
	}
}

func TestGetEndpoints_RequiredAuthIsNotWeakenedByOptAuth(t *testing.T) {
	noop := func(next http.Handler) http.Handler { return next }
	r := rapi.NewRouter()
	r.SetAuthMiddleware(noop)
	r.SetOptAuthMiddleware(noop)
	r.Auth().OptAuth().Get("/both", newElement(nil))
	r.OptAuth().Auth().Get("/reverse", newElement(nil))
	r.OptAuth().Get("/opt", newElement(nil))

	want := map[string]rapi.AuthType{"/both": rapi.AuthRequired, "/reverse": rapi.AuthRequired, "/opt": rapi.AuthOptional}
	for _, e := range rapi.GetEndpoints(r) {
		if e.Auth != want[e.Path] {
			t.Errorf("%s: Auth = %v, want %v", e.Path, e.Auth, want[e.Path])
		}
	}
}

func TestHandlerMethod_BeforeHandleErrorWritesResponse(t *testing.T) {
	hm := rapi.NewHandlerMethod(func(ctx context.Context, param *routerInput) (*routerOutput, error) {
		return nil, errors.New("error")
	})
	hm.BeforeHandleError(func(ctx context.Context, w http.ResponseWriter, r *http.Request, err error) error {
		http.Error(w, "handled", http.StatusTeapot)
		return nil
	})
	r := rapi.NewRouter()
	r.Get("/", hm)
	if w := request(r, http.MethodGet, "/"); w.Code != http.StatusTeapot || strings.TrimSpace(w.Body.String()) != "handled" {
		t.Errorf("status = %d, body = %q", w.Code, w.Body.String())
	}
}

func TestHandlerMethod_ErrorWithoutHandleErrorFunc(t *testing.T) {
	hm := rapi.NewHandlerMethod(func(ctx context.Context, param *routerInput) (*routerOutput, error) {
		return nil, errors.New("secret detail")
	})
	r := rapi.NewRouter()
	r.Get("/", hm)

	w := request(r, http.MethodGet, "/")
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "secret detail") {
		t.Errorf("内部のエラー内容が応答に出ている: %s", w.Body.String())
	}
}

func TestHandlerMethod_Sequence(t *testing.T) {
	var steps []string
	step := func(name string) { steps = append(steps, name) }

	hm := rapi.NewHandlerMethod(func(ctx context.Context, param *routerInput) (*routerOutput, error) {
		step("service:" + param.ID)
		return &routerOutput{}, nil
	})
	hm.SetInputFunc(func(ctx context.Context, r *http.Request, param any) error {
		step("input")
		rapi.FillURLParam(r, param)
		return nil
	})
	hm.AfterInput(func(ctx context.Context, r *http.Request, param *routerInput) error { step("afterInput"); return nil })
	hm.SetValidateFunc(func(ctx context.Context, param any) error { step("validate"); return nil })
	hm.AfterValidate(func(ctx context.Context, param *routerInput) error { step("afterValidate"); return nil })
	hm.SetRenderFunc(func(ctx context.Context, w http.ResponseWriter, r *http.Request, output any) { step("render") })

	r := rapi.NewRouter()
	r.Get("/{id}", hm)
	request(r, http.MethodGet, "/abc")

	if got := strings.Join(steps, ","); got != "input,afterInput,validate,afterValidate,service:abc,render" {
		t.Errorf("got %q", got)
	}
}

func TestHandlerMethod_ErrorStopsAndIsRewritten(t *testing.T) {
	original := errors.New("original")
	rewritten := errors.New("rewritten")
	called := false

	hm := rapi.NewHandlerMethod(func(ctx context.Context, param *routerInput) (*routerOutput, error) {
		called = true
		return nil, nil
	})
	hm.SetValidateFunc(func(ctx context.Context, param any) error { return original })
	hm.BeforeHandleError(func(ctx context.Context, w http.ResponseWriter, r *http.Request, err error) error {
		if err != original {
			t.Errorf("err = %v", err)
		}
		return rewritten
	})
	hm.SetHandleErrorFunc(func(ctx context.Context, w http.ResponseWriter, r *http.Request, err error) {
		http.Error(w, err.Error(), http.StatusBadRequest)
	})

	r := rapi.NewRouter()
	r.Get("/", hm)
	w := request(r, http.MethodGet, "/")

	if called {
		t.Error("検証に失敗したのに service が呼ばれた")
	}
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "rewritten") {
		t.Errorf("status = %d, body = %s", w.Code, w.Body.String())
	}
}
