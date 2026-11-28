---
name: pbt
description: |
  gqlgenc の関数に Property Based Testing（pgregory.net/rapid）を当て、テーブル駆動テストが選ばない入力で性質が破れる箇所を、最小の反例として確定するスキル。反例ごとに、利用者のスキーマ・クエリ・設定、サーバーの応答、client を呼ぶ利用者のコードのどれから届くかを調べ、反例をラベル付きのユニットテスト（[バグの疑い]）にし、GoDoc の Postcondition から写して反例の出なかった性質を rapid のテストとしてコミットする。
  以下の場合に特に有用です:
  - 名前の変換・import の管理・生成ファイルの書き出し・introspection の組み立て・client のエンコードとデコードに、境界で起きるバグがないかを調べたい時
  - 生成したコード（UnmarshalJSONFrom・MarshalJSONTo）の往復が崩れる入力を探したい時
  - リファクタリングの前後や、gqlgen から写した実装が、元の実装と同じ結果を返すかを確かめたい時
allowed-tools: ["Bash", "Read", "Edit", "Write", "Glob", "Grep", "Agent", "Skill"]
---

# Property Based Testing（PBT）ガイド

gqlgenc の関数へ PBT を当て、性質（どんな入力でも成り立つべき条件）が破れる反例を見つけ、その反例に利用者の入力から届くかを確かめたうえで、反例をテーブル駆動のユニットテストとして固定する。探索に使う rapid の PoC はコミットしない。コミットするのは、反例を縮めた最小の入力を期待値のリテラルで書いたユニットテストと、GoDoc の Postcondition・Invariant から写して反例の出なかった性質の rapid のテストである。

## 行動原則

- **段階を順に進める。** 段階 1（単独の純粋関数）をすべて終えてから段階 2（複合・生成したコード）へ進む。各段階の結果は、段階を終えるたびに短く報告して次へ進む
- **探索の PoC はコミットしない。** 実行のたびにシードが変わるため、未修正のバグの反例が関係のない変更の CI で突然出る（flaky になる）。PoC のファイルは `//go:build pbt` を付けて未追跡のまま使い、ほかのテストと lint の対象から外す。作業を終えたら、反例が出たかどうかにかかわらず削除する
- **ジェネレータの範囲は、今の入力の検証で到達できる範囲全体にする。** 入力ごとの範囲は「入力の出どころと範囲」の表に従う。生成コードの暗黙の前提（名前は英字で始まる、など）に合わせて範囲を狭めると、反例を見逃す
- **関数の GoDoc の Precondition は守る。** Precondition を破る入力による panic は、ノイズとして大量に出る
- **性質は計算式の再実装ではなく関係で書く。** 往復（エンコードしてデコードすると元に戻る）・冪等（2 回適用しても 1 回と同じ）・決定性（同じ入力から同じ出力）・2 実装の一致・出力の形（Go の識別子になる、構文解析できる、gofmt 済み）・包含関係（使った import だけを書く）などである。期待値をテスト対象と同じ式で計算して一致を比べない
- **GoDoc の Postcondition と Invariant を性質にする。** 対象の関数の GoDoc に `Postcondition:`・`Invariant:` があれば、各項目を 1 つの性質へ写し、性質のコメントに項目を言い換えずに引用する。この項目は、ほかの候補より先に当てる
- **2 実装の一致を使う。** gqlgen から写した関数（`gosrc.ToGo` と gqlgen の `templates.ToGo` など）と、置き換えた実装（`golang.org/x/tools/imports` から自前に替えた整形など）は、元の実装と同じ結果になることを性質にする。GoDoc が「同じになる」と書いているなら、それは Postcondition として扱う
- **本番コードは、GoDoc の Postcondition・Invariant を破る実装だけを直す。** 違反を今の挙動として固定するテストのコミットと、実装とテストの期待値を直すコミットに分ける。GoDoc に書いていない性質の反例では本番コードを直さず、`[バグの疑い]` のケースと Issue の下書きで示す。Issue は自分で作らない
- **ビルド・テストは対象のパッケージと関数だけを `-run` で実行する。** モジュール全体へ実行しない

## 全体の流れ

| Phase | やること | 成果物 |
|---|---|---|
| 1. 検討 | 対象の関数を読み、性質の候補を洗い出し、段階に分ける | 候補の一覧と段階の表（報告のみ） |
| 2. 準備 | rapid の依存と PoC のファイルを用意する | PoC 用の未追跡ファイル |
| 3. 段階 1 | 単独の純粋関数に性質を当てる | 反例の一覧 |
| 4. 段階 2 | 複数の関数をつないだ処理と、生成したコードに性質を当てる | 反例の一覧 |
| 5. 到達性 | 反例の入力に、利用者の入力から届くかをコードで調べる | 反例ごとの結論 |
| 6. テスト化 | 反例をラベル付きのユニットテストにし、反例の出なかった Postcondition の性質を rapid のテストにする。Postcondition を破る実装は直す | テストのコミット、実装の修正のコミット |
| 7. Issue の下書き | GoDoc に書いていない性質の反例について、利用者に見える問題を主題にした下書きを示す | 下書き（作成しない） |

## Phase 1: 検討

1. 対象の関数を読み、PBT を当てやすいかを確かめる。ファイル・ネットワーク・go list に依存しない純粋関数なら当てやすい。ファイルを書く関数（`gosrc.WriteFile` など）は、`t.TempDir()` に書けば当てられる
2. 性質の候補を、コードを読んで洗い出す。次に分け、関数名と `file:line` を付けて表にする
   - **panic になり得るもの**: サーバーの応答・利用者のスキーマ・利用者の Go の値が、検証を素通りして届く箇所（例: introspection の応答の null の要素）
   - **壊れたコードを生成するもの**: Go の識別子にならない名前、使っていない import、構文解析できない出力、同じ名前の型の重複
   - **値が黙ってずれるもの**: エンコードとデコードの往復で値が変わる、実行のたびに出力が変わる、元の実装と結果が違う
   - **GoDoc の Postcondition・Invariant**: 対象の関数の GoDoc の `Postcondition:`・`Invariant:` の項目をすべて候補に入れる
3. 候補を段階（1・2）に分ける。出力の退避と確定（`output_backup.go`）のように、操作の列と途中での失敗に依存する候補は状態機械のテストの対象として、この skill では扱わず報告に残す

| 段階 | 対象 | 性質の例 |
|---|---|---|
| 1 | 単独の純粋関数（`gosrc.ToGo`・`gosrc.Imports`・`client.MergeJSONObject`・`truncateForMessage`・`introspection.NewQuery`） | 結果が Go の識別子になる、gqlgen の実装と一致する、別名が import パスごとに一意、同じ入力から同じ出力 |
| 2 | つないだ処理と生成したコード（`gosrc.WriteFile`・introspection の検証と組み立て・リクエストの組み立て・生成した型の `UnmarshalJSONFrom`／`MarshalJSONTo`） | 検証を通れば panic しない、エンコードしてデコードすると元に戻る、出力が gofmt 済みで構文解析できる |

4. 候補と段階の表を報告し、Phase 2 へ進む

## 入力の出どころと範囲

ジェネレータの範囲と、Phase 5 の到達性は、入力の出どころで決める。

| 入力 | 出どころ | 範囲 |
|---|---|---|
| GraphQL の名前（型・フィールド・引数・オペレーション・フラグメント） | 利用者のスキーマとクエリ、サーバーの introspection の応答 | GraphQL の Name（`[_A-Za-z][_0-9A-Za-z]*`）全体。`_` だけ・`_` で始まる・数字を含む・頭字語（ID・URL）を含む名前も生成する |
| スキーマ・クエリの構造 | 利用者のファイル | gqlparser の検証を通るもの全体。通らない入力は、gqlparser が拒むことを確かめて `t.Skip` する |
| introspection の応答 | サーバー | 任意の JSON。仕様に沿った応答と、仕様から外れた応答（null の要素・未知の kind・型の一覧に無い参照）の両方 |
| レスポンスの本文 | サーバー | 任意のバイト列。仕様に沿った `{"data": …, "errors": […]}` と、壊れた本文の両方 |
| variables の Go の値 | client を呼ぶ利用者のコード | 生成した Vars の型の任意の値（`rapid.Make`）。`graphql.Upload` の `File` が nil・`ContentType` に改行を含むものも生成する |
| import パスとパッケージ名 | 束縛先のパッケージ（`bind.type.packages`・`@goModel`） | Go のモジュールパスとして正しい任意のパス。同じパッケージ名の別パス・`vendor/` を含むパス・末尾が `/v2` のパスも生成する |

## Phase 2: 準備

1. rapid の依存を確かめる（`grep -n rapid go.mod`）。無ければ `go get pgregory.net/rapid@latest` で足す。PoC のファイルがある状態で `go mod tidy` を実行しない。`go mod tidy` は build タグを付けたファイルの import も見る。rapid を import するテストをコミットしないなら、作業の最後に go.mod と go.sum を元に戻す
2. PoC のファイルを対象のパッケージに作る（例: `internal/gosrc/name_property_poc_test.go`、対象と同じパッケージ）。ファイルの先頭に `//go:build pbt` を書き、`-tags pbt` を付けたときだけコンパイルする。テスト関数名は `TestPoC_<対象>` にし、コミットするテストと区別する。このファイルは `git add` しない

## Phase 3〜4: 性質を当てる

### rapid の書き方

性質は `rapid.Check` の中に書き、入力は `rapid.StringMatching`・`rapid.SliceOfN`・`rapid.SampledFrom`・`rapid.Permutation`・`rapid.Bool`・`rapid.OneOf`・`rapid.Custom`・`rapid.Make` で生成する。構造体は、生成した値から構造体リテラルを組み立てる素朴なコードで作る。DSL のようなヘルパーを入れない。

```go
// gosrc.ToGo の GoDoc「結果は gqlgen の templates.ToGo と同じになる (同じ規則を写したもの)」
rapid.Check(t, func(t *rapid.T) {
	// GraphQL の Name 全体に、頭字語のつづりを混ぜて生成する
	name := rapid.OneOf(
		rapid.StringMatching(`[_A-Za-z][_0-9A-Za-z]{0,12}`),
		rapid.Custom(func(t *rapid.T) string {
			parts := rapid.SliceOfN(rapid.SampledFrom([]string{"id", "ID", "Id", "url", "URLs", "user", "_", "2", "HTTP"}), 1, 5).Draw(t, "parts")
			return strings.Join(parts, "")
		}),
	).Draw(t, "name")

	if got, want := ToGo(name), templates.ToGo(name); got != want {
		t.Fatalf("ToGo(%q) = %q, gqlgen の templates.ToGo は %q", name, got, want)
	}
})
```

### 失敗のメッセージに入力を出す

`t.Fatalf` のメッセージには、性質を破った入力の値を `%q`・`%v` で出す。rapid の `Draw` のログだけでは、組み立てた構造体やソースを読みにくいためである。

### 境界に寄せる

rapid は短い値を優先して生成するため、特定の形（`_` で始まって数字が続く名前、同じパッケージ名の import が 3 つ以上など）をなかなか引かない。全範囲と境界に寄せたジェネレータを `rapid.OneOf` で混ぜる。コードを読んで境界に寄せたジェネレータを別の性質として書いてもよい。報告では「境界に寄せたジェネレータ」と明記する。

### 仕様から外れた値をまれに混ぜる

introspection の応答のように、仕様から外れた値（null の要素・未知の kind）をまれに混ぜたいときは、`rapid.IntRange(0, 999).Draw(t, …) == 531` のように中ほどの値で判定する。rapid は端の値（0）を優先して引き、縮めるときも 0 へ寄せるため、`== 0` で判定すると「まれ」のはずの値が試行の大半で出て、検証がほぼすべての試行を止める。中ほどの値で判定すると、縮めた反例は仕様に沿った値に寄る。1 回の試行で判定を何百回も引くときは、全体で外れた値が 1 つも出ない試行が残るよう、確率を十分に小さくする（`introspection/validate_property_test.go` の `rareDraw`）。

### 検証を通った入力だけを渡す

「検証を通れば panic しない」を確かめるときは、呼び出し元が対象の関数の前に呼ぶ検証（`validateIntrospection`・gqlparser の `LoadSchema` など）を PoC でも同じ順に呼び、error を返した入力は `t.Skip` で打ち切る。無効な試行が `-rapid.checks` の 10 倍に達すると `[rapid] only generated N valid tests from M total` で失敗する。これは反例ではなく、検証やジェネレータが入力を止めすぎている印である。

### 実行と反例の読み方

```bash
go test -tags pbt -v -timeout 30m -run 'TestPoC_<対象>' ./<パッケージ> -rapid.checks=10000 -rapid.nofailfile > "$TMPDIR/pbt.log" 2>&1
```

| フラグ | 用途 |
|---|---|
| `-rapid.checks=N` | 試行回数（既定 100）。探索では 1000〜20000 に増やす |
| `-rapid.nofailfile` | 失敗時に `testdata/rapid/` へ再現用ファイルを書かない。書かせると未追跡のファイルが残る |
| `-rapid.seed=N` | rapid が失敗の出力に示したシードで、同じ入力を再現する |

- 成功した性質は、`-v` を付けたときに出る `[rapid] OK, passed N tests` の N を記録する。N が `-rapid.checks` より小さければ期限の手前で打ち切っているため、`-timeout` を延ばす
- 反例が出た性質は、`[rapid] failed after k tests` の k と、縮めた（shrink した）最小の入力を記録する
- 反例が出なかった性質も、性質・試行回数・結果を表にして報告する。GoDoc の Postcondition から写した性質は、表に項目を引用する

## Phase 5: 到達性

反例ごとに、「入力の出どころと範囲」のどの入力から届くかをコードで調べる。

- 対象の関数の全呼び出し元と、`gqlgenc` コマンド・client の公開 API からの経路（`gonav callers`）
- 反例の入力を止める検証（gqlparser のスキーマとクエリの検証、`config` の検証、`validateIntrospection`、生成時のエラー）の有無
- 反例の入力を、正しいスキーマ・クエリ・応答として書けるか。書けるなら、そのスキーマ・クエリで `gqlgenc` を実際に動かして、生成物と `go build` の結果を確かめる

結論は次のどれかにする。

| 結論 | 例 |
|---|---|
| 起こり得る（利用者のスキーマ・クエリ・設定から届く） | GraphQL として正しいフィールド名が、Go の識別子にならない名前に変わる |
| 起こり得る（サーバーの応答から届く） | 仕様から外れた introspection の応答で panic する |
| 起こり得る（client を呼ぶ利用者のコードから届く） | Vars の値によって、エンコードが壊れたリクエストになる |
| 起こり得ない（呼び出し元がその入力を作らない） | `Imports.Reserve` に渡すパッケージ名は、生成器のコードの定数だけ |
| 関数の GoDoc の Precondition で到達しない | PoC が Precondition を破る値を直接渡した反例 |

GoDoc に書かれていない前提は、Precondition として扱わない。すべての呼び出し元がその前提を満たすなら「起こり得ない」とし、GoDoc に Precondition を書き足すことを提案する。

## Phase 6: テスト化

反例を、対象の関数のテーブル駆動テストへケースとして足す。書き方はリポジトリの CLAUDE.md の UnitTest に従う（テスト関数は対象の関数ごとに 1 つ、`fields`・`args`・`want`、`cmp.Diff(want, got)`、日本語のケース名、`t.Parallel()`）。

- 入力は縮めた最小の反例にし、期待値は今の挙動のリテラルで書く
- Precondition で到達しない反例はラベルのない通常のケースにし、それ以外の反例はケース名の先頭に `[バグの疑い]` を付ける。本来の挙動が明らかなら、ケース名の末尾に `（正しくは…）` を書く
- ラベルを付けたケースのコメントに、`確認する点: …か` と `起こり得るか: …`（Phase 5 の結論と経路）を書く
- 足したケースの期待値を一度わざと誤った値に変えて落ちることを確かめてから戻す

### Postcondition の性質を rapid のテストにする

GoDoc の Postcondition・Invariant と、2 実装の一致を書いた GoDoc から写した性質のうち、今の実装で反例の出ない性質を、PoC から `<対象のファイル名>_property_test.go` へ移してコミットする。build タグを外し、テスト関数名を `Test<対象>_Property` にする（例: `TestToGo_Property`）。コミットの前に `-rapid.checks=10000` で反例が出ないことを確かめる。CI の既定の試行回数（100）で数秒以内に終わる大きさにする。`[バグの疑い]` にした性質と、GoDoc に書いていない性質は移さない。

### Postcondition を破る実装を直す

1. 反例を縮めた最小の入力を、今の実装が返す値を期待値にした `[バグの疑い]` のケースとして足し、コミットする
2. 実装を直し、1 のケースの期待値とケース名（ラベルと `（正しくは…）` を外す）を書き換えて、コミットする。入力は変えない
3. PoC の性質で反例が消えたことを `-rapid.checks=10000` で確かめ、rapid のテストをコミットする

生成するコードが変わる修正では、`testdata/` の生成物の差分も同じコミットに入れ、CHANGELOG に書く。

## Phase 7: Issue の下書き

GoDoc に書いていない性質の反例について、利用者に見える問題（生成したコードがコンパイルできない、panic する、値が黙って変わる）を主題にした下書きを示す。本文に、再現する最小のスキーマ・クエリ・応答、Phase 5 の経路、対応するユニットテストのケース名を書く。GitHub Issue は自分で作らず、作るかどうかはユーザが決める。

## 後片付け

- 作った PoC のファイルをすべて削除する（`command rm -f <パッケージ>/<名前>_poc_test.go`）
- `-rapid.nofailfile` を付け忘れると、rapid がパッケージの下の `testdata/rapid/<テスト名>/` に失敗ファイルを書く。消し、もとは無かった `testdata` が空で残ったら `rmdir` で消す
- `git status --short` で、未追跡の `*_poc_test.go` と `testdata/rapid/` が残っていないことを確かめる
- rapid のテストをコミットしなかったなら、go.mod と go.sum を元に戻す

## チェックリスト

- [ ] 段階 1 を終えてから段階 2 に進み、各段階の結果を報告したか
- [ ] ジェネレータの範囲を、「入力の出どころと範囲」の範囲全体にしたか
- [ ] 境界の形を、`rapid.OneOf` で引けるようにしたか
- [ ] 性質を計算式の再実装ではなく関係で書いたか
- [ ] GoDoc の Postcondition・Invariant の各項目を性質へ写し、項目ごとに結果（反例あり・反例なし・未実行）を報告したか
- [ ] PoC のファイルをコミットしていないか（`-rapid.nofailfile` を付けたか）
- [ ] 反例ごとに、どの入力から届くかをコードで調べ、ラベルを付けたケースのコメントに `起こり得るか: …` を書いたか
- [ ] 起こり得る反例は、そのスキーマ・クエリで `gqlgenc` を実際に動かして確かめたか
- [ ] Postcondition から写して反例の出なかった性質を、`<対象のファイル名>_property_test.go` の rapid のテストとしてコミットしたか
- [ ] Postcondition を破る実装を、違反を固定するテストのコミットと、実装と期待値を直すコミットに分けて直したか
- [ ] Issue を自分で作らず、下書きを示したか

## 参照

- **ユニットテストの書き方**: リポジトリの `CLAUDE.md`（UnitTest）
- **アーキテクチャとコードの読み方**: `README.ja.md`「アーキテクチャと処理フロー」「コードの読み方」
- **rapid**: https://pkg.go.dev/pgregory.net/rapid
