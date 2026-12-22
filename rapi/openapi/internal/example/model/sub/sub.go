package sub

// File はファイル
type File struct {
	URL string `json:"url"` // URL
}

// User は model.User と名前が重なる別の型
type User struct {
	Nickname string `json:"nickname"` // あだ名
}
