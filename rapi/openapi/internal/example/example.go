// Package example は openapi のテストで使う、rapi を使うアプリの見本
package example

import (
	"context"
	"net/http"

	"github.com/rabee-inc/go-pkg/rapi"
	"github.com/rabee-inc/go-pkg/rapi/openapi/internal/example/handler"
	"github.com/rabee-inc/go-pkg/rapi/openapi/internal/example/service"
)

type teamService struct{}

func (teamService) Get(context.Context, *service.TeamGetInput) (*service.TeamGetOutput, error) {
	return nil, nil
}
func (teamService) List(context.Context, *service.TeamListInput) (*service.TeamListOutput, error) {
	return nil, nil
}
func (teamService) Create(context.Context, *service.TeamCreateInput) (*service.TeamCreateOutput, error) {
	return nil, nil
}
func (teamService) Delete(context.Context, *service.TeamDeleteInput) error { return nil }
func (teamService) Members(context.Context) (*service.TeamMembersOutput, error) {
	return nil, nil
}
func (teamService) Archive(context.Context, *service.TeamArchiveInput) (*service.TeamArchiveOutput, error) {
	return nil, nil
}

func NewRouter() rapi.Router {
	noop := func(next http.Handler) http.Handler { return next }
	hTeam := handler.NewTeam(teamService{})

	r := rapi.NewRouter()
	r.SetAuthMiddleware(noop)
	r.SetOptAuthMiddleware(noop)
	r.Get("/ping", handler.Ping())
	r.Route("/manager", func(r rapi.Router) {
		r.Route("/teams", func(r rapi.Router) {
			r.Auth().Get("/", hTeam.List())
			r.Auth().With(noop).Post("/", hTeam.Create())
			r.With(noop).Route("/{team_id:[a-z]{2,}}", func(r rapi.Router) {
				r.OptAuth().Get("/", hTeam.Get())
				r.Auth().Delete("/", hTeam.Delete())
				r.Auth().Get("/members", hTeam.Members())
				r.Auth().Post("/archive", hTeam.Archive())
			})
		})
	})
	return r
}
