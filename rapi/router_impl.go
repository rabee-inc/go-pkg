package rapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func NewRouter() Router {
	r := &router{
		chiRouter:          chi.NewRouter(),
		children:           []*router{},
		authMiddlewares:    chi.Middlewares{},
		optAuthMiddlewares: chi.Middlewares{},
	}
	r.root = r
	return r
}

type router struct {
	method             string
	path               string
	root               *router
	auth               AuthType
	chiRouter          chi.Router
	element            RouterElement
	registeredFrom     string
	children           []*router
	authMiddlewares    chi.Middlewares
	optAuthMiddlewares chi.Middlewares
}

func (r *router) sub() *router {
	subRouter := &router{
		children: []*router{},
		root:     r.root,
		auth:     r.auth,
	}
	r.children = append(r.children, subRouter)
	return subRouter
}

func (r *router) handle(method string, pattern string, re RouterElement) {
	subRouter := r.sub()
	subRouter.chiRouter = r.chiRouter
	subRouter.element = re
	subRouter.path = pattern
	subRouter.method = method
	subRouter.registeredFrom = callerOutsideRapi()

	subRouter.chiRouter.MethodFunc(method, pattern, re.GetHandleFunc())
}

func (r *router) GetChiRouter() chi.Router {
	return r.chiRouter
}

func (r *router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.chiRouter.ServeHTTP(w, req)
}

func (r *router) Route(pattern string, fn func(r Router)) Router {
	subRouter := r.sub()
	subRouter.path = pattern

	r.chiRouter.Route(pattern, func(chiRouter chi.Router) {
		subRouter.chiRouter = chiRouter
		if fn != nil {
			fn(subRouter)
		}
	})

	return subRouter
}

func (r *router) Use(middlewares ...func(http.Handler) http.Handler) {
	r.chiRouter.Use(middlewares...)
}

func (r *router) SetAuthMiddleware(middlewares ...func(http.Handler) http.Handler) {
	r.root.authMiddlewares = append(r.root.authMiddlewares, middlewares...)
}

func (r *router) SetOptAuthMiddleware(middlewares ...func(http.Handler) http.Handler) {
	r.root.optAuthMiddlewares = append(r.root.optAuthMiddlewares, middlewares...)
}

func (r *router) With(middlewares ...func(http.Handler) http.Handler) Router {
	return r.with(middlewares...)
}

func (r *router) with(middlewares ...func(http.Handler) http.Handler) *router {
	subRouter := r.sub()
	subRouter.chiRouter = r.chiRouter.With(middlewares...)
	return subRouter
}

func (r *router) Auth() Router {
	// 未設定のまま進めると、認証なしで公開されるルートが起動時に気づかれず出来上がる
	if len(r.root.authMiddlewares) == 0 {
		panic("rapi: Auth() の前に SetAuthMiddleware() を呼んでください")
	}
	subRouter := r.with(r.root.authMiddlewares...)
	subRouter.auth = AuthRequired
	return subRouter
}

func (r *router) OptAuth() Router {
	if len(r.root.optAuthMiddlewares) == 0 {
		panic("rapi: OptAuth() の前に SetOptAuthMiddleware() を呼んでください")
	}
	subRouter := r.with(r.root.optAuthMiddlewares...)
	// 必須の認証の内側では、任意の認証を足しても必須のまま
	if r.auth != AuthRequired {
		subRouter.auth = AuthOptional
	}
	return subRouter
}

func (r *router) Connect(pattern string, re RouterElement) {
	r.handle(http.MethodConnect, pattern, re)
}

func (r *router) Delete(pattern string, re RouterElement) {
	r.handle(http.MethodDelete, pattern, re)
}

func (r *router) Get(pattern string, re RouterElement) {
	r.handle(http.MethodGet, pattern, re)
}

func (r *router) Head(pattern string, re RouterElement) {
	r.handle(http.MethodHead, pattern, re)
}

func (r *router) Options(pattern string, re RouterElement) {
	r.handle(http.MethodOptions, pattern, re)
}

func (r *router) Patch(pattern string, re RouterElement) {
	r.handle(http.MethodPatch, pattern, re)
}

func (r *router) Post(pattern string, re RouterElement) {
	r.handle(http.MethodPost, pattern, re)
}

func (r *router) Put(pattern string, re RouterElement) {
	r.handle(http.MethodPut, pattern, re)
}

func (r *router) Trace(pattern string, re RouterElement) {
	r.handle(http.MethodTrace, pattern, re)
}

// eachElement は登録されたエンドポイントを登録順にたどる
func (r *router) eachElement(fn func(r *router, fullPath string)) {
	var walk func(r *router, parentPath string)
	walk = func(r *router, parentPath string) {
		fullPath := parentPath + r.path
		if r.element != nil {
			fn(r, fullPath)
		}
		for _, child := range r.children {
			walk(child, fullPath)
		}
	}
	walk(r.root, "")
}

func (r *router) GetRouterDefinition() ([]*RouterDefinition, map[string]*TypeStructure) {
	ts := NewTypeScanner()
	ts.DisableStructField()
	ts.AddStructTagName("json", "form")

	routerDefinitions := []*RouterDefinition{}
	r.eachElement(func(r *router, fullPath string) {
		routerDefinitions = append(routerDefinitions, &RouterDefinition{
			FullPathName:        fullPath,
			CurrentPathName:     r.path,
			Method:              r.method,
			WithAuth:            r.auth != AuthNone,
			InputTypeStructure:  ts.Scan(r.element.GetEmptyInput()),
			OutputTypeStructure: ts.Scan(r.element.GetEmptyOutput()),
		})
	})
	return routerDefinitions, ts.Export()
}
