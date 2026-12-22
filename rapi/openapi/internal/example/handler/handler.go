package handler

import (
	"context"

	"github.com/rabee-inc/go-pkg/rapi"
	"github.com/rabee-inc/go-pkg/rapi/openapi/internal/example/service"
)

type empty struct{}

// NewHandlerMethod は各プロジェクトが持つ共通のラッパーを模したもの
func NewHandlerMethod[I, O any](f func(ctx context.Context, param *I) (*O, error)) rapi.HandlerMethod[I] {
	return rapi.NewHandlerMethod(f)
}

func NewEmptyInputHandlerMethod[O any](f func(ctx context.Context) (*O, error)) rapi.HandlerMethod[empty] {
	return NewHandlerMethod(func(ctx context.Context, param *empty) (*O, error) { return f(ctx) })
}

func NewEmptyOutputHandlerMethod[I any](f func(ctx context.Context, param *I) error) rapi.HandlerMethod[I] {
	return NewHandlerMethod(func(ctx context.Context, param *I) (*empty, error) { return &empty{}, f(ctx, param) })
}

// Ping は疎通を確認する
func Ping() rapi.RouterElement {
	return rapi.NewHandlerMethod[empty, empty](nil)
}

// チーム
type Team struct {
	sTeam service.Team
}

func NewTeam(sTeam service.Team) *Team {
	return &Team{sTeam}
}

func (h *Team) List() rapi.RouterElement {
	return NewHandlerMethod(h.sTeam.List)
}

func (h *Team) Get() rapi.RouterElement {
	return NewHandlerMethod(h.sTeam.Get)
}

// Create ... チームを作成する (ハンドラーのコメントを優先する)
func (h *Team) Create() rapi.RouterElement {
	return NewHandlerMethod(h.sTeam.Create)
}

func (h *Team) Delete() rapi.RouterElement {
	return NewEmptyOutputHandlerMethod(h.sTeam.Delete)
}

func (h *Team) Members() rapi.RouterElement {
	hm := NewEmptyInputHandlerMethod(h.sTeam.Members)
	return hm
}

func (h *Team) Archive() rapi.RouterElement {
	return NewHandlerMethod(h.sTeam.Archive)
}
