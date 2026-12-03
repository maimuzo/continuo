// Package orchestrator は continuo の中心である。カンバンを巡回して issue を dispatch し、
// run ごとに turn ループを回し、実行中の Status と worktree を照合して片付ける
// （docs/plans/continuo_design.md 3-4 / 3-5 / 3-8 / 3-16 / 3-21 / 3-25 / 3-27）。
//
// このパッケージが持つ状態は「実行中の一覧」1本だけである。
//
//	runs map[string]*runState   キーは project item の ID
//
// **これが「自分が取った」印であり、同時に「実行中の一覧」でもある**（設計 3-25）。
// 2つの集合を持たない。ディスクにもカンバンにも書かない（設計 3-4）。
//
// 巡回のループがやることは3つだけである（設計 3-8）。
//
//	候補を取る          … 空きスロットが尽きるまで dispatch する（着手の13段。3-16）
//	turn を送らせる      … NeedsPrompt が立った run の goroutine を起こす。**ブロックしない**
//	照合と片付け        … 実行中の Status を取り直し、worktree を照合する（3-9）
//
// **turn ループは run ごとの goroutine で動かす。**`agent.prompt` を wait つきで呼ぶと
// turn の終わりまで返らない（既定1時間）ので、巡回のループの中で同期的に呼んではならない。
package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/hookserver"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/instance"
	"github.com/maimuzo/continuo/internal/marginstatus"
	"github.com/maimuzo/continuo/internal/normalize"
	"github.com/maimuzo/continuo/internal/prompt"
	"github.com/maimuzo/continuo/internal/ratelimit"
	"github.com/maimuzo/continuo/internal/tracker"
	"github.com/maimuzo/continuo/internal/workspace"
)

// hook のイベント名である（設計 1-4 / 3-2）。
const (
	hookStop             = "Stop"
	hookUserPromptSubmit = "UserPromptSubmit"
	hookSubagentStop     = "SubagentStop"
	hookSubagentStart    = "SubagentStart"
	hookNotification     = "Notification"
	hookSessionStart     = "SessionStart"
	hookPreToolUse       = "PreToolUse"
	hookPostToolUse      = "PostToolUse"
)

// taskNotificationPrefix は Claude Code が自分自身に投入するプロンプトの目印である
// （設計 1-3 / 1-7）。**これで始まる UserPromptSubmit が来たら turn は続いている。**
const taskNotificationPrefix = "<task-notification>"

// transcript を読むときの待ちである（設計 3-25）。
const (
	// transcriptFirstWait は turn が終わってから transcript を読むまでの待ちである。
	// **`Stop` hook が走る時点では、その turn の最後の text ブロックがまだ書かれていない**
	// （13件すべてで未書き込み）。0.11 秒までには解消していたが、上限を測れていないので
	// 余裕を取って 0.5 秒にする。
	transcriptFirstWait = 500 * time.Millisecond
	// transcriptRetryWait は読み直しの間隔である。
	transcriptRetryWait = 100 * time.Millisecond
	// transcriptRetryCount は読み直しの回数の上限である。
	// **5回で諦める**（待つ合計は 0.5 + 0.5 = 1.0 秒）。それでも無ければ「表明なし」として
	// 扱い、次の turn で促す。
	transcriptRetryCount = 5
)

// baseRetryBackoff はリトライの指数バックオフの初項である（設計 3-21）。
// 上限は agent.max_retry_backoff_ms である。
const baseRetryBackoff = 5 * time.Second

// Tracker は orchestrator が使うトラッカーの操作である。
//
// ***tracker.Adapter がこれを満たす。**インタフェースにしてあるのは、巡回1回の
// リクエスト本数（設計 3-31 の3本）をテストから数えられるようにするためである。
type Tracker interface {
	// FetchIssuesByStates は候補を並び順のまま取る（設計 4-2）。
	FetchIssuesByStates(ctx context.Context, states []string) ([]tracker.Issue, error)
	// FetchIssuesByIDs は ID 指定で取り直す。
	// **「いまの Status を書いたのは誰か」（timeline）も一緒に取る**（設計 3-54）。
	FetchIssuesByIDs(ctx context.Context, ids []string) ([]tracker.Issue, error)
	// FetchIssuesByIDsWithoutTimeline は ID 指定で取り直すが、
	// **「いまの Status を書いたのは誰か」は取らない**（設計 3-61）。
	//
	// **どちらを呼ぶかは、その呼び出し元が `Issue.StatusChangedBy` /
	// `Issue.StatusChangedByAutomation` を読むかどうかだけで決まる。**
	// **6つの呼び出し元の内訳は次のとおりである。呼び出し元を足すときは、この表も足すこと。**
	//
	//	読む     reconcileRunning       終端と引き渡しの Status を待つかと、止めるときの案内を決める（reconcile.go）
	//	読む     handleTurnEnd          止めるときの案内を turn の終わりに決める（refreshIssue に真を渡す。lifecycle.go）
	//	読まない finishRunClaimed       片付けてよいかを Status だけで決める（refreshIssue に偽を渡す。lifecycle.go）
	//	読まない reconcileWorktrees     取り残された worktree を片付けてよいかを Status だけで決める（reconcile.go）
	//	読まない dispatchStatusAllowed  着手してよいかを Status だけで決める（dispatch.go）
	//	読まない refetchByIdentities    復元のときに Status と識別子だけを見る（restore.go）
	//
	// **「読まない」に timeline を渡さなくてよいのは、判断が要る場所へ届く写しが
	// 必ず「読む」側の取り直しで上書きされるからである。**知らない Status の判断
	// （`handleUnknownState` / `finishRunUnknownState`）へ入る直前には、
	// `reconcileRunning` か `handleTurnEnd` の `rs.setIssue` が必ず通っている。
	FetchIssuesByIDsWithoutTimeline(ctx context.Context, ids []string) ([]tracker.Issue, error)
	// FetchIssueByIdentifier は `<owner>/<repo>#<番号>` で1件引く（設計 3-25）。
	// **見つからないことをエラーにしない。**
	FetchIssueByIdentifier(ctx context.Context, identifier string) (tracker.Issue, bool, error)
	// UpdateStatus は Status を書き換える。**書く前に必ず ID 指定で取り直す**（設計 3-4）。
	// **戻り値の Previous がその取り直した値である。**「何から動かしたか」を issue へ
	// 書くのはこの値であって、巡回で読んだ値ではない（設計 3-29）。
	UpdateStatus(ctx context.Context, itemID, targetState string, blockedStates []string) (tracker.StatusWrite, error)
	// FetchComments は issue のコメントを取る（エージェントが書いたかの判別に使う）。
	// **selfLogin は continuo が使う gh の持ち主である**（設計 3-65）。印と併せて投稿者を
	// 見るために渡す。**空文字なら投稿者を照合せず、印だけで判別する。**
	FetchComments(ctx context.Context, issueNodeID string, cfg config.TrackerProviderCommentsConfig, markers config.TrackerCommentsConfig, selfLogin string) ([]tracker.Comment, error)
	// PostComment は continuo 自身のコメントを書く。
	// **continuo が書くコメントは、self_marker（空でないとき）か `<!-- continuo:` の印で始まる**
	// （設計 3-29。Claude Code を閉じた記録は後者。設計 3-85）。成果の要約は書かない。
	PostComment(ctx context.Context, issueNodeID, body, selfMarker string) (*tracker.Comment, error)
	// FetchAllComments は issue のコメントを1件残らず取る（設計 3-77a）。
	// **持ち回りの印が付いたコメントも落とさない。**担当の持ち回りの判定はこれを読む。
	FetchAllComments(ctx context.Context, issueNodeID string, cfg config.TrackerProviderCommentsConfig) ([]tracker.Comment, bool, error)
	// FetchRelayComments は、人間のコメントを最初のメッセージに付けて渡すためにコメントを1件残らず取る
	// （設計 3-85。issue #246）。**投稿者の立場と、隠されているかも取る**（relay 専用の問い合わせ）。
	// 2つ目の戻り値は、ページ数の上限で古い側を読み切れなかったら true である。
	FetchRelayComments(ctx context.Context, issueNodeID string) ([]tracker.Comment, bool, error)
	// FetchViewer は、いま使っているトークンの持ち主を返す（設計 3-77b）。
	// **自分のログイン名で書かれた印は、投稿者の立場を確かめずに数える**ために使う（issue #369）。
	FetchViewer(ctx context.Context) (tracker.Assignee, error)
	// LookupAssigneeField は担当continuo の欄と選択肢を読む（issue #369）。
	//
	// **issue の担当者（assignee）は読みも書きもしない。**担当は担当continuo の欄の値で決める。
	LookupAssigneeField(ctx context.Context) (tracker.AssigneeFieldLookup, error)
	// FetchAssigneeValues はカンバンの全部の item の担当continuo の値を読む（起動時の控えの作り直し）。
	FetchAssigneeValues(ctx context.Context) (tracker.AssigneeValues, error)
	// FetchAssigneeValuesByItemIDs は名指しした item の担当continuo の値を読む（巡回ごと・書く直前）。
	FetchAssigneeValuesByItemIDs(ctx context.Context, itemIDs []string) ([]tracker.AssigneeItemValue, error)
	// SetAssigneeValue は item の担当continuo の値を、その選択肢にする。
	SetAssigneeValue(ctx context.Context, itemID, optionID string) error
	// ClearAssigneeValue は item の担当continuo の値を空にする。
	ClearAssigneeValue(ctx context.Context, itemID string) error
	// ApplyAssigneeOptions は担当continuo の欄の選択肢を足す・外す（欄が無ければ作る）。
	ApplyAssigneeOptions(ctx context.Context, change tracker.AssigneeOptionChange) (tracker.AssigneeOptionWrite, error)
	// ConsolidateOwnAssigneeOptions は、自分の ULID の選択肢を、いまの表示名の1つにまとめる。
	ConsolidateOwnAssigneeOptions(ctx context.Context, ulid string, keep tracker.AssigneeOptionSpec) (tracker.AssigneeConsolidation, error)
	// CommentAuthorAssociation はコメントの投稿者の立場（author_association）を REST で読む。
	CommentAuthorAssociation(ctx context.Context, owner, repo, commentURL string) (string, error)
	// VerifyStatusOptions は Status の選択肢名がまだ設定と一致するかを検査し直す（設計 3-6）。
	VerifyStatusOptions(ctx context.Context, cfg config.TrackerConfig) error
	// StatusOptionNames はカンバン側の Status の選択肢名を全部返す（設計 3-83）。
	//
	// **`tracker.direct_chat_state` がカンバンに在るかを、候補を取りに行く前に見るために要る。**
	// **在らない名前を `FetchIssuesByStates` へ渡すと、その巡回の dispatch が丸ごと落ちる**
	// （カンバンに無い Status 名は0件ではなくエラーとして返るため）。
	//
	// **Bootstrap を通す前は nil が返る。**そのときは「まだ分からない」として扱い、
	// 候補の一覧へは足さない。
	StatusOptionNames() []string
}

// HerdrClient は orchestrator が使う herdr の socket API の部分集合である。
//
// ***herdr.Client がこれを満たす。**
// **`pane.split` と `tab.create` は含めない**（設計 4-5。1 worktree = 1 workspace）。
// `worktree.open` が作った workspace の pane を `pane.list` で引いて使う。
type HerdrClient interface {
	// PaneList は workspace の pane を引く（設計 3-16 の段8）。
	PaneList(ctx context.Context, params herdr.PaneListParams) (*herdr.PaneListResult, error)
	// WorkspaceList は workspace の一覧を引く（設計 3-83c の門4。worktree を開いている workspace を引く）。
	WorkspaceList(ctx context.Context) (*herdr.WorkspaceListResult, error)
	// WorktreeOpen は既にある worktree を workspace として開く。
	// **orchestrator からは呼ばない。**`worktree.open` は、statusline取得の workspace が
	// issue の親にされないよう loop を通すので、workspace の Manager からだけ呼ぶ（issue #284。
	// 着手の段7 と片付け）。ここから直に呼ぶと loop の押さえを素通りする。
	WorktreeOpen(ctx context.Context, params herdr.WorktreeOpenParams) (*herdr.WorktreeOpenResult, error)
	// PaneRename は pane の label に `owner/repo/issues/N` を書く（設計 3-3）。
	// **人間が herdr の画面で pane を見分けるための表示名である。**continuo は読み戻さない。
	PaneRename(ctx context.Context, params herdr.PaneRenameParams) (*herdr.PaneRenameResult, error)
	// PaneClose は pane を閉じる。**worker を止める唯一の手段である**（設計 3-5）。
	PaneClose(ctx context.Context, params herdr.PaneCloseParams) (*herdr.PaneCloseResult, error)
	// AgentStartWithRetry は agent を起動する（agent_pane_busy をリトライする。設計 2-1）。
	AgentStartWithRetry(ctx context.Context, params herdr.AgentStartParams, budget, delay time.Duration) (*herdr.AgentStartResult, error)
	// AgentPrompt はプロンプトを送る。**wait つきで送る**（設計 3-2）。
	AgentPrompt(ctx context.Context, params herdr.AgentPromptParams) (*herdr.AgentPromptResult, error)
	// AgentWait は agent の状態が落ち着くまで待つ。**単独では turn の終わりを待てない**（設計 3-2）。
	AgentWait(ctx context.Context, params herdr.AgentWaitParams) (*herdr.AgentWaitResult, error)
	// AgentGet は agent の状態を読む（stall の判定と起動の確認）。
	AgentGet(ctx context.Context, params herdr.AgentGetParams) (*herdr.AgentGetResult, error)
	// AgentList は agent の一覧を読む（agent 名の重複の検査）。
	AgentList(ctx context.Context) (*herdr.AgentListResult, error)
	// AgentSendKeys は agent にキーを送る。**blocked のとき `["esc"]` を送る**（設計 3-11）。
	AgentSendKeys(ctx context.Context, params herdr.AgentSendKeysParams) error
	// PaneProcessInfo は pane のシェルと前面のプロセスを読む（issue #369。`claude.config_dir` を書いたときだけ呼ぶ）。
	PaneProcessInfo(ctx context.Context, params herdr.PaneProcessInfoParams) (*herdr.PaneProcessInfoResult, error)
	// PaneSendText は pane へ文字をそのまま送る（issue #369。`export CLAUDE_CONFIG_DIR=…` を送る）。
	PaneSendText(ctx context.Context, params herdr.PaneSendTextParams) (*herdr.PaneSendTextResult, error)
	// PaneWaitForOutput は pane の出力に印の行が出るのを待つ（issue #369。送った値の読み戻し）。
	PaneWaitForOutput(ctx context.Context, params herdr.PaneWaitForOutputParams) (*herdr.PaneWaitForOutputResult, error)
	// AgentRead は agent の画面を読む。**確認の画面で止まったときに、閉じる前に1回だけ読む**
	// （設計 3-11。issue #347）。入力は送らない。
	AgentRead(ctx context.Context, params herdr.AgentReadParams) (*herdr.AgentReadResult, error)
}

// **本番の実装がこの2つのインタフェースを満たすことを、コンパイル時に確かめる。**
//
// **テストはテスト用トラッカー mockと stub しか渡さない。**`cmd/continuo` から本物の型を渡す
// 経路は第7段階で作るので、この表明が無いと、それまでシグネチャがずれても誰も気づかない。
var (
	_ Tracker     = (*tracker.Adapter)(nil)
	_ HerdrClient = (*herdr.Client)(nil)
)

// GHAuthCheckFunc は `gh` の認証がまだ有効かを検査する関数である（設計 3-6）。
//
// **毎巡回では呼ばない。**`tracker.verify_states_every`（既定20巡回に1回）の頻度で呼ぶ。
// **毎巡回で外部プロセスを起動しない。**
//
// ctx: 呼び出しに適用するコンテキスト。
// 戻り値: 認証が有効なら nil。失敗したらその巡回の dispatch を飛ばす（実行中の照合は止めない）。
type GHAuthCheckFunc func(ctx context.Context) error

// ghLoginTimeout は「gh の持ち主」を取る外部プロセスに掛ける期限である（設計 3-65）。
//
// **取れなくても起動は止めない**ので、長く待つ意味が無い。
const ghLoginTimeout = 10 * time.Second

// ghLoginRetryInterval は、持ち主を取れなかったあと次に取り直すまでの間隔である（設計 3-65）。
//
// **取れるまで取り直す。**1回で諦めると、`gh api` に一度届かなかっただけで、
// **プロセスが生きている間ずっと印だけの判定に戻る。**常駐して何日も経つと、
// そのことに気づく手掛かりが起動直後の1行しか残らない。
//
// **毎巡回では取り直さない**（既定の巡回は30秒に1回）。取り直しは外部プロセスの起動であり、
// 期限（ghLoginTimeout）ぶん巡回そのものを遅らせる。
const ghLoginRetryInterval = 5 * time.Minute

// Options は Orchestrator を組み立てるための入力である。
type Options struct {
	// Config は WORKFLOW.md の front matter である。
	Config config.Config
	// ConfigPath は読み直す WORKFLOW.md の絶対パスである（設計 3-24）。
	//
	// **空なら読み直さない。**テストは渡さないので、渡していないテストの挙動は変わらない。
	// **絶対パスでなければ読み直しを行わない**（config.Load が相対パスを受け付けない）。
	ConfigPath string
	// ConfigFile は、ファイルから読んだままの設定である（**CLI の上書きが入っていないもの**）。
	//
	// **「読み直しても効かない項目」を出すときの比較の相手になる。**
	// `Config` と比べると、`--port` の上書きのせいで
	// **利用者が1バイトも触っていない `server.port` が毎回「効きません」に出る。**
	// **nil なら Config で代用する。**
	ConfigFile *config.Config
	// Prompt は1回目に送る指示書の断片である（設計 5-3 / 5-3c）。
	//
	// **組み込みの前半・固有・組み込みの後半の3つを、この順に持っている。**
	// 組み立てるのは internal/prompt の Build であり、**呼ぶのは常駐プロセスの起動である。**
	Prompt prompt.Fragments
	// Tracker はカンバンの読み書きである。必須。
	Tracker Tracker
	// Herdr は herdr の socket API のクライアントである。必須。
	Herdr HerdrClient
	// Workspace は worktree の用意と片付けである。必須。
	Workspace *workspace.Manager
	// RateLimit は usage APIの読み取りである（`rate_limit.source: oauth_usage_api`
	// のとき。issue #284）。**nil なら usage API を読まない**（テストの多くは渡さない）。
	RateLimit *ratelimit.Reader
	// StatuslineSocketPath は使用率を受ける socket（sl.sock）の絶対パスである（issue #284）。
	// issue ごとの設定ファイルと statusline取得用の設定ファイルの `statusLine` に埋め込む。
	// **空なら statusLine を書かず、statusline取得も開かない**（テストの多くは渡さない）。
	StatuslineSocketPath string
	// HookSocketPath は hook を受ける socket の絶対パスである（設定ファイルに埋め込む）。必須。
	// `<socket の置き場所>/<ULID>/hooks.sock` である（issue #369。internal/socketpath の Prepare）。
	HookSocketPath string
	// StateDir は `.continuo_state/` の絶対パスである（issue #369。internal/instance の Paths.StateDir）。
	//
	// **issue ごとの設定ファイル・hook の逃がし先（`--pending-dir`）・system-prompt.md・quota.json・
	// margin-status・plugins/・statusline-fetch/ は、すべてこの下に置く。**socket の置き場所からは導かない
	// （socket は `.continuo_state/` に置かない。パスの長さの上限のため）。
	//
	// **空なら filepath.Dir(HookSocketPath) を使う。**これはテストのための口であり、本番（internal/daemon）は
	// 必ず渡す。空のまま本番で動くと、`.continuo_state/` ではなく socket の隣へ書く。
	StateDir string
	// Instance はこの continuo の ULID・表示名・置き場所である（issue #369）。
	//
	// **nil ならテストのための既定である**（ULID を使う処理は自分の選択肢を1つも持たないものとして動く）。
	// 本番（internal/daemon）は必ず渡す。
	Instance *instance.Instance
	// ContinuoPath は `continuo hook` を起動する実行ファイルの絶対パスである。
	// 空なら os.Executable() の結果を使う。
	ContinuoPath string
	// Logger はログの出力先である。nil なら slog.Default() を使う。
	Logger *slog.Logger
	// Now は現在時刻を返す関数である。nil なら time.Now を使う。
	Now func() time.Time
	// NewSessionUUID は Claude Code のセッション UUID を採番する関数である。
	// nil なら crypto/rand で v4 の UUID を作る。**使い回してはならない**（設計 3-3）。
	NewSessionUUID func() (string, error)
	// GHAuthCheck は `gh` の認証の検査である。nil なら検査しない。
	GHAuthCheck GHAuthCheckFunc
	// GHLogin は「continuo が使う gh の持ち主」を取る関数である（設計 3-65）。
	//
	// **nil なら `gh api --hostname <接続先ホスト> user --jq .login`（tracker.GHAPIUserLoginForHost）を使う。**
	// **テストは偽の関数を渡して外部プロセスの起動を避けること。**
	GHLogin tracker.GHLoginFunc
	// TranscriptRoot は hook が渡す `transcript_path` を受け入れる根である。
	//
	// **空なら `~/.claude/projects` を使う**（Claude Code が transcript を書く場所。設計 3-15）。
	// **この外を指す `transcript_path` は捨てる。**hook の中身はエージェントが
	// 書き換えられる外部入力であり、別の run の transcript や任意のファイルを
	// 読ませる経路になる。テストが一時ディレクトリを渡せるようにしてある。
	TranscriptRoot string
}

// Orchestrator は巡回・dispatch・turn ループ・照合・リトライ・stall 検知を持つ。
type Orchestrator struct {
	// cfg は組み立てのときに固まる設定である。**走っている間は1バイトも変わらない。**
	//
	// **読み直しでここを差し替えてはならない。**多数の goroutine が錠なしで読んでおり、
	// `[]string` や `map` を持つので代入は不可分ではない。
	// **走行中に変えてよいキーは reloadable が持つ**（設計 3-24）。
	cfg             config.Config
	promptFragments prompt.Fragments
	tracker         Tracker
	herdr           HerdrClient
	ws              *workspace.Manager
	// rl は usage API の読み取りである（issue #284）。nil なら読まない。
	rl *ratelimit.Reader
	// relayTimeout は、最初のメッセージの直前にコメントを読む処理全体の期限である（設計 3-85）。
	// **0 以下なら relayFetchTimeout（60秒）を使う。**テストが短く差し替える。
	relayTimeout time.Duration
	// slSocketPath は使用率を受ける socket（sl.sock）の絶対パスである（issue #284）。空なら使わない。
	slSocketPath string
	// slDisabled は statusline を使えなくした印である（sl.sock を開けなかったとき。DisableStatusline）。
	// **立っていれば statusLine を書かず、statusline取得も開かない**（issue #284）。
	slDisabled atomic.Bool
	socketPath string
	// stateDir は `.continuo_state/` の絶対パスである（issue #369。Options.StateDir）。
	stateDir string
	// inst はこの continuo の ULID・表示名・置き場所である（issue #369。nil ならテストの既定）。
	inst *instance.Instance
	// assignees は担当continuo の欄について持つ状態である（issue #369。assignee.go）。
	assignees      assigneeBook
	continuoPath   string
	transcriptRoot string
	// configDirNotPassedWarned は「CLAUDE_CONFIG_DIR が pane に届いていない」を1度書いた印である（issue #369。hookinput.go）。
	configDirNotPassedWarned atomic.Bool
	// paneEnvOpts は pane へ CLAUDE_CONFIG_DIR を渡すときの予算と間隔である（issue #369。claudeconfigdir.go）。
	// ゼロ値なら herdr の既定（30秒・500ms）。テストだけが SetPaneEnvOptionsForTest で縮める。
	paneEnvOpts    herdr.PaneEnvOptions
	logger         *slog.Logger
	now            func() time.Time
	newSessionUUID func() (string, error)
	ghAuthCheck    GHAuthCheckFunc
	// ghLogin は「continuo が使う gh の持ち主」を取る関数である（設計 3-65）。
	ghLogin tracker.GHLoginFunc
	// ghLoginAttemptMu は取得そのものを1本に絞る。**外部プロセスを同時に何本も起こさない。**
	//
	// **状態を守る `ghLoginMu` と分ける。**取得は外部プロセスの実行なので
	// 最大 ghLoginTimeout だけ掛かる。同じ錠で状態も守ると、その間ずっと
	// 「取れているか」を読む側（`ghLoginName`）まで待たされる。
	ghLoginAttemptMu sync.Mutex
	// ghLoginMu は selfLogin と取得の失敗の記録を守る。
	//
	// **`mu`（runs / sessions を守るもの）と分ける。**持ち主は turn ループの goroutine から
	// 読むので、`mu` を持ったまま入る経路と重なると相互待ちになりうる。
	ghLoginMu sync.Mutex
	// selfLogin は取れた持ち主のログイン名である。**空文字は「取れていない」を表し、
	// そのときは印だけで判定する形に落ちる**（設計 3-65）。
	selfLogin string
	// ghLoginFailures は持ち主を取れなかった回数である（取れた時点で数えるのをやめる）。
	// **失敗が続いていることをログに書くために持つ。**
	ghLoginFailures int
	// ghLoginFirstFailedAt は最初に取れなかった時刻である。ゼロ値なら1回も失敗していない。
	ghLoginFirstFailedAt time.Time
	// ghLoginLastTriedAt は最後に取得を試みた時刻である。
	// **ghLoginRetryInterval を空けてから取り直すために持つ。**
	ghLoginLastTriedAt time.Time
	// knownStateNames は continuo が意味を知っている Status 名の一覧である（設計 3-50）。
	//
	// **設定から作る値であり、走っている間は変わらない。**巡回のたびに作り直すと、
	// 実行中の run 1件ごとに確保と整列をやり直すことになる（`reconcileRunning` は
	// run ごとに `isKnownState` を引く）。**組み立てのときに1度だけ計算して持つ。**
	knownStateNames []string

	// configPath は読み直す WORKFLOW.md の絶対パスである（設計 3-24）。
	// **空なら読み直さない。**
	configPath string
	// reloadable は、走っている最中に差し替える設定である（設計 3-24）。
	//
	// **多数の goroutine が読むので atomic で持つ**（internal/i18n の Catalog と同じ形）。
	// **cfg とは別に持つ。**あちらは組み立てのときに固まり、以後1バイトも変わらない。
	// **New が必ず初期値を入れる。**入れ忘れると、読む6箇所が nil 参照でプロセスごと落ちる。
	reloadable atomic.Pointer[config.Reloadable]

	// reloadMu は configStamp と reloadNote を守る。
	//
	// **巡回のループだけが触るが、Tick はテストから直に呼ばれる。**
	// **`mu`（runs / sessions を守るもの）と分けている。**読み直しは `mu` を1度も取らない。
	reloadMu sync.Mutex
	// configStamp は最後に読んだ WORKFLOW.md の印である。
	configStamp config.FileStamp
	// baseline は、最後に読み込んだ WORKFLOW.md の中身そのものである。
	//
	// **「読み直しても効かない項目」は、これと比べて出す。**
	// **`cfg` と比べてはならない。**あちらは CLI の `--port` の上書きが入っており
	// （daemon が `config.Load` のあとに書き換える）、**利用者が1バイトも触っていない
	// `server.port` が毎回「効きません」に出る。**
	baseline config.Config
	// reloadNote は、前の巡回で出した読み直しの知らせである（成功・失敗のどちらも）。
	//
	// **同じ知らせを出し続けない。**巡回の間隔の既定は30秒であり、壊れたファイルを
	// 保存したまま席を立つと、同じ WARN が永久に流れる。
	reloadNote string

	// quotaMu は使用率の保管値（quota）を守る（issue #284。quota.go）。
	// **mu とは別にする。**hook の受け取りと錠を取り合わない。錠の順は mu → quotaMu と、
	// quotaWriteMu → quotaMu だけである。
	quotaMu sync.Mutex
	// quota は使用率の保管値である。
	quota quotaStore
	// quotaWriteMu は quota.json の書き込みを1本にする（最後に書かれるのが最新の写しになる）。
	quotaWriteMu sync.Mutex
	// quotaPath は quota.json の絶対パスである。空なら置かない。
	quotaPath string
	// marginStatusPath は margin-status の絶対パスである（issue #262。設計 3-27a）。空なら書かない。
	//
	// **`internal/marginstatus` の `Path` で決める。**システムプロンプトへパスを入れる `RenderData` も
	// 同じ関数を呼ぶので、指示書が指すパスと、本体が書くパスはずれない。
	// **空の機械（`rate_limit.source: none`）では、切り上げの判定も行わない**（もともと使用率が無い）。
	marginStatusPath string
	// marginStatusWarnOnce は、margin-status を書けなかったときの Warn を1回だけ出すためのものである。
	marginStatusWarnOnce sync.Once
	// statuslineNotify は、statusline取得で値が届いたことを巡回のループへ知らせる（容量1）。
	statuslineNotify chan struct{}
	// fetchListMu は statusline取得の閉じ残しの一覧の読み書きを1本にする。
	fetchListMu sync.Mutex

	// mu は runs / sessions / notified / tickCount を守る。
	mu sync.Mutex
	// runs は「自分が取った」印であり「実行中の一覧」でもある（設計 3-10 / 3-25）。
	// キーは project item の ID。
	runs map[string]*runState
	// sessions は Claude Code のセッション UUID から run を引く索引である。
	// hook はどの run のものかを session_id でしか名乗らない（設計 3-2）。
	sessions map[string]*runState
	// notified は未信頼のリポジトリへコメントした時刻である（設計 3-6）。
	// **キーは `<owner>/<repo>` である。**issue ごとではない。
	// 素朴に issue ごとにすると、30秒ごとに永久にコメントが積まれる。
	notified map[string]time.Time
	// labelSkipped は、必須のラベルが足りずに飛ばしたことを知らせ済みの issue である
	// （issue #134。キーは project item の ID）。
	//
	// **ログを1回だけにするためだけに持つ。**判定には1度も使わない。
	labelSkipped map[string]struct{}
	// gated は、着手の関門で止めた issue の記録である（issue #134 / #136 / #140）。
	// キーは project item の ID。**mu が守る。**
	//
	// **判定には1度も使わない。**ダッシュボードと「案内を1回だけ」のためだけに持つ。
	// **`runs` に相乗りしない。**あちらは「印＝実行中」であり、入れると
	// 空きスロットの数え方（`freeSlotBlocker`）と重複判定（`lookupRunByID`）の両方が壊れる。
	gated map[string]*gateNote
	// failures は issue（project item の ID）ごとの失敗の記録である。
	//
	// **印（runs）の外に置く。**印は run が終わると消えるので、そこに数えていると
	// 「同じ理由で必ず失敗する issue」を次の巡回が0回目として拾い直してしまう。
	// **永続化はしない**（再起動したら数え直す。設計の方針）。
	failures map[string]*failureNote
	// tokenTotals は run をまたぐトークンの累計である（issue #238）。**mu が守る。**
	//
	// **「この continuo が起動してから、turn の終わりに読み取った transcript の合計」である。**
	// **引き継いだ run（`Adopt`）では、起動より前に書かれた分も含む。**
	// **走行中の turn の分はまだ入っていない**（集計は turn の終わりにしか走らない）。
	// **メモリだけに持つ。**再起動すると0へ戻る。
	//
	// **`runs` に相乗りできない。**印は run が終わると `release` で消え、そのトークンも
	// 一緒に消える。**そのため、いままで画面の合計は「いま走っている run」だけを足していた。**
	// 作りは docs/plans/impl/09_dashboard.md の「run をまたぐ累計」にある。
	tokenTotals TokenUsage
	// tokenLedger は「最後に累計へ計上した内容」である（issue #238）。**mu が守る。**
	// **キーは issue の識別子（`<owner>/<repo>#<番号>`）である。project item の ID ではない。**
	//
	// **item の ID にすると、ボードから外して載せ直したときに鍵が変わりうる。**
	// continuo 自身が「続きを進めたいならカンバンへ戻してください。worktree は残してあります」と
	// 案内している（lifecycle.go の `noteMissingItem`）ので、その操作は起きる。
	// **鍵が変われば台帳の項目が孤児になり、同じ transcript が最初から全部足される。**
	//
	// **`release` では消さない。**引き渡しのあと同じセッションへ `--resume` で復帰する経路が
	// あり、消すと二重に数える。**消すのは worktree を消したときだけである**
	// （`forgetTokenLedger`）。**したがって上限は無い。**worktree を消さずに手放した issue
	// （引き渡し・失敗）の数だけ増える。1件あたりは識別子とパスの文字列2本と int 5本である。
	tokenLedger map[string]tokenLedgerEntry
	// tickCount は巡回した回数である（verify_states_every の判定に使う）。
	tickCount int
	// directChatMissingNoted は「tracker.direct_chat_state の選択肢がカンバンに無い」を
	// 既に知らせたかどうかである（設計 3-83）。**1回だけ出す。**
	// 選択肢は人間がカンバンを触ったときにしか増えないので、毎巡回で言い直す意味が無い。
	directChatMissingNoted bool
	// closeSet は「agent 名を問わず閉じる worktree の集合」である（設計 3-83f の表の最後から2行目）。
	// **キーは project item の ID、値はその worktree の絶対パス。mu が守る。メモリだけに持つ。**
	//
	// **入れるのは3つである。**復元で取り直しに失敗した worktree・復元で herdr の一覧を
	// 取れなかった worktree・`reconcileWorktrees` が見たときに印を持たずに Status が
	// `direct_chat_state` だった worktree。
	// **入れないと、**取り残しの処理（3-9 の手順7b）は agent 名の無い pane を飛ばすので、
	// 戻したときの着手がその pane をそのまま使い、herdr が登録していない生きた Claude Code の
	// 入力欄へ `claude --resume …` を送る。
	closeSet map[string]string
	// deferNoticeTried は「片付けを見送った通知の投稿を、この process が試みた worktree の集合」である
	// （設計 3-9 の手順2c）。**キーは worktree の絶対パス。mu が守る。メモリだけに持つ。**
	//
	// **巡回（`reconcileWorktrees`）からの投稿をやり直さないために持つ。**投稿がエラーを返しても、
	// 書かれなかったとは限らない（設計 3-85）。成否に関わらず、試みた時点で入れる。
	// **外すのは2つのときだけである。**その worktree に着手したとき・走査に出てこなくなったとき。
	deferNoticeTried map[string]struct{}
	// cleanupStreaks は、worktree が巡回で続けて片付かなかった記録である（設計 3-9 の手順2c。issue #359）。
	// **キーは worktree の絶対パス。mu が守る。メモリだけに持つ。**
	cleanupStreaks map[string]*cleanupStreak
	// cleanupErrors は、片付けのエラーの控えである（キーと守り方は同じ）。
	cleanupErrors map[string]cleanupError
	// directChatSetupFailures は、direct chat の用意（設計 3-83d の用意の段2）が落ちた記録である
	// （キーは project item の ID。**mu が守る。メモリだけに持つ**）。
	//
	// **通常の着手の失敗の記録（`failures`）とは混ぜない。**混ぜると、通常の着手で失敗が積もった
	// issue（人間がまさに引き取りたいもの）が、用意の1回の失敗で上限を超えて `failure_state` へ落ちる。
	directChatSetupFailures map[string]*directChatSetupFailure
	// directChatAssigneeWriting は、担当continuo が自分ではない direct chat のカードへ書く経路（設計 3-83h）が
	// 走っている最中の issue の集合である（キーは project item の ID。**mu が守る。メモリだけに持つ**）。
	// **立っているあいだは次の書き込みを立てない**（2本が並ぶと、コメントが2件付きうる）。
	directChatAssigneeWriting map[string]bool
	// viewer はいま使っているトークンの持ち主である（設計 3-77b）。
	//
	// **一度取れたら取り直さない。**持ち主が変わるのは `gh auth switch` を人間が
	// 叩いたときだけで、その操作は continuo を止めずに行うものではない。
	viewer tracker.Assignee
	// viewerLastTriedAt は、持ち主を最後に取りに行った時刻である（設計 3-77b）。
	//
	// **取れなかったときに `ghLoginRetryInterval` を空けるために持つ。**
	// 空けないと、`gh` が落ちているあいだ**巡回の候補ごとに GraphQL を1本ずつ投げる。**
	viewerLastTriedAt time.Time
	// handoffFetches は、いまの巡回で持ち回りのためにコメントを読んだ issue の数である
	// （設計 3-77a）。**巡回の頭で 0 に戻す。**
	handoffFetches int

	// wg は run ごとの turn ループの goroutine を数える。Close が待ち合わせる。
	wg sync.WaitGroup
	// shutdown は Close が閉じるコンテキストである。
	//
	// **turn ループの待ちには期限が無い**（`claude.turn_timeout_ms` は turn の総実行時間の
	// 上限ではない。設計 3-21）。呼び出し側の ctx が終わらないまま Close だけを呼ばれると、
	// `Stop` hook を待っている goroutine が永久に返らず、Close も返らない。
	// **turn ループの ctx はこれと呼び出し側の ctx の両方で終わる。**
	shutdown context.Context
	// shutdownCancel は shutdown を終わらせる。Close が呼ぶ。
	shutdownCancel context.CancelFunc
}

// New は Orchestrator を組み立てる。
//
// opts: 設定・トラッカー・herdr・workspace・socket のパス・ログ。
// 戻り値: 組み立てた Orchestrator。Tracker / Herdr / Workspace が nil の場合、
// **Config に Status 名が1つも無い場合**、HookSocketPath が空または絶対パスでない場合、
// `continuo` の実行ファイルの場所を決められない場合はエラーを返す。
func New(opts Options) (*Orchestrator, error) {
	if opts.Tracker == nil {
		return nil, errors.New("トラッカーのアダプタ（Tracker）が nil です")
	}
	if opts.Herdr == nil {
		return nil, errors.New("herdr のクライアント（Herdr）が nil です")
	}
	if opts.Workspace == nil {
		return nil, errors.New("worktree の管理（Workspace）が nil です")
	}
	if opts.HookSocketPath == "" || !filepath.IsAbs(opts.HookSocketPath) {
		return nil, fmt.Errorf(
			"hook を受ける socket のパス %q が絶対パスではありません（設定ファイルへ埋め込めない）",
			opts.HookSocketPath)
	}
	// **知っている Status の一覧は組み立てのときに1度だけ計算する**（`knownStateNames`）。
	// **計算に使う設定が空のまま渡されても、いままでは黙って通っていた。**
	// 1つも取れないと、continuo は**カンバン上のどの Status も「知らない Status」と判定し、
	// 着手した run を片端から止める。**しかも止めた理由には「いま知っているのは です」と
	// 空欄が出るだけで、原因が読み取れない。
	// **他の必須の依存と同じく、ここで名前つきのエラーにする。**
	knownStateNames := config.KnownStates(opts.Config.Tracker)
	// **門は `RequiredBoardStates` で数える**（設計 3-83）。
	//
	// **`KnownStates` で数えてはならない。**`tracker.direct_chat_state` の既定は
	// `"Direct Chat"` なので、他の Status を全部空にした設定でも1件返ってしまい、
	// **この門が二度と発火しない。**`RequiredBoardStates` はそこから direct chat だけを
	// 差し引くので、「continuo が実際に動かす Status」の件数になる。
	if len(config.RequiredBoardStates(opts.Config.Tracker)) == 0 {
		return nil, errors.New(
			"continuo が扱う Status が1つも設定されていません（Config）" +
				"（WORKFLOW.md の tracker.active_states / terminal_states / running_state / " +
				"dispatch_state / failure_state / status_signal_map の遷移先を確かめてください）")
	}

	continuoPath := opts.ContinuoPath
	if continuoPath == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, i18n.Errorf(i18n.KeyOrchestratorNewExecutablePathUnknown, err)
		}
		continuoPath = exe
	}
	if !filepath.IsAbs(continuoPath) {
		return nil, fmt.Errorf("continuo の実行ファイルのパス %q が絶対パスではありません", continuoPath)
	}

	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	// hook が渡す transcript_path を受け入れる根を決める（外部入力の検査に使う）。
	transcriptRoot, rootErr := resolveTranscriptRoot(opts.TranscriptRoot, opts.Config.Claude.ConfigDir)
	if rootErr != nil {
		// **起動は止めない。**根が決まらなくても「通常のファイルか」の検査は効く。
		logger.Warn("transcript の置き場所の根を決められません（置き場所の検査だけを行いません）",
			"error", rootErr)
	}
	nowFunc := opts.Now
	if nowFunc == nil {
		nowFunc = time.Now
	}
	newUUID := opts.NewSessionUUID
	if newUUID == nil {
		newUUID = NewSessionUUID
	}
	// **持ち主の取得は既定で本物の `gh` を呼ぶ**（設計 3-65）。`GHAuthCheck` のように
	// 「nil なら何もしない」にすると、**呼び出し元が渡し忘れた瞬間に印だけの判定へ静かに戻る。**
	//
	// **持ち回りで参加者を見分ける値は、このログイン名ではなく continuo の ULID である**（issue #369。設計 3-77-0）。
	// 同じ GitHub アカウントで、Claude アカウントごとに continuo を動かせる。
	// このログイン名は、印の投稿者が自分のものかを見分けるのに使う（同じログイン名の印は立場を確かめずに残す）。
	ghLogin := opts.GHLogin
	if ghLogin == nil {
		ghLogin = tracker.GHAPIUserLoginForHost(opts.Config.Tracker.Provider.Host)
	}
	// **`.continuo_state/` の場所**（issue #369）。本番は必ず渡す。空はテストの口である（Options.StateDir）。
	stateDir := opts.StateDir
	if stateDir == "" {
		stateDir = filepath.Dir(opts.HookSocketPath)
	}
	if !filepath.IsAbs(stateDir) {
		return nil, i18n.Errorf(i18n.KeyOrchestratorStateDirNotAbs, stateDir)
	}

	shutdown, shutdownCancel := context.WithCancel(context.Background())

	// **読み直しは絶対パスのときだけ行う**（設計 3-24）。`config.Load` は相対パスを受け付けない。
	configPath := opts.ConfigPath
	if configPath != "" && !filepath.IsAbs(configPath) {
		logger.Warn("WORKFLOW.md のパスが絶対パスではないので、設定の読み直しを行いません",
			"config_path", configPath)
		configPath = ""
	}

	orc := &Orchestrator{
		cfg:             opts.Config,
		promptFragments: opts.Prompt,
		tracker:         opts.Tracker,
		herdr:           opts.Herdr,
		ws:              opts.Workspace,
		rl:              opts.RateLimit,
		slSocketPath:    opts.StatuslineSocketPath,
		socketPath:      opts.HookSocketPath,
		stateDir:        stateDir,
		inst:            opts.Instance,
		continuoPath:    continuoPath,
		transcriptRoot:  transcriptRoot,
		logger:          logger,
		now:             nowFunc,
		newSessionUUID:  newUUID,
		ghAuthCheck:     opts.GHAuthCheck,
		ghLogin:         ghLogin,
		// **集めるのは `config.KnownStates` の1箇所だけである**（設計 3-57）。
		// **起動時にカンバンと照合する一覧（`tracker` の `requiredStatesForBootstrap`）は、
		// 同じ関数の戻り値そのものである。**ずれると、起動時に通した設定が実行時には
		// 別の意味になる（対応表のキーは、どちらにも入れない）。
		knownStateNames: knownStateNames,
		configPath:      configPath,

		runs:         map[string]*runState{},
		sessions:     map[string]*runState{},
		notified:     map[string]time.Time{},
		labelSkipped: map[string]struct{}{},
		gated:        map[string]*gateNote{},
		failures:     map[string]*failureNote{},
		tokenLedger:  map[string]tokenLedgerEntry{},
		closeSet:     map[string]string{},
		// **片付けを見送った通知を試みた worktree**（設計 3-9 の手順2c）。
		deferNoticeTried: map[string]struct{}{},
		// **片付かなかった続きと、そのエラーの控え**（設計 3-9 の手順2c）。
		cleanupStreaks: map[string]*cleanupStreak{},
		cleanupErrors:  map[string]cleanupError{},
		// **用意の失敗の記録は、通常の着手の失敗（`failures`）と別に持つ**（設計 3-83d）。
		directChatSetupFailures: map[string]*directChatSetupFailure{},
		// **担当continuo の値による書き込みの番**（設計 3-83h）。
		directChatAssigneeWriting: map[string]bool{},
		shutdown:                  shutdown,
		shutdownCancel:            shutdownCancel,

		quota:            newQuotaStore(),
		statuslineNotify: make(chan struct{}, 1),
	}
	// **quota.json と margin-status は `.continuo_state/` に置く**（issue #284・#369）。
	// 使用率を読む設定（`none` 以外）のときだけ。
	orc.marginStatusPath = marginstatus.Path(opts.Config.RateLimit, orc.stateDir)
	if opts.Config.RateLimit.Source != ratelimit.SourceNone {
		orc.quotaPath = filepath.Join(orc.stateDir, quotaFileName)
	}
	// **`oauth_usage_api` で refresh_interval_ms が polling.interval_ms 以下なら、起動時に1回だけ知らせる**
	// （issue #284）。起動は止めず、polling.interval_ms の2倍として扱う（quotaRefreshInterval）。
	// **設定の読み直しでは出さない**（rate_limit は読み直さない）。
	if rl := opts.Config.RateLimit; rl.Source == ratelimit.SourceOAuthUsageAPI &&
		rl.RefreshIntervalMs <= opts.Config.Polling.IntervalMs {
		logger.Warn("rate_limit.refresh_interval_ms が polling.interval_ms 以下なので、polling.interval_ms の2倍として扱います"+
			"（短いと、usage API が読めないあいだ巡回のたびに statusline取得が走ります）。refresh_interval_ms を polling.interval_ms より長くしてください",
			"rate_limit.refresh_interval_ms", rl.RefreshIntervalMs,
			"polling.interval_ms", opts.Config.Polling.IntervalMs,
			"扱う値_ms", 2*opts.Config.Polling.IntervalMs)
	}
	// **relay を選んでいるのに self_marker が空なら、起動時に1回だけ知らせる**（設計 3-85。issue #246）。
	// 空だと continuo 自身の「Status を動かしました」などに目印が付かず、人間のコメントとして
	// 渡ってしまうので、relay は効かない（`relayEnabled`）。起動は止めない。
	if relayRequestedWithoutSelfMarker(opts.Config) {
		logger.Warn("tracker.comments.self_marker が空なので、人間のコメントを最初のメッセージに付けて渡す機能"+
			"（agent.relay_trusted_comments）は効きません。使うなら self_marker に目印を書いてください",
			"agent.relay_trusted_comments", opts.Config.Agent.RelayTrustedComments,
			"claude.permission_mode", opts.Config.Claude.PermissionMode)
	}
	// **読み直せる設定の初期値を、ここで必ず入れる**（設計 3-24）。
	// **入れ忘れると、読む6箇所が nil 参照で落ちる。**そのうち3箇所は turn ループの
	// goroutine から引かれるので、**panic はプロセスごと落とす。**
	reloadable := config.ExtractReloadable(opts.Config)
	orc.reloadable.Store(&reloadable)
	// **比較の相手は、ファイルから読んだままの設定である**（CLI の上書きが入っていないもの）。
	// **渡されていなければ Config で代用する。**テストは渡さないので、そちらは変わらない。
	orc.baseline = opts.Config
	if opts.ConfigFile != nil {
		orc.baseline = *opts.ConfigFile
	}
	// **いま渡された設定は、このファイルから読んだものである**（daemon が `config.Load` の
	// 結果をそのまま渡す）。**印を入れておかないと、最初の巡回が必ず「読み直し」を1回走らせ、
	// 何も変わっていないのに1行出る。**取れなくても起動は止めない（次の巡回で取り直す）。
	if configPath != "" {
		if stamp, err := config.StampOf(configPath); err == nil {
			orc.configStamp = stamp
		}
	}
	return orc, nil
}

// reloadableConfig は、いま効いている「読み直せる設定」を返す（設計 3-24）。
//
// **cfg と混ぜて読まないこと。**ここにあるキーは走行中に変わり、cfg のほうは変わらない。
// **New が必ず初期値を入れるので、nil は返らない。**
//
// 戻り値: いま効いている読み直せる設定。**書き換えてはならない。**
func (o *Orchestrator) reloadableConfig() *config.Reloadable { return o.reloadable.Load() }

// Run は巡回のループを回す。ctx が終わるまで返らない。
//
// **turn ループはここでは回さない。**run ごとの goroutine が回す（設計 3-8）。
//
// ctx: 巡回を止めるコンテキスト。
// 戻り値: ctx が終わったときの理由（context.Canceled など）。
func (o *Orchestrator) Run(ctx context.Context) error {
	interval := time.Duration(o.cfg.Polling.IntervalMs) * time.Millisecond
	if interval <= 0 {
		interval = 30 * time.Second
	}
	// **巡回を始める前に、担当continuo の欄と自分の選択肢を用意する**（issue #369。assignee.go）。
	// **daemon は復元より前に呼んでいる**（復元が担当を判定するため）。用意済みなら呼び直さない。
	// 呼ばれていない道（テスト）のためにここにも残す。
	// **用意できなければ巡回を始めずに誤りを返す。**daemon はそれを起動の失敗として返す。
	// 担当を判定できないまま巡回すると、自分の担当の issue を他の continuo の入札に渡しうる。
	if !o.assigneeFieldPrepared() {
		if err := o.PrepareAssigneeField(ctx); err != nil {
			// **止めろと言われて途中で切れたのなら、ふつうの停止として返す。**用意の誤りとして返すと、
			// 起動の直後に Ctrl+C を押しただけで daemon が異常終了（終了コード 1）を報告する。
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	// **巡回を呼ぶのはこの goroutine だけである**（起動直後の1回も同じ goroutine）。
	// 2つの巡回が同時に走ることは無い。
	o.drainStatuslineNotify()
	o.Tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			// **巡回を回す前に知らせを空にする。**巡回より前に溜まった知らせは、この巡回1回に
			// 畳まれる。巡回の途中に届いた知らせは残るので、巡回のあとにもう1回回る。
			o.drainStatuslineNotify()
			o.Tick(ctx)
		case <-o.statuslineNotify:
			// **statusline取得で値が届いた。巡回を1回すぐ回して入札する**（issue #284）。
			// 巡回のあとで30秒の刻みを数え直す（直後にふだんの巡回が続けて回らないように）。
			// **刻みで回した巡回のあとは数え直さない**（巡回の間隔は今と同じ）。
			o.drainStatuslineNotify()
			o.Tick(ctx)
			ticker.Reset(interval)
		}
	}
}

// drainStatuslineNotify は、溜まっている statusline取得の知らせを捨てる。
func (o *Orchestrator) drainStatuslineNotify() {
	select {
	case <-o.statuslineNotify:
	default:
	}
}

// notifyStatusline は、statusline取得で値が届いたことを巡回のループへ知らせる。
// **容量1で、置いてあれば足さない。**知らせが巡回の途中に何度届いても、巡回のあとに1回だけ回る。
func (o *Orchestrator) notifyStatusline() {
	select {
	case o.statuslineNotify <- struct{}{}:
	default:
	}
}

// Close は turn ループへ終わるように伝え、終わるのを待つ。
//
// **待つ前に必ず伝える。**turn ループは `Stop` hook が来るまで期限なしで待つので
// （`claude.turn_timeout_ms` は turn の総実行時間の上限ではない。設計 3-21）、
// 伝えずに待つと永久に返らない。
//
// **pane は閉じない。**巡回を止めるだけでは run を諦めたことにならない（設計 3-4 の
// 「起動時の検査で落ちたとき、pane を閉じてはならない」と同じ考え方）。
func (o *Orchestrator) Close() {
	o.shutdownCancel()
	o.wg.Wait()
}

// Tick は巡回を1回だけ回す。
//
// 順番は設計 3-25 / 3-16 が定めるとおりである。
//
//  1. verify_states_every に1回、Status の選択肢名と gh の認証を検査する
//     （**バックオフ明けの再 dispatch より前。**再 dispatch も段0 から入り直す dispatch
//     なので、検査に落ちた巡回では見送る）
//  2. バックオフが明けた run を拾う（**候補の取得より前。**空きスロットの計算に効く）
//  3. usage API で使用率を読む（`source: oauth_usage_api` のとき、次に試してよい時刻を過ぎていれば。
//     issue #284。pollAPI）。ステータスラインから届いた値は受け口が保管値へ入れる
//  4. 候補を取る                 ← 巡回の GraphQL リクエスト 1本目
//  5. 実行中の Status を照合する  ← 2本目
//  6. worktree を照合する         ← 3本目
//  7. stall を判定する
//  8. 空きスロットが尽きるまで印を付ける（着手の段0〜1）。**段2以降は別の goroutine で回す**
//  9. turn ループを起こす（NeedsPrompt / 引き継いだ working の run）
//
// ctx: 呼び出しに適用するコンテキスト。
func (o *Orchestrator) Tick(ctx context.Context) {
	// **設定の読み直しは巡回の頭で1回だけ行う**（設計 3-24）。turn の途中では行わない。
	// **失敗しても巡回は続ける。**最後に正常だった設定のまま動き続ける。
	o.reloadConfig(ctx)

	o.mu.Lock()
	o.tickCount++
	tick := o.tickCount
	o.mu.Unlock()

	// **「gh の持ち主」を取る**（設計 3-65）。**取れるまで ghLoginRetryInterval ごとに
	// 取り直し、一度取れたらそれ以降は取りに行かない**（判定は ghLoginDue）。
	// 取れないあいだも巡回は続ける（印だけで判定する形に落ちる）。
	o.ensureGHLogin(ctx)

	// **検査を先に行う。**落ちた巡回では新規の dispatch も再 dispatch も見送る
	// （再 dispatch も着手の段0 から入り直す dispatch である。設計 3-25）。
	dispatchAllowed := o.verifyPeriodically(ctx, tick)

	o.resumeBackoff(ctx, dispatchAllowed)
	o.pollAPI(ctx)

	candidates, err := o.tracker.FetchIssuesByStates(ctx, o.candidateStates())
	if err != nil {
		o.logger.Warn("候補の取得に失敗しました（この巡回の dispatch は行いません）", "error", err)
		dispatchAllowed = false
	} else {
		// **取れた候補一覧に居ないものだけを消す**（設計 3-68 の「通ったら印を消す」の補い）。
		// **`dispatchCandidates` のループは見ない。**空きスロットが尽きて途中で
		// 打ち切られた巡回でも、記録は1件も減らない。
		// **取得に失敗した巡回では呼ばない。**呼ぶと記録が全件消える。
		o.forgetGatedNotOnBoard(candidates)
	}

	// **担当の判定より先に、自分の選択肢が在るかを確かめる**（issue #369。assignee.go）。
	// 消えていれば足し直し、控えた item のうち空になったものへ自分の値を書き戻す。
	o.maintainOwnOption(ctx)
	// **書けていなかった released を書き直す**（releaseOwnValue・releaseStrayHold が控えたもの）。
	// 着手の判定より前に行う。書ければ、この巡回からその issue を判定し直せる。
	o.retryPendingReleased(ctx)
	// **この巡回で使う担当continuo の値をまとめて読む**（候補と走っている run の item）。
	o.refreshAssigneeValues(ctx, tick, o.assigneeItemIDsForTick(candidates))

	o.reconcileRunning(ctx)
	o.reconcileWorktrees(ctx)
	o.checkStalls(ctx)

	if dispatchAllowed {
		// **候補を2つに分ける**（設計 3-83b）。direct chat の候補は専用の1パスへ回し、
		// `dispatchCandidates` へは1件も渡さない（あちらに direct chat の分岐を1つも持たせない）。
		//
		// **direct chat のパスを先に走らせる。**両方が `agent.max_concurrent_agents` の同じ枠を取るので、
		// 後にすると、通常の候補が枠を埋めた巡回では、人間が名指しで頼んだ pane が1つもできない。
		// **これは「返ってきた配列の順序をそのまま使う」（設計 4-2）の例外である。**
		//
		// **このパスも `dispatchAllowed` が真のときだけ走らせる。**この判断に例外を作らない（設計 3-83b）。
		directChat, others := o.splitDirectChatCandidates(candidates)
		o.prepareDirectChatPanes(ctx, directChat)
		o.dispatchCandidates(ctx, others)
	}

	o.wakeRuns(ctx)

	// **巡回の最後に、statusline取得の要否を判定する**（issue #284。statuslinefetch.go）。
	// 巡回の中で値を待たない。待つあいだ、止まった run の検知・ほかの issue の着手が止まる。
	o.maybeStartStatuslineFetch(ctx)
}

// candidateStates は、この巡回で候補として取りに行く Status 名を返す（設計 3-83）。
//
//	tracker.active_states                    … 常に入る
//	tracker.direct_chat_state                … **カンバンに選択肢が実在するときだけ入る**
//
// **実在を確かめずに足してはならない。**`FetchIssuesByStates` は、カンバンに無い Status 名を
// 渡されると0件ではなくエラーを返す（`tracker.verifyKnownStates`）。**そのエラーは
// 候補の取得そのものを失敗させ、その巡回の dispatch を丸ごと飛ばす。**
// 既定が `"Direct Chat"` である以上、選択肢をまだ作っていない利用者は
// **起動はできるのに1件も着手されない continuo を手に入れることになる。**
//
// **選択肢がまだ読めていないとき（`Bootstrap` の前）も足さない。**
// 分からないものを足すのは、無いものを足すのと同じ結果になる。
//
// **足せなかったことは1回だけ知らせる。**毎巡回で出すと、この機能を使わない利用者の
// ログが30秒ごとに1行ずつ埋まる。
//
// 戻り値: `FetchIssuesByStates` へ渡す Status 名の一覧。
func (o *Orchestrator) candidateStates() []string {
	want := strings.TrimSpace(o.cfg.Tracker.DirectChatState)
	if want == "" {
		return o.cfg.Tracker.ActiveStates
	}
	options := o.tracker.StatusOptionNames()
	if !containsFold(options, want) {
		// **選択肢がまだ読めていないのか、本当に無いのかは、ここでは区別しない。**
		// どちらでも「足さない」が正しい。
		if len(options) > 0 && o.noteDirectChatMissing() {
			o.logger.Warn("tracker.direct_chat_state の Status がカンバンにありません（direct chat は使えません。"+
				"使うなら GitHub の画面で Status の選択肢を1つ足してください。API で足すとき既存の選択肢の id を添えないと、設定済みの Status の値が消えます）",
				"direct_chat_state", want,
				"カンバンの選択肢", strings.Join(options, ", "))
		}
		return o.cfg.Tracker.ActiveStates
	}
	out := make([]string, 0, len(o.cfg.Tracker.ActiveStates)+1)
	out = append(out, o.cfg.Tracker.ActiveStates...)
	out = append(out, want)
	return out
}

// noteDirectChatMissing は「direct chat の選択肢が無い」の警告を、まだ出していなければ真を返す。
//
// **1回だけ出すためだけのものである。**選択肢は人間がカンバンを触ったときにしか増えないので、
// 増えたかどうかを毎巡回で言い直す必要が無い。
//
// 戻り値: この呼び出しで初めて印を立てたなら true。
func (o *Orchestrator) noteDirectChatMissing() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.directChatMissingNoted {
		return false
	}
	o.directChatMissingNoted = true
	return true
}

// verifyPeriodically は Status の選択肢名と `gh` の認証を、
// `tracker.verify_states_every` の頻度で検査する（設計 3-6 の「巡回ごとに検査するもの」）。
//
// **毎巡回では行わない。**選択肢名が変わるのは人間がカンバンを触ったときだけであり、
// **毎巡回で外部プロセス（`gh`）を起動しない。**
//
// ctx: 呼び出しに適用するコンテキスト。
// tick: 何回目の巡回か（1始まり）。
// 戻り値: この巡回で dispatch してよければ true。**失敗しても実行中の照合は止めない。**
func (o *Orchestrator) verifyPeriodically(ctx context.Context, tick int) bool {
	every := o.cfg.Tracker.VerifyStatesEvery
	if every <= 0 {
		// 0 なら起動時の1回だけ（Bootstrap）。巡回では検査しない。
		return true
	}
	if (tick-1)%every != 0 {
		return true
	}

	if err := o.tracker.VerifyStatusOptions(ctx, o.cfg.Tracker); err != nil {
		o.logger.Warn(
			"Status の選択肢名が設定と一致しません（この巡回の dispatch を飛ばします。実行中の照合は止めません）",
			"error", err)
		return false
	}
	if o.ghAuthCheck != nil {
		if err := o.ghAuthCheck(ctx); err != nil {
			o.logger.Warn(
				"gh の認証が有効ではありません（この巡回の dispatch を飛ばします。実行中の照合は止めません）",
				"error", err)
			return false
		}
	}
	return true
}

// ensureGHLogin は「continuo が使う gh の持ち主」を、取れるまで取り直す（設計 3-65）。
//
// **これが分からないと、印（`tracker.comments.marker` / `self_marker`）だけで
// 「continuo の側が書いたコメント」を判定することになる。**印は本文の先頭に置く
// ただの文字列なので、issue にコメントできる人なら誰でも同じものを書ける。
//
// **取れなくても起動も巡回も止めない。**止めると、`gh api` に一時的に届かないだけで
// continuo が動かなくなる。**取れないあいだは印だけの判定へ落ちる。**
//
// **1回で諦めない。**諦めると、`gh api` に一度届かなかっただけで、プロセスが生きている
// あいだずっと印だけの判定に戻る。**取れるまで ghLoginRetryInterval ごとに取り直し、
// 取り直しに失敗するたびに、連続して失敗している回数を添えて WARN を残す。**
// 常駐して何日経っても、いま印だけで判定していることがログから読める。
//
// **取れたら、そのあとは取り直さない。**持ち主が変わるのは `gh auth switch` を人間が
// 叩いたときだけで、その操作は continuo を止めずに行うものではない。
//
// ctx: 呼び出しに適用するコンテキスト。**既に終わっているなら何もしない**
// （止められている最中に外部プロセスを起こさない。次の起動でやり直せる）。
func (o *Orchestrator) ensureGHLogin(ctx context.Context) {
	if ctx.Err() != nil || o.ghLogin == nil || !o.ghLoginDue() {
		return
	}
	// **取得そのものは1本に絞る。**巡回とコメントの確認は別の goroutine から来る。
	o.ghLoginAttemptMu.Lock()
	defer o.ghLoginAttemptMu.Unlock()
	// **待っているあいだに、別の呼び出しが取り終えていることがある。**
	if !o.ghLoginDue() {
		return
	}
	runCtx, cancel := context.WithTimeout(ctx, ghLoginTimeout)
	defer cancel()
	login, err := o.ghLogin(runCtx)
	if err != nil {
		if ctx.Err() != nil {
			// **止められただけである。**失敗として数えない（数えると、`Ctrl+C` のたびに
			// 「取れません」が1行増え、本当に取れないときと見分けがつかなくなる）。
			o.logger.Debug("止められたので、gh の持ち主の取得は次の起動に回します")
			return
		}
		failures, since := o.noteGHLoginFailure()
		o.logger.Warn(
			"gh の持ち主を取れません（コメントの印だけで判定します。"+
				"第三者が同じ印で書いたコメントをエージェントのものと読み違えることがあります）",
			"連続して失敗した回数", failures, "最初に失敗した時刻", since, "error", err)
		return
	}
	o.ghLoginMu.Lock()
	o.selfLogin = login
	o.ghLoginMu.Unlock()
	o.logger.Info("gh の持ち主を確認しました（コメントの印と併せて見ます）", "login", login)
}

// ghLoginDue は、いま持ち主を取りに行くべきかを返す（設計 3-65）。
//
// 戻り値: まだ取れておらず、かつ前に試してから ghLoginRetryInterval が過ぎていれば true。
// **1回目（まだ1度も試していない）は必ず true になる。**
func (o *Orchestrator) ghLoginDue() bool {
	o.ghLoginMu.Lock()
	defer o.ghLoginMu.Unlock()
	if o.selfLogin != "" {
		return false
	}
	if o.ghLoginLastTriedAt.IsZero() {
		return true
	}
	return !o.now().Before(o.ghLoginLastTriedAt.Add(ghLoginRetryInterval))
}

// noteGHLoginFailure は持ち主を取れなかったことを記録する（設計 3-65）。
//
// 戻り値の1つ目: 連続して失敗した回数（今回を含む）。
// 戻り値の2つ目: 最初に失敗した時刻。
func (o *Orchestrator) noteGHLoginFailure() (int, time.Time) {
	o.ghLoginMu.Lock()
	defer o.ghLoginMu.Unlock()
	now := o.now()
	o.ghLoginLastTriedAt = now
	o.ghLoginFailures++
	if o.ghLoginFirstFailedAt.IsZero() {
		o.ghLoginFirstFailedAt = now
	}
	return o.ghLoginFailures, o.ghLoginFirstFailedAt
}

// ghLoginName は取れている「gh の持ち主」を返す（設計 3-65）。
//
// 戻り値: ログイン名。**取れていなければ空文字**（呼び出し側は印だけで判定する）。
func (o *Orchestrator) ghLoginName() string {
	o.ghLoginMu.Lock()
	defer o.ghLoginMu.Unlock()
	return o.selfLogin
}

// DisableStatusline は statusline を使えなくする（issue #284）。
//
// **daemon が sl.sock を開けなかったときに呼ぶ**（`source: oauth_usage_api` のときだけ。
// `statusline` なら起動を止める）。立てたあとは、issue ごとの設定ファイルに statusLine を書かず、
// statusline取得も開かない。**復元が設定ファイルを書く前に呼ぶこと。**
func (o *Orchestrator) DisableStatusline() {
	o.slDisabled.Store(true)
}

// apiMaxRetryAfter は Retry-After に掛ける上限である（issue #284）。
//
// **これより長い値は、この長さに丸める。**壊れた値や極端な値で、usage API を何日も試さなく
// ならないようにする。
const apiMaxRetryAfter = 24 * time.Hour

// pollAPI は usage API で使用率を読む（`rate_limit.source: oauth_usage_api` のとき。issue #284）。
//
// **巡回の中で同期で叩く**（錠の外。全体の上限は30秒。ba24db63 までと同じ）。読めた値は
// OnAPISnapshot が保管値の錠の下で入れる。次に試してよい時刻・切り替え・恒久的な失敗で
// 諦めた印は、保管値の錠の下で持つ。
//
//	読めた（200 で session か weekly_all が1件以上）… 次は poll_interval_ms のあと。切り替えを解く
//	トークンが恒久的に読めない … 切り替える。立て直すまで usage API を試さない
//	トークンが一時的に読めない … 切り替える。次は poll_interval_ms のあと
//	401 / 403                  … 切り替える。次は poll_interval_ms のあと（401 は一時的でもありうる）
//	429 / 5xx / 通信の失敗 / session も weekly_all も無い 200 … 切り替える。
//	                             次は max(poll_interval_ms, Retry-After) のあと（上限24時間）
//
// **止めるときの取り消しは先に判定する。**トークンでも HTTP でも、切り替えず WARN も出さない。
// **WARN は切り替えた1回だけである**（恒久的な失敗へ変わったときはもう1回）。戻ったら INFO を1行。
//
// ctx: 巡回のコンテキスト。
func (o *Orchestrator) pollAPI(ctx context.Context) {
	if o.rl == nil || !o.rl.Enabled() || o.cfg.RateLimit.Source != ratelimit.SourceOAuthUsageAPI {
		return
	}
	now := o.now()
	o.quotaMu.Lock()
	skip := o.quota.apiGaveUp || now.Before(o.quota.apiNextAt)
	o.quotaMu.Unlock()
	if skip {
		return
	}

	snap, err := o.rl.Fetch(ctx)
	if ctx.Err() != nil {
		// **止めるときの取り消しは、読めなかったことにしない。**
		return
	}
	if err == nil && snap == nil {
		return
	}
	poll := o.apiPollInterval()
	if err == nil {
		o.OnAPISnapshot(snap)
		now = o.now()
		o.quotaMu.Lock()
		wasSwitched := o.quota.apiSwitched
		o.quota.apiSwitched = false
		o.quota.apiLastOK = true
		o.quota.apiNextAt = now.Add(poll)
		o.quotaMu.Unlock()
		if wasSwitched {
			o.logger.Info("usage API で使用率を読めたので、statusline取得への切り替えを解きます")
		}
		return
	}

	wait := poll
	var credErr *ratelimit.CredentialError
	var limited *ratelimit.RateLimitedError
	permanent := false
	switch {
	case errors.As(err, &credErr):
		permanent = credErr.Permanent
	case errors.As(err, &limited):
		ra := limited.RetryAfter
		if !limited.RetryAt.IsZero() {
			ra = limited.RetryAt.Sub(o.now())
		}
		if ra > apiMaxRetryAfter {
			ra = apiMaxRetryAfter
		}
		if ra > wait {
			wait = ra
		}
	}
	now = o.now()
	o.quotaMu.Lock()
	wasSwitched := o.quota.apiSwitched
	wasGaveUp := o.quota.apiGaveUp
	o.quota.apiSwitched = true
	o.quota.apiLastOK = false
	o.quota.apiNextAt = now.Add(wait)
	if permanent {
		o.quota.apiGaveUp = true
	}
	o.quotaMu.Unlock()

	if wasSwitched && (!permanent || wasGaveUp) {
		o.logger.Debug("usage API で使用率を読めません（statusline取得へ切り替えたままです）",
			"error", err, "next_attempt_at", now.Add(wait))
		return
	}
	o.warnAPISwitched(err, credErr, permanent, now.Add(wait))
}

// warnAPISwitched は、usage API から statusline取得へ切り替えたことを WARN で1回知らせる（issue #284）。
//
// **Keychain の案内は、トークンの読み取りの失敗（恒久的・一時的）の WARN だけに出す。**
//
// err: usage API の誤り。
// credErr: トークンの読み取りの失敗なら、その誤り（それ以外は nil）。
// permanent: 恒久的な失敗か。
// next: 次に試す時刻。
func (o *Orchestrator) warnAPISwitched(err error, credErr *ratelimit.CredentialError, permanent bool, next time.Time) {
	var why string
	var statusErr *ratelimit.StatusError
	keychain := o.cfg.RateLimit.TokenSource == ratelimit.TokenSourceKeychain
	switch {
	case credErr != nil && permanent:
		why = "usage API のトークンを読めないので、continuo を立て直すまで usage API を試しません。" +
			"rate_limit.token_source と rate_limit.token_env を確かめてください。" +
			"API キーで Claude Code を使っているなら rate_limit.source を none にしてください"
		if keychain {
			why += "。macOS の Keychain から読むなら、continuo allow-keychain-access を1回実行して「常に許可」を選んでから立て直してください"
		}
	case credErr != nil:
		why = "usage API のトークンを期限内に読めませんでした（Keychain の確認のダイアログに誰も答えていないかもしれません）。" +
			"rate_limit.poll_interval_ms のあとに試し直します"
		if keychain {
			why += "。continuo allow-keychain-access を1回実行して「常に許可」を選ぶと、ダイアログは出なくなります"
		}
	case errors.As(err, &statusErr) &&
		(statusErr.StatusCode == http.StatusUnauthorized || statusErr.StatusCode == http.StatusForbidden):
		why = "usage API が使用率を返しませんでした（401 はトークンの更新の途中など一時的なこともあります）。" +
			"rate_limit.poll_interval_ms のあとに試し直します。API キーで Claude Code を使っているなら rate_limit.source を none にしてください"
	default:
		why = "usage API で使用率を読めません。次に試す時刻のあとに試し直します"
	}
	if o.statuslineUsable() {
		o.logger.Warn("usage API から statusline取得へ切り替えます（"+why+"）",
			"error", err, "next_attempt_at", next)
		return
	}
	o.logger.Warn("usage API で使用率を読めず、statusline も使えないので、usage API が読めるまで新しい値が入りません"+
		"（値が古くなると入札を見送ります。"+why+"）",
		"error", err, "next_attempt_at", next)
}

// **`dispatchPaused` は消えた**（人間の決定。2026-09-06。issue #173）。
//
// **`rate_limit.pause_above_percent` を超えたら、この巡回の dispatch を丸ごとやめる段だった。**
// **消した理由は3つある。**
//
//	一、余裕値と同じことを2つの閾値で言っていて、使い分けができていなかった。
//	    既定（マージン10）では、担当者のいない issue には余裕値が先に効く。あちら（96から）が効いていたのは、
//	    担当が自分の issue の着手だけである。消したので、96以上でも担当が自分の issue は着手する
//	    （その後 issue #262 で、担当が自分の issue も、着手の前にレートリミットのマージンを見るようになった。設計 3-27a）
//	二、丸ごとやめると、`handoffGate` の中にある「期限切れの担当を外す」経路も通らない。
//	    詰まったカンバンを誰も解けなくなる
//	三、マージンは5時間と1週間で別々に持てる。あちらは全部の枠の最大値ひとつでしか判定できない
//
// **止めるのは `handoffGate` の中の余裕値の判定だけになった。**issue ごとに落とすので、
// **巡回のループは最後まで回る。**

// wakeRuns は turn ループの goroutine を必要な run について起こす（設計 3-8 / 3-4 の段5a2・段5c）。
//
// **起こす対象は2種類ある。**
//
//	awaitTurnEnd が立っている  … 復元で `working` を引き継いだ run。**turn は送らず**、
//	                             走っている turn の終わりを待つところから入る（段5a2）
//	NeedsPrompt が立っている   … 次の turn を送る run（段5c、および起こし損ねた run）
//
// **巡回のループはブロックしない。**turn ループは run ごとの goroutine で回す。
// **起こせなかったら印を立て直す。**古い turn ループが待ち受けから戻っていないと
// 2本目は立てられないので、黙って捨てずに次の巡回で起こし直す。
//
// ctx: turn ループへ渡すコンテキスト。
func (o *Orchestrator) wakeRuns(ctx context.Context) {
	for _, rs := range o.snapshotRuns() {
		if rs.isFinished() {
			continue
		}
		// **人間が引き取っている run は起こさない**（設計 3-83）。
		//
		// **担当の確認より前に置くことが要である。**あとに置くと、
		// `handoffLostOnResume` が「担当が自分でない」と判定した瞬間に
		// 引き継ぎの印が付く。**人間がチャットしながら自分を
		// 担当者に付けるのは普通の操作であり、そこで画面が消える。**
		//
		// **印だけでなく、控えの Status でも見る**（`cardInDirectChat`）。印を立てるのは巡回の段1 なので、
		// turn の終わりが控えを `direct_chat_state` にしたあと、段1 が印を立てる前に送る印を読むと、
		// **カンバンでは Direct Chat のまま人間の pane へ続きの指示が届く**（巡回の取り直しが失敗した・
		// 巡回の途中で turn が終わった）。**送る印は下ろさない。**作業中へ戻した巡回で
		// `reconcileRunning` が控えを上書きすれば、ここで送られる。
		if rs.inDirectChatMode() || o.cardInDirectChat(rs) {
			continue
		}
		// **direct chat の pane を用意している最中の run も起こさない**（設計 3-83d の用意の段2）。
		// 送るか下ろすかは用意の段3 が決める。**ここで担当を確かめ直すと、用意の段2 が使っている
		// pane を引き継ぎの手を離す道が閉じうる。**
		if rs.isPreparing() {
			continue
		}
		// **終わらせる処理が走っている run も起こさない**（設計 3-83f）。turn の終わりが direct chat を見て
		// 送る印を立てたあと、巡回より先に人間が `Done` などへ動かすと、印が残ったまま終わらせる処理が始まる。
		// 起こすと、終わらせる処理（成果のコメントの確認・`after_run`・`pane.close`）と並んで続きの指示が届く。
		// **担当の確認より前に置く。**終わらせている run に引き継ぎの印を付けて手を離す道へ入れないためである。
		if rs.isTerminating() {
			continue
		}
		// **turn を送る前に、担当がこの機械のままかを1回だけ確かめる**（設計 3-77c）。
		// **効くのは復元した run と、この機能より前に着手した run だけである。**
		// **確かめずに送ると、担当が既に移っていても丸ごと1回ぶん働く**（`after_run` も走る）。
		// **移っていたら止めずに引き継ぎの印を付ける**（issue #369）。turn ループの頭が、push を頼む文面だけを
		// 1度送るか手を離すかを決める。走っている turn の終わりを待つ run は、その終わりで決める。
		if lost, newAccount := o.handoffLostOnResume(ctx, rs); lost {
			rs.markHandoffMoved(newAccount)
			if !rs.awaitingTurnEnd() {
				rs.setNeedsPrompt()
			}
		}
		if rs.takeAwaitTurnEnd() {
			if !o.startTurnLoop(ctx, rs, true) {
				rs.setAwaitTurnEnd()
			}
			continue
		}
		if !rs.takeNeedsPrompt() {
			continue
		}
		if !o.startTurnLoop(ctx, rs, false) {
			o.logger.Warn("turn ループが既に走っているので、次の巡回で起こし直します",
				"identifier", rs.issue().Identifier)
			rs.setNeedsPrompt()
		}
	}
}

// snapshotRuns は印の集合の写しを返す（走査中に map を書き換えても壊れないようにする）。
//
// 戻り値: 印の集合に入っている runState の並び。
func (o *Orchestrator) snapshotRuns() []*runState {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]*runState, 0, len(o.runs))
	for _, rs := range o.runs {
		out = append(out, rs)
	}
	return out
}

// claim は「自分が取った」印を付ける（着手の段1。設計 3-16）。
//
// **空きスロットの検査（段-1）と dispatch 直前の検査（段0）を通ったあとで呼ぶ。**
// 印を付けてから弾くと、印が残る。
//
// issueID: project item の ID。
// issue: issue のスナップショット。
// 戻り値の1つ目: 付けた印。
// 戻り値の2つ目: 既に印を持っていた場合は false（**dispatch しない**）。
func (o *Orchestrator) claim(issueID string, issue tracker.Issue) (*runState, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, exists := o.runs[issueID]; exists {
		return nil, false
	}
	rs := newRunState(issueID, issue, o.now())
	o.runs[issueID] = rs
	return rs, true
}

// release は印を外し、セッションの索引からも外す。
//
// **run が終わった（片付けた・worker を止めた・failure_state へ落とした）ときだけ呼ぶ。**
// バックオフ中の run は外さない（外すと30秒後の巡回で即座に拾い直される。設計 3-25）。
//
// rs: 外す run。
func (o *Orchestrator) release(rs *runState) {
	rs.markFinished()
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.runs, rs.IssueID)
	for uuid, cur := range o.sessions {
		if cur == rs {
			delete(o.sessions, uuid)
		}
	}
}

// tokenLedgerEntry は、1つの issue について最後に累計へ計上した内容である（issue #238）。
//
// **パスと絶対値を対で持つ。**`ReadTranscript` が返すのは「その transcript 1ファイルの
// 絶対値」なので、**どのファイルから読んだ値なのかが分からないと差分を取れない。**
type tokenLedgerEntry struct {
	// session は最後に計上した transcript のセッション UUID である。
	//
	// **パスではなくセッション UUID にする。**transcript のファイル名はセッション UUID で、
	// **`--resume` で復帰しても同じファイルのままである**（設計 3-3b の実測）。
	// **hook が名乗る `transcript_path` は使わない。**あれはエージェントが書き換えられる
	// 外部入力で（`hookinput.go` の「hook の中身はエージェントが書き換えられる外部入力である」）、
	// **毎 turn 違うファイル名を名乗るだけで、同じ中身を何度でも新しい鍵として全額計上させられる。**
	// **セッション UUID は continuo が `newSessionUUID` で採るか、pane から読んだ値である。**
	session string
	// usage は session の transcript について、ここまで累計へ計上した合計である。
	//
	// **「最後に読んだ絶対値」ではない。**丸めが起きたときは、項目ごとに大きいほうを残す
	// （`addTokenUsage`）。**残さないと、次に伸びたときに丸めたぶんを二重に足す。**
	usage TokenUsage
}

// addTokenUsage は、transcript から読み取った絶対値を run をまたぐ累計へ差分で足し、
// あわせて run ごとの値も更新する（issue #238）。
//
// **`SPEC.md` 13.5 が「絶対値の合計を扱うときは、二重計上を避けるため、最後に報告した
// 合計との差分を追うこと」と求めている。**`usage` は turn を重ねるたびに単調に増えるので、
// **そのまま毎回足すと、10 turn 回った run は10回ぶん足される。**
//
// **累計と run ごとの値を、1つの `o.mu` の区間で書く。**
// **分けて書くと、その隙間にダッシュボードが両方を読み切ったときに
// 「累計が走行中の run の合計より小さい」写しができる。**
// **1つにまとめれば、どの瞬間を切り取っても累計のほうが大きいか等しい。**
// `rs.setTokens` は中で `rs.mu` を取るが、**このリポジトリの順序は `o.mu` → `rs.mu` なので
// 入れ子にしてよい**（`RunViews` が `o.mu` の中で `rs.snapshot()` を呼ぶのと同じ形である）。
//
// **絶対条件: `rs.mu` を持ったまま呼んではならない。**逆向きの入れ子ができ、
// **ダッシュボードを開いた HTTP のハンドラと turn の終わりが噛み合うと continuo 全体が固まる。**
// **巡回も turn ループも `o.mu` を通るので、固まったことは外から「無音」としてしか見えない。**
//
// **丸めたときは、台帳へ小さいほうを書かない。**項目ごとに大きいほうを残す
// （`prev.usage.Add(delta)` は項目ごとの最大値になる）。
// **小さいほうを書くと、次にファイルが伸びたときに丸めたぶんをもう一度足す。**
//
// rs: 対象の run（`setTokens` を呼ぶ相手）。
// identifier: issue の識別子（`<owner>/<repo>#<番号>`）。**project item の ID ではない**
// （`tokenLedger` のコメントを見よ）。
// sessionUUID: `usage` を読み出した transcript のセッション UUID。
// **呼ぶ側が、パスを写し取ったのと同じ `rs.mu` の区間で取ること。**
// usage: その transcript 1ファイルから読んだ絶対値。
// now: 集計した時刻。
// 戻り値: 差分の1項目でも0へ丸めたら true（呼ぶ側が WARN を出す）。
func (o *Orchestrator) addTokenUsage(
	rs *runState, identifier, sessionUUID string, usage TokenUsage, now time.Time,
) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	delta, clamped := usage, false
	counted := usage
	if prev, ok := o.tokenLedger[identifier]; ok && prev.session == sessionUUID {
		delta, clamped = usage.Sub(prev.usage)
		// **項目ごとに大きいほうを残す。**`prev.usage + delta` がちょうどそれになる。
		counted = prev.usage.Add(delta)
	}
	o.tokenTotals = o.tokenTotals.Add(delta)
	o.tokenLedger[identifier] = tokenLedgerEntry{session: sessionUUID, usage: counted}
	rs.setTokens(usage, now)
	return clamped
}

// forgetTokenLedger は台帳からこの issue の項目を落とす（issue #238）。
//
// **worktree を消したときだけ呼ぶこと。**worktree が無ければ、同じセッションへ
// `--resume` で復帰する道が無い（復帰の条件は身元ファイルの読み取りである）。
// **worktree を残したまま落とすと、復帰した run が transcript 全体をもう一度計上する。**
//
// **累計（`tokenTotals`）は減らさない。**落とすのは「次に来る値との差分の相手」だけである。
//
// identifier: issue の識別子。
func (o *Orchestrator) forgetTokenLedger(identifier string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.tokenLedger, identifier)
}

// TokenTotals は run をまたぐトークンの累計を返す（issue #238）。
//
// **ダッシュボード（第9段階）が読む。**判断には使わない。
// 意味は `tokenTotals` のコメントにある。
//
// **`RunViews` より後に呼ぶこと。**累計は減らないので、この順序なら
// 「累計が走行中の run の合計より小さい」写しは作れない（internal/server の `snapshot`）。
//
// 戻り値: 累計。
func (o *Orchestrator) TokenTotals() TokenUsage {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.tokenTotals
}

// bindSession はセッション UUID から run を引ける状態にする。
//
// **hook はどの run のものかを session_id でしか名乗らない**（設計 3-2）。
// 再 dispatch のたびに UUID は新しくなるので、古い対応は消してから入れる。
//
// rs: 対象の run。
// sessionUUID: 新しいセッション UUID。
func (o *Orchestrator) bindSession(rs *runState, sessionUUID string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for uuid, cur := range o.sessions {
		if cur == rs {
			delete(o.sessions, uuid)
		}
	}
	o.sessions[sessionUUID] = rs
}

// lookupRunByID は project item の ID で印を引く。
//
// issueID: project item の ID。
// 戻り値の1つ目: 見つかった run。
// 戻り値の2つ目: 印を持っていれば true。
func (o *Orchestrator) lookupRunByID(issueID string) (*runState, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	rs, ok := o.runs[issueID]
	return rs, ok
}

// lookupRunBySession はセッション UUID で run を引く（hook の配送に使う）。
//
// sessionUUID: Claude Code のセッション UUID。
// 戻り値の1つ目: 見つかった run。
// 戻り値の2つ目: 索引にあれば true。
func (o *Orchestrator) lookupRunBySession(sessionUUID string) (*runState, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	rs, ok := o.sessions[sessionUUID]
	return rs, ok
}

// Adopt は復元（第7段階）が引き継ぐと決めた run を印の集合へ入れ直す（設計 3-4 の段6）。
//
// **入れ直さないと、pane が生きているのに印が無い issue ができ、次の巡回で
// もう1つ dispatch されて同じ worktree に Claude Code が2つ立つ。**
//
// **turn は送らない。**代わりに NeedsPrompt を立て、巡回の turn ループが非同期に送る
// （設計 3-4 の段5c。復元の中で wait つきの agent.prompt を呼ぶと1時間返らない）。
//
// issue: 引き継ぐ issue のスナップショット。
// state: 引き継ぐ run の実行時状態（agent 名・pane・セッション UUID・worktree など）。
// needsPrompt: 継続の指示を送るなら true。**`agent_status` が `working` のときは偽にする**
// （走っている最中に投げると turn が混ざる。設計 3-4 の段5a2）。
// 戻り値: 新しく入れ直したら true。既に印を持っていた場合は false（何もしない）。
func (o *Orchestrator) Adopt(issue tracker.Issue, state AdoptedRun, needsPrompt bool) bool {
	o.mu.Lock()
	if _, ok := o.runs[issue.ID]; ok {
		o.mu.Unlock()
		return false
	}
	now := o.now()
	rs := newRunState(issue.ID, issue, now)
	rs.AgentName = state.AgentName
	rs.PaneID = state.PaneID
	// **引き取った pane では Claude Code が起動済みである**（設計 3-83f。判断票6周目）。
	rs.startedPaneID = state.PaneID
	rs.SessionUUID = state.SessionUUID
	rs.WorktreePath = state.WorktreePath
	rs.Base = state.Base
	rs.SettingsPath = state.SettingsPath
	rs.HerdrWorkspaceID = state.HerdrWorkspaceID
	// 引き継いだ時刻を入れる（「この run が書いたコメント」の判別に使う。設計 3-25）。
	rs.StartedAt = now
	rs.NeedsPrompt = needsPrompt
	// **`agent_status` が `working` の run はこちらを立てる**（設計 3-4 の段5a2）。
	// turn は送らないが、走っている turn の `Stop` を読む goroutine は要る。
	rs.awaitTurnEnd = state.AwaitTurnEnd
	// **direct chat の run は、印に入れたその場で direct chat へ入れる**（設計 3-83）。
	// **入れないと、`reconcileWorktrees` が「取り残された worktree」として
	// 人間の pane を閉じる隙間ができる**（巡回は `reconcileRunning` より先に
	// この印を見る保証が無い）。
	if state.DirectChat {
		rs.enterDirectChatMode()
	}
	// **SendFirstPrompt は立てない**（ゼロ値の偽のままにする）。走っている worker を
	// そのまま引き継いでいるので、送るのは**継続の指示（5-4）**である。
	// **1回目の本文（5-3）ではない**（設計 3-4 の段5c）。
	// エージェントは issue の URL も完了の作法も既に知っている。
	// **turn 数を 1 から数え直すのは打ち切りの計算のためであって、1回目をやり直すことではない。**
	o.runs[issue.ID] = rs
	if state.SessionUUID != "" {
		o.sessions[state.SessionUUID] = rs
	}
	o.mu.Unlock()
	// **取り得る値のファイルを書き直す**（issue #274。設計 3-25）。
	// 立て直しは `settings.json` を書き直さないが、このファイルは書き直す。
	// `tracker.status_signal_map` が変わるのは立て直しのときだけなので、ここで書き直せば
	// hook と本体は同じ対応表を見る。**`o.mu` を放してから書く**（ロックの中でファイルを書かない）。
	o.writeStatusSignalFile(issue.Identifier)
	return true
}

// AdoptedRun は復元が引き継ぐ run の実行時状態である（設計 3-4 の段5c）。
//
// **PromptID は含めない。**復元できないので空のままにする（空のときは prompt_id の
// 照合を行わない）。**TurnCount も含めない。**1 から数え直す（設計 3-4 の段7）。
type AdoptedRun struct {
	// AgentName は herdr の agent 名である（agent.list から引き直したもの）。
	AgentName normalize.SafeName
	// PaneID は herdr の pane ID である。
	PaneID string
	// SessionUUID は Claude Code のセッション UUID である（pane の agent_session から取る）。
	SessionUUID string
	// WorktreePath は worktree の絶対パスである。
	WorktreePath string
	// Base は worktree を作ったときの base である。
	Base normalize.SafeName
	// SettingsPath は issue ごとの Claude Code の設定ファイルのパスである。
	SettingsPath string
	// HerdrWorkspaceID は herdr の workspace の ID である。
	HerdrWorkspaceID string
	// **`Revision` は消えた**（issue #173。実装レビュー1周目の MEDIUM）。
	// **引き継いだ pane の画面の版を種にしていたが、どの判定も読んでいなかった。**
	// AwaitTurnEnd は「turn を送らずに、走っている turn の終わりを待つ」ことを表す。
	//
	// **`agent_status` が `working` の run を引き継ぐときに真にする**（設計 3-4 の段5a2）。
	// **`NeedsPrompt` とは同時に立てない。**立てないと turn ループの goroutine が1本も
	// 起きず、その run の `Stop` hook を誰も読まないまま claude.turn_timeout_ms まで放置される。
	AwaitTurnEnd bool
	// DirectChat は「direct chat の run として引き継ぐ」ことを表す（設計 3-83）。
	//
	// **真なら turn を1つも送らず、pane も閉じない。**`NeedsPrompt` とも
	// `AwaitTurnEnd` とも同時に立てない。**指示を送るのは人間である。**
	DirectChat bool
}

// OnHook は hookserver から hook を1件受け取る（hookserver.HookSink の実装）。
//
// **判断はここではほとんどしない。**外部入力を検査し、stall の時計を進め、prompt_id と
// transcript のパスを覚え、turn の終わりの判定に使うイベントを run の受け口へ流すだけである。
//
// ev: 届いた hook。
// 戻り値: 知っている session_id なら true。知らなければ false（hookserver が警告を出して捨てる）。
// **検査に落ちて捨てた hook でも true を返す**（session_id そのものは知っているため）。
func (o *Orchestrator) OnHook(ev hookserver.HookEvent) bool {
	rs, ok := o.lookupRunBySession(ev.SessionID)
	if !ok {
		return false
	}

	// **hook の中身は外部入力である**（設計 3-2）。`cwd` と `transcript_path` を先に検査し、
	// 通らなかったものは捨てる。とくに `transcript_path` は、そのまま `os.Open` へ渡すと
	// FIFO で永久に返らず、turn ループの goroutine ごと固まる。
	ev, ok = o.sanitizeHookEvent(ev, rs)
	if !ok {
		return true
	}

	// `agent_type` が空文字の SubagentStop は数えない（設計 1-3。対応する SubagentStart が
	// 0/22・0/44 で存在せず、道具を1つも使わない turn でも出る）。
	if ev.HookEventName == hookSubagentStop && ev.AgentType == "" {
		o.logger.Debug("agent_type が空文字の SubagentStop を捨てました",
			"identifier", rs.issue().Identifier, "session_id", ev.SessionID)
		return true
	}

	if ev.HookEventName == hookNotification && ev.NotificationType == "permission_prompt" {
		// どの turn が権限の確認で止まったかを記録する（設計 3-11）。
		o.logger.Warn("権限の確認で止まりました",
			"identifier", rs.issue().Identifier, "prompt_id", ev.PromptID)
	}

	rs.noteHook(ev, o.now())

	// **走っている subagent を覚える**（設計 3-11）。`blocked` で esc を送る前に、
	// 走っているものが無いかを見るためだけに使う。**turn の終わりの判定には使わない。**
	switch ev.HookEventName {
	case hookSubagentStart:
		rs.noteSubagentStart(ev.AgentID, ev.AgentType)
	case hookSubagentStop:
		// **ここへ来るのは `agent_type` が入っているものだけである**（上で捨てている）。
		rs.noteSubagentStop(ev.AgentID)
	}

	if !isTurnBoundaryHook(ev) {
		return true
	}
	// **direct chat では受け口へ流さない**（設計 3-83）。
	//
	// **読む者が居ない。**turn ループはdirect chat では走らないので、流しても溜まるだけである。
	// 受け口は256件で埋まり、**人間が話しかけるたびに「あふれたので捨てました」の WARN が
	// 1行ずつ出てログが埋まる。**
	//
	// **捨てても turn の終わりの判定は壊れない。**`beginTurn` は turn を送る直前に
	// `stopSeenAt` と `hookSeenThisTurn` を消し、受け口も空にする。**戻したあとの
	// 1回目の判定は、人間が話していた間の hook を1件も見ない。**
	if rs.inDirectChatMode() {
		o.logger.Debug("人間が引き取っているので、turn の終わりの判定に使う hook は流しません",
			"identifier", rs.issue().Identifier, "hook", ev.HookEventName)
		return true
	}
	select {
	case rs.hookCh <- ev:
	default:
		o.logger.Warn("turn の終わりの判定に使う hook の受け口があふれたので捨てました",
			"identifier", rs.issue().Identifier, "hook", ev.HookEventName)
	}
	return true
}

// isTurnBoundaryHook は turn の終わりの判定に使う hook かを返す（設計 3-2）。
//
// 使うのは2つだけである。
//
//	Stop              turn の終わりの判定の起点
//	UserPromptSubmit  `<task-notification>` の検出（来たら turn は続いている）
//
// **`PreToolUse` / `PostToolUse` は使わない。**生きていることの確認だけに使う（設計 3-21）。
//
// ev: 判定する hook。
// 戻り値: 判定に使うなら true。
func isTurnBoundaryHook(ev hookserver.HookEvent) bool {
	switch ev.HookEventName {
	case hookStop:
		return true
	case hookUserPromptSubmit:
		return strings.HasPrefix(strings.TrimSpace(ev.Prompt), taskNotificationPrefix)
	default:
		return false
	}
}

// IssueSlug は issue の識別子から、設定ファイルと逃がし先の置き場所に使うスラグを作る
// （設計 3-2 の「`<issue のスラグ>` の作り方を1つに決める」）。
//
// **英数字とハイフン以外を全部ハイフンに置き換え、連続するハイフンを1つにまとめ、
// 小文字にする。**例: `Octocat/Hello_World#188` → `octocat-hello-world-188`。
//
// identifier: `<owner>/<repo>#<番号>` の形の識別子。
// 戻り値: スラグ。前後のハイフンは落とす。空になる場合は "issue" を返す。
func IssueSlug(identifier string) string {
	var b strings.Builder
	prevHyphen := false
	for _, r := range strings.ToLower(identifier) {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAlnum {
			b.WriteRune(r)
			prevHyphen = false
			continue
		}
		if prevHyphen {
			continue
		}
		b.WriteByte('-')
		prevHyphen = true
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "issue"
	}
	return s
}

// issueDir は issue ごとのディレクトリを返す（設計 3-12 / 3-19。issue #369）。
//
//	<.continuo_state>/issues/<issue のスラグ>
//
// identifier: issue の識別子。
// 戻り値: issue ごとのディレクトリの絶対パス。
func (o *Orchestrator) issueDir(identifier string) string {
	return filepath.Join(o.stateDir, hookserver.IssuesDirName, IssueSlug(identifier))
}

// pendingDir は hook の逃がし先を返す（設計 3-19）。
//
// identifier: issue の識別子。
// 戻り値: 逃がし先の絶対パス。
func (o *Orchestrator) pendingDir(identifier string) string {
	return filepath.Join(o.issueDir(identifier), hookserver.PendingDirName)
}

// RunningIdentifiers は印の集合（＝実行中の一覧）に入っている issue の識別子を返す。
//
// **印の集合は「実行中の一覧」と同じ1本である**（設計 3-25）。この関数は、その1本を
// 外から観測するためだけのものであり、判断には使わない。
//
// 戻り値: 印を持っている issue の識別子（順序は不定）。
func (o *Orchestrator) RunningIdentifiers() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]string, 0, len(o.runs))
	for _, rs := range o.runs {
		out = append(out, rs.issue().Identifier)
	}
	return out
}

// RunView は印を持っている run を外から観測するための写しである。
//
// **判断には使わない。**巡回・turn ループ・stall 検知はすべて内部の runState を見る。
// これは監視（第9段階のダッシュボード）と検査のための読み取り口である。
type RunView struct {
	// Identifier は issue の識別子である。
	Identifier string
	// TurnCount は continuo が送った turn の回数である（設計 3-14）。
	// **Claude Code 自身が投入する `<task-notification>` は数えていない。**
	TurnCount int
	// RetryCount は stall や起動失敗で積んだリトライの回数である。
	RetryCount int
	// BackoffUntil はこの時刻まで再 dispatch しない、という時刻である。
	BackoffUntil time.Time
	// WaitingQuota は枠待ちと判定して時計を止めていることを表す。
	WaitingQuota bool
	// WaitingHandoff は、切り上げを終え、行き先を待っていることを表す（「行き先を待つ」印。
	// runState の AwaitDestination。issue #262 / #273。設計 3-27a）。
	// **このあいだ continuo は turn を送らない。**担当を外すかは巡回の手放しが決める。
	WaitingHandoff bool
	// State は最後に取り直した Status である。
	State string
	// Title は issue のタイトルである。
	// **外部から来る文字列である。**表示するときは必ずエスケープすること。
	Title string
	// URL は issue の URL である。draft issue は URL を持たないので空文字になる。
	URL string
	// StartedAt はこの run が最初の turn を送った時刻である。ゼロ値ならまだ送っていない。
	StartedAt time.Time
	// LastHookAt は最後に hook を実際に受けた時刻である。
	// **ゼロ値なら、この run から hook を1件も受けていない。**
	// 人間が「エージェントが生きているか」を判断するのはこの値である。
	LastHookAt time.Time
	// StallClockAt は stall の時計である（設計 3-21）。
	// **hook 以外でも進む**（turn を送った・枠待ちを外した・猶予を与えた）。
	// **「最後に hook を受けた時刻」ではない。**それは LastHookAt である。
	StallClockAt time.Time
	// Tokens はこの run が始めてからの累計のトークンである（設計 3-15）。
	// **`requestId` で重複排除済みで、再 dispatch でセッションが変わった分も足してある。**
	Tokens TokenUsage
	// TokensAt は Tokens を集計した時刻である。ゼロ値なら一度も集計していない。
	TokensAt time.Time
}

// RunViews は印の集合に入っている run の写しを返す。
//
// 戻り値: run の写し（順序は不定）。
func (o *Orchestrator) RunViews() []RunView {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]RunView, 0, len(o.runs))
	for _, rs := range o.runs {
		snap := rs.snapshot()
		out = append(out, RunView{
			Identifier:     snap.Identifier,
			TurnCount:      snap.TurnCount,
			RetryCount:     snap.RetryCount,
			BackoffUntil:   snap.BackoffUntil,
			WaitingQuota:   snap.WaitingQuota,
			WaitingHandoff: snap.AwaitDestination,
			State:          snap.State,
			Title:          snap.Title,
			URL:            snap.URL,
			StartedAt:      snap.StartedAt,
			LastHookAt:     snap.LastHookAt,
			StallClockAt:   snap.LastSeenAt,
			Tokens:         snap.Tokens,
			TokensAt:       snap.TokensAt,
		})
	}
	return out
}
