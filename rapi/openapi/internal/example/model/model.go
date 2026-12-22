package model

import (
	"encoding/json"
	"time"

	"github.com/rabee-inc/go-pkg/rapi/openapi/internal/example/model/sub"
)

// TeamStatus ... チームの状態
type TeamStatus string

const (
	TeamStatusActive  TeamStatus = "active"
	TeamStatusDeleted TeamStatus = "deleted"
)

// Timestamps は共通の日時
type Timestamps struct {
	CreatedAt int64 `json:"created_at"`           // 作成日時
	UpdatedAt int64 `json:"updated_at,omitempty"` // 更新日時
}

// チーム
type Team struct {
	ID       string      `json:"id"`                   // UUID
	Name     string      `json:"name"`                 // 名前
	Status   TeamStatus  `json:"status"`               // 状態
	Icon     *sub.File   `json:"icon,omitempty"`       // アイコン
	Owner    *User       `json:"owner"`                // オーナー
	Parent   *Team       `json:"parent,omitempty"`     // 親チーム
	Settings []*Setting  `json:"settings"`             // 設定
	Secret   string      `json:"-"`                    // 出力しない
	Extra    any         `json:"extra,omitempty"`      // 自由な値
	OpenedAt time.Time   `json:"opened_at"`            // 開設日時
	Labels   Labels      `json:"labels"`               // 独自の形で出力する
	Custom   *Customized `json:"customized,omitempty"` // 変換を挟む型
	Timestamps
}

type User struct {
	// ログイン情報

	ID string `json:"id"`
	// 表示名。
	// 省略不可
	Name string `json:"name"`
	// 連絡先
	Email string `json:"email"` // メールアドレス
}

// Setting は設定の 1 項目。入力にも出力にも使う
type Setting struct {
	Key   string `json:"key" validate:"required"` // キー
	Value *int   `json:"value"`                   // 値
}

// Labels は文字列か、文字列の配列になる
type Labels struct {
	Values []string
}

func (l Labels) MarshalJSON() ([]byte, error) {
	return json.Marshal(l.Values)
}

type Customized struct {
	Raw json.RawMessage `json:"raw"`
	Bin []byte          `json:"bin"`
}

func (c *Customized) MarshalJSON() ([]byte, error) {
	type alias Customized
	return json.Marshal((*alias)(c))
}
