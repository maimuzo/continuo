package config_test

import (
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/maimuzo/continuo/internal/config"
)

// loadTrustRows は、trust.repositories に行を書いた設定を読む。
//
// t: 呼び出し元のテスト。
// rows: `repositories:` の下に置く行（字下げ込み）。
// 戻り値: config.Load の戻り値そのもの。
func loadTrustRows(t *testing.T, rows string) (*config.Loaded, error) {
	t.Helper()
	return config.Load(writeWorkflow(t, validFrontMatter+"trust:\n  repositories:\n"+rows, ""))
}

// 目的: 分岐元を書いた行と、今までの文字列の行を、同じリストに混ぜて読めることを確認する（issue #376）。
// 与える情報: 文字列の行・分岐元を書いた行・`repository` だけの行。
// 成功条件: 名前が書いた順に並び、分岐元は書いた行だけに付くこと。大文字と小文字の違いは区別しないこと。
func TestLoad_trust_repositoriesに分岐元を書ける(t *testing.T) {
	loaded, err := loadTrustRows(t, "    - octocat/hello-world\n"+
		"    - repository: acme/anvil\n      new_branch_from: release/1.x\n"+
		"    - repository: acme/plain\n")
	if err != nil {
		t.Fatalf("正しい設定なのに読み込めなかった: %v", err)
	}
	trust := loaded.Config.Trust
	if got := strings.Join(trust.RepositoryNames(), ","); got != "octocat/hello-world,acme/anvil,acme/plain" {
		t.Errorf("リポジトリ名が違う: %s", got)
	}
	for name, want := range map[string]string{
		"octocat/hello-world": "", "acme/anvil": "release/1.x", "ACME/Anvil": "release/1.x",
		"acme/plain": "", "acme/unlisted": "",
	} {
		owner, repo, _ := strings.Cut(name, "/")
		if got := trust.NewBranchFrom(owner, repo); got != want {
			t.Errorf("%s の分岐元が違う: got %q, want %q", name, got, want)
		}
	}
}

// 目的: 分岐元の書き誤りを、起動時に行を名指して断ることを確認する（issue #376）。
// 与える情報: 値の無い行・文字列でない値・branch の名前以外のもの・使えない名前・知らないキー・食い違う2行。
// 成功条件: 読み込みが失敗し、誤りの文にキーと理由が入ること。
func TestLoad_trust_repositoriesの分岐元の書き誤りを断る(t *testing.T) {
	row := func(value string) string {
		return "    - repository: acme/anvil\n      new_branch_from:" + value + "\n"
	}
	key := "trust.repositories[0].new_branch_from"
	cases := map[string]struct {
		rows string
		want []string
	}{
		"値が無い":          {row(""), []string{key, "値が無い"}},
		"null":          {row(" null"), []string{key, "値が無い"}},
		"チルダ":           {row(" ~"), []string{key, "値が無い"}},
		"空文字":           {row(` ""`), []string{key, "値が無い"}},
		"小数":            {row(" 8.0"), []string{key, "文字列ではない"}},
		"真偽値":           {row(" true"), []string{key, "文字列ではない"}},
		"originで始まる":    {row(" origin/main"), []string{key, "branch の名前だけ"}},
		"refsで始まる":      {row(" refs/heads/main"), []string{key, "branch の名前だけ"}},
		"HEAD":          {row(" HEAD"), []string{key, "branch の名前だけ"}},
		"日本語の名前":        {row(" 開発"), []string{key, "扱えない名前"}},
		"知らないキー":        {"    - repository: acme/anvil\n      base: main\n", []string{"base"}},
		"repositoryが無い": {"    - new_branch_from: main\n", []string{"trust.repositories[0]"}},
		"値の無い行":         {"    -\n", []string{"trust.repositories[0]"}},
		"綴り違いで食い違う": {
			row(" develop") + "    - ACME/Anvil\n",
			[]string{"trust.repositories[1].new_branch_from", "食い違っている"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := loadTrustRows(t, tc.rows)
			if err == nil {
				t.Fatal("書き誤りがあるのに読み込めた")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("誤りの文に %q が無い: %v", want, err)
				}
			}
		})
	}
}

// 目的: 大文字と小文字だけが違う2行でも、分岐元が食い違わなければ今までどおり読めることを確認する（issue #376）。
// 与える情報: 分岐元の無い2行と、同じ分岐元の2行。
// 成功条件: どちらも読み込めること。
func TestLoad_trust_repositoriesの綴り違いは分岐元が同じなら通す(t *testing.T) {
	for name, rows := range map[string]string{
		"どちらにも無い": "    - acme/anvil\n    - ACME/anvil\n",
		"どちらも同じ": "    - repository: acme/anvil\n      new_branch_from: develop\n" +
			"    - repository: ACME/anvil\n      new_branch_from: develop\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := loadTrustRows(t, rows); err != nil {
				t.Fatalf("今まで読めた書き方が読めない: %v", err)
			}
		})
	}
}

// 目的: 設定を YAML に書き戻したとき、分岐元の無い行が文字列のままであることを確認する
// （設定の変更を知らせるログが、書き戻した YAML を比べる。issue #376）。
// 与える情報: 分岐元の無い行と在る行。
// 成功条件: 無い行は文字列、在る行は2つのキーで書き出されること。
func TestTrustRepository_書いた形のまま書き戻す(t *testing.T) {
	out, err := yaml.Marshal([]config.TrustRepository{
		{Repository: "octocat/hello-world"},
		{Repository: "acme/anvil", NewBranchFrom: "develop"},
	})
	if err != nil {
		t.Fatalf("書き出せない: %v", err)
	}
	want := "- octocat/hello-world\n- repository: acme/anvil\n  new_branch_from: develop\n"
	if string(out) != want {
		t.Errorf("書き出した形が違う:\ngot:\n%s\nwant:\n%s", out, want)
	}
}
