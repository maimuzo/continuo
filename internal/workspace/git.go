package workspace

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/normalize"
)

// gitBinary は実行する git の名前である。PATH から解決する。
const gitBinary = "git"

// ghqBinary は実行する ghq の名前である。PATH から解決する。
const ghqBinary = "ghq"

// gitOutputLimit は git の標準出力を読む上限（バイト）である。
//
// **上限が無いと、エージェントが worktree に作った大量のファイルの一覧が、
// そのまま常駐プロセスのメモリに載る。**ここを超えた出力は「読み切れなかった」として
// エラーにする（**切り詰めた出力を解析して、無いものを無いと判断しないため**）。
const gitOutputLimit = 4 * 1024 * 1024

// gitStderrLimit は git の標準エラー出力をエラー文に載せる上限（バイト）である。
const gitStderrLimit = 8 * 1024

// gitWaitDelay は、コンテキストが切れて git を殺したあと、出力の読み取りを諦めるまでの
// 猶予である。**これが無いと、git が起こした子プロセスが pipe を握ったままのときに
// Cmd.Wait が返らない**（workspace_hooks と同じ理由。hooks.go の hookWaitDelay を見よ）。
const gitWaitDelay = 5 * time.Second

// runGit は `git -C <dir> <args...>` を実行し、標準出力を返す。
//
// **引数に生の文字列を混ぜないこと。**branch 名など利用者の入力に由来する値は
// normalize.SafeName を通してから渡す（3-7）。
//
// **標準出力は gitOutputLimit までしか読まない。**超えた場合はエラーにする
// （切り詰めた出力を解析すると、branch や worktree の取りこぼしが起きる）。
//
// ctx: 実行に適用するコンテキスト。
// dir: `-C` に渡す作業ディレクトリ。空文字なら `-C` を付けない。
// args: git のサブコマンド以降の引数。
// 戻り値の1つ目: 標準出力（前後の空白を落とす）。
// 戻り値の2つ目: 実行に失敗した場合・出力が上限を超えた場合のエラー。
// 標準エラー出力の内容を必ず含める。
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	out, truncated, err := runGitLimited(ctx, dir, gitOutputLimit, args...)
	if err != nil {
		return out, err
	}
	if truncated {
		full := args
		if dir != "" {
			full = append([]string{"-C", dir}, args...)
		}
		return out, i18n.Errorf(
			i18n.KeyWorkspaceRunGitOutputTooLarge,
			strings.Join(full, " "), gitOutputLimit)
	}
	return out, nil
}

// runGitLimited は標準出力の読み取り上限を指定して git を実行する。
//
// **「出力が空かどうか」しか要らない検査**（`git status --porcelain`）は、小さい上限で
// 呼んで truncated を無視してよい。切り詰めても「空ではない」という答えは変わらない。
//
// ctx: 実行に適用するコンテキスト。
// dir: `-C` に渡す作業ディレクトリ。空文字なら `-C` を付けない。
// stdoutLimit: 標準出力を読む上限（バイト）。
// args: git のサブコマンド以降の引数。
// 戻り値の1つ目: 標準出力（前後の空白を落とす。上限までしか読んでいない）。
// 戻り値の2つ目: 上限を超えて捨てた分があれば true。
// 戻り値の3つ目: 実行に失敗した場合のエラー。標準エラー出力の内容を必ず含める。
func runGitLimited(
	ctx context.Context,
	dir string,
	stdoutLimit int,
	args ...string,
) (string, bool, error) {
	out, truncated, err := runGitRaw(ctx, dir, stdoutLimit, args...)
	return strings.TrimSpace(out), truncated, err
}

// runGitRaw は runGitLimited と同じだが、**標準出力の前後の空白を落とさない。**
//
// **`git status -z` の項目は、先頭が空白のことがある**（` M file`）。落とすと名前が1文字欠ける。
//
// 引数と戻り値は runGitLimited と同じである。
func runGitRaw(
	ctx context.Context,
	dir string,
	stdoutLimit int,
	args ...string,
) (string, bool, error) {
	return runGitRawEnv(ctx, dir, nil, stdoutLimit, args...)
}

// runGitRawEnv は runGitRaw と同じだが、環境変数を足して実行する。
//
// env: いまの環境に足す `名前=値` の並び。nil なら何も足さない。
// ほかの引数と戻り値は runGitRaw と同じである。
func runGitRawEnv(
	ctx context.Context,
	dir string,
	env []string,
	stdoutLimit int,
	args ...string,
) (string, bool, error) {
	full := args
	if dir != "" {
		full = append([]string{"-C", dir}, args...)
	}
	cmd := exec.CommandContext(ctx, gitBinary, full...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	stdout := newCappedBuffer(stdoutLimit)
	stderr := newCappedBuffer(gitStderrLimit)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = gitWaitDelay
	if err := cmd.Run(); err != nil {
		return stdout.String(), stdout.Truncated(), i18n.Errorf(
			i18n.KeyWorkspaceRunGitRunFailed,
			strings.Join(full, " "), stderr.text(), err)
	}
	return stdout.String(), stdout.Truncated(), nil
}

// gitExitCode は `git -C <dir> <args...>` を実行し、終了コードを返す。
//
// **終了コードそのものが答えになる検査に使う**（`git diff --quiet` は差分が無ければ 0、
// あれば 1 を返す。`git rev-parse @{u}` は upstream が無ければ非 0 を返す）。
//
// ctx: 実行に適用するコンテキスト。
// dir: `-C` に渡す作業ディレクトリ。
// args: git のサブコマンド以降の引数。
// 戻り値の1つ目: git の終了コード。
// 戻り値の2つ目: git を起動できなかった場合のエラー（終了コードが非 0 なだけなら nil）。
func gitExitCode(ctx context.Context, dir string, args ...string) (int, error) {
	full := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, gitBinary, full...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.WaitDelay = gitWaitDelay
	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return -1, i18n.Errorf(i18n.KeyWorkspaceGitExitCodeStartFailed, strings.Join(full, " "), err)
}

// remoteTrackingPrefix は base に据えるリモート追跡 ref の接頭辞である（3-22d）。
//
// **`origin` 以外の remote は見ない。**continuo が引く clone は ghq が作ったものであり、
// そこでは issue のリポジトリが必ず `origin` である。
const remoteTrackingPrefix = "origin/"

// gitFetchTimeout は、リンクされた branch を1本取りに行くときの上限である（3-22d）。
//
// **上限が無いと、遅い回線で、同じ巡回で着手する後ろの issue がいつまでも待つ。**
// 巡回そのものは止まらない（着手は別の goroutine で走る）。**設定のキーにはしていない。**
const gitFetchTimeout = 30 * time.Second

// gitFetchRetryDelay は fetch をやり直すまでの間隔である。やり直しは1回だけ行う。
const gitFetchRetryDelay = time.Second

// gitEnsureRemoteBranch は、リンクされた branch のリモート追跡 ref が手元に無ければ、
// **その1本だけ** fetch する（3-22d）。
//
// **手元にあるなら1バイトも通信しない。**
//
// **refspec を明示した形だけを叩く。**素の `git fetch origin <名前>` にすると、
// `--single-branch` で作られた clone では FETCH_HEAD しか動かず、
// **リモート追跡 ref ができないので worktree が切れない。**素の clone でも結果は同じなので、
// clone の作られ方で場合分けしない。
//
// **`--no-tags` を付ける。**tag は base の解決に要らず、大きなリポジトリでは
// tag の取得だけで数秒かかる。**`--all` も `--prune` も付けない。**
//
// **やり直しは1回だけである。**2回落ちたらエラーを返し、着手そのものを失敗させる。
// **黙って既定 branch へ倒さない。**倒すと、人間がリンクした branch とは別の起点で
// エージェントが作業を始め、食い違いに気づくのは PR を出したあとになる。
//
// **2回落ちたエラーには ErrRetryable の印を付ける。**印が無いと、orchestrator は
// これを人間へ渡す失敗として扱い、**回線が61秒（30秒×2＋1秒）切れただけの issue を
// `failure_state` に置く。**`failure_state` は `tracker.active_states` に入っていないので、
// 人間がカンバンで戻すまで continuo は二度と拾わない。
//
// **「branch が本当に消えている」場合も同じ印を付ける。**git の失敗の理由は
// 終了コードにも stderr にも安定した形では出ないので、**「回線が切れた」と
// 「remote に無い」を、その場で言い分けることはできない。**言い分けようとして
// stderr の文面を読むと、git の版と言語の設定で外れる。
// **やり直しは無限ではない**ので、言い分けなくても困らない。orchestrator の
// `abandonRun` が `agent.max_retries`（既定3回）まで試し、使い切ったら
// `failure_state` へ落として issue にも理由を書く。**消えた branch は、
// 数回のやり直しのあとで必ず人間に届く。**遅れるのはそのぶんだけである。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: clone の作業ディレクトリ。
// branch: リンクされた branch の生の名前（`origin/` は付けない）。
// logger: やり直しを知らせる先。
// 戻り値: 取ってこられなかった場合のエラー（**ErrBaseUnknown と ErrRetryable の両方に一致する**）。
func gitEnsureRemoteBranch(ctx context.Context, repoDir, branch string, logger *slog.Logger) error {
	if branch == "" {
		return nil
	}
	present, err := gitRemoteRefExists(ctx, repoDir, branch)
	if err != nil {
		return err
	}
	if present {
		return nil
	}

	refspec := "+refs/heads/" + branch + ":refs/remotes/" + remoteTrackingPrefix + branch
	var lastErr error
	for attempt := 1; attempt <= 2; attempt++ {
		fetchCtx, cancel := context.WithTimeout(ctx, gitFetchTimeout)
		_, lastErr = runGit(fetchCtx, repoDir, "fetch", "--no-tags", "origin", refspec)
		cancel()
		if lastErr == nil {
			return nil
		}
		if attempt == 1 {
			if logger != nil {
				logger.Warn("リンクされた branch を取ってこられなかったのでやり直します",
					"repo", repoDir, "branch", branch, "error", lastErr)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(gitFetchRetryDelay):
			}
		}
	}
	return markRetryable(i18n.Errorf(
		i18n.KeyWorkspaceGitFetchLinkedBranchFailed,
		ErrBaseUnknown, branch, repoDir, repoDir, branch, branch, lastErr))
}

// startBranchFetchTimeout は、分岐元の最新を1回取りに行くときの上限である（issue #376）。
//
// **リンクされた branch の上限（gitFetchTimeout）より長い。**手元に在っても毎回取るので、長く取っていない
// 大きなリポジトリでは差分が大きい。途中で切ると、次も最初からになり、いつまでも着手できない。
const startBranchFetchTimeout = 10 * time.Minute

// startBranchFetchAttempts は、分岐元の最新を取るのを試す回数である（最初の1回を含む）。
//
// **同じ clone への fetch が重なると、ref のロックの取り合いで落ちる。**実測（2026-12-28、git 2.54.0）では、
// 4本同時で80回中60回が落ち、1秒おいてやり直すと2回目までに全部通った。
const startBranchFetchAttempts = 5

// gitFetchStartBranch は、新しい branch の分岐元を remote から取り、
// `refs/remotes/origin/<branch>` を最新にする（issue #376）。
//
// **手元に在っても毎回取る。**在るかどうかで飛ばすと、古い commit から作業が始まる。
//
// **落ちたらエラーを返し、着手そのものを失敗させる。黙って手元の branch へ倒さない。**
// エラーには ErrRetryable の印を付ける（理由は gitEnsureRemoteBranch と同じ）。
//
// **`fetch.hideRefs=refs/heads/` を付ける。**取ったものが揃ったかを git が確かめるとき、手元の branch を
// 使わせないためである。付けないと、電源断などで中身が空になった branch が1本あるだけで、
// 関係の無い branch の fetch まで落ちる（実測: 2026-12-28、git 2.54.0）。**何も消さない。**
//
// **`GIT_TERMINAL_PROMPT=0` を付ける。**認証が切れているときに、誰も見ていない端末で入力を待たせない。
// 画面を出す認証の道具と、SSH の鍵のパスフレーズの問いは、これでは止まらない。
//
// **`--no-recurse-submodules` を付ける。**付けないと、clone に展開済みの submodule も取りに行き、
// submodule の側に届かないだけで、分岐元は取れているのに失敗が返る（実測: 2026-12-29、git 2.54.0）。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: clone の作業ディレクトリ。
// branch: 分岐元の生の名前（`origin/` は付けない）。
// logger: やり直しを知らせる先。nil でもよい。
// 戻り値: 取れなかった場合のエラー（**ErrBaseUnknown と ErrRetryable の両方に一致する**）。
func gitFetchStartBranch(ctx context.Context, repoDir, branch string, logger *slog.Logger) error {
	refspec := "+refs/heads/" + branch + ":refs/remotes/" + remoteTrackingPrefix + branch
	var lastErr error
	for attempt := 1; attempt <= startBranchFetchAttempts; attempt++ {
		fetchCtx, cancel := context.WithTimeout(ctx, startBranchFetchTimeout)
		_, _, lastErr = runGitRawEnv(fetchCtx, repoDir, []string{"GIT_TERMINAL_PROMPT=0"}, gitOutputLimit,
			"-c", "fetch.hideRefs=refs/heads/", "fetch", "--no-tags", "--no-recurse-submodules", "origin", refspec)
		timedOut := fetchCtx.Err() != nil
		cancel()
		if lastErr == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// **上限に当たったら、その場ではやり直さない。**もう10分待っても同じことになりやすい。
		if timedOut || attempt == startBranchFetchAttempts {
			break
		}
		if logger != nil {
			logger.Warn("分岐元の branch の最新を取れなかったのでやり直します",
				"repo", repoDir, "branch", branch, "attempt", attempt, "error", lastErr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(gitFetchRetryDelay):
		}
	}
	return markRetryable(i18n.Errorf(
		i18n.KeyWorkspaceGitFetchStartBranchFailed,
		ErrBaseUnknown, branch, repoDir, repoDir, branch, branch, lastErr))
}

// gitRemoteRefExists は `refs/remotes/origin/<branch>` が手元にあるかを返す。
//
// **`git rev-parse --verify` ではなく `for-each-ref` で引く。**rev-parse は
// 同名のローカル branch や tag にも当たるので、**リモート追跡 ref があることの証拠にならない。**
//
// **返ってきた名前を完全一致で比べる。この比較は外せない。**`for-each-ref` に渡した
// パターンは、**スラッシュまでの前方一致でも当たる。**
// 実測（2026-09-02、git 2.51）: `refs/remotes/origin/work` が無い clone で
// `refs/remotes/origin/work/issue-42` だけを作ると、
// `for-each-ref --count=1 --format=%(refname) refs/remotes/origin/work` は
// `refs/remotes/origin/work/issue-42` を返す。同じ状態で
// `git rev-parse --verify origin/work` は `fatal: Needed a single revision` で落ちる。
//
// **「空でなければ在る」と答えると、gitEnsureRemoteBranch が fetch を飛ばす。**
// そのあと `git worktree add` が `origin/work` を解決できずに落ち、
// **やり直しも効かない。**「確かめ方」「対処」を添えた文面も出ないまま、
// 生の git のエラーだけが人間に届く。
//
// **`--count=1` を残してよい理由。**git は `refs/x` と `refs/x/y` を同時に持てない
// （実測: `cannot lock ref 'refs/remotes/origin/work': 'refs/remotes/origin/work/issue-42'
// exists`）。**当たる集合は「求めた ref だけ」か「その下の子だけ」のどちらかであり、
// 両方が混ざることはない。**だから1本だけ読めば判別できる。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: clone の作業ディレクトリ。
// branch: リンクされた branch の生の名前。
// 戻り値の1つ目: リモート追跡 ref があれば true。
// 戻り値の2つ目: git の実行に失敗した場合のエラー。
func gitRemoteRefExists(ctx context.Context, repoDir, branch string) (bool, error) {
	want := "refs/remotes/" + remoteTrackingPrefix + branch
	out, err := runGit(ctx, repoDir,
		"for-each-ref", "--count=1", "--format=%(refname)", want)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) == want, nil
}

// gitWorktreePrune は `git worktree prune` を実行する（3-22 の段1）。
//
// 「登録は残っているが実体が消えている」状態を先に解消しないと、
// `fatal: missing but already registered worktree` で worktree の作成が失敗する（実測）。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// 戻り値: 実行に失敗した場合のエラー。
func gitWorktreePrune(ctx context.Context, repoDir string) error {
	_, err := runGit(ctx, repoDir, "worktree", "prune")
	return err
}

// gitStaleWorktreesExcept は、**実体の無い worktree の登録**のうち、except 以外のものを返す
// （3-37-9b）。
//
// **`git worktree prune` を撃ってよいかを決めるためにある。**prune はリポジトリ全体に効くので、
// **利用者がディレクトリごと移した worktree の登録も一緒に落とす。**落とされると git は
// その branch を守らなくなり、**あとの `git branch -D` が通ってしまう。**
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// except: 数に入れない worktree の絶対パス（**continuo が自分で消したもの**）。
// 戻り値の1つ目: 実体の無い登録のパス（except を除く）。
// 戻り値の2つ目: 一覧を引けない場合のエラー。
func gitStaleWorktreesExcept(ctx context.Context, repoDir, except string) ([]string, error) {
	entries, err := gitWorktreeEntries(ctx, repoDir)
	if err != nil {
		return nil, err
	}
	var stale []string
	for _, entry := range entries {
		if samePath(entry.Path, except) {
			continue
		}
		if _, statErr := os.Stat(entry.Path); errors.Is(statErr, os.ErrNotExist) {
			stale = append(stale, entry.Path)
		}
	}
	return stale, nil
}

// worktreeEntry は `git worktree list --porcelain` が返す worktree 1件である。
type worktreeEntry struct {
	// Path は worktree の絶対パスである（filepath.Clean 済み）。
	Path string
	// Branch はその worktree がチェックアウトしている branch 名である。
	// **detached HEAD の worktree では空文字になる**（`branch` の行が出ない）。
	Branch string
	// Detached はその worktree が detached HEAD かどうかである。
	//
	// **Branch が空になる理由は2つあり、この真偽値だけが両者を分ける。**
	// 1つは detached HEAD（`detached` の行が出る）、もう1つは
	// **その branch の ref が壊れていて git が答えを出せない**場合
	// （`HEAD 000…0` の行だけが出て、`branch` も `detached` も出ない。実測: 2026-08-25）。
	Detached bool
}

// gitWorktreeEntries は `git worktree list --porcelain` の出力を1件ずつに切って返す。
//
// **出力は worktree ごとの塊であり、`worktree <パス>` の行で始まる。**
// その塊の中に `branch refs/heads/<名前>` の行があれば、その worktree はその branch を
// チェックアウトしている。detached HEAD の塊には `detached` の行が出て `branch` は無い。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// 戻り値の1つ目: 登録されている worktree の一覧（git が返した順）。
// 戻り値の2つ目: 実行に失敗した場合のエラー。
func gitWorktreeEntries(ctx context.Context, repoDir string) ([]worktreeEntry, error) {
	out, err := runGit(ctx, repoDir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var entries []worktreeEntry
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := scanner.Text()
		if rest, ok := strings.CutPrefix(line, "worktree "); ok {
			entries = append(entries, worktreeEntry{Path: filepath.Clean(strings.TrimSpace(rest))})
			continue
		}
		if strings.TrimSpace(line) == "detached" && len(entries) > 0 {
			entries[len(entries)-1].Detached = true
			continue
		}
		rest, ok := strings.CutPrefix(line, "branch ")
		if !ok || len(entries) == 0 {
			continue
		}
		entries[len(entries)-1].Branch = strings.TrimPrefix(strings.TrimSpace(rest), "refs/heads/")
	}
	if err := scanner.Err(); err != nil {
		return nil, i18n.Errorf(i18n.KeyWorkspaceGitWorktreeListOutputUnreadable, err)
	}
	return entries, nil
}

// gitWorktreePaths は `git worktree list --porcelain` が返す worktree のパスの一覧を返す。
//
// 「実体はあるが git の登録が無い」（3-22 の段3）の判定に使う。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// 戻り値の1つ目: 登録されている worktree の絶対パスの一覧。
// 戻り値の2つ目: 実行に失敗した場合のエラー。
func gitWorktreePaths(ctx context.Context, repoDir string) ([]string, error) {
	entries, err := gitWorktreeEntries(ctx, repoDir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		paths = append(paths, entry.Path)
	}
	return paths, nil
}

// gitShowRefMissingExitCode は `git show-ref --verify --quiet` が
// 「その ref を解決できなかった」ときに返す終了コードである（実測: 2026-08-25）。
//
// **これ以外の非 0 を「無い」に丸めてはならない。**リポジトリ側の異常
// （`fatal: not a git repository` など）の終了コードは 128 であり、それを「無い」と
// 答えると、**調べられなかっただけの branch が「もう無い」ものとして扱われる。**
// runGhqList が ghq の終了コードでしているのと同じ区別である。
const gitShowRefMissingExitCode = 1

// gitBranchExists は branch が既にあるかを返す。
//
// **「無い」と答えるのは終了コードが 1 のときだけである。**それ以外の非 0 はエラーにして、
// 呼び出し側に「調べられなかった」ことを伝える（「無い」と「調べられない」は別である）。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// branch: 検査する branch 名。
// 戻り値の1つ目: 存在すれば true。
// 戻り値の2つ目: git を起動できなかった場合・**終了コードが 0 でも 1 でもない場合**の
// エラー（判定できないので、呼び出し側は「無い」と言ってはならない）。
func gitBranchExists(ctx context.Context, repoDir string, branch normalize.SafeName) (bool, error) {
	code, err := gitExitCode(ctx, repoDir, "show-ref", "--verify", "--quiet", "refs/heads/"+branch.String())
	if err != nil {
		return false, err
	}
	switch code {
	case 0:
		return true, nil
	case gitShowRefMissingExitCode:
		return false, nil
	default:
		return false, i18n.Errorf(
			i18n.KeyWorkspaceGitBranchExistsUnexpectedExitCode, branch.String(), repoDir, code)
	}
}

// worktreeStart は、branch を新しく切るときの起点である。
type worktreeStart struct {
	// ref は `git worktree add -b` に渡す起点である。
	ref string
	// noTrack は `--no-track` を付けるかである。
	//
	// **remote の分岐元から切るときに付けないと、作った branch の push 先として分岐元が記録され**、
	// `push.default` の設定しだいで `git push` が分岐元へ直に出る（実測: 2026-12-28、git 2.54.0）。
	noTrack bool
}

// gitWorktreeAdd は worktree を作る（3-22 の段4・段5・段5b）。
//
// **失敗したら壊れた ref を1回だけ始末して、もう一度だけ試す**（段5b。設計 3-22b）。
// `<clone>/.git/refs/heads/<branch>` が読めない状態（`reference broken`）になっていると、
// `git worktree add` は何度叩いても同じ失敗を返す。そのファイルは git のコマンドでは
// 消せないので、continuo がファイルとして消してから作り直す。
//
// **やり直しは1回だけである。**2回目も失敗したら、そのままの失敗を返す。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// path: 作る worktree の絶対パス。
// branch: worktree が指す branch 名。
// start: branch を新しく作るときの起点。branch が既にある場合は使わない。
// policy: 壊れた ref を消してよいかの判断に使う材料。
// 戻り値: 作成に失敗した場合のエラー。孤児 branch の削除も試みた場合は、
// その結果をエラー文に含める。
func gitWorktreeAdd(
	ctx context.Context,
	repoDir, path string,
	branch normalize.SafeName,
	start worktreeStart,
	policy brokenRefPolicy,
) error {
	err := gitWorktreeAddOnce(ctx, repoDir, path, branch, start)
	if err == nil {
		return nil
	}
	pruned, pruneErr := pruneBrokenBranchRef(ctx, repoDir, branch, policy)
	if pruneErr != nil {
		policy.log(slog.LevelWarn, "壊れた ref を始末できませんでした（元の失敗をそのまま返します）",
			"branch", branch.String(), "repo", repoDir, "error", pruneErr)
		return err
	}
	if !pruned {
		// **壊れた ref ではなかった。**今までどおりの失敗を返す。
		return err
	}
	// **packed-refs 側の ref が生き返っていることがある。**その場合、やり直しは
	// base からの作り直しではなく、**packed-refs が指す（古いかもしれない）commit の
	// チェックアウト**になる。どちらだったのかを必ずログに残す。
	if revived, existsErr := gitBranchExists(ctx, repoDir, branch); existsErr == nil && revived {
		tip, _ := gitBranchTip(ctx, repoDir, branch)
		policy.log(slog.LevelWarn,
			"壊れた loose な ref を消したら packed-refs 側の ref が生き返ったので、その commit で worktree を作ります",
			"branch", branch.String(), "worktree", path, "repo", repoDir, "sha", tip)
	} else {
		policy.log(slog.LevelInfo, "壊れた ref を消したので worktree の作成をやり直します",
			"branch", branch.String(), "worktree", path, "repo", repoDir)
	}
	return gitWorktreeAddOnce(ctx, repoDir, path, branch, start)
}

// gitWorktreeAddOnce は worktree を1回だけ作りに行く（3-22 の段4・段5）。
//
// branch が既にあればそれをチェックアウトし、無ければ base から新しく作る。
// **`git worktree add -b` は branch を先に作ってからパスを検査するので、
// パスの検査で落ちても branch が残る**（実測）。そこで新しく作る経路が失敗したときは、
// その場で孤児 branch を消す（段5）。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// path: 作る worktree の絶対パス。
// branch: worktree が指す branch 名。
// start: branch を新しく作るときの起点。branch が既にある場合は使わない。
// 戻り値: 作成に失敗した場合のエラー。孤児 branch の削除も試みた場合は、
// その結果をエラー文に含める。
func gitWorktreeAddOnce(
	ctx context.Context,
	repoDir, path string,
	branch normalize.SafeName,
	start worktreeStart,
) error {
	exists, err := gitBranchExists(ctx, repoDir, branch)
	if err != nil {
		return err
	}
	if exists {
		_, err := runGit(ctx, repoDir, "worktree", "add", path, branch.String())
		return err
	}

	args := []string{"worktree", "add"}
	if start.noTrack {
		args = append(args, "--no-track")
	}
	args = append(args, "-b", branch.String(), path, start.ref)
	if _, err := runGit(ctx, repoDir, args...); err != nil {
		// 段5: 先に作られてしまった孤児 branch をその場で消す。
		//
		// **消す前に存在を確かめる。**base を解決できない等で branch が作られる前に
		// 落ちた場合、無条件に `git branch -D` を叩くと「孤児 branch の削除も失敗しました」
		// となり、**孤児 branch が無いだけなのに削除の失敗として見える。**
		// 段5 が求めているのは「先に作られた孤児 branch を消す」ことだけである。
		orphan, existsErr := gitBranchExists(ctx, repoDir, branch)
		if existsErr != nil {
			return i18n.Errorf(
				i18n.KeyWorkspaceGitWorktreeAddOrphanCheckFailed, err, branch.String(), existsErr)
		}
		if !orphan {
			return err
		}
		if _, delErr := runGit(ctx, repoDir, "branch", "-D", branch.String()); delErr != nil {
			return i18n.Errorf(i18n.KeyWorkspaceGitWorktreeAddOrphanDeleteFailed, err, branch.String(), delErr)
		}
		return i18n.Errorf(i18n.KeyWorkspaceGitWorktreeAddOrphanDeleted, err, branch.String())
	}
	return nil
}

// gitCurrentBranch は worktree が実際にチェックアウトしている branch 名を返す。
//
// **worktree を作り直してよいかの判定に使う**（3-22 の再利用の判定）。
// **片付けの段4 の検算には使わない。**あちらはリポジトリ側に答えさせる
// （gitWorktreeBranchAt。worktree の `.git` が壊れていても答えが出るため）。
//
// ctx: 実行に適用するコンテキスト。
// worktreePath: 対象の worktree のパス（まだ消していないこと）。
// 戻り値の1つ目: チェックアウト中の branch 名。detached HEAD なら "HEAD" が返る。
// 戻り値の2つ目: 実行に失敗した場合のエラー。
func gitCurrentBranch(ctx context.Context, worktreePath string) (string, error) {
	return runGit(ctx, worktreePath, "rev-parse", "--abbrev-ref", "HEAD")
}

// gitWorktreeBranchAt は、そのパスの worktree がチェックアウトしている branch 名を、
// **リポジトリ側に答えさせて**返す（3-9 の段4 の検算）。
//
// **worktree の `.git` を1バイトも読まない。**あれはエージェントが書き換えられるファイル
// であり、壊れていると `git -C <worktree> …` が1つも通らない（issue #23）。
// `git -C <リポジトリ> worktree list --porcelain` は、worktree の `.git` が空でも
// でたらめでも無くても、その worktree の `branch refs/heads/<名前>` を答える
// （実測: 2026-08-25。`.git` を消した場合は `prunable` の行が増えるだけである）。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: 検算済みのリポジトリの作業ディレクトリ。
// worktreePath: 対象の worktree の絶対パス。
// 戻り値の1つ目: チェックアウト中の branch 名。**detached HEAD なら空文字である。**
// 戻り値の2つ目: detached HEAD かどうか。
// **branch 名が空になる理由は2つあり、この真偽値だけが両者を分ける**
// （detached HEAD か、ref が壊れていて git が答えを出せないか）。
// 戻り値の3つ目: 一覧を引けない場合・**その worktree が登録されていない場合**のエラー。
func gitWorktreeHeadAt(ctx context.Context, repoDir, worktreePath string) (string, bool, error) {
	entries, err := gitWorktreeEntries(ctx, repoDir)
	if err != nil {
		return "", false, err
	}
	for _, entry := range entries {
		if samePath(entry.Path, worktreePath) {
			return entry.Branch, entry.Detached, nil
		}
	}
	return "", false, i18n.Errorf(i18n.KeyWorkspaceGitWorktreeBranchAtNotRegistered, worktreePath, repoDir)
}

// worktreeHeadRefs は、`<共通ディレクトリ>/worktrees/*/HEAD` を直接読んで、
// **各 worktree がどの branch を指しているか**を返す（設計 3-22b）。
//
// **`git worktree list --porcelain` の代わりではなく、その穴を埋めるものである。**
// あちらは ref が壊れた worktree について `branch` の行を出さない（実測: 2026-08-25）。
// **その worktree の branch を「誰も使っていない」と誤判定すると、生きている
// worktree の ref を消しに行くことになる。**HEAD のファイルは symref の1行
// （`ref: refs/heads/<名前>`）なので、ref が壊れていても読める。
//
// commonDir: リポジトリの共通ディレクトリ（`.git`）。
// 戻り値の1つ目: worktree の絶対パス（Clean 済み）から branch 名への対応。
// **読めなかった worktree は入らない。**
// 戻り値の2つ目: `worktrees` の下を読めなかった場合のエラー。**そこが無い場合は
// エラーにしない**（worktree を1つも持たないリポジトリでは普通に無い）。
func worktreeHeadRefs(commonDir string) (map[string]string, error) {
	base := filepath.Join(filepath.Clean(commonDir), "worktrees")
	dirs, err := os.ReadDir(base)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, i18n.Errorf(i18n.KeyWorkspaceWorktreeHeadRefsUnreadable, base, err)
	}
	refs := map[string]string{}
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		// `gitdir` は `<worktree>/.git` の絶対パスを1行で持つ。
		gitdir, err := os.ReadFile(filepath.Join(base, dir.Name(), "gitdir"))
		if err != nil {
			continue
		}
		worktreePath := filepath.Clean(filepath.Dir(strings.TrimSpace(string(gitdir))))
		head, err := os.ReadFile(filepath.Join(base, dir.Name(), "HEAD"))
		if err != nil {
			continue
		}
		name, ok := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: refs/heads/")
		if !ok || name == "" {
			// detached HEAD の worktree は SHA が1行あるだけである。
			continue
		}
		refs[worktreePath] = name
	}
	return refs, nil
}

// gitBranchTip は branch が指している commit の SHA を返す。
//
// **強制削除の前に控えておくために使う**（3-9 の手順6b）。`git branch -D` は
// マージ状態を見ないので、消したあと `git branch <名前> <SHA>` で戻せるように、
// 消す前の SHA をログへ残す。控えを取れなくても削除は止めない（戻せる手掛かりが
// 減るだけである）。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// branch: 対象の branch 名。
// 戻り値の1つ目: branch が指す commit の SHA。
// 戻り値の2つ目: 実行に失敗した場合のエラー。
func gitBranchTip(ctx context.Context, repoDir string, branch normalize.SafeName) (string, error) {
	return runGit(ctx, repoDir, "rev-parse", branch.String())
}

// gitUnpushedCommits は、どの remote にも載っていない commit の数を返す（3-37-9）。
//
// **worktree が1つも無くても答えが出る。**`git rev-list --count <branch> --not --remotes`
// はリポジトリの中だけで完結し、worktree の作業ディレクトリを1つも要らない
// （実測: 2026-08-25）。**「worktree が無いので未 push の commit は調べられない」は誤りである。**
//
// **upstream の設定は要らない。**`--not --remotes` は remote-tracking ref の全部を除くので、
// upstream を設定していない branch でも「どこにも push されていない commit」を数えられる。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// branch: 数える branch 名（**実在すること。**無ければ git は 128 で終わる）。
// 戻り値の1つ目: どの remote にも載っていない commit の数。**0 なら失うものは無い。**
// 戻り値の2つ目: 実行に失敗した場合・出力を数値として読めない場合のエラー。
func gitUnpushedCommits(ctx context.Context, repoDir string, branch normalize.SafeName) (int, error) {
	out, err := runGit(ctx, repoDir, "rev-list", "--count", branch.String(), "--not", "--remotes")
	if err != nil {
		return 0, err
	}
	n, convErr := strconv.Atoi(strings.TrimSpace(out))
	if convErr != nil {
		return 0, i18n.Errorf(i18n.KeyWorkspaceGitUnpushedCountUnreadable, branch.String(), out, convErr)
	}
	return n, nil
}

// gitWorktreesUsingBranch は、その branch を使っていることになっている worktree の
// 登録のパスを返す（3-37-9b）。
//
// **`git branch -D` が `used by worktree` で断ったときに、断った相手を人間へ見せるためにある。**
// 実体が消えている登録（`prunable` の行が付くもの）もそのまま返す。**git はそれでも
// branch を守る**ので、利用者にはその登録の在りかこそが要る情報である（実測: 2026-08-25）。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// branch: 調べる branch 名。
// 戻り値の1つ目: その branch をチェックアウトしていることになっている worktree のパス。
// 戻り値の2つ目: 一覧を引けない場合のエラー。
func gitWorktreesUsingBranch(
	ctx context.Context, repoDir string, branch normalize.SafeName,
) ([]string, error) {
	entries, err := gitWorktreeEntries(ctx, repoDir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		if entry.Branch == branch.String() {
			paths = append(paths, entry.Path)
		}
	}
	return paths, nil
}

// gitBranchDelete は `git branch -D` で branch を消す（3-9 の段4）。
// herdr の worktree.remove は branch を消さないので、continuo が自分で叩く。
//
// **`git branch -D` が失敗したら、壊れた ref を1回だけ始末する**（設計 3-22b）。
// ref のファイルが読めない状態（`reference broken`）だと `git branch -D` は
// `error: branch '<名前>' not found` で断り、**その branch は誰にも消せないまま残る。**
//
// **ファイルを消しただけで「消えた」と答えてはならない。**壊れた loose な ref が
// packed-refs 側の生きた ref を隠していると、**loose を消した瞬間に packed 側が生き返る**
// （実測: 2026-08-25、git 2.50.1）。しかも packed 側は古い commit を指しうる。
// そこで**消したあとに存在を確かめ直し、生き返っていたら `git branch -D` を1回だけ撃ち直す。**
// それでも残るなら、**「消した」とは答えずにエラーを返す**（呼び出し側が Leftovers に積む）。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// branch: 消す branch 名。
// policy: 壊れた ref を消してよいかの判断に使う材料。
// 戻り値: 削除に失敗した場合のエラー。**nil を返したときは branch が本当に無い。**
func gitBranchDelete(
	ctx context.Context, repoDir string, branch normalize.SafeName, policy brokenRefPolicy,
) error {
	_, err := runGit(ctx, repoDir, "branch", "-D", branch.String())
	if err == nil {
		return nil
	}
	pruned, pruneErr := pruneBrokenBranchRef(ctx, repoDir, branch, policy)
	if pruneErr != nil {
		policy.log(slog.LevelWarn, "壊れた ref を始末できませんでした（元の失敗をそのまま返します）",
			"branch", branch.String(), "repo", repoDir, "error", pruneErr)
		return err
	}
	if !pruned {
		return err
	}
	return confirmBranchGone(ctx, repoDir, branch, policy, err)
}

// confirmBranchGone は、壊れた ref のファイルを消したあとに branch が本当に消えたかを
// 確かめ、packed-refs 側から生き返っていたら `git branch -D` を1回だけ撃ち直す。
//
// **撃ち直しは合計1回で止める。**そこまでやって残るなら、消せない理由は
// 壊れた ref ではない。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// branch: 消した branch 名。
// policy: ログの出し先。
// original: 最初の `git branch -D` の失敗（エラー文に含める）。
// 戻り値: **branch が残っている場合のエラー。**消え切っていれば nil。
func confirmBranchGone(
	ctx context.Context,
	repoDir string,
	branch normalize.SafeName,
	policy brokenRefPolicy,
	original error,
) error {
	exists, existsErr := gitBranchExists(ctx, repoDir, branch)
	if existsErr != nil {
		return i18n.Errorf(
			i18n.KeyWorkspaceBrokenRefBranchCheckFailed, branch.String(), original, existsErr)
	}
	if !exists {
		return nil
	}
	tip, _ := gitBranchTip(ctx, repoDir, branch)
	policy.log(slog.LevelWarn,
		"壊れた loose な ref を消したら packed-refs 側の ref が生き返ったので、branch を消し直します",
		"branch", branch.String(), "repo", repoDir, "sha", tip)
	if _, retryErr := runGit(ctx, repoDir, "branch", "-D", branch.String()); retryErr != nil {
		return i18n.Errorf(
			i18n.KeyWorkspaceBrokenRefBranchSurvived, branch.String(), retryErr)
	}
	still, existsErr := gitBranchExists(ctx, repoDir, branch)
	if existsErr != nil {
		return i18n.Errorf(
			i18n.KeyWorkspaceBrokenRefBranchCheckFailed, branch.String(), original, existsErr)
	}
	if still {
		return i18n.Errorf(i18n.KeyWorkspaceBrokenRefBranchSurvived, branch.String(), original)
	}
	return nil
}

// gitStatusPorcelainLimit は `git status --porcelain` の出力を読む上限（バイト）である。
//
// **片付けの判定は「空かどうか」しか見ない**ので、切り詰めても答えは変わらない
// （切り詰められるほど出ているなら、それは空ではない）。エージェントが worktree に
// 大量のファイルを作った状態でも、常駐プロセスのメモリに全量を載せない。
//
// **件数を数える側は、切り詰めたかどうかを一緒に運ぶこと**（Inspect）。
// 打ち切った出力の行数をそのまま見せると、**失う量を実際より少なく見せる。**
const gitStatusPorcelainLimit = 8 * 1024

// gitStatusEntries は `git status --porcelain -z -uall` の項目の名前を返す（3-9 の段2）。
//
// **`-z` で読む。**付けないと、日本語の名前が `"\346…"` の形になり、名前を人間に見せられない。
//
// **未追跡のファイルも数に入れる**（既定で出力される）。エージェントが作った成果物が
// 消えるのを防ぐため、出力が空でなければ「残っている」とする。
//
// **`-uall` を外してはならない。**既定の `-unormal` は**未追跡のディレクトリを
// 1行に畳む**（実測: 2026-08-25、git 2.50.1。5ファイル入りの `node_modules/a/b/` は
// `?? node_modules/` の1行にしかならない）。行数を件数として見せる Inspect が
// この畳んだ出力を数えると、**数千ファイルを失う worktree が「1 ファイル」に見える。**
// 人間はその数を見て `--force` を付けるかどうかを決めるので、
// **見せた数より多く失う**という、いちばん困る誤りになる。
// 片付けの判定（空かどうか）は `-uall` の有無で変わらない。
//
// **excludePaths に渡した名前は数に入れない。**continuo 自身が worktree の直下に置く
// 身元ファイル（3-18）とその一時ファイルを「利用者の成果」と数えると、
// **その worktree が永久に片付かない**（cleanup.require_clean_worktree が真のままになる）。
// `info/exclude` への登録は利用者の `git status` を汚さないための親切であって、
// **片付けの正しさをその成否に依存させない。**
//
// ctx: 実行に適用するコンテキスト。
// worktreePath: 検査する worktree のパス。
// excludePaths: 数に入れない、worktree の直下のファイル名（`.continuo.json` など）。
// 戻り値の1つ目: 変更された項目の、worktree からの相対パス（gitStatusPorcelainLimit まで）。
// 戻り値の2つ目: 上限で打ち切ったかどうか（**真なら、この出力の先にまだファイルがある**）。
// 戻り値の3つ目: 実行に失敗した場合のエラー。
func gitStatusEntries(
	ctx context.Context, worktreePath string, excludePaths ...string,
) ([]string, bool, error) {
	args := []string{"status", "--porcelain", "-z", "-uall"}
	if len(excludePaths) > 0 {
		// pathspec は cwd（= worktree の直下）からの相対である。
		args = append(args, "--", ".")
		for _, name := range excludePaths {
			args = append(args, ":(exclude)"+name)
		}
	}
	out, truncated, err := runGitRaw(ctx, worktreePath, gitStatusPorcelainLimit, args...)
	if err != nil {
		return nil, truncated, err
	}
	return parseStatusZ(out), truncated, nil
}

// parseStatusZ は `git status --porcelain -z` の出力から名前を取り出す。
//
// **1項目は `XY 名前` である。**名前の変更とコピーは、次の欄に元の名前が続くので読み飛ばす。
// **終端の無い最後の欄は、上限で切れている。**名前の途中なので捨てる。
//
// out: 標準出力そのまま。
// 戻り値: 名前の並び。
func parseStatusZ(out string) []string {
	var names []string
	fields := strings.Split(out, "\x00")
	if len(fields) > 0 {
		// 最後は空（終端のあと）か、切れた欄である。
		fields = fields[:len(fields)-1]
	}
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		names = append(names, f[3:])
		if f[0] == 'R' || f[0] == 'C' || f[1] == 'R' || f[1] == 'C' {
			i++
		}
	}
	return names
}

// gitHasUpstream は現在の branch に upstream があるかを返す（3-9 の段2b）。
//
// ctx: 実行に適用するコンテキスト。
// worktreePath: 検査する worktree のパス。
// 戻り値の1つ目: upstream があれば true。
// 戻り値の2つ目: git を起動できなかった場合のエラー。
func gitHasUpstream(ctx context.Context, worktreePath string) (bool, error) {
	code, err := gitExitCode(ctx, worktreePath, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	if err != nil {
		return false, err
	}
	return code == 0, nil
}

// gitAheadOfUpstream は `git rev-list --count @{u}..HEAD` の値を返す（3-9 の段2b）。
// **0 なら push 済みである。**
//
// ctx: 実行に適用するコンテキスト。
// worktreePath: 検査する worktree のパス。
// 戻り値の1つ目: upstream より先にある commit の数。
// 戻り値の2つ目: 実行に失敗した場合・出力を数値として読めない場合のエラー。
func gitAheadOfUpstream(ctx context.Context, worktreePath string) (int, error) {
	out, err := runGit(ctx, worktreePath, "rev-list", "--count", "@{u}..HEAD")
	if err != nil {
		return 0, err
	}
	n, convErr := strconv.Atoi(strings.TrimSpace(out))
	if convErr != nil {
		return 0, i18n.Errorf(i18n.KeyWorkspaceGitAheadOfUpstreamCountUnreadable, out, convErr)
	}
	return n, nil
}

// gitRemoteRefContainsHead は HEAD を含むリモート追跡 ref が1本でもあるかを返す
// （#144（worktree の branch は変えず push 先だけ分ける）の片付けの段1）。
//
// **upstream にも base にも頼らずに「HEAD が remote に載っているか」を答えられる。**
// `git push origin HEAD:<別名>` は `-u` を付けない限り upstream を張り替えないが、
// **リモート追跡 ref（`refs/remotes/…`）は `-u` の有無にかかわらず更新される。**
// だから push 先を分けた worktree も、この判定なら片付けられる。
//
// **通信しない。**`refs/remotes/` は手元にある ref である。
// `--contains` は history を辿るので ref の数に比例するが、
// **このリポジトリ（`refs/remotes/` の ref が12本）で 0.010 秒**であった（2026-09-02 実測）。
// `--count=1` を付けて、出力を1本に抑えている。
//
// **見落としが起きる条件。**リモート追跡 ref を記録したあとに remote 側でその commit が
// 消された場合（force push・branch の削除）、「載っていた」と判定する。
// **受け入れる。**`@{u}` を使う判定でも同じことが起きる（どちらも fetch した時点の記録である）。
//
// ctx: 実行に適用するコンテキスト。
// worktreePath: 検査する worktree のパス。
// 戻り値の1つ目: HEAD を含むリモート追跡 ref が1本でもあれば true。
// 戻り値の2つ目: 実行に失敗した場合のエラー（HEAD を解決できない等）。
func gitRemoteRefContainsHead(ctx context.Context, worktreePath string) (bool, error) {
	out, err := runGit(ctx, worktreePath,
		"for-each-ref", "--count=1", "--contains", "HEAD", "--format=%(refname)", "refs/remotes/")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// gitNoDiffFromBase は `git diff --quiet <base>...HEAD` が真（差分なし）かを返す
// （3-9 の段2b の upstream が無い側）。
//
// **commit の有無で判定してはならない。**commit していなくても編集したファイルが
// 残っていれば成果はあるので、その判定は段2（gitStatusEntries）が担う。
//
// ctx: 実行に適用するコンテキスト。
// worktreePath: 検査する worktree のパス。
// base: worktree を作ったときの base。
// 戻り値の1つ目: 差分が無ければ true（消してよい）。
// 戻り値の2つ目: git を起動できなかった場合・終了コードが 0 でも 1 でもない場合のエラー
// （base が解決できない等。判定できないので呼び出し側は消してはならない）。
func gitNoDiffFromBase(ctx context.Context, worktreePath string, base normalize.SafeName) (bool, error) {
	code, err := gitExitCode(ctx, worktreePath, "diff", "--quiet", base.String()+"...HEAD")
	if err != nil {
		return false, err
	}
	switch code {
	case 0:
		return true, nil
	case 1:
		return false, nil
	default:
		return false, i18n.Errorf(
			i18n.KeyWorkspaceGitNoDiffFromBaseUnexpectedExitCode, base.String(), code)
	}
}

// gitCommonDir は `git rev-parse --path-format=absolute --git-common-dir` の値を返す。
//
// **worktree では `.git` はファイルである**（ディレクトリではない）。
// 共通ディレクトリはこのコマンドでしか引けない。身元ファイルを `info/exclude` へ
// 登録する先（3-18）と、branch を消すためのリポジトリの位置の特定に使う。
//
// ctx: 実行に適用するコンテキスト。
// worktreePath: 対象の worktree のパス。
// 戻り値の1つ目: 共通ディレクトリの絶対パス（通常は `<リポジトリ>/.git`）。
// 戻り値の2つ目: 実行に失敗した場合のエラー。
func gitCommonDir(ctx context.Context, worktreePath string) (string, error) {
	out, err := runGit(ctx, worktreePath, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	return filepath.Clean(out), nil
}

// gitToplevel は `git rev-parse --path-format=absolute --show-toplevel` の値を返す。
//
// **信頼を引く鍵はこの出力である**（3-6 の段2）。シンボリックリンクが解決された
// 実体のパスが返る。**worktree のパスで引いてはならない**（信頼はリポジトリ単位で
// 記録されるので必ず「未承認」になる）。
//
// ctx: 実行に適用するコンテキスト。
// dir: リポジトリの中のディレクトリ。
// 戻り値の1つ目: 作業ディレクトリの最上位の絶対パス。
// 戻り値の2つ目: 実行に失敗した場合のエラー。
func gitToplevel(ctx context.Context, dir string) (string, error) {
	out, err := runGit(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return filepath.Clean(out), nil
}

// gitWorktreeRemove は `git worktree remove` で worktree を消す。
//
// **herdr.worktree.create_via_herdr が false のときの経路である**（3-22）。
// 真のときは herdr の worktree.remove を使う（そちらでないと workspace が残る）。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// worktreePath: 消す worktree の絶対パス。
// 戻り値: 削除に失敗した場合のエラー。
func gitWorktreeRemove(ctx context.Context, repoDir, worktreePath string) error {
	_, err := runGit(ctx, repoDir, "worktree", "remove", "--force", worktreePath)
	return err
}

// ghqNotFoundExitCode は `ghq list -p -e` が「該当が無い」ときに返す終了コードである。
// **これ以外の非 0 は本当の失敗として扱う**（clone が無いことに丸めない）。
const ghqNotFoundExitCode = 1

// ghqTarget は `ghq list` へ渡す `<ホスト>/<owner>/<repo>` を組み立てる（設計 3-22 / 3-86）。
//
// **ホストを必ず付ける。**`ghq list -e` は末尾側の部分パスとの完全一致で引くので、
// `<owner>/<repo>` の2要素だと、ghq の root の下の1階層目（ホスト）が何であっても当たる。
// 同じ名前の clone が github.com と GitHub Enterprise の両方に在ると2行返り、
// **1行目を採ると、別のホストの clone から worktree を切る**（ghq 1.10.1 で実測。2026-10-03）。
// **2要素で引き直すこともしない。**接続先の clone が無く別のホストの同名の clone だけが
// 在る機械で、それを返してしまう。
//
// **正規化（3-7）を通してはならない。**normalize.Normalize は**置き場所の
// ディレクトリ名を作るための変換**であり、要素の先頭のドットを `_` に、
// 末尾の `.lock` を `_lock` に書き換える。ghq が要るのは
// **GitHub に実在するリポジトリの名前そのもの**なので、書き換えると
// `<owner>/.github`（組織の community health 用リポジトリ。実在する）が
// `<owner>/_github` になり、**手元に clone があっても永久に「ありません」になる。**
// しかも人間へ出す案内（workspace.prepare.clone_not_found）は生の名前を埋めるので、
// **案内どおりに叩くと1行返り、continuo だけが「無い」と言い続ける。**
//
// **代わりに、外部コマンドの引数として通してよい形かを検査する。**GitHub の
// owner 名とリポジトリ名は英数字・ハイフン・アンダースコア・ドットしか取らないので、
// それ以外が混ざったら組み立てずにエラーにする（**別名に直さない**）。
// **先頭の `-` は弾く。**そのまま渡すと ghq のオプションとして解釈される。
//
// host: 接続先ホスト（`tracker.provider.host`）。空文字なら github.com。
// owner: リポジトリの所有者名。
// repo: リポジトリ名。
// 戻り値の1つ目: `<ホスト>/<owner>/<repo>`。
// 戻り値の2つ目: どれかが上の形に合わない場合のエラー。
func ghqTarget(host, owner, repo string) (string, error) {
	h, err := ghqHost(host)
	if err != nil {
		return "", err
	}
	if err := checkGhqName(owner); err != nil {
		return "", err
	}
	if err := checkGhqName(repo); err != nil {
		return "", err
	}
	return h + "/" + owner + "/" + repo, nil
}

// ghqHost は ghq へ渡すホスト名を検査して返す（設計 3-86）。
//
// **設定の検査（config.NormalizeHost）と同じ関数を通す。**設定を通らずに組み立てた値
// （テストなど）でも、`-` で始まる値を ghq のオプションとして渡さないためである。
//
// host: 接続先ホスト。空文字なら github.com。
// 戻り値: 小文字にしたホスト名と、形が合わない場合のエラー。
func ghqHost(host string) (string, error) {
	if strings.TrimSpace(host) == "" {
		return config.DefaultHost, nil
	}
	h, err := config.NormalizeHost(host)
	if err != nil {
		return "", i18n.Errorf(i18n.KeyWorkspaceGhqNameInvalid, host)
	}
	return h, nil
}

// GhqCloneURL は `ghq get` へ渡す clone 元の URL を組み立てる（設計 3-22 / 3-86）。
//
// **`https://<ホスト>/<owner>/<repo>` の形で渡す。**`<ホスト>/<owner>/<repo>` の形だと、
// ghq は1要素目が「ドットのあとに英字だけが続く」形のときだけホストと読み、それ以外
// （ドットの無い名前・最後のラベルに数字かハイフンを含む名前）は github.com の下のパスと読む
// （ghq の公開ソースの `url.go` を読んだ結果。実行しては確かめていない）。
// **人間へ出す案内にも、同じ形を使う。**案内どおりに叩いて別の場所から取ってこさせないためである。
//
// host: 接続先ホスト。空文字なら github.com。
// owner: リポジトリの所有者名。
// repo: リポジトリ名。
// 戻り値の1つ目: clone 元の URL。
// 戻り値の2つ目: どれかが ghq へ渡せない形の場合のエラー。
func GhqCloneURL(host, owner, repo string) (string, error) {
	target, err := ghqTarget(host, owner, repo)
	if err != nil {
		return "", err
	}
	return "https://" + target, nil
}

// GhqListTarget は `ghq list -p -e` へ渡す名前を返す（人間へ出す案内に使う）。
//
// host: 接続先ホスト。空文字なら github.com。
// owner: リポジトリの所有者名。
// repo: リポジトリ名。
// 戻り値: `<ホスト>/<owner>/<repo>`。**形が合わない値は、検査せずにそのまま繋いで返す**
// （案内の文面に出すだけで、コマンドとしては実行しないため）。
func GhqListTarget(host, owner, repo string) string {
	if target, err := ghqTarget(host, owner, repo); err == nil {
		return target
	}
	return host + "/" + owner + "/" + repo
}

// checkGhqName は ghq へ渡す名前1つ分を検査する。
//
// name: owner 名またはリポジトリ名。
// 戻り値: 空・`.` や `..` そのもの・先頭が `-`・英数字とハイフンとアンダースコアと
// ドット以外を含む場合のエラー。
func checkGhqName(name string) error {
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, "-") {
		return i18n.Errorf(i18n.KeyWorkspaceGhqNameInvalid, name)
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-' || r == '_' || r == '.':
		default:
			return i18n.Errorf(i18n.KeyWorkspaceGhqNameInvalid, name)
		}
	}
	return nil
}

// GhqListForHost は、接続先ホストの clone の絶対パスを
// `ghq list -p -e <ホスト>/<owner>/<repo>` で引く関数を返す（設計 3-22 / 3-86）。
//
// **ghq に worktree を作る機能は無い**（サブコマンドは6つだけ。実測）。
// ここで引くのは「どのリポジトリから worktree を切るか」と「信頼を引く鍵の元」である。
//
// **関数の形 `(ctx, owner, repo)` は変えない。**`continuo trust`・statusline取得の clone 選び・
// 片付けの検算は issue の URL を持たないので、ホストを引数で渡せない。
// **1つのプロセスが見る接続先は1つで、走っている最中には変わらない**ので、
// ホストはここで閉じ込める。
//
// host: 接続先ホスト（`tracker.provider.host`）。空文字なら github.com。
// 戻り値: clone のパスを引く関数。その関数の戻り値の1つ目は clone の絶対パスで、
// **clone が無ければ空文字を返す**（エラーにしない）。複数行返った場合は1行目を採る。
// 2つ目は、ghq を起動できなかった場合・**該当が無いこと以外の理由で非 0 で終わった場合**・
// 名前が ghq へ渡せない形の場合のエラー（標準エラー出力の内容を含める）。
func GhqListForHost(host string) GhqListFunc {
	return func(ctx context.Context, owner, repo string) (string, error) {
		return runGhqList(ctx, host, owner, repo)
	}
}

// runGhqList は GhqListForHost の実体である。
func runGhqList(ctx context.Context, host, owner, repo string) (string, error) {
	target, err := ghqTarget(host, owner, repo)
	if err != nil {
		return "", err
	}

	cmd := exec.CommandContext(ctx, ghqBinary, "list", "-p", "-e", target)
	stdout := newCappedBuffer(gitOutputLimit)
	stderr := newCappedBuffer(gitStderrLimit)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = gitWaitDelay
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			return "", i18n.Errorf(
				i18n.KeyWorkspaceRunGhqListStartFailed, target, stderr.text(), err)
		}
		// **「該当が無い」と「ghq が失敗した」を区別する。**該当が無いときの終了コードは
		// 1 である。それ以外の非 0 を「clone が無い」に丸めると、設定の誤りや ghq 自身の
		// 異常が「clone を作りに行け」という誤った案内になり、原因も残らない。
		if exitErr.ExitCode() != ghqNotFoundExitCode || strings.TrimSpace(stdout.String()) != "" {
			return "", i18n.Errorf(
				i18n.KeyWorkspaceRunGhqListExitFailed, target, exitErr.ExitCode(), stderr.text())
		}
		return "", nil
	}

	for line := range strings.SplitSeq(strings.TrimSpace(stdout.String()), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return filepath.Clean(trimmed), nil
		}
	}
	return "", nil
}

// gitLocalBranches はリポジトリの local branch 名の一覧を返す（3-9 の手順6b）。
//
// **`git branch` ではなく `git for-each-ref` を使う。**`git branch` の出力は
// チェックアウト中の branch に `*` や `+` の印を付け、worktree のパスを添えるため、
// 名前だけを取り出すのに文字列の削り取りが要る。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// 戻り値の1つ目: local branch 名の一覧（git が返した順）。
// 戻り値の2つ目: 実行に失敗した場合のエラー。
func gitLocalBranches(ctx context.Context, repoDir string) ([]string, error) {
	out, err := runGit(ctx, repoDir, "for-each-ref", "--format=%(refname:short)", "refs/heads")
	if err != nil {
		return nil, err
	}
	var names []string
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		name := strings.TrimSpace(scanner.Text())
		if name != "" {
			names = append(names, name)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, i18n.Errorf(i18n.KeyWorkspaceGitLocalBranchesOutputUnreadable, err)
	}
	return names, nil
}

// gitWorktreeBranches は、いずれかの worktree がチェックアウトしている branch 名の集合を返す
// （3-9 の手順6b の「対応する worktree も無く」の判定に使う）。
//
// `git worktree list --porcelain` の `branch refs/heads/<名前>` の行を読む。
// detached HEAD の worktree にはこの行が無いので、集合に入らない。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: リポジトリの作業ディレクトリ。
// 戻り値の1つ目: チェックアウト中の branch 名の集合。
// 戻り値の2つ目: 実行に失敗した場合のエラー。
func gitWorktreeBranches(ctx context.Context, repoDir string) (map[string]bool, error) {
	entries, err := gitWorktreeEntries(ctx, repoDir)
	if err != nil {
		return nil, err
	}
	branches := map[string]bool{}
	for _, entry := range entries {
		if entry.Branch != "" {
			branches[entry.Branch] = true
		}
	}
	return branches, nil
}

// GhqGetForHost は、接続先ホストから clone を取ってくる関数を返す
// （`ghq get --vcs git https://<ホスト>/<owner>/<repo>`。設計 3-22 / 3-86）。
//
// **これは書き込みを伴う唯一の ghq の呼び出しである。**呼ぶのは `continuo trust` の
// 本番実行だけで、`--dry-run` と巡回のループからは呼ばない（設計 3-22 / 3-33）。
// **巡回から呼ぶと、カンバンに載っただけのリポジトリを無断で clone することになる。**
//
// **`--vcs git` を付ける。**付けないと、ghq は github.com 以外のホストで
// `https://<ホスト>/<owner>/<repo>?go-get=1` を取りに行って VCS の判定から入る
// （ghq 1.10.1 で実測。2026-10-03）。GitHub Enterprise の実機でその判定が通るかを
// 確かめられないので、判定そのものを飛ばす。
//
// host: 接続先ホスト（`tracker.provider.host`）。空文字なら github.com。
// 戻り値: clone を取ってくる関数。その関数は、ghq を起動できなかった場合・非 0 で終わった場合・
// 名前が ghq へ渡せない形の場合にエラーを返す（標準エラー出力の内容を含める）。成功したら nil。
// **その関数へは、タイムアウトを含めた ctx を渡すこと。**
func GhqGetForHost(host string) func(ctx context.Context, owner, repo string) error {
	return func(ctx context.Context, owner, repo string) error {
		return runGhqGet(ctx, host, owner, repo)
	}
}

// runGhqGet は GhqGetForHost の実体である。
func runGhqGet(ctx context.Context, host, owner, repo string) error {
	target, err := GhqCloneURL(host, owner, repo)
	if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, ghqBinary, "get", "--vcs", "git", target)
	stderr := newCappedBuffer(gitStderrLimit)
	// **標準出力は捨てる。**ghq は進捗を出すが、continuo の画面に混ぜても読めない。
	cmd.Stdout = io.Discard
	cmd.Stderr = stderr
	cmd.WaitDelay = gitWaitDelay
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			return i18n.Errorf(
				i18n.KeyWorkspaceRunGhqGetStartFailed, target, stderr.text(), err)
		}
		return i18n.Errorf(
			i18n.KeyWorkspaceRunGhqGetExitFailed, target, exitErr.ExitCode(), stderr.text())
	}
	return nil
}
