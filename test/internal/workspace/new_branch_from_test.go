package workspace_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

// wrapGit は、指定したサブコマンドの手前で好きなシェルの文を走らせる偽物の git を PATH の先頭に置く。
//
// **それ以外は本物の git へそのまま渡す。**
//
// t: 呼び出し元のテスト。
// sub: 対象の git のサブコマンド（`fetch` など）。
// script: そのときに走らせる文。`$REAL` が本物の git、`$LOG` が戻り値のファイルを指す。
// 戻り値: script が書き込めるファイルのパス。
func wrapGit(t *testing.T, sub, script string) string {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("git が見つからない: %v", err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	body := fmt.Sprintf("#!/bin/sh\nREAL='%s'\nLOG='%s'\ncase \" $* \" in *' %s '*)\n%s\n;; esac\nexec \"$REAL\" \"$@\"\n",
		realGit, log, sub, script)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(body), 0o700); err != nil {
		t.Fatalf("偽物の git を書けない: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// 目的: 分岐元の fetch が1度落ちてもやり直すことと、fetch に渡す引数と環境変数を確認する（issue #376）。
// 与える情報: 1回目の fetch だけを落とす git。
// 成功条件: Prepare が成功して remote の先頭から始まり、fetch が2回走り、どちらにも
// `GIT_TERMINAL_PROMPT=0` と `--no-recurse-submodules` が渡ること。
func TestPrepare_分岐元のfetchが1度落ちてもやり直す(t *testing.T) {
	repo := newTestRepo(t)
	sha := advanceOrigin(t, repo, "main")
	fx := newFixture(t, fixtureOptions{Repo: repo, Mutate: withNewBranchFrom("", nil)})
	log := wrapGit(t, "fetch", `echo "prompt=$GIT_TERMINAL_PROMPT $*" >> "$LOG"
if [ "$(wc -l < "$LOG")" -eq 1 ]; then echo "cannot lock ref" >&2; exit 1; fi`)

	result, err := fx.Manager.Prepare(context.Background(), sampleIssue(42))
	if err != nil {
		t.Fatalf("1度落ちただけで着手をあきらめている: %v", err)
	}
	requireStart(t, result, "origin/main", sha)

	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("fetch の記録を読めない: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("fetch の回数が違う: got %d, want 2\n%s", len(lines), raw)
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "prompt=0 ") || !strings.Contains(line, " --no-recurse-submodules ") {
			t.Errorf("fetch に渡すものが足りない: %s", line)
		}
	}
}

// 目的: fetch のあいだに別の continuo が同じ名前の branch を作ったとき、その branch を
// 自分が作ったものとして控えないことを確認する（issue #376。控えると、あとの孤児の掃除で消えうる）。
// 与える情報: fetch の最中に、同じ名前の branch を別の worktree で作る git。
// 成功条件: Prepare が失敗し、控えにその branch が無いこと。
func TestPrepare_fetchのあいだに他者が作ったbranchを控えない(t *testing.T) {
	const branch = "continuo/octocat/hello-world/42"
	repo := newTestRepo(t)
	fx := newFixture(t, fixtureOptions{
		Repo: repo, Mutate: withNewBranchFrom("", nil), BranchesPath: filepath.Join(t.TempDir(), "branches.json"),
	})
	wrapGit(t, "fetch", fmt.Sprintf(`"$REAL" -C '%s' worktree add -q -b '%s' '%s' main`,
		repo.Dir, branch, filepath.Join(t.TempDir(), "other")))

	if _, err := fx.Manager.Prepare(context.Background(), sampleIssue(42)); err == nil {
		t.Fatal("別の worktree が使っている branch なのに Prepare が成功した")
	}
	recorded, err := fx.Manager.IsRecordedBranch(repo.Dir, branch)
	if err != nil {
		t.Fatalf("控えを読めない: %v", err)
	}
	if recorded {
		t.Error("他者が作った branch を控えている")
	}
}

// 目的: この issue 自身の branch の ref が壊れているときも、別の worktree が使う branch の ref が
// 壊れているときも、分岐元の最新から始まることを確認する（issue #376）。
// 与える情報: origin だけが進んだ clone と、中身が0バイトの ref。
// 成功条件: どちらも Prepare が成功し、remote の先頭から始まること。
func TestPrepare_壊れたbranchが在っても分岐元の最新から始める(t *testing.T) {
	for name, broken := range map[string]int{"この issue 自身の branch": 42, "別の worktree が使う branch": 7} {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t, fixtureOptions{Mutate: withNewBranchFrom("", nil)})
			if broken != 42 {
				if _, err := fx.Manager.Prepare(context.Background(), sampleIssue(broken)); err != nil {
					t.Fatalf("別の issue の worktree を作れない: %v", err)
				}
			}
			breakBranchRef(t, fx.Repo.Dir, fmt.Sprintf("continuo/octocat/hello-world/%d", broken))
			sha := advanceOrigin(t, fx.Repo, "main")

			result, err := fx.Manager.Prepare(context.Background(), sampleIssue(42))
			if err != nil {
				t.Fatalf("Prepare に失敗した: %v", err)
			}
			requireStart(t, result, "origin/main", sha)
		})
	}
}

// 目的: branch が在るかの確かめが一時的に失敗しても、手元の古い分岐元から始めないことを確認する（issue #376）。
// 与える情報: origin だけが進んだ clone と、最初の `git show-ref` だけが 128 で終わる git。
// 成功条件: Prepare が成功し、remote の先頭から始まること。
func TestPrepare_branchの確かめが一時的に失敗しても分岐元を取る(t *testing.T) {
	repo := newTestRepo(t)
	sha := advanceOrigin(t, repo, "main")
	fx := newFixture(t, fixtureOptions{Repo: repo, Mutate: withNewBranchFrom("", nil)})
	log := wrapGit(t, "show-ref", `if [ ! -e "$LOG" ]; then : > "$LOG"; exit 128; fi`)

	result, err := fx.Manager.Prepare(context.Background(), sampleIssue(42))
	if err != nil {
		t.Fatalf("Prepare に失敗した: %v", err)
	}
	if _, err := os.Stat(log); err != nil {
		t.Fatalf("前提が崩れている（確かめを1度も失敗させていない）: %v", err)
	}
	requireStart(t, result, "origin/main", sha)
}

// 目的: 同じ clone で同時に着手しても、全部が分岐元の最新から始まることを確認する（issue #376）。
// 与える情報: origin だけが進んだ clone と、同時に始める4件の issue。
// 成功条件: 4件とも Prepare が成功し、remote の先頭から始まること。
func TestPrepare_同じcloneで同時に着手しても分岐元の最新から始める(t *testing.T) {
	repo := newTestRepo(t)
	sha := advanceOrigin(t, repo, "main")
	fx := newFixture(t, fixtureOptions{Repo: repo, Mutate: withNewBranchFrom("", nil)})

	results := make([]*workspace.PrepareResult, 4)
	errs := make([]error, len(results))
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = fx.Manager.Prepare(context.Background(), sampleIssue(100+i))
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("%d件目の Prepare に失敗した: %v", i+1, err)
			continue
		}
		requireStart(t, results[i], "origin/main", sha)
	}
}
