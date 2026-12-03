// Package workspace は issue ごとの git worktree を用意・再利用・片付けし、
// その worktree が誰のものかを worktree の中の身元ファイルに書く
// （docs/plans/continuo_design.md 3-22 / 3-18 / 3-20 / 3-9）。
//
// このパッケージが守る境界は次の3つである。
//
//   - **トラッカーを知らない。**issue へのコメントは投稿せず、
//     見送った理由を CleanupResult で返して、知らせるかどうかを orchestrator に決めさせる。
//     トラッカーへの投稿口を注入すると、この層のテストのたびにテスト用トラッカー mockが要る
//   - **git は自分で叩き、herdr には「開く」と「消す」だけを任せる**（3-22）。
//     prune・worktree add・孤児 branch の始末・branch -D は herdr の API に無い
//   - **`~/.claude.json` は読むだけである。**信頼の登録は人間が Claude Code の画面で行う
package workspace

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/maimuzo/continuo/internal/claudedir"
	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/instance"
	"github.com/maimuzo/continuo/internal/loop"
)

// HerdrClient は internal/workspace が使う herdr の socket API の部分集合である。
//
// **worktree を作る worktree.create は含めない。**worktree の実体は git が作り終えて
// いるので、herdr には既にあるものを開かせる（3-22 の段7）。
//
// **workspace.list と workspace.close は含める。**`worktree.open` は cwd に渡した
// リポジトリの workspace（**リポジトリの親 workspace**）も一緒に開き、`worktree.remove` は
// そちらを閉じない。放っておくと issue 1件につき1つ溜まる（issue #19）。
// **閉じてよいかの判定に workspace.list が要る**（3-9 の段3b。closeRepoWorkspace を見よ）。
//
// *herdr.Client がこのインタフェースを満たす。
type HerdrClient interface {
	// WorktreeOpen は既にある worktree を herdr の workspace として開く。
	WorktreeOpen(ctx context.Context, params herdr.WorktreeOpenParams) (*herdr.WorktreeOpenResult, error)
	// WorktreeRemove は herdr workspace の ID を指定して worktree を消す。
	WorktreeRemove(ctx context.Context, params herdr.WorktreeRemoveParams) (*herdr.WorktreeRemoveResult, error)
	// WorkspaceRename は開いたあとの herdr workspace に label を書き直す。
	//
	// **worktree.open の label は、既に開かれている workspace には効かない。**
	// 開き直すたびにこれを呼ばないと、旧い label が残る（3-3）。
	WorkspaceRename(ctx context.Context, params herdr.WorkspaceRenameParams) (*herdr.WorkspaceRenameResult, error)
	// WorkspaceList は herdr が開いている workspace の一覧を取る。
	WorkspaceList(ctx context.Context) (*herdr.WorkspaceListResult, error)
	// WorkspaceClose は herdr workspace を閉じる（worktree の実体は消さない）。
	WorkspaceClose(ctx context.Context, params herdr.WorkspaceCloseParams) (*herdr.WorkspaceCloseResult, error)
	// WorkspaceCreate は herdr workspace を作る。**statusline取得の workspace にだけ使う**
	// （issue #284。statusline.go）。
	WorkspaceCreate(ctx context.Context, params herdr.WorkspaceCreateParams) (*herdr.WorkspaceCreateResult, error)
}

// GhqListFunc は `ghq list -p -e <ホスト>/<owner>/<repo>` 相当の処理を行う関数の型である。
//
// 本番は GhqListForHost が返す関数を使う（ホストはその中に閉じ込めてある。設計 3-86）。テストでは ghq を実際に実行せずに済むよう、別の関数を
// 差し替えて渡す（internal/tracker の GHAuthTokenFunc と同じ考え方で、
// グローバル変数ではなく Options で差し替える）。
//
// owner: リポジトリの所有者名。
// repo: リポジトリ名。
// 戻り値: clone の絶対パス。**clone が無ければ空文字を返し、エラーにはしない**
// （「clone が無い」と「ghq の実行そのものに失敗した」を呼び出し側で区別するため）。
type GhqListFunc func(ctx context.Context, owner, repo string) (string, error)

// Options は Manager を組み立てるための入力である。
type Options struct {
	// Config は WORKFLOW.md から読んだ設定である。
	// workspace / workspace_hooks / herdr.worktree / cleanup の各節を読む。
	Config config.Config
	// Herdr は herdr の socket API のクライアントである。
	// nil でも Manager は作れる（herdr.worktree.create_via_herdr が false のときは使わない）。
	Herdr HerdrClient
	// Loop は herdr の workspace の開け閉めを1つずつ行う loop である（issue #284。serial.go）。
	//
	// **Herdr を渡すなら必須である。**無ければ New が誤りを返す（渡し忘れを黙って
	// その場で呼ぶ形にしない。渡し忘れると、statusline取得の workspace が issue の親に
	// される守りが黙って消える）。常駐は1つの loop を渡し、`continuo abandon` は
	// loop.Inline を渡す（1つの issue を1つずつ片付け、statusline取得をしないため）。
	// **Herdr を渡さない Manager は loop を持たない**（`continuo doctor`・テストの一部）。
	// そのときは包んだ箇所をその場で呼ぶ。
	Loop loop.Runner
	// Logger は構造化ログの出力先である。nil なら何も出力しないロガーを使う。
	Logger *slog.Logger
	// Now は現在時刻を返す関数である。nil なら time.Now を使う。
	Now func() time.Time
	// HomeDir は `~/.claude.json` を探すホームディレクトリである。
	// 空なら os.UserHomeDir() の結果を使う。テストが一時ディレクトリを渡せるようにしてある。
	HomeDir string
	// GhqList は clone のパスを引く関数である。nil なら GhqListForHost(Config の接続先ホスト)（本物の ghq 実行）を使う。
	GhqList GhqListFunc
	// SettingsRoot は issue ごとの Claude Code の設定ファイルを置くディレクトリである
	// （3-12 の `<起動したディレクトリ>/.continuo_state/issues`）。
	//
	// **片付けが身元ファイルの settings_path を消す前に、このディレクトリの内側かを
	// 確かめるために持つ。**身元ファイルは worktree の直下にあり、その worktree では
	// エージェントが `--permission-mode auto`（既定）で動く（3-16 の段9）ので、
	// **settings_path はエージェントが書き換えられる値である。**検査せずに os.Remove へ
	// 渡すと、任意の1ファイルを消させられる。
	//
	// **空なら settings_path を消さない**（内側かどうかを確かめられないため。
	// 消さなかったことは警告としてログに残す）。絶対パスでなければ New がエラーを返す。
	SettingsRoot string
	// DirAccess は、ディレクトリを自分が扱えるかを答える関数である。nil なら本物を見る。
	// **他人の持ち物は特権の無いテストでは作れない**ので、差し替えられるようにしてある。
	DirAccess DirAccessFunc
	// RemoveAll は worktree の実体を消す関数である。nil なら os.RemoveAll を使う。
	// **消している最中の失敗**をテストが作れるようにしてある。
	RemoveAll func(path string) error
	// InstanceULID はこの continuo の ULID である（issue #369。internal/instance）。
	//
	// **渡すと、worktree を `<workspace.root>/<ULID>/<host>/<owner>/<repo>/<スラグ>` に置く。**
	// 走査・掃除・復元・封じ込め検査・`continuo abandon` は、全部 `<workspace.root>/<ULID>/` の下だけを扱う
	// （ResolvedRoot がその段を返す）。同じ機械の2つの continuo が `workspace.root` を共有しても、
	// 互いの worktree と pane を自分のものとして扱わない。statusline取得の workspace の label にも足す
	// （herdr.StatuslineFetchLabelFor）。身元ファイルの owner_id にも書く（照合には使わない）。
	//
	// **空なら ULID の段を入れない**（いまと同じ置き場所。テストと、ULID の決まらない `continuo doctor` の道）。
	// 空でなければ ULID の形（instance.ValidULID）であること。違えば New が誤りを返す。
	InstanceULID string
	// BranchesPath は、この continuo が作った branch の控え（`.continuo_state/branches.json`。branches.go）の絶対パスである。
	//
	// **空なら控えを持たない**（孤児の掃除と `continuo abandon` の branch だけの片付けは、いままでどおり接頭辞だけで決める）。
	// 常駐と `continuo abandon` は必ず渡すこと。絶対パスでなければ New が誤りを返す。
	BranchesPath string
}

// Manager は worktree の用意・再利用・身元ファイルの読み書き・封じ込め検査・後始末を行う。
//
// **New が workspace.root を作る**（3-20 の段1）。封じ込め検査は解決済みの root と
// 比較するので、root が存在しない状態では検査そのものが成立しない。
//
// **複数の goroutine から同時に呼んでよい。**turn ループは run ごとに goroutine を1つ持ち
// （3-8）、agent.max_concurrent_agents の既定は 2 なので、**1つの Manager を複数の run が
// 共有する。**守り方は次の3つである。
//
//   - after_run の実行済みの印は afterRunMu で守る
//   - **身元ファイルの読み書きは worktree ごとに直列化する**（identityMu）。
//     SetAgentName / IncrementTakeover / MarkCleanupDeferred / WriteIdentity は
//     読んで書き戻すので、守らないと、あとの書き込みが前の書き込みを消す
//   - **`info/exclude` の更新は共通ディレクトリごとに直列化する**（identityMu の別の鍵）。
//     1つのリポジトリの1本のファイルを、worktree ごとに触るためである
type Manager struct {
	cfg   config.Config
	herdr HerdrClient
	// loop は herdr の workspace の開け閉めを1つずつ行う（serial.go）。herdr が無ければ nil。
	loop         loop.Runner
	logger       *slog.Logger
	now          func() time.Time
	homeDir      string
	ghqList      GhqListFunc
	settingsRoot string
	// dirAccess と removeAll は、消し切れるかの確かめ（deletable.go）が使う口である。
	dirAccess DirAccessFunc
	removeAll func(path string) error

	// clonePaths は `ghq list -p -e <owner>/<repo>` の答えを短い間だけ覚える
	// （clonePathCacheTTL）。信頼の判定と、破壊的な git コマンドの宛先の検算が
	// issue ごとに ghq を起動するので、そのままではカンバンの件数ぶんプロセスが立つ。
	clonePaths *ttlCache[string]
	// trustResults は信頼の判定の結果を短い間だけ覚える（trustCacheTTL）。
	// **判定1回につき ghq と git を1本ずつ起動し `~/.claude.json` を読み直す**ので、
	// カンバンの項目ごとに呼ばれると費用が跳ね上がる（3-6）。
	trustResults *ttlCache[bool]
	// identityMu は身元ファイルと `info/exclude` の読んで書き戻す処理を鍵ごとに直列化する。
	// 鍵は identityLockKey / excludeLockKey が作る。
	identityMu *keyedMutex

	// resolvedRoot はこの continuo の worktree の根をシンボリックリンク解決した絶対パスである（3-20 の段2）。
	// この機械の ~/ghq の下は全部シンボリックリンクなので、素朴な文字列比較では
	// 封じ込め検査が必ず落ちる（3-22）。
	//
	// **ULID を渡したときは `<workspace.root>/<ULID>` である**（issue #369）。渡さなければ workspace.root そのもの。
	resolvedRoot string
	// baseRoot は workspace.root そのものをシンボリックリンク解決した絶対パスである（issue #369）。
	// ULID を渡さなければ resolvedRoot と同じ。**他の continuo の worktree を見分けるときだけ使う**（elsewhere.go）。
	baseRoot string
	// ulid はこの continuo の ULID である。空なら ULID の段を入れない。
	ulid string
	// branchesPath は branch の控えの絶対パスである。空なら控えを持たない（branches.go）。
	branchesPath string
	// branchesMu は branch の控えの読んで書き戻す処理を、このプロセスの中で直列化する。
	branchesMu sync.Mutex
	// statuslineLabel は statusline取得の workspace に貼る label である（herdr.StatuslineFetchLabelFor）。
	statuslineLabel string

	// afterRunMu は afterRunDone を守る排他である。
	// **2つの run が同時に終わると RunAfterRunOnce が同じ map へ同時に書く**ので、
	// これが無いと Go ランタイムが concurrent map write で落ちる。
	afterRunMu sync.Mutex
	// afterRunDone は、**いま進行中の run について** after_run を実行済みの worktree の
	// パスの集合である。「run が終わったときに1回だけ」（3-9 の段0）をこの層で担保する。
	//
	// **印は run 単位である。**worktree を再利用するということは、その issue が再び
	// dispatch されたということであり、**そこから先は別の run である**（3-18）。
	// そこで Prepare が worktree ごとの印を消す（BeginRun）。消さないと、2回目以降の
	// run で after_run が二度と実行されない。
	//
	// **プロセスを再起動すると消えるが、それでよい。**再起動をまたいで同じ run は続かない。
	afterRunDone map[string]bool
}

// New は Manager を組み立て、そのときに workspace.root を 0700 で作る（3-20 の段1）。
//
// **root を作るのは封じ込め検査より前でなければならない。**検査は root を
// filepath.EvalSymlinks で解決してから比較するので、root が無いと解決に失敗する。
//
// **workspace.identity_file がファイルの名前かどうかもここで確かめる**（3-18）。
// パスの区切りや `..` を含む値だと、身元ファイルが worktree の外側へ書かれる。
//
// opts: 設定・herdr クライアント・ログ・時刻・ホームディレクトリ・ghq の差し替え・
// issue ごとの設定ファイルの置き場所。
// 戻り値: 組み立てた Manager。workspace.root が空・相対パス・作成に失敗・解決に失敗した
// 場合、workspace.identity_file がファイルの名前でない場合、SettingsRoot が相対パスの
// 場合はエラーを返す。
func New(opts Options) (*Manager, error) {
	if err := ValidateIdentityFileName(opts.Config.Workspace.IdentityFile); err != nil {
		return nil, err
	}
	if opts.SettingsRoot != "" && !filepath.IsAbs(opts.SettingsRoot) {
		return nil, i18n.Errorf(i18n.KeyWorkspaceNewSettingsRootNotAbsolute, opts.SettingsRoot)
	}
	if opts.Herdr != nil && opts.Loop == nil {
		return nil, i18n.Errorf(i18n.KeyWorkspaceNewLoopMissing)
	}

	if opts.InstanceULID != "" && !instance.ValidULID(opts.InstanceULID) {
		return nil, i18n.Errorf(i18n.KeyWorkspaceNewInstanceULIDInvalid, opts.InstanceULID)
	}
	if opts.BranchesPath != "" && !filepath.IsAbs(opts.BranchesPath) {
		return nil, i18n.Errorf(i18n.KeyWorkspaceNewBranchesPathNotAbsolute, opts.BranchesPath)
	}

	baseRoot, err := EnsureRoot(opts.Config.Workspace.Root)
	if err != nil {
		return nil, err
	}
	resolvedRoot := baseRoot
	if opts.InstanceULID != "" {
		// **ULID の段も 0700 で作ってから解決する**（封じ込め検査は解決済みの根と比べるため）。
		// workspace.root を解決したあとに足すので、workspace.root がシンボリックリンクでも段はその先に入る。
		resolvedRoot, err = EnsureRoot(filepath.Join(baseRoot, opts.InstanceULID))
		if err != nil {
			return nil, err
		}
	}

	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	nowFunc := opts.Now
	if nowFunc == nil {
		nowFunc = time.Now
	}
	ghqList := opts.GhqList
	if ghqList == nil {
		// **接続先ホストは設定から取る**（設計 3-86）。Manager を組み立てる3箇所
		// （常駐・`continuo abandon`・`continuo doctor`）は、どれも Config を渡している。
		ghqList = GhqListForHost(opts.Config.Tracker.Provider.Host)
	}
	homeDir := opts.HomeDir
	if homeDir == "" {
		homeDir, err = os.UserHomeDir()
		if err != nil {
			return nil, i18n.Errorf(i18n.KeyWorkspaceNewHomeDirUnknown, err)
		}
	}

	access := opts.DirAccess
	if access == nil {
		access = dirAccess
	}
	removeAll := opts.RemoveAll
	if removeAll == nil {
		removeAll = os.RemoveAll
	}

	settingsRoot := opts.SettingsRoot
	if settingsRoot != "" {
		settingsRoot = filepath.Clean(settingsRoot)
	}

	// **どの `.claude.json` で信頼を判定するかを1回だけ残す**
	// （3-6）。HOME を差し替えた環境で起動すると判定の根拠ごと変わるので、
	// あとから「どのファイルを見ていたのか」を追えるようにしておく。**中身は出さない。**
	// **判定が実際に読むパス（claudeConfigPath と同じ claudedir.ConfigFile）を出す**（issue #369）。
	// `claude.config_dir` を書いた continuo では `<config_dir>/.claude.json` を読むので、
	// ホームの直下を出すと、見ていないファイルを名乗ることになる。
	claudeConfig, cfgErr := claudedir.ConfigFile(opts.Config.Claude.ConfigDir, homeDir)
	if cfgErr != nil {
		claudeConfig = filepath.Join(homeDir, ClaudeConfigFileName)
	}
	logger.Info("リポジトリの信頼はこのファイルで判定します", "claude_config", claudeConfig)

	return &Manager{
		cfg:             opts.Config,
		herdr:           opts.Herdr,
		loop:            managerLoop(opts),
		logger:          logger,
		now:             nowFunc,
		homeDir:         homeDir,
		ghqList:         ghqList,
		settingsRoot:    settingsRoot,
		dirAccess:       access,
		removeAll:       removeAll,
		clonePaths:      newTTLCache[string](clonePathCacheTTL, nowFunc),
		trustResults:    newTTLCache[bool](trustCacheTTL, nowFunc),
		identityMu:      newKeyedMutex(),
		resolvedRoot:    resolvedRoot,
		baseRoot:        baseRoot,
		ulid:            opts.InstanceULID,
		branchesPath:    cleanOrEmpty(opts.BranchesPath),
		statuslineLabel: herdr.StatuslineFetchLabelFor(opts.InstanceULID),
		afterRunDone:    map[string]bool{},
	}, nil
}

// ResolvedRoot は、この continuo の worktree の根（シンボリックリンクを解決した絶対パス）を返す。
// 封じ込め検査（CheckContainment）に渡す基準のパスである。
//
// **ULID を渡した Manager では `<workspace.root>/<ULID>` である**（issue #369）。この下だけが自分の worktree である。
func (m *Manager) ResolvedRoot() string { return m.resolvedRoot }

// BaseRoot は workspace.root そのもの（シンボリックリンクを解決した絶対パス）を返す（issue #369）。
// ULID を渡さない Manager では ResolvedRoot と同じである。
func (m *Manager) BaseRoot() string { return m.baseRoot }

// InstanceULID は、この Manager に渡した continuo の ULID を返す（渡していなければ空文字）。
func (m *Manager) InstanceULID() string { return m.ulid }

// IssueRef は worktree を用意するために必要な issue の情報である。
//
// **tracker.Issue そのものは受け取らない。**このパッケージはトラッカーを知らないため、
// 必要な項目だけを写した値で受け取る。
type IssueRef struct {
	// URL は issue の URL である。置き場所の <host> をここから取る（3-22）。
	// **空なら github.com を使う。**
	URL string
	// Identifier は `<owner>/<repo>#<番号>` の形の人間可読な名前である（身元ファイルに書く）。
	Identifier string
	// ProjectItemID は project item の ID である（身元ファイルに書く）。
	ProjectItemID string
	// Owner はリポジトリの所有者名である。branch 名と置き場所の組み立てに使う。
	Owner string
	// Repo はリポジトリ名である。
	Repo string
	// Number は GitHub issue の番号である。
	Number int
	// LinkedBranch は base に使うリンクされた branch の名前である（設計 3-22d）。
	//
	// **`origin/` は付いていない生の名前である**（`work/issue-42`）。base に据えるときに
	// `origin/` を足す。**空なら今までどおり**（設定の base → 既定 branch）に倒す。
	//
	// **トラッカーが「ちょうど1本で、issue と同じリポジトリ」と判定したときだけ入る。**
	// 0本・2本以上・別のリポジトリを指すリンクでは空である。
	LinkedBranch string
	// NativeRef はトラッカーのアダプタが入れた provider 固有の値である。
	// **このパッケージが読むのは "default_branch" の1キーだけである**
	// （herdr.worktree.base が null のときの base。3-22 の段4。
	// 「orchestrator は NativeRef の中身を解釈しない」の唯一の例外がここである）。
	NativeRef map[string]any
}

// cleanOrEmpty は空文字を空文字のまま返し、それ以外を filepath.Clean する（Clean は空文字を "." にするため）。
func cleanOrEmpty(path string) string {
	if path == "" {
		return ""
	}
	return filepath.Clean(path)
}

// managerLoop は Manager が持つ loop を決める。herdr を渡さない Manager は loop を持たない。
func managerLoop(opts Options) loop.Runner {
	if opts.Herdr == nil {
		return nil
	}
	return opts.Loop
}
