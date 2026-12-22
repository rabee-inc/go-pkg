package service

import (
	"context"

	"github.com/rabee-inc/go-pkg/rapi/openapi/internal/example/model"
	"github.com/rabee-inc/go-pkg/rapi/openapi/internal/example/model/sub"
)

type Reader interface {
	// チームを取得する
	Get(ctx context.Context, param *TeamGetInput) (*TeamGetOutput, error)
}

type Team interface {
	Reader

	// List はチームの一覧を取得する
	//
	// 作成日時の新しい順に返す。
	List(ctx context.Context, param *TeamListInput) (*TeamListOutput, error)

	// チームを作成する
	Create(ctx context.Context, param *TeamCreateInput) (*TeamCreateOutput, error)

	// チームを削除する
	Delete(ctx context.Context, param *TeamDeleteInput) error

	// 所属メンバーを取得する
	Members(ctx context.Context) (*TeamMembersOutput, error)

	// Arch
	Archive(ctx context.Context, param *TeamArchiveInput) (*TeamArchiveOutput, error)
}

type TeamListInput struct {
	MeUserID string             `assign:"user_id"  validate:"required"`
	Language string             `assign:"language" validate:"required"`
	Limit    int                `form:"limit"      validate:"omitempty,min=1,max=100"` // 件数
	Cursor   string             `form:"cursor"`                                        // 続きの位置
	Statuses []model.TeamStatus `form:"statuses"`                                      // 状態
}

type TeamListOutput struct {
	Teams      []*model.Team          `json:"teams"`       // チーム
	OwnerMap   map[string]*model.User `json:"owner_map"`   // オーナー ID ごとのオーナー
	NextCursor string                 `json:"next_cursor"` // 続きの位置
}

type TeamGetInput struct {
	TeamID string `url:"team_id" validate:"required"` // チーム ID
}

type TeamGetOutput struct {
	Team    *model.Team `json:"team"`
	Creator *sub.User   `json:"creator,omitempty"`
}

type TeamCreateInput struct {
	MeUserID string           `assign:"user_id" validate:"required"`
	Name     string           `json:"name"      validate:"required,max=30"`    // 名前
	Size     int              `json:"size"      validate:"gt=0,lte=50"`        // 人数
	Emails   []string         `json:"emails"    validate:"min=1,dive,email"`   // 招待先
	Plan     string           `json:"plan"      validate:"oneof=free starter"` // プラン
	Settings []*model.Setting `json:"settings"`                                // 設定
	SiteURL  *string          `json:"site_url"  validate:"omitempty,url"`      // サイト
	Status   model.TeamStatus `json:"status"    validate:"required"`           // 状態
	NoTag    string
}

type TeamCreateOutput struct {
	Team *model.Team `json:"team"`
}

type TeamDeleteInput struct {
	TeamID string `url:"team_id" validate:"required"`
}

type TeamMembersOutput struct {
	Members []*model.User `json:"members"`
}

type TeamArchiveInput struct {
	TeamID string `url:"team_id" validate:"required"`
}

type TeamArchiveOutput struct{}
