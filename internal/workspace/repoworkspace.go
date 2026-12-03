package workspace

import (
	"context"
	"errors"

	"github.com/maimuzo/continuo/internal/herdr"
)

// リポジトリの親 workspace の扱い（issue #19）。
//
// **`worktree.open` は herdr の workspace を2つ開く。**worktree のぶんと、`cwd` に渡した
// リポジトリのぶんである。後者を**リポジトリの親 workspace**と呼ぶ。
//
// **実測で分かっていること**（2026-08-25、test/live/herdr_test.go）。
//
//	cwd を省く（0.8.x）   … worktree_not_found で断られる。**外せない**
//	cwd を省く（0.9.1）   … linked_worktree_source で断られる（実測: 2026-09-29）。**外せない**
//	                         前面の workspace が git の作業ツリーの外なら not_git_worktree（実測: 2026-10-02）
//	cwd に worktree を渡す … linked_worktree_source で断られる。**リポジトリ本体しか渡せない**
//	親を閉じる（0.8.x）   … **その下の worktree の workspace と pane も一緒に消える**
//	親を閉じる（0.9.0 以降）… workspace_group_close_required で断られ、何も閉じない（実測: 2026-09-24）
//	worktree.remove       … 親は閉じない。**issue 1件につき1つ溜まる**
//
// **だから閉じるのは片付けの最後で、かつ2つの条件を両方満たすときだけである。**
//
//	1 continuo がその親を開かせたこと（身元ファイルの herdr_repo_workspace_id が空でない）
//	2 その親の下に worktree の workspace が1つも残っていないこと
//
// 1 を見ないと**人間が自分で開いたリポジトリの workspace を閉じてしまう。**
// 2 を見ないと、herdr 0.8.x では**別の issue が使っている worktree の pane ごと消す**（0.9.0 以降は断られる）。

// repoWorkspaceOpen は、そのリポジトリの親 workspace が既に開かれているかを返す
// （`worktree.open` を呼ぶ前に見る）。
//
// **問い合わせられなかったら「開かれている」と答える。**答えられない状態で
// 「無かった」と記録すると、**人間が開いた workspace を continuo のものとして閉じにいく。**
// 分からないときは触らない側に倒す。
//
// ctx: 実行に適用するコンテキスト。
// repoPath: リポジトリ本体の作業ディレクトリ。
// 戻り値: 親 workspace が既にあれば true。**問い合わせに失敗した場合も true。**
func (m *Manager) repoWorkspaceOpen(ctx context.Context, repoPath string) bool {
	if m.herdr == nil {
		return true
	}
	list, err := m.herdr.WorkspaceList(ctx)
	if err != nil {
		m.logger.Warn("herdr の workspace の一覧を引けないので、リポジトリの親 workspace は触りません",
			"repo", repoPath, "error", err)
		return true
	}
	return findRepoWorkspace(list.Workspaces, repoPath) != ""
}

// repoWorkspaceID はそのリポジトリの親 workspace の ID を引く
// （`worktree.open` を呼んだ直後に見る）。
//
// ctx: 実行に適用するコンテキスト。
// repoPath: リポジトリ本体の作業ディレクトリ。
// 戻り値: 親 workspace の ID。見つからない場合と問い合わせに失敗した場合は空文字
// （**空文字は「閉じる責任を負わない」を意味する**）。
func (m *Manager) repoWorkspaceID(ctx context.Context, repoPath string) string {
	if m.herdr == nil {
		return ""
	}
	list, err := m.herdr.WorkspaceList(ctx)
	if err != nil {
		m.logger.Warn("herdr の workspace の一覧を引けないので、リポジトリの親 workspace を控えません",
			"repo", repoPath, "error", err)
		return ""
	}
	return findRepoWorkspace(list.Workspaces, repoPath)
}

// findRepoWorkspace は、そのリポジトリ本体を開いている workspace を1つ探す。
//
// **worktree の workspace と混ぜない。**リポジトリの親 workspace は
// `checkout_path` がリポジトリ本体そのものを指す（worktree のものは worktree を指す）。
//
// workspaces: `workspace.list` が返した一覧。
// repoPath: リポジトリ本体の作業ディレクトリ。
// 戻り値: 見つかった workspace の ID。無ければ空文字。
func findRepoWorkspace(workspaces []herdr.Workspace, repoPath string) string {
	for _, ws := range workspaces {
		if ws.Worktree == nil {
			continue
		}
		if samePath(ws.Worktree.CheckoutPath, repoPath) {
			return ws.WorkspaceID
		}
	}
	return ""
}

// closeRepoWorkspace は、continuo が開かせたリポジトリの親 workspace を閉じる
// （3-9 の段3b。`worktree.remove` の直後に呼ぶ）。
//
// **閉じてよい条件を2つとも確かめてから閉じる。**このファイルの冒頭の表を見よ。
// **どちらか一方でも確かめられなければ閉じない。**閉じ残しは「herdr の画面が
// 見づらい」で済むが、閉じ間違いは**人間や別の issue の pane を消す。**
//
// **失敗してもエラーにしない。**片付けそのものは既に済んでおり、ここで止めると
// 「worktree は消えたのに Cleanup は失敗を返す」という、呼び出し側が扱えない結果になる。
//
// ctx: 実行に適用するコンテキスト。
// repoDir: 検算済みのリポジトリ本体の作業ディレクトリ。
// identity: 読み取った身元ファイル。
func (m *Manager) closeRepoWorkspace(ctx context.Context, repoDir string, identity *Identity) {
	target := identity.HerdrRepoWorkspaceID
	if target == "" || m.herdr == nil {
		return
	}

	// **一覧を引いてから閉じるまでを1つの仕事として loop に通す**（issue #284。serial.go）。
	// 間に別の `worktree.open` が挟まると、herdr 0.8.x では走っている issue の pane まで消える。
	// **引き継ぎを身元ファイルへ書く handOverRepoWorkspace は仕事の外で行う**（git を呼ぶので、
	// loop を長く止めない）。
	//
	// **clone のロック（clonelock.go）も取る**（issue #369 実装レビュー2周目）。loop は1つのプロセスの中でしか
	// 効かないので、同じ clone を共有する別の continuo の `worktree.open` が、一覧を引いてから閉じるまでの間に
	// 挟まりうる。**待たずに1度だけ取り（tryRunOpen と同じ取り方）、取れなければ閉じずに見送る。**
	// 閉じ残しは「herdr の画面が見づらい」で済むが、閉じ間違いは走り出した run の pane を消す。
	lock, lerr := m.tryCloneLock(ctx, repoDir)
	if errors.Is(lerr, errCloneLocked) {
		m.logger.Info("clone のロックを別の仕事（同じ機械の別の continuo の着手や statusline取得など）が持っているので、"+
			"リポジトリの親 workspace は閉じずに残します",
			"repo", repoDir, "workspace_id", target)
		return
	}
	defer lock.release()
	var handOver []herdr.Workspace
	// **仕事が1度も走らずに返ったとき（順番待ちの間に取り消された・loop が閉じた）も黙らない。**
	if err := m.run(ctx, "", func(ctx context.Context) error {
		handOver = m.closeRepoWorkspaceLocked(ctx, repoDir, target)
		return nil
	}); err != nil {
		m.logger.Warn("herdr の workspace を閉じる順番が来ないまま止まったので、リポジトリ本体の herdr workspace は残ります（手で閉じてください）",
			"repo", repoDir, "workspace_id", target, "error", err)
	}
	if handOver != nil {
		m.handOverRepoWorkspace(ctx, handOver, repoDir, target)
	}
}

// closeRepoWorkspaceLocked は closeRepoWorkspace の本体である。loop の仕事の中で呼ぶ。
//
// 戻り値: 閉じる責任を渡すべきなら、そのときの `workspace.list` の一覧。渡さないなら nil。
func (m *Manager) closeRepoWorkspaceLocked(ctx context.Context, repoDir, target string) []herdr.Workspace {
	list, err := m.herdr.WorkspaceList(ctx)
	if err != nil {
		m.logger.Warn("herdr の workspace の一覧を引けないので、リポジトリの親 workspace を閉じません",
			"repo", repoDir, "workspace_id", target, "error", err)
		return nil
	}

	// **身元ファイルの値をそのまま herdr へ渡さない。**この値もエージェントが
	// 書き換えられる（deletableBranch / resolveWorkspaceID と同じ理由）。検算せずに
	// 閉じると、**同じ機械で動いている別のリポジトリの workspace を閉じさせられる。**
	// 通す条件は「その ID の workspace が、いま片付けたリポジトリ本体を開いている」ことである。
	if findRepoWorkspace(list.Workspaces, repoDir) != target {
		m.logger.Warn("身元ファイルの herdr_repo_workspace_id がリポジトリの現物と一致しないので閉じません",
			"identity_repo_workspace_id", target, "repo", repoDir)
		return nil
	}

	// **まだ使っている worktree があれば閉じない。**herdr 0.8.x で親を閉じると、その下の
	// worktree の workspace と pane も一緒に消える（実測: 2026-08-25）。0.9.0 以降は断られる。
	//
	// **代わりに、閉じる責任をその worktree へ渡す。**渡さないと、同じリポジトリの
	// issue を2件並行して走らせたとき（agent.max_concurrent_agents の既定は2）、
	// **親を開かせた側が先に片付いた時点で ID がどこにも残らない。**残った側の
	// 身元ファイルは herdr_repo_workspace_id が空なので、その issue が終わっても
	// 何もせず、**親 workspace は誰にも閉じられないまま溜まり続ける。**
	if id, path := otherWorktreeOf(list.Workspaces, repoDir); id != "" {
		m.logger.Info("同じリポジトリの worktree がまだ開いているので、リポジトリの親 workspace は残します",
			"repo", repoDir, "repo_workspace_id", target,
			"open_workspace_id", id, "open_worktree", path)
		return list.Workspaces
	}

	if _, err := m.herdr.WorkspaceClose(ctx, herdr.WorkspaceCloseParams{WorkspaceID: target}); err != nil {
		// **herdr 0.9.0 以降は、配下に worktree の workspace がある親を断り、何も閉じない。**
		// 主に、一覧を引いてから閉じるまでの間に別の worktree が開いたときに起きる。
		// **ここで責任は渡さない。**あとから開いた worktree の身元ファイルは着手の段6 で
		// 初めて書かれるので、この時点では書き込む先が無く、書けても段6 の上書きで消える。
		// **親は残る。**herdr の画面から閉じると close_group が付いて配下の pane ごと閉じるので、
		// 「手で閉じて」とは案内しない。
		if herdr.IsCode(err, herdr.ErrCodeWorkspaceGroupCloseRequired) {
			m.logger.Warn("herdr が配下の worktree を理由に断ったので、リポジトリの親 workspace は残します"+
				"（閉じるなら、同じリポジトリの worktree が全部片付いてから herdr の画面で閉じてください）",
				"repo", repoDir, "workspace_id", target, "error", err)
			return nil
		}
		m.logger.Warn("リポジトリの親 workspace を閉じられませんでした（手で閉じてください）",
			"repo", repoDir, "workspace_id", target, "error", err)
		return nil
	}
	m.logger.Info("リポジトリの親 workspace を閉じました",
		"repo", repoDir, "workspace_id", target)
	return nil
}

// handOverRepoWorkspace は、リポジトリの親 workspace を閉じる責任を、まだ残っている
// worktree の身元ファイルへ書き移す。
//
// **なぜ要るか。**親を開かせた issue が先に片付くと、その ID は身元ファイルごと消える。
// 残った worktree は「自分より先に親があった」と見て空文字を書いているので
// （prepare.go の repoWorkspaceExisted）、**親を閉じる責任を誰も持たなくなる。**
//
// **残っている worktree の全部へ書く。**1つだけに渡すと、その worktree の片付けが
// 途中で落ちた時点で責任が消える。全部が持っていれば、**最後に片付いた1つが閉じる**
// （それより前の片付けは「まだ他の worktree がある」ので閉じずに書き直すだけである）。
//
// **書いてよい相手は3つの条件を満たすものだけである。**
//
//	1 その workspace の checkout_path が置き場所（workspace.root）の内側にあること
//	2 身元ファイルを読めること（continuo が作った worktree だという証拠である）
//	3 その身元ファイルの herdr_repo_workspace_id が空であること（既に持っているなら触らない）
//
// 1 を落とすと、**人間が自分で開いた worktree のディレクトリへ continuo が書き込む。**
//
// **失敗してもエラーにしない。**片付けそのものは既に済んでおり、ここで止めると
// 呼び出し側が扱えない結果になる。書けなかったことはログに残す。
//
// ctx: 実行に適用するコンテキスト（`info/exclude` の登録に使う）。
// workspaces: `workspace.list` が返した一覧。
// repoDir: 検算済みのリポジトリ本体の作業ディレクトリ。
// target: 引き継がせる親 workspace の ID（空文字ではないこと）。
func (m *Manager) handOverRepoWorkspace(
	ctx context.Context, workspaces []herdr.Workspace, repoDir, target string,
) {
	handed := 0
	for _, ws := range workspaces {
		if ws.Worktree == nil {
			continue
		}
		if !samePath(ws.Worktree.RepoRoot, repoDir) || samePath(ws.Worktree.CheckoutPath, repoDir) {
			continue
		}
		if owner := m.otherInstanceULID(ws.Worktree.CheckoutPath); owner != "" {
			// **同じ機械の別の continuo の worktree である**（issue #369 実装レビュー2周目）。
			// 置き場所の外側ではないので WARN にしない。他の continuo の身元ファイルへは書かず、数えもしない。
			m.logger.Debug("別の continuo の worktree には親 workspace の引き継ぎを書きません",
				"repo", repoDir, "worktree", ws.Worktree.CheckoutPath, "持ち主の ULID", owner)
			continue
		}
		path, err := CheckContainmentResolved(m.resolvedRoot, ws.Worktree.CheckoutPath)
		if err != nil {
			m.logger.Warn("置き場所の外側の worktree には親 workspace の引き継ぎを書きません",
				"repo", repoDir, "worktree", ws.Worktree.CheckoutPath, "error", err)
			continue
		}
		switch err := m.SetRepoWorkspaceID(ctx, path, target); {
		case err == nil:
			handed++
			m.logger.Info("リポジトリの親 workspace を閉じる責任を、残っている worktree へ渡しました",
				"repo", repoDir, "repo_workspace_id", target, "worktree", path)
		case errors.Is(err, errRepoWorkspaceIDTaken):
			// 既に誰かが持っている。**上書きしない。**
			handed++
		default:
			m.logger.Warn("リポジトリの親 workspace の引き継ぎを書けませんでした",
				"repo", repoDir, "repo_workspace_id", target, "worktree", path, "error", err)
		}
	}
	if handed == 0 {
		m.logger.Warn("リポジトリの親 workspace を閉じる責任を、残っている worktree へ渡せませんでした"+
			"（閉じるなら、同じリポジトリの worktree が全部片付いてから herdr の画面で閉じてください）",
			"repo", repoDir, "repo_workspace_id", target)
	}
}

// otherWorktreeOf は、そのリポジトリに属する worktree の workspace を1つ探す。
//
// **リポジトリ本体そのものを開いている workspace は数えない**（それが親である）。
//
// workspaces: `workspace.list` が返した一覧。
// repoDir: リポジトリ本体の作業ディレクトリ。
// 戻り値の1つ目: 見つかった workspace の ID。無ければ空文字。
// 戻り値の2つ目: その workspace が開いている作業ディレクトリ（ログに出す）。
func otherWorktreeOf(workspaces []herdr.Workspace, repoDir string) (string, string) {
	for _, ws := range workspaces {
		if ws.Worktree == nil {
			continue
		}
		if !samePath(ws.Worktree.RepoRoot, repoDir) {
			continue
		}
		if samePath(ws.Worktree.CheckoutPath, repoDir) {
			continue
		}
		return ws.WorkspaceID, ws.Worktree.CheckoutPath
	}
	return "", ""
}
