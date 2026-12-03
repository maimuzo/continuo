package herdr

import (
	"context"
	"encoding/json"

	"github.com/maimuzo/continuo/internal/i18n"
)

// メソッド名・params の引数名・result の形は 2026-08-18 に `herdr api schema --json` で
// 確認済みである（docs/plans/continuo_design.md 2-1 の
// 「socket API の実在するメソッドと引数」。protocol=19 / herdr 0.8.0）。
// 2026-09-24 に herdr 0.9.1（protocol=22）の `herdr api schema --json` と照合し、continuo が使う
// メソッドが1つも消えていないことを確かめた。**`workspace.close` に任意の `close_group` が増えた**
// （continuo は送らない。workspace.go）。**`worktree.create` / `worktree.open` / `worktree.list` /
// `worktree.remove` に任意の `trust_repository` が増えた**（continuo は送らない）。
// **`workspace.create` は 2026-09-25 に herdr 0.9.1 で確かめた**（statusline取得が使う。issue #284）。
// 0.8.x で同じ形かは確かめていない。

// MethodWorkspaceList は herdr の workspace の一覧を取るメソッド名である。
//
// 引数は無い（`herdr api schema --json` の request に WorkspaceListParams が無い）。
const MethodWorkspaceList = "workspace.list"

// MethodWorkspaceClose は herdr workspace を閉じるメソッド名である。
//
// **worktree.remove では閉じきれない workspace があるので要る。**
// worktree.open に cwd を渡すと、herdr は「その worktree の workspace」に加えて
// 「cwd のリポジトリの workspace」も開く（実測: 2026-08-24。test/live で確認した）。
// worktree.remove は前者しか閉じないので、後者はこれで閉じる。
// 引数は workspace_id（必須）と close_group（任意。herdr 0.9.0 から）である。
const MethodWorkspaceClose = "workspace.close"

// WorkspaceListResult は workspace.list の result である。
//
// **形は実測で確認済みである。**`herdr workspace list`（読み取りのみ）の応答は
// `{"id":"cli:workspace:list","result":{"type":"workspace_list","workspaces":[…]}}` であった。
type WorkspaceListResult struct {
	// Type は応答の変種を表す判別子である（"workspace_list"）。
	Type string `json:"type"`
	// Workspaces は一覧である。
	Workspaces []Workspace `json:"workspaces"`
}

// WorkspaceList は workspace.list を呼び、herdr の workspace の一覧を取る。
//
// ctx: 呼び出しに適用するコンテキスト。
// 戻り値: workspace の一覧。herdr のエラー応答は *Error として返る。
func (c *Client) WorkspaceList(ctx context.Context) (*WorkspaceListResult, error) {
	raw, err := c.call(ctx, MethodWorkspaceList, nil, c.timeouts.Read)
	if err != nil {
		return nil, err
	}
	var result WorkspaceListResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, i18n.Errorf(i18n.KeyHerdrCallUnmarshalFailed, MethodWorkspaceList, err)
	}
	return &result, nil
}

// WorkspaceCloseParams は workspace.close の params である
// （`schemas.request.$defs.WorkspaceCloseParams`。必須は workspace_id だけである）。
//
// **herdr 0.9.0 から任意の `close_group` が増えたが、continuo は送らない。**
// 送らないと、配下に worktree の workspace を持つ親は閉じず、
// `workspace_group_close_required` で断られる（ErrCodeWorkspaceGroupCloseRequired）。
// **送ると、配下の worktree の pane ごと閉じる。**continuo は配下が残っていないことを
// 確かめてから親を閉じるので、断られるのは主に、その間に別の worktree が開いたときである。
type WorkspaceCloseParams struct {
	// WorkspaceID は閉じる workspace の ID である。
	WorkspaceID string `json:"workspace_id"`
}

// WorkspaceCloseResult は workspace.close の result である。
//
// 実測の応答は `{"id":"cli:workspace:close","result":{"type":"ok"}}` であった
// （変種 `ok` は type 以外のフィールドを持たない）。
type WorkspaceCloseResult struct {
	// Type は応答の変種を表す判別子である（"ok"）。
	Type string `json:"type"`
}

// WorkspaceClose は workspace.close を呼び、herdr workspace を閉じる。
//
// **worktree の実体は消さない。**worktree ごと消すのは WorktreeRemove である。
//
// ctx: 呼び出しに適用するコンテキスト。
// params: 閉じる workspace の ID。
// 戻り値: herdr の応答。herdr のエラー応答は *Error として返る。
func (c *Client) WorkspaceClose(ctx context.Context, params WorkspaceCloseParams) (*WorkspaceCloseResult, error) {
	raw, err := c.call(ctx, MethodWorkspaceClose, params, c.timeouts.Read)
	if err != nil {
		return nil, err
	}
	var result WorkspaceCloseResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, i18n.Errorf(i18n.KeyHerdrCallUnmarshalFailed, MethodWorkspaceClose, err)
	}
	return &result, nil
}

// MethodWorkspaceCreate は herdr workspace を新しく作るメソッド名である（issue #284）。
//
// **statusline取得（使用率を受け取るために短い haiku の Claude Code を開くこと）にだけ使う。**
// issue の worktree は `worktree.open` で開く（worktree.go）。
// 引数は cwd・label・focus で、応答は workspace・tab・root_pane を持つ
// （実測: 2026-09-25、herdr 0.9.1。`workspace.list` に渡した label がそのまま出る）。
// **作った直後の workspace は `worktree` 欄を持たない**（実測: 2026-09-28）。
// **`env` も取る**（issue #369。2026-12-03 に herdr 0.9.1 の schema と実機で確かめた。WorkspaceCreateParams.Env）。
const MethodWorkspaceCreate = "workspace.create"

// WorkspaceCreateParams は workspace.create の params である。
type WorkspaceCreateParams struct {
	// Cwd は root の pane の作業ディレクトリである。
	Cwd string `json:"cwd,omitempty"`
	// Label は workspace に貼るラベルである。
	Label string `json:"label,omitempty"`
	// Focus は作った workspace へ画面を切り替えるかである。偽なら人間の画面を奪わない。
	Focus *bool `json:"focus,omitempty"`
	// Env は root の pane のシェルへ渡す環境変数である（issue #369）。
	// **statusline取得の pane へ `CLAUDE_CONFIG_DIR` を渡すのに使う**（`claude.config_dir` を書いたときだけ）。
	// 空（nil）なら送らない。送らなければ、いまと同じ引数（cwd・label・focus）だけになる。
	//
	// 実測（2026-12-03、herdr 0.9.1）: `herdr api schema --json` の WorkspaceCreateParams に
	// `env`（値が文字列の object）が在る。空白を含む値を渡すと、その pane のシェルで
	// `echo "$名前"` がそのまま出た。**`SHELL` を渡すと pane のシェルそのものが変わる**
	// （`/bin/bash` を渡すと root の pane が bash になった）ので、`SHELL` は載せないこと。
	Env map[string]string `json:"env,omitempty"`
}

// WorkspaceCreateResult は workspace.create の result である。
type WorkspaceCreateResult struct {
	// Type は応答の変種を表す判別子である。
	Type string `json:"type"`
	// Workspace は作った herdr workspace である。
	Workspace Workspace `json:"workspace"`
	// Tab は workspace の中の tab である。
	Tab Tab `json:"tab"`
	// RootPane は tab の中の最初の pane である。
	RootPane Pane `json:"root_pane"`
}

// WorkspaceCreate は workspace.create を呼び、herdr workspace を作る（issue #284）。
//
// **期限は Read（`herdr.read_timeout_ms`）を使う。**worktree を作らないので長くは掛からない。
//
// ctx: 呼び出しに適用するコンテキスト。
// params: cwd・label・focus・env（env は issue #369 から。空なら送らない）。
// 戻り値: 作った workspace と root の pane。herdr のエラー応答は *Error として返る。
func (c *Client) WorkspaceCreate(ctx context.Context, params WorkspaceCreateParams) (*WorkspaceCreateResult, error) {
	raw, err := c.call(ctx, MethodWorkspaceCreate, params, c.timeouts.Read)
	if err != nil {
		return nil, err
	}
	var result WorkspaceCreateResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, i18n.Errorf(i18n.KeyHerdrCallUnmarshalFailed, MethodWorkspaceCreate, err)
	}
	return &result, nil
}

// MethodWorkspaceRename は herdr workspace に label を書くメソッド名である。
//
// worktree.create / worktree.open は label を引数で渡せるが、**開いたあとに label を
// 書き換える経路はこれである。**設計 3-3 は workspace の label に `owner/repo/issues/N` を
// 書くと定めている（人間が herdr の画面で見分けるための表示名）。
const MethodWorkspaceRename = "workspace.rename"

// WorkspaceRenameParams は workspace.rename の params である
// （`schemas.request.$defs.WorkspaceRenameParams`。引数は workspace_id と label で、
// **2つとも必須である**）。
type WorkspaceRenameParams struct {
	// WorkspaceID は label を書き込む herdr workspace の ID である。**必須の引数である。**
	WorkspaceID string `json:"workspace_id"`
	// Label は workspace に書くラベルである。**`owner/repo/issues/N` を書く**（3-3）。
	// **必須の引数である**ので、空でも送る（omitempty を付けない）。
	Label string `json:"label"`
}

// WorkspaceRenameResult は workspace.rename の result である。
//
// 【メソッドと応答の対応づけは推定である】
// 応答のスキーマ自体は実在するが、**スキーマは「どのメソッドがどの変種を返すか」を
// 書いていない。**workspace を対象にした更新なので `workspace_info`
// （`{"type":"workspace_info","workspace":WorkspaceInfo}`）を返すものとして解釈する。
// 推定が外れていれば Type が "workspace_info" 以外になるので、呼び出し側で気づける。
type WorkspaceRenameResult struct {
	// Type は応答の変種を表す判別子である（推定: "workspace_info"）。
	Type string `json:"type"`
	// Workspace は label を書いたあとの workspace である。
	Workspace Workspace `json:"workspace"`
}

// WorkspaceRename は workspace.rename を呼び、herdr workspace に label を書く（3-3）。
// **label は人間が herdr の画面で workspace を見分けるための表示名である。**
// continuo は読み戻さない（例外は statusline取得用の workspace だけで、片付けの照合と、作るのに
// 失敗したときの拾い上げに読む。issue #284）。
//
// ctx: 呼び出しに適用するコンテキスト。
// params: workspace の ID と label（2つとも必須）。
// 戻り値: herdr の応答。herdr のエラー応答は *Error として返る。
func (c *Client) WorkspaceRename(
	ctx context.Context,
	params WorkspaceRenameParams,
) (*WorkspaceRenameResult, error) {
	raw, err := c.call(ctx, MethodWorkspaceRename, params, c.timeouts.Read)
	if err != nil {
		return nil, err
	}
	var result WorkspaceRenameResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, i18n.Errorf(i18n.KeyHerdrCallUnmarshalFailed, MethodWorkspaceRename, err)
	}
	return &result, nil
}
