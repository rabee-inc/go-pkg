# OpenAPI yaml の自動生成

rapi の Router に登録したルートから、OpenAPI 3.0 の yaml を作る。
説明文は Go のコメントから取るので、yaml は手で書かない。

## 使い方

ローカルサーバーを起動するときと同じ方法で Router を組み立て、`openapi.Generate` に渡す。

```go:command/openapi/main.go
// go run ./command/openapi
package main

func main() {
	e := &app.Environment{}
	e.Get()
	d := &api.Dependency{}
	d.Inject(e)
	r := rapi.NewRouter()
	api.Routing(r, d)

	doc, err := openapi.Generate(r, &openapi.Config{
		Title:         "Manager Internal API",
		Servers:       []openapi.Server{{URL: "http://localhost:8080/manager", Description: "local"}},
		PathPrefix:    "/manager",
		Enums:         constants.ConstantsData.GetConstIDs(),
		AssignHeaders: map[string]openapi.Header{"language": {Name: "X-Language"}},
	})
	if err != nil {
		log.Fatal(err)
	}
	for _, m := range doc.MissingSummaries {
		fmt.Println("コメントが無い:", m)
	}
	if err := doc.WriteFile("docs/references/manager_internal_api.yaml"); err != nil {
		log.Fatal(err)
	}
}
```

Go のソースと `go` コマンドが要るので、リポジトリの中で実行する (デプロイ先では動かない)。
出力されるのは、組み立てた Router に登録されたルートだけ。
環境によって登録するルートを変えているアプリでは、いつも同じ環境で生成する。

1 つの Router を複数の yaml に分けるときは、`PathPrefix` を変えて繰り返し呼ぶ。

## コメントの書き方

| yaml の項目 | 取り出す場所 |
|---|---|
| `summary` | ハンドラーのメソッドのコメントの 1 行目。無ければ、ハンドラーに渡した service の interface のメソッドのコメントの 1 行目 |
| `description` | 同じコメントの 2 行目以降 |
| 項目の説明 | struct のフィールドの行末のコメント。無ければ、上の行のコメント |
| 型の説明 | 型のコメント |
| タグ | ハンドラーの型名 (`Team` など)。説明は型のコメント |

```go
type Team interface {
	// チームを作成する
	//
	// 作成した人がオーナーになる。
	Create(ctx context.Context, param *TeamCreateInput) (*TeamCreateOutput, error)
}

type TeamCreateInput struct {
	Name string `json:"name" validate:"required,max=30"` // チーム名
}
```

コメントが `Create は` や `Create ...` のようにメソッド名で始まるときは、その部分を除いて使う。

見出しのコメントは下のメソッドとのあいだに空行を入れる。
空行が無いと、Go の決まりでそのメソッドのコメントになる。
`ManagerList` の上の `// Manager` のように、メソッド名の先頭と一致するだけのコメントは見出しとみなし、`summary` には使わない。

説明を決められないルートは `summary` が空になり、`MissingSummaries` に入る。
ハンドラーの中で service のメソッドを 2 つ以上渡しているときも、どちらの説明か決められないので空になる。

## 型とタグの対応

| Go | yaml |
|---|---|
| `url` タグ | パスパラメーター |
| `form` タグ (GET・DELETE・HEAD) | クエリパラメーター。配列は `name[]` になる |
| `json` タグ (POST・PUT・PATCH) | リクエストの JSON |
| `assign` タグ | 出力しない。`AssignHeaders` に書いたものだけ、ヘッダーのパラメーターになる |
| `validate` タグ | `required`・`min`・`max`・`len`・`gt`・`gte`・`lt`・`lte`・`oneof`・`email`・`url`。`dive` の後ろは要素に付く |
| `Enums` に渡した定数の型 | `enum` |
| `Auth()` / `OptAuth()` | 認証が必須 / 任意 |

`required` の決まりはリクエストとレスポンスで違う。

- リクエスト: `validate:"required"` があるもの
- レスポンス: `omitempty` も `omitzero` も無いもの

両方で使う型は 2 つに分けて出力し、リクエスト側の名前の末尾に `Input` を付ける。

## 出力されないもの

- `json` タグが無いリクエストの項目
- 200 以外の応答。エラーの種類は `description` に書く
- 空の struct を返すエンドポイントの応答の中身。`NewEmptyOutputHandlerMethod` のように、返した値とは別のものを描画することがあるため
- 独自の `MarshalJSON` を持ち、`json` タグが無い型の中身

独自の `MarshalJSON` を持つ型でも、`json` タグがあれば、タグのとおりの形とみなす。
