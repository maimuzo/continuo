package config

import (
	"fmt"
	"strings"

	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/normalize"
)

// TrustRepository は `trust.repositories` の1行である（issue #376）。
//
// **2つの書き方を受け付ける。**今までの `- owner/repo` と、分岐元を一緒に書く次の形である。
//
//   - repository: owner/repo
//     new_branch_from: develop
//
// **リポジトリ名と分岐元を同じ行に置くのは、同じ名前を2か所に書かせないためである**（人間の決定）。
type TrustRepository struct {
	// Repository は "owner/repo" の形のリポジトリ名である。
	Repository string
	// NewBranchFrom は、新しい branch を切るときの分岐元の branch 名である（`origin/` は付けない）。
	// **空なら書かれていない。**そのときの分岐元は internal/workspace の resolveBase が決める。
	NewBranchFrom string
	// rejected は `new_branch_from` に書かれた、受け付けない値である。書き方に誤りが無ければ nil。
	//
	// **読む途中で誤りを返さないのは、何番目の行かがここでは分からないためである。**
	// 番号を付けて断るのは validateTrustRepositories である。
	rejected *rejectedValue
}

// rejectedValue は、受け付けない値を、値そのものが nil のときも「在る」と分かる形で持つ。
type rejectedValue struct {
	// Value は YAML から読んだ値である（値の無い行では nil）。
	Value any
}

// trustRepositoryRow は、分岐元を書いた行を YAML で読み書きする形である。
type trustRepositoryRow struct {
	Repository    any `yaml:"repository"`
	NewBranchFrom any `yaml:"new_branch_from"`
}

// UnmarshalYAML は1行を読む。文字列の行と、`repository` を持つ行の両方を受ける
// （goccy/go-yaml の `InterfaceUnmarshaler`）。
//
// **値は any で読み、型を自分で見る**（weekly_margin_table.go と同じ理由）。string へ直に読むと、
// goccy は `new_branch_from: 8.0` を "8" に、値の無い `new_branch_from:` を空文字にする。
// 前者は書いた名前と違う branch を探し、後者は書いたつもりの分岐元が黙って使われない。
//
// unmarshal: goccy が渡す、この行の中身を読む関数。
// 戻り値: YAML として読めない場合と、知らないキーがある場合の誤り。
func (r *TrustRepository) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	keys, isMap := raw.(map[string]any)
	if !isMap {
		*r = TrustRepository{Repository: scalarText(raw)}
		return nil
	}
	// **構造体へ読み直すのは、知らないキーを YAML のライブラリに断らせるためである**（`yaml.Strict()`）。
	var row trustRepositoryRow
	if err := unmarshal(&row); err != nil {
		return err
	}
	out := TrustRepository{Repository: scalarText(row.Repository)}
	if _, written := keys["new_branch_from"]; written {
		if s, ok := row.NewBranchFrom.(string); ok && s != "" {
			out.NewBranchFrom = s
		} else {
			out.rejected = &rejectedValue{Value: row.NewBranchFrom}
		}
	}
	*r = out
	return nil
}

// MarshalYAML は1行を、書いた人が使った形で書き出す。分岐元が無ければ文字列1つにする。
//
// **設定の変更を知らせるログ（FrozenChanges）が、設定を YAML に書き出して比べるので要る。**
// 無いと、分岐元を書いていない行まで map の形でログに出る。
//
// 戻り値: 文字列か、2つのキーを持つ構造体。
func (r TrustRepository) MarshalYAML() (any, error) {
	if r.NewBranchFrom == "" {
		return r.Repository, nil
	}
	return trustRepositoryRow{Repository: r.Repository, NewBranchFrom: r.NewBranchFrom}, nil
}

// scalarText は YAML から any で読んだ値を文字列にする。値が無ければ空文字を返す。
//
// v: 読んだ値。
// 戻り値: 文字列。形の検査は validateTrustRepositories が行う。
func scalarText(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// RepositoryNames は `trust.repositories` に書かれたリポジトリ名を、書いた順に返す。
//
// 戻り値: "owner/repo" の並び。1行も無ければ空のスライス。
func (c TrustConfig) RepositoryNames() []string {
	names := make([]string, 0, len(c.Repositories))
	for _, r := range c.Repositories {
		names = append(names, r.Repository)
	}
	return names
}

// NewBranchFrom は、そのリポジトリの行に書かれた分岐元を返す。
//
// **大文字と小文字を区別しない。**GitHub がリポジトリ名を区別しないので、
// 区別すると、綴りの違う行の分岐元が黙って使われない。
//
// owner: リポジトリの所有者。
// repo: リポジトリの名前。
// 戻り値: 分岐元の branch 名。行が無いか、行に書かれていなければ空文字。
func (c TrustConfig) NewBranchFrom(owner, repo string) string {
	for _, r := range c.Repositories {
		if r.NewBranchFrom != "" && strings.EqualFold(r.Repository, owner+"/"+repo) {
			return r.NewBranchFrom
		}
	}
	return ""
}

// newBranchFromProblem は、行に書かれた分岐元を受け付けない理由を返す。
//
// **着手の途中ではなく起動時に断る。**着手で気づくと、issue の Status を動かしたあとで
// やり直しを重ね、`failure_state` に落ちてから理由が分かる。
//
// 戻り値の1つ目: 誤りの文面に出す値。
// 戻り値の2つ目: 受け付けない理由。受け付けるなら空文字。
func (r TrustRepository) newBranchFromProblem() (any, string) {
	if r.rejected != nil {
		if s, isString := r.rejected.Value.(string); r.rejected.Value == nil || (isString && s == "") {
			return "", i18n.T(i18n.KeyConfigValidateTrustNewBranchFromEmpty)
		}
		return r.rejected.Value, i18n.T(i18n.KeyConfigValidateTrustNewBranchFromNotString)
	}
	name := r.NewBranchFrom
	if name == "" {
		return "", ""
	}
	if name == "HEAD" || strings.HasPrefix(name, "origin/") || strings.HasPrefix(name, "refs/") {
		return name, i18n.T(i18n.KeyConfigValidateTrustNewBranchFromNameOnly)
	}
	// **正規化で1文字でも変わる名前は使えない。**fetch は書いた名前で取り、worktree は
	// 正規化した名前から切るので、別の名前を探して必ず落ちる（設計 3-22d）。
	if safe, _ := normalize.Normalize(name); safe.String() != name {
		return name, i18n.T(i18n.KeyConfigValidateTrustNewBranchFromUnsupportedName, safe.String())
	}
	return name, ""
}
