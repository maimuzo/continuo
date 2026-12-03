package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/maimuzo/continuo/internal/i18n"
)

// clone の git の共通ディレクトリに置くロックファイルで、herdr の workspace の開け閉めの順番を
// プロセスをまたいで決める（issue #369。設計 3-4d）。
//
// **なぜ要るか。**serial.go の押さえ（loop の key）は1つのプロセスの中でしか効かない。
// 同じ機械の2つの continuo は ghq の clone を共有するので、片方の statusline取得の workspace が
// その clone で開いている間に、もう片方が `worktree.open` を叩くと、その workspace が issue の親にされる（issue #284）。
//
// **取り方は4つである。**
//
//	statusline取得       `workspace.create` の前に待たずに取る（LOCK_EX|LOCK_NB）。取れなければその回は見送る。
//	                     取れたら workspace を閉じる（CloseStatuslineWorkspace）まで持つ
//	`worktree.open` の前 loop の外の呼び出し側の goroutine で、待たずに取るのを短い間隔で試し直す。
//	                     ctx が切れたら諦める。開き終えたらすぐ放す
//	巡回の中の片付け     待たずに1度だけ取る。取れなければ ErrCloneBusy（後の巡回へ回す）
//	リポジトリの親 workspace を閉じる（repoworkspace.go の closeRepoWorkspace）
//	                     待たずに1度だけ取る。取れなければ閉じずに見送る（親 workspace は残る）
//
// **待ちの LOCK_EX は使わない。**flock(2) の待ちは ctx を見ないので、諦めたあとにロックを取ったまま漏れる。
//
// **同じプロセスの中でも、`worktree.open` の前には毎回取る。**プロセスの中の押さえが外れた直後に、
// 別のプロセスの statusline取得がロックを取ると、押さえだけを見て積んだ `worktree.open` がロック無しで走るためである。
// flock は開いたファイルごとに掛かるので、同じプロセスの別の fd からの取り直しは待つだけで、行き詰まらない。

// CloneLockFileName は clone の git の共通ディレクトリに置くロックファイルの名前である。
const CloneLockFileName = "continuo-workspace.lock"

// cloneLockRetryInterval は `worktree.open` の前にロックを取り直す間隔である。
//
// statusline取得の workspace は最長で数分開いている（既定の全体の上限は5分）ので、細かく刻む意味は無い。
// 短すぎると git の共通ディレクトリのファイルを開き直す回数が増えるだけである。
const cloneLockRetryInterval = 200 * time.Millisecond

// errCloneLocked は、別の continuo（か同じプロセスの別の仕事）がロックを持っていることを表す。
var errCloneLocked = errors.New("clone lock is held")

// ErrStatuslineCloneBusy は、statusline取得の clone で、別の continuo か同じ continuo の着手・片付けが
// herdr の workspace を開け閉めしているので、その回の statusline取得を見送ったことを表す（issue #369）。
//
// **workspace は作っていない。**閉じ残しの一覧へ足すものも無い。呼び出し側は次の回にやり直す。
var ErrStatuslineCloneBusy = i18n.Sentinel(i18n.KeyWorkspaceErrStatuslineCloneBusy)

// cloneLock は取ったロック1つである。
type cloneLock struct {
	file *os.File
	path string
}

// release はロックを放して fd を閉じる。nil でも呼べる。**ロックファイルは消さない**（internal/lock の Release と同じ理由）。
func (l *cloneLock) release() {
	if l == nil || l.file == nil {
		return
	}
	_ = syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	_ = l.file.Close()
	l.file = nil
}

// tryCloneLockAt は path のロックファイルを開き、待たずに排他ロックを取る。
//
// **一時ファイルを経ない**（CLAUDE.md の「一時ファイルへ書いてから差し替える」の例外）。
// flock は inode に掛かるので、差し替えるとロックが切れる。**中身も書かない**（O_TRUNC も付けない）。
//
// path: ロックファイルの絶対パス。
// 戻り値: 取ったロック。持たれていれば errCloneLocked、開けなければその理由。
func tryCloneLockAt(path string) (*cloneLock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, errCloneLocked
		}
		return nil, err
	}
	return &cloneLock{file: f, path: path}, nil
}

// cloneLockPath は clone のロックファイルのパスを返す（`<git の共通ディレクトリ>/continuo-workspace.lock`）。
//
// **共通ディレクトリに置く。**clone の作業ディレクトリへ置くと `git status` に出て、利用者の clone を汚す。
// 共通ディレクトリは clone とその worktree の全部で同じなので、どの経路から引いても同じファイルになる。
//
// ctx: git の実行に使う。
// repoDir: clone の作業ディレクトリ。
// 戻り値: ロックファイルの絶対パスと、共通ディレクトリを引けないときのエラー。
func cloneLockPath(ctx context.Context, repoDir string) (string, error) {
	commonDir, err := gitCommonDir(ctx, repoDir)
	if err != nil {
		return "", err
	}
	return filepath.Join(commonDir, CloneLockFileName), nil
}

// tryCloneLock は clone のロックを1度だけ待たずに取る。
//
// **ロックファイルを開けない（共通ディレクトリを引けない・書けない）ときは、ロック無しで進める。**
// そのときは nil, nil を返し、WARN を残す。ロックはプロセスをまたいだ順番の守りであり、
// 開けないことを理由に着手や片付けを止めると、その clone の issue が1件も進まなくなる。
//
// ctx: git の実行に使う。
// repoDir: clone の作業ディレクトリ。空なら nil, nil（押さえを見ない。cloneKey と同じ扱い）。
// 戻り値: 取ったロック（nil のこともある）と、持たれていたときの errCloneLocked。
func (m *Manager) tryCloneLock(ctx context.Context, repoDir string) (*cloneLock, error) {
	if repoDir == "" {
		return nil, nil
	}
	path, err := cloneLockPath(ctx, repoDir)
	if err != nil {
		// **取り消されて git が止められたときは WARN を出さない。**終了の途中で必ず起き、
		// 読む人に「ロックが壊れた」と誤って伝える。続く仕事も同じ ctx で止まるので、ロック無しで返してよい。
		if ctx.Err() != nil {
			return nil, nil
		}
		m.logger.Warn("clone のロックファイルの場所を決められないので、ロックを取らずに進めます（同じ機械の別の continuo と workspace の開け閉めが重なりえます）",
			"repo", repoDir, "error", err)
		return nil, nil
	}
	l, err := tryCloneLockAt(path)
	if errors.Is(err, errCloneLocked) {
		return nil, errCloneLocked
	}
	if err != nil {
		m.logger.Warn("clone のロックファイルを開けないので、ロックを取らずに進めます（同じ機械の別の continuo と workspace の開け閉めが重なりえます）",
			"lock_file", path, "error", err)
		return nil, nil
	}
	return l, nil
}

// waitCloneLock は clone のロックを、待たずに取るのを短い間隔で試し直して取る。
//
// **loop の外の呼び出し側の goroutine で呼ぶこと。**loop の仕事の中で待つと、loop が止まる。
//
// ctx: 諦める合図。切れたら ctx.Err() を返す。
// repoDir: clone の作業ディレクトリ。
// 戻り値: 取ったロック（ロックファイルを開けなければ nil）と、ctx が切れたときのエラー。
func (m *Manager) waitCloneLock(ctx context.Context, repoDir string) (*cloneLock, error) {
	logged := false
	for {
		l, err := m.tryCloneLock(ctx, repoDir)
		if err == nil {
			return l, nil
		}
		if !logged {
			logged = true
			m.logger.Info("clone のロックを別の仕事（同じ機械の別の continuo の statusline取得など）が持っているので、放されるのを待ちます",
				"repo", repoDir)
		}
		timer := time.NewTimer(cloneLockRetryInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// runOpen は `worktree.open` を含む一続きを、clone のロックを取ってから loop に積む。
//
// **ロックは loop の外で取る**（waitCloneLock）。取ってから積み、仕事が返ったらすぐ放す。
//
// ctx: 取り消しに使う。
// repoDir: clone の作業ディレクトリ。押さえの key もここから作る（cloneKey）。
// fn: 実行する一続き。
// 戻り値: fn の誤り・ctx の誤り・loop が閉じていたこと。
func (m *Manager) runOpen(ctx context.Context, repoDir string, fn func(ctx context.Context) error) error {
	l, err := m.waitCloneLock(ctx, repoDir)
	if err != nil {
		return err
	}
	defer l.release()
	return m.run(ctx, cloneKey(repoDir), fn)
}

// tryRunOpen は runOpen と同じだが、ロックか押さえが持たれていたら待たずに ErrCloneBusy を返す。
func (m *Manager) tryRunOpen(ctx context.Context, repoDir string, fn func(ctx context.Context) error) error {
	l, err := m.tryCloneLock(ctx, repoDir)
	if errors.Is(err, errCloneLocked) {
		return ErrCloneBusy
	}
	defer l.release()
	return m.tryRun(ctx, cloneKey(repoDir), fn)
}
