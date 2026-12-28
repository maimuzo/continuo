package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/normalize"
)

// NativeRefDefaultBranch は、設定にもリンクにも分岐元が無いときに base として読む
// Issue.NativeRef のキーである（3-22 の段4）。
// **このキーも無ければ、その issue を失敗として扱う。base を推測しない。**
const NativeRefDefaultBranch = "default_branch"

// ErrUnregisteredWorktree は、目的のパスに実体はあるが git の登録が無いことを表す
// （3-22 の段3）。
//
// **乗っ取らずエラーにする。**continuo が作ったものではない可能性があり、
// 空ディレクトリは git が黙って乗っ取るためである。
var ErrUnregisteredWorktree = errors.New("目的のパスに実体があるのに git の worktree として登録されていません")

// ErrBranchInUseElsewhere は、目的の branch を**目的のパス以外の worktree** が既に
// チェックアウトしていることを表す（着手の段0。設計 3-16b）。
//
// **git は1つの branch を2つの worktree に出せない。**この状態で `git worktree add` を
// 叩くと `fatal: '<branch>' is already used by worktree at '<別のパス>'` で必ず落ちる。
// **目的のパスにはまだ何も無い**ので、ErrUnregisteredWorktree では拾えない。
var ErrBranchInUseElsewhere = errors.New("目的の branch を別の場所の worktree が使っています")

// ErrCloneNotFound は `ghq list -p -e <owner>/<repo>` で clone を引けなかったことを表す。
// **continuo は勝手に clone しない**（3-22）。その issue を飛ばして人間に知らせる。
var ErrCloneNotFound = errors.New("ghq に対象リポジトリの clone がありません")

// ErrRepoMismatch は worktree の `.git` が指すリポジトリが、置き場所のパスと ghq から
// 決まるリポジトリと食い違うことを表す（3-20 / 3-22 の検算）。
//
// **「調べられない」とは別である。**調べられないだけなら、branch には触らずに worktree の
// 実体を片付けてよい（issue #23）。**食い違っているのは書き換えの痕跡であり、
// 消す相手を取り違えている可能性がある。**そのときは1バイトも消さない。
var ErrRepoMismatch = errors.New("worktree の .git が指すリポジトリが検算に合いません")

// ErrBaseUnknown は base を決められなかったことを表す（3-22 の段4）。
// 設定にもリンクにも分岐元が無く、Issue.NativeRef["default_branch"] も無いか使えない名前の場合と、
// 分岐元を remote から取れなかった場合に返る（後者は ErrRetryable にも一致する）。
var ErrBaseUnknown = errors.New("worktree を切る base を決められません")

// ErrRetryable は「いまは失敗したが、待てば通るかもしれない」ことを表す（3-22d）。
//
// **この印が付いたエラーを受け取った側は、人間へ渡さずに次の巡回で試し直す。**
// orchestrator は着手の段3 でこれを見て、自分の `ErrStartupRetryable` へ翻訳する
// （[internal/orchestrator/dispatch.go](../orchestrator/dispatch.go) の startRun）。
// **翻訳しないと、回線が数十秒切れただけの issue が `failure_state` に置かれ、
// 人間がカンバンで戻すまで continuo は二度と拾わない**（`failure_state` は
// `tracker.active_states` に入っていない）。同じ形の事故が 2026-08-21 に起きている
// （dispatch.go の `ErrStartupRetryable` の説明）。
//
// **やり直しは無限ではない。**orchestrator の `abandonRun` が `agent.max_retries`
// （既定3回）まで指数バックオフで試し、使い切ったら `failure_state` へ落として
// 人間へ渡す。**だから「branch が本当に消えている」ような直らない失敗も、
// 数回のやり直しのあとで必ず人間に届く。**
//
// **errors.Is の比較対象なので、この値の identity を変えてはならない。**
//
// **文言は Error() が呼ばれるたびに資源から引く**（i18n.Sentinel）。
// errors.New に日本語で書くと、日本語の文言の件数を数える検査に引っかかる。
var ErrRetryable = i18n.Sentinel(i18n.KeyWorkspaceErrRetryable)

// retryableError は、元のエラーの文面を1文字も変えずに ErrRetryable の印だけを足す。
//
// **`fmt.Errorf("%w: %w", …)` で連ねない。**連ねると番兵の文言（「いまは失敗しましたが…」）が
// 人間向けの文面の頭に挟まり、**【確かめ方】【対処】を添えた案内が読みにくくなる。**
// Error() は包んだエラーのものをそのまま返し、`errors.Is` だけが2つとも見えるようにする。
type retryableError struct {
	// err は印を付ける元のエラーである。
	err error
}

// Error は包んだエラーの文面をそのまま返す。
func (e *retryableError) Error() string { return e.err.Error() }

// Unwrap は包んだエラーと ErrRetryable の両方を返す。
// **`errors.Is` は両方を辿るので、元の番兵（ErrBaseUnknown など）も見え続ける。**
func (e *retryableError) Unwrap() []error { return []error{e.err, ErrRetryable} }

// markRetryable は err に「待てば通るかもしれない」印を付ける。
//
// err: 印を付けるエラー。nil ならそのまま nil を返す。
// 戻り値: ErrRetryable にも一致するようになったエラー。
func markRetryable(err error) error {
	if err == nil {
		return nil
	}
	return &retryableError{err: err}
}

// ErrWorktreeDetached は worktree がどの branch にも載っていないことを表す
// （detached HEAD。issue #132）。
//
// **ErrUnregisteredWorktree では拾えない。**登録はされていて、branch に載っていないだけである。
// **文面を分けないと、人間は「worktree が期待と違う branch に載っています: … は "HEAD" を
// チェックアウトしています」という、原因を伝えない案内を読むことになる。**
// "HEAD" という名前の branch を探しに行く。
//
// **文言は Error() が呼ばれるたびに資源から引く**（i18n.Sentinel）。
// errors.New に日本語で書くと、日本語の文言の件数を数える検査に引っかかる。
var ErrWorktreeDetached = i18n.Sentinel(i18n.KeyWorkspaceErrWorktreeDetached)

// ErrWorktreeBranchMismatch は worktree が期待と違う branch に載っていることを表す
// （issue #142）。
//
// **ErrUnregisteredWorktree では拾えない。**登録はされていて、載っている branch が違うだけである。
// **文面を分けないと、人間は「登録されていません」を読んで、生きている worktree を消しにいく。**
//
// **detached HEAD（ErrWorktreeDetached）とも分ける。**3-68 の通知が
// 「飛ばした理由の種類」を鍵に含めるので、2つを同じ番兵にすると数え直しが効かない。
//
// **文言は Error() が呼ばれるたびに資源から引く**（i18n.Sentinel）。
// errors.New に日本語で書くと、日本語の文言の件数を数える検査に引っかかる。
var ErrWorktreeBranchMismatch = i18n.Sentinel(i18n.KeyWorkspaceErrWorktreeBranchMismatch)

// isDetachedHead は、その worktree が detached HEAD かどうかをリポジトリ側に答えさせる。
//
// **`git rev-parse --abbrev-ref HEAD` の戻り値を "HEAD" と文字列比較しない。**
// あちらは detached でも壊れた ref でも同じ答えを返しうるし、
// **同じ問いに対する答えが package の中で2通りになる。**
// `gitWorktreeHeadAt` が `worktree list --porcelain` の `detached` の行を読んで
// 正確に答えるので、それを使う（設計 3-9 の段4 と同じ見分け方）。
//
// **判定できないときは false を返す。**判定できないことを理由に着手を止めない
// （3-34b）。呼び出し元は今までどおり branch 名の食い違いとして扱う。
func (m *Manager) isDetachedHead(ctx context.Context, repoPath, worktreePath string) bool {
	_, detached, err := gitWorktreeHeadAt(ctx, repoPath, worktreePath)
	if err != nil {
		return false
	}
	return detached
}

// PrepareResult は worktree を用意した結果である。
type PrepareResult struct {
	// Path は worktree の絶対パスである（シンボリックリンク解決済み）。
	Path string
	// Branch はテンプレートの変数展開と正規化を通した branch 名である。
	Branch normalize.SafeName
	// Base は worktree を作ったときの base である。
	// **片付けの手順2b（upstream が無い側の判定）で使う**ので、呼び出し側が保持すること。
	Base normalize.SafeName
	// RepoPath は ghq で引いた clone の絶対パスである（branch の削除などに使う）。
	RepoPath string
	// Created は worktree を新しく作ったかどうかである。
	// **偽なら再利用である。**workspace_hooks.after_create は真のときだけ実行する（3-16 の段4）。
	Created bool
	// HerdrWorkspaceID は herdr が開いた workspace の ID である。
	// **worktree.remove がこの ID を要求する**（3-9）。身元ファイルへ必ず書くこと。
	// herdr.worktree.create_via_herdr が false のときは空文字になる。
	HerdrWorkspaceID string
	// HerdrRepoWorkspaceID は、**この呼び出しが開かせてしまったリポジトリの親 workspace の
	// ID** である（issue #19。Identity.HerdrRepoWorkspaceID を見よ）。
	// **`worktree.open` を呼ぶ前から親 workspace があった場合は空文字である**
	// （人間が開いたものなので閉じてはならない）。身元ファイルへ必ず書くこと。
	HerdrRepoWorkspaceID string
	// HerdrPaneID は worktree.open が作った workspace の中の pane の ID である。
	// **pane.split も tab.create も呼ばない**（4-5）。この pane をそのまま使う。
	HerdrPaneID string
	// AlreadyOpen は、その worktree が herdr で既に開かれていたかどうかである。
	AlreadyOpen bool
	// ExistingIdentity は再利用のときに読めた既存の身元ファイルである。
	// **無い・壊れている場合は nil**（新規として扱う。3-18）。
	// MergeForReuse にそのまま渡すことで takeover_count と created_at の扱いが決まる。
	ExistingIdentity *Identity
	// Warnings は識別子の正規化で情報が落ちた場合の警告である（3-7）。
	Warnings []normalize.Warning
}

// Prepare は issue のための worktree を用意する（3-22 の手順7段を、その順で実行する）。
//
//  1. git worktree prune
//  2. 目的のパスに worktree があり git にも登録されていて、**その worktree が
//     目的の branch をチェックアウトしていれば**再利用する
//  3. 実体はあるが登録が無ければエラーにする（乗っ取らない）
//  4. 無ければ作る（branch があればチェックアウト、無ければ base から作る）
//  5. 作成に失敗したらその場で孤児 branch を消す
//  6. 封じ込め検査を通す（3-20）
//  7. herdr の worktree.open を呼ぶ（create ではない）
//
// **封じ込め検査は作る前と作ったあとの2回行う**（3-20）。作る前はパスがまだ無いので
// 解決できず、作ったあとに EvalSymlinks で解決して比較し直す。
// **食い違ったら worktree を消さずに残してエラーを返す**（消してよい対象か判断できない）。
//
// **成功したら BeginRun を呼ぶ。**用意が済んだ時点から新しい run が始まるので、
// after_run の「1回だけ」の印をここで消す（3-18。再利用＝再び dispatch された）。
//
// ctx: 実行に適用するコンテキスト。
// issue: 対象の issue。
// 戻り値の1つ目: 用意した worktree の情報。
// 戻り値の2つ目: clone を引けない（ErrCloneNotFound）・base を決められない
// （ErrBaseUnknown）・**どの branch にも載っていない**（ErrWorktreeDetached）・
// **別の branch を出している**（ErrWorktreeBranchMismatch）・
// 登録の無い実体がある（ErrUnregisteredWorktree）・
// 封じ込め検査に落ちた・git や herdr の実行に失敗した場合のエラー。
func (m *Manager) Prepare(ctx context.Context, issue IssueRef) (*PrepareResult, error) {
	loc, warnings, err := Locate(m.resolvedRoot, m.cfg.Herdr.Worktree.BranchTemplate, issue)
	if err != nil {
		return nil, err
	}

	// 3-20 の段3: 作る前の封じ込め検査。パスはまだ無いので解決せずに比較する。
	if err := CheckContainment(m.resolvedRoot, loc.Path); err != nil {
		return nil, err
	}

	repoPath, err := m.ghqList(ctx, issue.Owner, issue.Repo)
	if err != nil {
		return nil, err
	}
	if repoPath == "" {
		// **コマンドは実値で組み立てる。**`<owner>/<repo>` のまま出すと、
		// 人間がコピーしても叩けない（設計 3-34b）。
		return nil, i18n.Errorf(
			i18n.KeyWorkspacePrepareCloneNotFound,
			ErrCloneNotFound,
			GhqListTarget(m.cfg.Tracker.Provider.Host, issue.Owner, issue.Repo),
			issue.Owner, issue.Repo)
	}

	// 段1: 「登録は残っているが実体が消えている」を先に解消する。
	if err := gitWorktreePrune(ctx, repoPath); err != nil {
		return nil, err
	}

	result := &PrepareResult{
		Path:     loc.Path,
		Branch:   loc.Branch,
		RepoPath: repoPath,
		Warnings: warnings,
	}

	registered, err := m.isRegisteredWorktree(ctx, repoPath, loc.Path)
	if err != nil {
		return nil, err
	}
	_, statErr := os.Stat(loc.Path)
	exists := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return nil, i18n.Errorf(i18n.KeyWorkspacePrepareStatFailed, loc.Path, statErr)
	}

	switch {
	case exists && registered:
		// 段2: 再利用する。
		//
		// **再利用する前に、その worktree が本当に目的の branch を出しているかを
		// git に答えさせる。**人間が同じ worktree で別の branch へ切り替えていた場合、
		// そのまま再利用するとエージェントが意図しない branch の上で作業し、
		// 食い違いに気づくのは片付けのとき（成果が別 branch に積まれたあと）になる。
		head, err := gitCurrentBranch(ctx, loc.Path)
		if err != nil {
			return nil, err
		}
		if head != loc.Branch.String() && m.isDetachedHead(ctx, repoPath, loc.Path) {
			// **detached HEAD は、別の branch にいるのとは原因も直し方も違う**（issue #132）。
			// 文面を分けないと、人間が "HEAD" という名前の branch を探しに行く。
			return nil, i18n.Errorf(
				i18n.KeyWorkspacePrepareDetachedHead,
				ErrWorktreeDetached, loc.Path, loc.Path,
				loc.Path, loc.Branch.String(), loc.Path, loc.Branch.String())
		}
		if head != loc.Branch.String() {
			// 段3 と同じ判断である。**乗っ取らない。**
			//
			// **「登録されていません」と名乗ってはならない**（issue #142）。
			// 登録されていることを確かめた直後であり、読んだ人間は
			// docs/FAQ.md の別の症状（ディレクトリだけが残っている）へ行き、
			// 生きている worktree を消しにいく。
			return nil, i18n.Errorf(
				i18n.KeyWorkspacePrepareBranchMismatch,
				ErrWorktreeBranchMismatch, loc.Path, head, loc.Branch.String(),
				loc.Path, loc.Path, loc.Branch.String(), loc.Path, loc.Branch.String())
		}
		// 既存の身元ファイルを先に読む（3-18）。
		result.Created = false
		if identity, err := m.ReadIdentity(loc.Path); err != nil {
			// 無い・壊れているときは新規として扱う（3-18）。**消さない。**
			m.logger.Info("既存の身元ファイルを使えないので新規として扱います",
				"worktree", loc.Path, "error", err)
		} else {
			result.ExistingIdentity = identity
		}
	case exists && !registered:
		// 段3: 乗っ取らない。
		return nil, i18n.Errorf(
			i18n.KeyWorkspacePrepareUnregisteredWorktree,
			ErrUnregisteredWorktree, loc.Path, loc.Path, loc.Path)
	default:
		// 段4・段5。
		//
		// **branch が在るかを、base を取りに行く前に見る。**在れば分岐元からは切らないので、最新を取らない。
		// 中身が空の壊れた ref は「無い」と出るので、取ってから、始末したあとに切り直す（gitWorktreeAdd の段5b）。
		// 確かめが一時的に失敗したときも取る。取らずに進むと、次の確かめで「無い」と出て手元の古い分岐元から始まる。
		branchExists, existsErr := gitBranchExists(ctx, repoPath, loc.Branch)
		base, err := m.resolveBaseFetched(ctx, repoPath, issue, existsErr != nil || !branchExists)
		if err != nil {
			return nil, err
		}
		result.Base = base.name
		if err := os.MkdirAll(filepath.Dir(loc.Path), rootDirPerm); err != nil {
			return nil, i18n.Errorf(i18n.KeyWorkspacePrepareParentDirCreateFailed, filepath.Dir(loc.Path), err)
		}
		// **branch を新しく作る道だけ、worktree を作る前に控える。**作ったあとに控えると、その間で落ちたとき、
		// この continuo が作った branch が控えに無いまま残り、孤児の掃除にも `continuo abandon` にも消されない。
		// **既に在る branch（別の continuo が作った・前の担当が push した branch を引き継ぐ）は、作れてから控える**
		// （issue #369 実装レビュー2周目）。先に控えて add が失敗すると、他人の branch が控えに入り、孤児の掃除で消えうる。
		// 在るかを確かめられないときも、在るものとして扱う（他人の branch を控えに入れない側）。
		//
		// **控える直前にもう一度見る。**上で見てからここまでに fetch が挟まり、そのあいだに別の continuo が
		// 同じ名前の branch を作ることがある（issue #376）。
		branchIsNew := existsErr == nil && !branchExists
		if branchIsNew {
			appeared, err := gitBranchExists(ctx, repoPath, loc.Branch)
			branchIsNew = err == nil && !appeared
		}
		if branchIsNew {
			m.recordPreparedBranch(repoPath, loc.Branch.String())
		}
		if err := gitWorktreeAdd(ctx, repoPath, loc.Path, loc.Branch, base.startPoint(), m.brokenRefPolicy()); err != nil {
			// **この呼び出しで新しく作るはずだった branch が実在しなければ、控えから外す**（作れなかった）。
			// 作られて残っている（孤児を消せなかった）なら、自分が作った branch なので控えたままにする。
			if branchIsNew {
				if still, xerr := gitBranchExists(ctx, repoPath, loc.Branch); xerr == nil && !still {
					if ferr := m.ForgetBranch(repoPath, loc.Branch.String()); ferr != nil {
						m.logger.Warn("作れなかった branch を控え（branches.json）から外せませんでした",
							"repo", repoPath, "branch", loc.Branch.String(), "error", ferr)
					}
				}
			}
			return nil, err
		}
		result.Created = true
		if !branchIsNew {
			m.recordPreparedBranch(repoPath, loc.Branch.String())
		}
	}

	if !result.Created {
		// 再利用でも足す（前の版で作った worktree や、引き継いで checkout した branch も、ここで控えに入る）。
		m.recordPreparedBranch(repoPath, loc.Branch.String())
	}

	if result.Base == "" {
		// 再利用の経路でも、片付けの手順2b が base を要る（3-9）。
		// ここで決められない場合（default_branch が無い等）は空のままにし、
		// 片付け側が「判定できないので消さない」と扱う。
		//
		// **リンクされた branch を base にする経路（3-22d）は、ここでも fetch を通す。**
		// 通さないと、手元に無い `origin/<名前>` が身元ファイルの base に書かれ、
		// 片付けの段3（`git diff --quiet <base>...HEAD`）がそれを解決できず、
		// **判定できないまま見送り続ける。**
		// **一度取れば `refs/remotes/origin/<名前>` が手元に残るので、通信は増えない。**
		// `new_branch_from` と既定 branch は、ここでは名前を決めるだけで取りに行かない（issue #376）。
		if base, err := m.resolveBaseFetched(ctx, repoPath, issue, false); err == nil {
			result.Base = base.name
		} else {
			m.logger.Warn("既存の worktree の base を決められませんでした（片付けは見送りになります）",
				"identifier", issue.Identifier, "worktree", loc.Path, "error", err)
		}
	}

	// 3-20 の段4: 作ったあとにもう一度解決して比較する。
	resolvedPath, err := CheckContainmentResolved(m.resolvedRoot, loc.Path)
	if err != nil {
		// **worktree を消さずに残す。**置き場所の外側に実体があるので、
		// continuo が消してよい対象か判断できない（3-20）。
		return nil, err
	}
	result.Path = resolvedPath

	// 段7: herdr に開かせる。**create ではない**（実体は段4 で git が作り終えている）。
	if m.cfg.Herdr.Worktree.CreateViaHerdr {
		if m.herdr == nil {
			return nil, fmt.Errorf(
				"herdr.worktree.create_via_herdr が真ですが herdr のクライアントが設定されていません")
		}
		// **段7 の一続きは1つの仕事として loop に通す**（issue #284。serial.go）。
		// statusline取得の workspace がこの clone で開いている間は、閉じるまで後に回る。
		// 開いている間に `worktree.open` をすると、その workspace が issue の親にされる。
		// **一続きの途中に別の開け閉めが割り込まないよう、一覧を見るところから label を
		// 書き直すところまでをまとめる。**
		// **別のプロセス（同じ機械の別の continuo）の statusline取得とも順番を決める**（issue #369。clonelock.go）。
		// clone のロックは loop に積む前に、この goroutine で取る。
		if err := m.runOpen(ctx, repoPath, func(ctx context.Context) error {
			return m.openWorktreeInHerdr(ctx, issue, repoPath, resolvedPath, result)
		}); err != nil {
			return nil, err
		}
	}

	// **ここから先は新しい run である**（3-18）。after_run の「1回だけ」の印を消す。
	// 消さないと、再利用した worktree の2回目の run で after_run が実行されない。
	m.BeginRun(resolvedPath)

	return result, nil
}

// openWorktreeInHerdr は着手の段7 の一続き（親 workspace の有無を見る → worktree.open →
// 親の ID を控える → label を書き直す）を行う。**loop の仕事の中で呼ぶ**（serial.go）。
//
// ctx: 仕事の ctx。
// issue: 着手する issue。
// repoPath: リポジトリ本体の作業ディレクトリ（worktree.open の cwd）。
// resolvedPath: 開く worktree の絶対パス。
// result: 開いた workspace の ID などを書き込む先。
// 戻り値: 開けなかった理由・別のパスを開いた誤り。
func (m *Manager) openWorktreeInHerdr(
	ctx context.Context, issue IssueRef, repoPath, resolvedPath string, result *PrepareResult,
) error {
	focus := false
	// **開く前に、リポジトリの親 workspace が既にあるかを見ておく**（issue #19）。
	// 無かったのに開いたあとにあれば、それは**この呼び出しが開かせたもの**であり、
	// 片付けで閉じる責任が continuo にある。**先にあったなら人間のものなので触らない。**
	repoWorkspaceExisted := m.repoWorkspaceOpen(ctx, repoPath)
	// **`path` と `branch` は片方だけ渡す。**両方渡すと herdr が
	// `invalid_request: exactly one of path or branch is required` で弾く（実測: 2026-08-20）。
	// **worktree は直前に git で作ってあるので、パスで開く。**
	//
	// **`cwd` はリポジトリ本体を渡す。外せない。**worktree のパスを渡すと herdr は
	// `linked_worktree_source: New and open worktree actions start from the repo parent workspace.`
	// で断り、`cwd` を省いても断る（**返るコードは版で変わる。**herdr 0.8.x は
	// `worktree_not_found: worktree path not found`（実測: 2026-08-25）、
	// herdr 0.9.1 は同じ `linked_worktree_source`（実測: 2026-09-29）。test/live）。
	// **リポジトリの親 workspace は herdr の必須の親である。**
	//
	// **label は `owner/repo/issues/N` の形である**（設計 3-3）。
	// 組み立ては herdr.IssueLabel に寄せてある（orchestrator 側と形がずれないため）。
	label := herdr.IssueLabel(issue.Owner, issue.Repo, issue.Number)
	opened, err := m.herdr.WorktreeOpen(ctx, herdr.WorktreeOpenParams{
		Path:  resolvedPath,
		Cwd:   repoPath,
		Focus: &focus,
		Label: label,
	})
	if err != nil {
		return i18n.Errorf(i18n.KeyWorkspacePrepareWorktreeOpenFailed, resolvedPath, err)
	}
	result.HerdrWorkspaceID = opened.Workspace.WorkspaceID
	if !repoWorkspaceExisted {
		result.HerdrRepoWorkspaceID = m.repoWorkspaceID(ctx, repoPath)
	}
	result.HerdrPaneID = opened.RootPane.PaneID
	result.AlreadyOpen = opened.AlreadyOpen
	// **herdr が開いたものが、いま作った worktree と同じかを必ず確かめる。**
	//
	// **実運用で、clone のほうを開いた workspace が返ってきた**（2026-08-21、設計 6-2）。
	// そうなると pane の cwd が clone を指し、そこで Claude Code が起動する。
	// 気づかないまま進むと、**別の issue の作業を同じ場所で始めることになる。**
	if opened.Worktree.Path != "" && !samePath(opened.Worktree.Path, resolvedPath) {
		return i18n.Errorf(i18n.KeyWorkspacePrepareWorktreePathMismatch,
			resolvedPath, opened.Worktree.Path, opened.Workspace.WorkspaceID)
	}
	// **label は worktree.open では上書きされない。**既に開かれていた workspace
	// （already_open）には作成時の label が残るので、開き直すたびに書き直す。
	// **IssueLabel が空文字を返したら呼ばない**（draft issue で壊れた label を書かない）。
	if label != "" {
		if _, err := m.herdr.WorkspaceRename(ctx, herdr.WorkspaceRenameParams{
			WorkspaceID: opened.Workspace.WorkspaceID,
			Label:       label,
		}); err != nil {
			// **致命にしない。**label は人間が herdr の画面で見分けるためのもので
			// あり、復元の照合は pane の cwd で行う（設計 3-3）。
			m.logger.Warn("herdr workspace の label を書き直せませんでした",
				"workspace_id", opened.Workspace.WorkspaceID, "label", label, "error", err)
		}
	}
	return nil
}

// isRegisteredWorktree は path が git の worktree として登録されているかを返す。
//
// **シンボリックリンクを解決してから比較する。**git は実体に解決したパスを返すので、
// 素朴な文字列比較では一致しない（3-22）。
//
// ctx: 実行に適用するコンテキスト。
// repoPath: リポジトリの作業ディレクトリ。
// path: 検査する worktree のパス。
// 戻り値の1つ目: 登録されていれば true。
// 戻り値の2つ目: `git worktree list` の実行に失敗した場合のエラー。
func (m *Manager) isRegisteredWorktree(ctx context.Context, repoPath, path string) (bool, error) {
	registered, err := gitWorktreePaths(ctx, repoPath)
	if err != nil {
		return false, err
	}
	candidates := map[string]bool{filepath.Clean(path): true}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		candidates[filepath.Clean(resolved)] = true
	}
	for _, entry := range registered {
		if candidates[entry] {
			return true, nil
		}
		if resolved, err := filepath.EvalSymlinks(entry); err == nil && candidates[filepath.Clean(resolved)] {
			return true, nil
		}
	}
	return false, nil
}

// baseChoice は、worktree を切る base を決めた結果である。
type baseChoice struct {
	// name は base の名前である。run と身元ファイルが持ち、片付けの比較に使う。
	name normalize.SafeName
	// fetch は、branch を新しく切る前に最新を取る branch の生の名前である（`origin/` は付けない）。
	// **空なら最新を取らない**（`herdr.worktree.base` と、リンクされた branch）。
	fetch string
	// linked は、リンクされた branch を採ったなら true である。
	linked bool
}

// startPoint は、branch を新しく切るときに `git worktree add` へ渡す起点を返す。
//
// 戻り値: 起点。最新を取った branch なら `refs/remotes/origin/<名前>`、それ以外は base の名前のまま。
func (b baseChoice) startPoint() worktreeStart {
	if b.fetch == "" {
		return worktreeStart{ref: b.name.String()}
	}
	// **`origin/<名前>` ではなく全部書く。**手元に `origin/main` という名前の branch か tag があると、
	// 短い名前では git がどちらか決められずに落ちる（実測: 2026-12-28、git 2.54.0）。
	return worktreeStart{ref: "refs/remotes/" + b.name.String(), noTrack: true}
}

// resolveBase は worktree を切る base を決める（3-22 の段4、3-22d、issue #376）。
//
// **上から順に、決まった時点で止まる。**
//
//  1. 設定の `herdr.worktree.base`。**`trust.repositories` の行に `new_branch_from` があるリポジトリでは見ない**
//  2. issue にリンクされた branch（`origin/<名前>`。IssueRef.LinkedBranch）
//  3. 行の `new_branch_from`（`origin/<名前>`）
//  4. Issue.NativeRef["default_branch"]（issue のリポジトリの既定 branch。`origin/<名前>`）
//
// **行の指定が1を退けるのは、行はそのリポジトリだけの指定で、`base` はカンバン全体の指定だからである。**
// 逆にすると、`base` を書いている人が `new_branch_from` を足しても何も起きない。
//
// **どれも無ければ ErrBaseUnknown を返す。base を推測しない。**
//
// **3と4 は remote の追跡 ref を指す。**手元の既定 branch は人間が pull しない限り進まないので、
// そこから切ると、何週間も前の commit から作業が始まる。最新を取るのは呼び出し側である。
//
// **2 のリンクは、正規化で名前が1文字でも変わるなら捨てて次へ倒す。**
// fetch に失敗したとき（ErrBaseUnknown と ErrRetryable で着手ごとやり直させる）とは
// 扱いを変えている。**分けている理由は「やり直しで直るか」が逆だからである。**
// fetch の失敗は回線や権限が戻れば次の巡回で通るので、やり直す価値がある。
// **正規化で変わる名前は、人間が GitHub 側で branch を rename しない限り永久に変わらない。**
// 毎回の巡回で同じ issue を失敗させ続けても、やり直しで直る見込みが1つも無い。
// **代わりに WARN で branch の生の名前と正規化後の名前を並べて出す**（下の logger.Warn）。
// 症状（リンクした branch から始まらない）と対処は
// [docs/FAQ.md](../../docs/FAQ.md) に載せてある。
// **4 の既定 branch は、同じ理由で使えなくても倒す先が無いので、名前を示して落とす。**
// 3 は起動時の検査（internal/config の validateTrustRepositories）が先に断っている。
//
// **`origin/` を付ける理由。**name は片付けの `git diff --quiet <base>...HEAD`
// （git.go の gitNoDiffFromBase）へも渡る。**手元に無い名前は解決できない。**
//
// issue: 対象の issue。
// 戻り値の1つ目: 決めた base。
// 戻り値の2つ目: base を決められない場合の ErrBaseUnknown。
func (m *Manager) resolveBase(issue IssueRef) (baseChoice, error) {
	newBranchFrom := m.cfg.Trust.NewBranchFrom(issue.Owner, issue.Repo)
	if configured := m.cfg.Herdr.Worktree.Base; newBranchFrom == "" && configured != nil && *configured != "" {
		name, warnings := normalize.Normalize(*configured)
		m.logWarnings(warnings)
		return baseChoice{name: name}, nil
	}
	if issue.LinkedBranch != "" {
		// normalize はスラッシュを通すので、`origin/work/issue-42` はそのまま残る。
		want := remoteTrackingPrefix + issue.LinkedBranch
		name, warnings := normalize.Normalize(want)
		m.logWarnings(warnings)
		// **正規化で1文字でも変わったら、そのリンクを使わない。**
		// fetch が作るのは `refs/remotes/origin/<生の名前>` なので、**別の名前を base に
		// 据えると、取ってきたばかりの ref を解決できずに `git worktree add` が落ちる。**
		// git は refname に非 ASCII を許すが、normalize は許可した文字以外を "_" へ潰す。
		if name.String() == want {
			return baseChoice{name: name, linked: true}, nil
		}
		m.logger.Warn("リンクされた branch の名前が正規化で変わるので base に使いません",
			"identifier", issue.Identifier, "linked_branch", issue.LinkedBranch,
			"normalized", name.String())
	}
	branch := newBranchFrom
	if branch == "" {
		raw, ok := issue.NativeRef[NativeRefDefaultBranch]
		if !ok {
			return baseChoice{}, i18n.Errorf(
				i18n.KeyWorkspaceResolveBaseDefaultBranchMissing,
				ErrBaseUnknown, issue.Identifier, issue.Owner, issue.Repo)
		}
		s, ok := raw.(string)
		if !ok || s == "" {
			return baseChoice{}, i18n.Errorf(
				i18n.KeyWorkspaceResolveBaseDefaultBranchNotString,
				ErrBaseUnknown, NativeRefDefaultBranch, issue.Identifier, raw)
		}
		branch = s
	}
	want := remoteTrackingPrefix + branch
	name, warnings := normalize.Normalize(want)
	if name.String() != want {
		m.logWarnings(warnings)
		return baseChoice{}, i18n.Errorf(
			i18n.KeyWorkspaceResolveBaseUnsupportedName,
			ErrBaseUnknown, branch, issue.Identifier, issue.Owner, issue.Repo)
	}
	return baseChoice{name: name, fetch: branch}, nil
}

// resolveBaseFetched は resolveBase で base を決め、要る branch を remote から取る（3-22d、issue #376）。
//
//   - リンクされた branch: 手元に無ければ1本だけ取る（newBranch に関わらない）
//   - `new_branch_from` と既定 branch: **branch を新しく切るときだけ、毎回最新を取る**
//
// **既に在る worktree か branch の続きでは、最新を取らない。**分岐元からは切らないので要らず、
// 必須にすると、回線が切れているだけで作業の続きに入れなくなる。
//
// ctx: 実行に適用するコンテキスト。
// repoPath: clone の作業ディレクトリ。
// issue: 対象の issue。
// newBranch: branch を新しく切るなら true。
// 戻り値の1つ目: 決めた base。
// 戻り値の2つ目: base を決められない（ErrBaseUnknown）・fetch に失敗した場合のエラー。
func (m *Manager) resolveBaseFetched(
	ctx context.Context, repoPath string, issue IssueRef, newBranch bool,
) (baseChoice, error) {
	base, err := m.resolveBase(issue)
	if err != nil {
		return baseChoice{}, err
	}
	switch {
	case base.linked:
		err = gitEnsureRemoteBranch(ctx, repoPath, issue.LinkedBranch, m.logger)
	case base.fetch != "" && newBranch:
		err = gitFetchStartBranch(ctx, repoPath, base.fetch, m.logger)
	}
	if err != nil {
		return baseChoice{}, err
	}
	return base, nil
}

// logWarnings は識別子の正規化で情報が落ちた警告をログへ出す（3-7）。
// naming.warn_on_information_loss が偽なら何もしない。
//
// warnings: 出力する警告。
func (m *Manager) logWarnings(warnings []normalize.Warning) {
	if !m.cfg.Naming.WarnOnInformationLoss {
		return
	}
	for _, w := range warnings {
		m.logger.Warn(w.Message, "original", w.Original, "result", w.Result.String())
	}
}

// CheckWorktreeUsable は「その issue に着手したら段2 と段3 で必ず落ちるか」を、
// **1バイトも書かずに**判定する（3-22 の段2・段3 と同じ判断を、着手の段0 で行う）。
//
// **なぜ Prepare と同じ判断を2箇所に持つのか。**Prepare（着手の段3）は、
// カンバンの Status を running_state へ書いたあと（段2）に走る。目的のパスに
// 実体があるのに git の worktree として登録されていない場合、着手は必ず失敗するのに
// **その前に Status だけが書き換わる。**`In Progress` は active_states なので
// 次の巡回でまた候補に上がり、`In Progress` と `Blocked` の往復が永久に続く。
// **この判定を段0（preflight）へ置くことで、失敗が確定している issue は
// Status を1バイトも動かさずに飛ばせる。**Prepare 側の検査は保険として残す。
//
// **読み取りだけを行う。**`git worktree prune` も `git worktree add` も呼ばない。
// prune は「登録が残っているのに実体が消えている」を解消するものであり、
// ここで見る「実体があるのに登録が無い」には効かない。
//
// **判定できない事情では落とさない。**clone を引けない・git を実行できないといった
// 事情は、**段3 に任せて `failure_state` と issue のコメントで人間へ渡す**（3-34b）。
// ここで落とすと、その issue は候補に残ったままログにしか出ず、人間へ届かない。
// **この関数がエラーを返すのは「何度やっても必ず失敗する」と言い切れる形だけである。**
//
// **見るのは4つである。**
//
//	目的のパスに実体があるのに git の登録が無い          → ErrUnregisteredWorktree
//	目的のパスの worktree が別の branch を出している    → ErrWorktreeBranchMismatch
//	目的のパスの worktree がどの branch にも載っていない  → ErrWorktreeDetached
//	目的の branch を目的のパス以外の worktree が使っている → ErrBranchInUseElsewhere
//
// **4つ目は目的のパスに何も無くても起きる**（実機で1件通して見つかった。設計 3-16b）。
//
// ctx: 実行に適用するコンテキスト。
// issue: 検査する issue。
// 戻り値: 上のいずれかに当たった場合の ErrUnregisteredWorktree・ErrWorktreeBranchMismatch・
// ErrWorktreeDetached・ErrBranchInUseElsewhere のいずれか。
// 置き場所を決められない場合と封じ込め検査に落ちた場合は
// そのエラー。**それ以外はすべて nil を返す**（まだ何も無い、正しく再利用できる、
// 判定できない、のいずれか）。
func (m *Manager) CheckWorktreeUsable(ctx context.Context, issue IssueRef) error {
	loc, _, err := Locate(m.resolvedRoot, m.cfg.Herdr.Worktree.BranchTemplate, issue)
	if err != nil {
		return err
	}
	if err := CheckContainment(m.resolvedRoot, loc.Path); err != nil {
		return err
	}

	// **clone の場所は短い間だけ覚える**（clonePath）。判定のたびに ghq のプロセスを
	// 起こすと、カンバンの件数ぶん外部プロセスが立つ。
	repoPath, err := m.clonePath(ctx, issue.Owner, issue.Repo)
	if err != nil || repoPath == "" {
		m.logger.Debug("着手できるかを段0 で判定できませんでした（段3 に任せます）",
			"identifier", issue.Identifier, "worktree", loc.Path, "error", err)
		return nil
	}

	// **目的のパスに何も無くても落ちる経路がある。**branch を別の場所の worktree が
	// 使っていると、段4 の `git worktree add` が必ず失敗する。**os.Stat より前に見る。**
	if err := m.checkBranchFree(ctx, repoPath, loc, issue); err != nil {
		return err
	}

	if _, statErr := os.Stat(loc.Path); statErr != nil {
		// まだ何も無い（あるいは見に行けない）。段4 が作るので、ここでは何も言わない。
		return nil
	}

	registered, err := m.isRegisteredWorktree(ctx, repoPath, loc.Path)
	if err != nil {
		m.logger.Debug("worktree の登録を段0 で確かめられませんでした（段3 に任せます）",
			"identifier", issue.Identifier, "worktree", loc.Path, "error", err)
		return nil
	}
	if !registered {
		// 3-22 の段3 と同じ判断である。**乗っ取らない。**
		return i18n.Errorf(
			i18n.KeyWorkspacePrepareUnregisteredWorktree,
			ErrUnregisteredWorktree, loc.Path, loc.Path, loc.Path)
	}

	// 3-22 の段2 と同じ判断である。**人間が別の branch へ切り替えていたら再利用しない。**
	head, err := gitCurrentBranch(ctx, loc.Path)
	if err != nil {
		m.logger.Debug("worktree の branch を段0 で確かめられませんでした（段3 に任せます）",
			"identifier", issue.Identifier, "worktree", loc.Path, "error", err)
		return nil
	}
	if head != loc.Branch.String() && m.isDetachedHead(ctx, repoPath, loc.Path) {
		// 段2 と同じ判断である（issue #132）。
		return i18n.Errorf(
			i18n.KeyWorkspacePrepareDetachedHead,
			ErrWorktreeDetached, loc.Path, loc.Path,
			loc.Path, loc.Branch.String(), loc.Path, loc.Branch.String())
	}
	if head != loc.Branch.String() {
		// 3-22 の段2 と同じ判断である（issue #142）。**専用の番兵で断る。**
		return i18n.Errorf(
			i18n.KeyWorkspacePrepareBranchMismatch,
			ErrWorktreeBranchMismatch, loc.Path, head, loc.Branch.String(),
			loc.Path, loc.Path, loc.Branch.String(), loc.Path, loc.Branch.String())
	}
	return nil
}

// checkBranchFree は、目的の branch を**目的のパス以外の worktree** が使っていないかを
// 見る（着手の段0。設計 3-16b）。
//
// **なぜ要るか。**git は1つの branch を2つの worktree に出せない。目的のパスに何も
// 無くても、その branch を別の場所の worktree が出していれば、段4 の
// `git worktree add <目的のパス> <branch>` は
// `fatal: '<branch>' is already used by worktree at '<別のパス>'` で必ず落ちる。
// **目的のパスしか見ない検査（ErrUnregisteredWorktree）ではこの経路を拾えない。**
//
// **目的のパス自身が出している場合は問題ない**（3-22 の段2 の再利用の経路）。除外する。
//
// **読み取りだけを行う。**`git worktree list --porcelain` を読むだけで、
// `prune` も `add` も呼ばない。
//
// **判定できない事情では落とさない。**git を実行できない等は段3 に任せて、
// `failure_state` と issue のコメントで人間へ渡す（3-34b）。
//
// ctx: 実行に適用するコンテキスト。
// repoPath: リポジトリの作業ディレクトリ。
// loc: 目的の置き場所（パスと branch）。
// issue: 検査する issue（対処の案内に URL を載せる）。
// 戻り値: 目的のパス以外の worktree がその branch を使っている場合の
// ErrBranchInUseElsewhere。それ以外は nil。
func (m *Manager) checkBranchFree(
	ctx context.Context, repoPath string, loc *Location, issue IssueRef,
) error {
	entries, err := gitWorktreeEntries(ctx, repoPath)
	if err != nil {
		m.logger.Debug("branch の使われ方を段0 で確かめられませんでした（段3 に任せます）",
			"identifier", issue.Identifier, "worktree", loc.Path, "error", err)
		return nil
	}
	for _, entry := range entries {
		if entry.Branch != loc.Branch.String() {
			continue
		}
		if samePath(entry.Path, loc.Path) {
			// 目的のパス自身である。**再利用の経路なので問題ない。**
			continue
		}
		return i18n.Errorf(
			i18n.KeyWorkspacePrepareBranchInUseElsewhere,
			ErrBranchInUseElsewhere, loc.Branch.String(), entry.Path,
			repoPath, IssueURLForHuman(issue), entry.Path)
	}
	return nil
}

// IssueURLForHuman は、人間が `continuo abandon` に貼れる issue の URL を返す。
//
// **IssueRef.URL は空のことがある**（トラッカーが URL を持たない場合）。
// そのときは置き場所と同じ規則（`<scheme>://<ホスト>/<owner>/<repo>/issues/<番号>`）で
// 組み立てる。**ホストは HostFromIssueURL が決める**（空なら DefaultHost）。
//
// issue: 対象の issue。
// 戻り値: issue の URL。
func IssueURLForHuman(issue IssueRef) string {
	if issue.URL != "" {
		return issue.URL
	}
	return fmt.Sprintf("https://%s/%s/%s/issues/%d",
		HostFromIssueURL(issue.URL), issue.Owner, issue.Repo, issue.Number)
}

// recordPreparedBranch は、着手で使う branch をこの continuo の branch として控える（issue #369。branches.go）。
//
// 孤児の掃除と `continuo abandon` の branch だけの片付けは、控えに在るものだけを消す。
// **控えられなくても着手は止めない。**控えに無い branch は消されないだけである。
func (m *Manager) recordPreparedBranch(repoPath, branch string) {
	if err := m.RecordBranch(repoPath, branch); err != nil {
		m.logger.Warn("branch を控え（branches.json）に足せませんでした（この branch は孤児の掃除で消されません）",
			"repo", repoPath, "branch", branch, "error", err)
	}
}
