package workspace_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/workspace"
)

// advanceOrigin は、手元の clone を古いまま残して、origin の branch だけを1つ進める。
//
// **「ほかの人の変更がマージされたが、手元では pull していない」状態を作る。**
// 進めるのに別の clone を使うので、手元の branch も追跡 ref も動かない。
//
// t: 呼び出し元のテスト。
// repo: 対象のリポジトリ。
// branch: 進める branch。origin に無ければ、既定 branch から作る。
// 戻り値: 進めたあとの先頭の commit の SHA。
func advanceOrigin(t *testing.T, repo *testRepo, branch string) string {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	runGit(t, "", "clone", "--quiet", repo.Origin, other)
	runGit(t, other, "config", "user.email", "continuo@example.test")
	runGit(t, other, "config", "user.name", "continuo test")
	if branch != repo.Base {
		runGit(t, other, "checkout", "--quiet", "-B", branch)
	}
	runGit(t, other, "commit", "--quiet", "--allow-empty", "-m", branch+" を進める")
	runGit(t, other, "push", "--quiet", "origin", "HEAD:refs/heads/"+branch)
	return runGit(t, other, "rev-parse", "HEAD")
}

// withNewBranchFrom は、sampleIssue のリポジトリの行を trust.repositories に書く Mutate を返す。
//
// branch: `new_branch_from` の値。空なら書かない行にする。
// base: `herdr.worktree.base` の値。nil なら書かない。
// 戻り値: fixtureOptions.Mutate に渡す関数。
func withNewBranchFrom(branch string, base *string) func(cfg *config.Config) {
	return func(cfg *config.Config) {
		issue := sampleIssue(1)
		cfg.Herdr.Worktree.Base = base
		cfg.Trust.Repositories = []config.TrustRepository{
			{Repository: issue.Owner + "/" + issue.Repo, NewBranchFrom: branch},
		}
	}
}

// requireStart は、用意した worktree の base の名前と起点の commit を確かめる。
//
// t: 呼び出し元のテスト。
// result: Prepare の結果。
// base: 期待する base の名前。
// sha: 期待する HEAD の SHA。
func requireStart(t *testing.T, result *workspace.PrepareResult, base, sha string) {
	t.Helper()
	if got := result.Base.String(); got != base {
		t.Errorf("base が違う: got %q, want %q", got, base)
	}
	if head := runGit(t, result.Path, "rev-parse", "HEAD"); head != sha {
		t.Errorf("worktree の起点が違う: got %q, want %q", head, sha)
	}
}

// 目的: 手元の branch が古くても、分岐元の remote の先頭から worktree ができることを確認する（issue #376）。
// 与える情報: origin の `main` と `develop` だけが進んだ clone と、行の3つの書き方。
// 成功条件: `new_branch_from` を書いた行はその branch、書かない行と行の無いリポジトリは既定 branch の、
// remote の先頭から始まること。`herdr.worktree.base` が在っても、行の指定が勝つこと。
func TestPrepare_分岐元のremoteの先頭から始める(t *testing.T) {
	configured := "main"
	cases := map[string]struct {
		mutate func(cfg *config.Config)
		branch string
	}{
		"行に分岐元を書いた":    {withNewBranchFrom("develop", nil), "develop"},
		"全体の指定より行が勝つ":  {withNewBranchFrom("develop", &configured), "develop"},
		"行に分岐元を書いていない": {withNewBranchFrom("", nil), "main"},
		"リポジトリの行が無い":   {func(cfg *config.Config) { cfg.Herdr.Worktree.Base = nil }, "main"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			repo := newTestRepo(t)
			heads := map[string]string{
				"main": advanceOrigin(t, repo, "main"), "develop": advanceOrigin(t, repo, "develop"),
			}
			if heads["main"] == heads["develop"] || heads["main"] == runGit(t, repo.Dir, "rev-parse", "main") {
				t.Fatal("前提が崩れている（origin だけを進められていない）")
			}
			fx := newFixture(t, fixtureOptions{Repo: repo, Mutate: tc.mutate})

			result, err := fx.Manager.Prepare(context.Background(), sampleIssue(42))
			if err != nil {
				t.Fatalf("Prepare に失敗した: %v", err)
			}
			requireStart(t, result, "origin/"+tc.branch, heads[tc.branch])

			// **分岐元を push 先として記録しない。**記録すると `git push` が分岐元へ出うる。
			if out, err := gitTry(t, result.Path, "rev-parse", "--abbrev-ref", "@{upstream}"); err == nil {
				t.Errorf("作った branch に upstream が付いている: %s", out)
			}
		})
	}
}

// 目的: 分岐元を取れないとき、手元の古い branch から黙って始めないことを確認する（issue #376）。
// 与える情報: origin に無い branch を書いた行。
// 成功条件: ErrBaseUnknown と ErrRetryable の両方に一致する誤りが返り、文に branch の名前と手で確かめる
// コマンドが入り、branch が作られないこと。
func TestPrepare_分岐元を取れなければ始めない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{Mutate: withNewBranchFrom("no-such-branch", nil)})

	_, err := fx.Manager.Prepare(context.Background(), sampleIssue(42))
	if !errors.Is(err, workspace.ErrBaseUnknown) || !errors.Is(err, workspace.ErrRetryable) {
		t.Fatalf("分岐元を取れないのに、やり直せる失敗になっていない: %v", err)
	}
	for _, want := range []string{"no-such-branch", "fetch --no-tags origin"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("誤りの文に %q が無い: %v", want, err)
		}
	}
	if branches := runGit(t, fx.Repo.Dir, "branch", "--list", "continuo/*"); branches != "" {
		t.Errorf("始めないはずなのに branch が作られている: %q", branches)
	}
}

// 目的: リンクされた branch が、行の分岐元より優先されることを確認する（issue #376 の受け入れ目標4）。
// 与える情報: `new_branch_from` を書いた行と、別の branch をリンクした issue。`herdr.worktree.base` も書く。
// 成功条件: リンクされた branch から始まること。
func TestPrepare_リンクされたbranchは行の分岐元より優先される(t *testing.T) {
	repo := newTestRepo(t)
	linkedSHA := pushLinkedBranch(t, repo, "work/issue-42")
	advanceOrigin(t, repo, "develop")
	configured := "main"
	fx := newFixture(t, fixtureOptions{Repo: repo, Mutate: withNewBranchFrom("develop", &configured)})

	result, err := fx.Manager.Prepare(context.Background(), linkedIssue(42, "work/issue-42"))
	if err != nil {
		t.Fatalf("Prepare に失敗した: %v", err)
	}
	requireStart(t, result, "origin/work/issue-42", linkedSHA)
}

// 目的: 既に在る worktree と、branch だけが残った issue の続きでは、分岐元を取りに行かないことを確認する
// （issue #376。取りに行くと、回線が切れているだけで続きに入れない）。
// 与える情報: 1度 Prepare したあと、origin の実体を消した clone。
// 成功条件: worktree の再利用も、worktree だけを消したあとの作り直しも成功し、前の commit から続くこと。
func TestPrepare_作業の続きでは分岐元を取りに行かない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{Mutate: withNewBranchFrom("", nil)})
	first, err := fx.Manager.Prepare(context.Background(), sampleIssue(42))
	if err != nil {
		t.Fatalf("1回目の Prepare に失敗した: %v", err)
	}
	runGit(t, first.Path, "commit", "--quiet", "--allow-empty", "-m", "push していない作業")
	sha := runGit(t, first.Path, "rev-parse", "HEAD")
	if err := os.RemoveAll(fx.Repo.Origin); err != nil {
		t.Fatalf("origin を消せません: %v", err)
	}

	again, err := fx.Manager.Prepare(context.Background(), sampleIssue(42))
	if err != nil {
		t.Fatalf("worktree の再利用に失敗した（分岐元を取りに行っている）: %v", err)
	}
	requireStart(t, again, "origin/main", sha)

	runGit(t, fx.Repo.Dir, "worktree", "remove", "--force", first.Path)
	rebuilt, err := fx.Manager.Prepare(context.Background(), sampleIssue(42))
	if err != nil {
		t.Fatalf("残った branch からの作り直しに失敗した（分岐元を取りに行っている）: %v", err)
	}
	requireStart(t, rebuilt, "origin/main", sha)
}

// 目的: 関係の無い branch の ref が壊れていても、手元に `origin/main` という名前の branch が在っても、
// 分岐元の最新から始められることを確認する（issue #376）。
// 与える情報: 別の issue の branch の ref が0バイトで、`origin/main` という名前の手元の branch を持つ clone。
// 成功条件: Prepare が成功して remote の先頭から始まり、壊れた ref のファイルが残っていること。
func TestPrepare_ほかのbranchが壊れていても分岐元を取れる(t *testing.T) {
	repo := newTestRepo(t)
	runGit(t, repo.Dir, "branch", "origin/main")
	refPath := breakBranchRef(t, repo.Dir, "continuo/octocat/hello-world/7")
	sha := advanceOrigin(t, repo, "main")
	fx := newFixture(t, fixtureOptions{Repo: repo, Mutate: withNewBranchFrom("", nil)})

	result, err := fx.Manager.Prepare(context.Background(), sampleIssue(42))
	if err != nil {
		t.Fatalf("Prepare に失敗した: %v", err)
	}
	requireStart(t, result, "origin/main", sha)
	if _, err := os.Stat(refPath); err != nil {
		t.Errorf("関係の無い branch の ref に触っている: %v", err)
	}
}

// 目的: 既定 branch の名前を continuo が扱えないとき、取りに行く前に名前を示して断ることを確認する（issue #376）。
// 与える情報: 日本語の既定 branch を持つ issue。
// 成功条件: ErrBaseUnknown に一致し、ErrRetryable には一致せず（やり直しでは直らない）、
// 文に branch の名前と `new_branch_from` が入ること。
func TestPrepare_扱えない名前の既定branchは名前を示して断る(t *testing.T) {
	fx := newFixture(t, fixtureOptions{Mutate: withNewBranchFrom("", nil)})
	issue := sampleIssue(42)
	issue.NativeRef = map[string]any{"default_branch": "開発"}

	_, err := fx.Manager.Prepare(context.Background(), issue)
	if !errors.Is(err, workspace.ErrBaseUnknown) || errors.Is(err, workspace.ErrRetryable) {
		t.Fatalf("やり直しで直らない失敗として断っていない: %v", err)
	}
	for _, want := range []string{"開発", "new_branch_from"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("誤りの文に %q が無い: %v", want, err)
		}
	}
}

// 目的: 再着手で身元ファイルを書き直すとき、実際に切った分岐元の記録を保つことを確認する（issue #376）。
// 与える情報: 記録の値3つ（使える値・空・正規化で変わる値）と、設定から決め直した `origin/main`。
// 成功条件: 使える記録は残り、空と変わる値は決め直した値になること。
func TestMergeForReuse_切った分岐元の記録を保つ(t *testing.T) {
	for recorded, want := range map[string]string{
		"origin/develop": "origin/develop", "": "origin/main", "origin/開発": "origin/main",
	} {
		got := workspace.MergeForReuse(workspace.Identity{Base: "origin/main"}, &workspace.Identity{Base: recorded})
		if got.Base != want {
			t.Errorf("記録 %q のときの base が違う: got %q, want %q", recorded, got.Base, want)
		}
	}
}
