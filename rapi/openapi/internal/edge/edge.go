// Package edge は、説明や型の対応を取り違えやすい書き方を集めた、openapi のテスト用の見本
package edge

import (
	"context"

	"github.com/rabee-inc/go-pkg/rapi"
)

type Service interface {
	// 監査の記録を残す
	Audit(ctx context.Context, param *Input) error

	// 更新する
	Update(ctx context.Context, param *Input) (*Output, error)

	// 削除する
	Delete(ctx context.Context, param *Input) error
}

type Func func(ctx context.Context, param *Input) (*Output, error)

// Wrap は型引数を持たない共通のラッパー
func Wrap(f func(ctx context.Context, param *Input) (*Output, error)) rapi.RouterElement {
	return rapi.NewHandlerMethod(f)
}

// WrapNamed は名前付きの関数型を受け取る共通のラッパー
func WrapNamed(f Func) rapi.RouterElement {
	return rapi.NewHandlerMethod(func(ctx context.Context, param *Input) (*Output, error) { return f(ctx, param) })
}

func newEmptyOutput(f func(ctx context.Context, param *Input) error) rapi.RouterElement {
	return rapi.NewHandlerMethod(func(ctx context.Context, param *Input) (*struct{}, error) { return nil, f(ctx, param) })
}

func observe(func(ctx context.Context, param *Input) error) {}

type Handler struct {
	S Service
}

func (h *Handler) DeleteWithAudit() rapi.RouterElement {
	observe(h.S.Audit)
	return newEmptyOutput(h.S.Delete)
}

// Element は I と O を持つだけの RouterElement を作る
func Element[I, O any]() rapi.RouterElement {
	return rapi.NewHandlerMethod[I, O](nil)
}

type Input struct {
	MeUserID string `json:"me_user_id" assign:"user_id"`
	ID       string `json:"id" url:"id"`
	Name     string `json:"name"`
}

type Base struct {
	ID string `json:"id"`
}

type EmbedA struct {
	Base
	A string `json:"a"`
}

type Details struct {
	Note string `json:"note"`
}

type Output struct {
	EmbedA
	*Details
	Name string `json:"name"`
}

type Box[T any] string

type BoxInput struct {
	A Box[string]   `url:"a"`
	B Box[[]string] `url:"b"`
}

type Implementation struct{}

func (Implementation) Audit(context.Context, *Input) error             { return nil }
func (Implementation) Update(context.Context, *Input) (*Output, error) { return nil, nil }
func (Implementation) Delete(context.Context, *Input) error            { return nil }
