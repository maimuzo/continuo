// `continuo init` が置く雛形が、リポジトリごとの決まりを本文へ書かせず、
// 各リポジトリの CLAUDE.md などへ向けることの検査である（issue #358）。
//
// **外部へ1回も接続しない。**雛形の全文と、そこから組み立てた送る文面を読むだけである。
package scaffold_test

import (
	"os"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/prompt"
	"github.com/maimuzo/continuo/internal/scaffold"
)

// repositoryRules は、リポジトリごとの決まりの在りかを指す節と、そこに置く1文である。
var repositoryRules = []struct {
	heading string // 雛形の見出し
	want    string // その節に置く1文の全文
}{
	{
		"### テストの走らせ方",
		"テストを走らせるコマンドは、この節に書いていなければ、worktree の CLAUDE.md・AGENTS.md・CONTRIBUTING.md に書いてあるものを使ってください（文書どうしが食い違うときは、先に並べたものを優先します）。",
	},
	{
		"### pull request の決まり",
		"base にする branch と付けるラベルは、この節に書いていなければ、worktree の CLAUDE.md・AGENTS.md・CONTRIBUTING.md に書いてあるものに従ってください（文書どうしが食い違うときは、先に並べたものを優先します）。",
	},
	{
		"### レビューを頼む subagent",
		"レビューを頼む subagent の名前は、この節に書いていなければ、worktree の CLAUDE.md・AGENTS.md・CONTRIBUTING.md に、差分を読む役と関連処理まで見る役に分けて書いてあるものを使ってください（文書どうしが食い違うときは、先に並べたものを優先します）。",
	},
}

// sectionOf は、text から見出し heading の節（見出しの次の行から、次の `### ` の直前まで）を取り出す。
//
// t: 呼び出し元のテスト。
// text: 節を探す文面。
// heading: 節の見出し。
// 戻り値: 節の中身。
func sectionOf(t *testing.T, text, heading string) string {
	t.Helper()
	at := strings.Index(text, "\n"+heading+"\n")
	if at < 0 {
		t.Fatalf("文面に見出し %q がありません", heading)
	}
	rest := text[at+len("\n"+heading+"\n"):]
	if end := strings.Index(rest, "\n### "); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// 目的: 雛形の3つの節が、リポジトリごとの決まりを各リポジトリの文書へ向ける1文を持ち、
// それが送る文面まで届くことを固定する（issue #358）。
//
// **なぜ要るか。**本文はカンバンに1枚で、どのリポジトリの run にも同じものが送られる。
// リポジトリごとの値を本文へ書かせると、別のリポジトリの決まりが届く。
// 1文が消えるか、送る前に落ちると、CLAUDE.md などに書いた値が決まりにならない。
//
// **節を切り出して見る。**別の節（始める前に読む文書）にも CLAUDE.md が在るので、
// 文面全体を見ると、3つの1文を消しても通る。
//
// 与える情報: 雛形の本文と、そこから組み立てた送る文面。
// 成功条件: 3つの節のどれにも、その節の1文の全文が在ること。
func TestTemplate_リポジトリごとの決まりは各リポジトリの文書へ向ける(t *testing.T) {
	body := bodyOf(t, "雛形", scaffold.TemplateWithValues(scaffold.Values{}))
	text := prompt.Build(body, "/dev/null/WORKFLOW.md").Text()
	for _, c := range repositoryRules {
		if got := sectionOf(t, body, c.heading); !strings.Contains(got, c.want) {
			t.Errorf("雛形の %q の節に、リポジトリの文書へ向ける1文がありません:\n%s", c.heading, got)
		}
		if got := sectionOf(t, text, c.heading); !strings.Contains(got, c.want) {
			t.Errorf("送る文面の %q の節に、リポジトリの文書へ向ける1文がありません:\n%s", c.heading, got)
		}
	}
}

// 目的: 雛形が、リポジトリごとの値を本文へ書かせる案内を持たないことを固定する（issue #358）。
//
// 与える情報: 雛形の本文（案内のコメントを含む）。
// 成功条件: 本文へリポジトリごとの値を書かせていた案内が1つも残っていないこと。
func TestTemplate_リポジトリごとの値を本文へ書かせる案内を持たない(t *testing.T) {
	body := bodyOf(t, "雛形", scaffold.Template())
	for _, old := range []string{
		"このリポジトリでテストを走らせるコマンドを書いてください",
		"このリポジトリでだけ効く決まりを書いてください",
		"使う名前を2つ書いてください",
	} {
		if strings.Contains(body, old) {
			t.Errorf("雛形に「%s」が残っています。本文はどのリポジトリの run にも送られます（issue #358）", old)
		}
	}
}

// 目的: 既にある WORKFLOW.md へ貼る見本（docs/upgrading.md）が、雛形の1文と同じであることを固定する。
//
// **なぜ要るか。**雛形だけを直すと、既存の利用者が写す見本が古いまま残る。
//
// 与える情報: docs/upgrading.md の全文。
// 成功条件: 3つの節の見出しと1文が、雛形と同じ文字列で在ること。
func TestUpgrading_リポジトリごとの決まりの見本は雛形と同じ(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/upgrading.md")
	if err != nil {
		t.Fatalf("docs/upgrading.md を読めません: %v", err)
	}
	for _, c := range repositoryRules {
		if !strings.Contains(string(raw), c.heading+"\n\n"+c.want+"\n") {
			t.Errorf("docs/upgrading.md に、%q の節の見本が雛形と同じ文面で在りません", c.heading)
		}
	}
}
