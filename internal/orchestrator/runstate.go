package orchestrator

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/hookserver"
	"github.com/maimuzo/continuo/internal/normalize"
	"github.com/maimuzo/continuo/internal/statussignal"
	"github.com/maimuzo/continuo/internal/tracker"
)

// hookChanSize は run ごとの hook の受け口の深さである。
//
// **溢れたら捨てて警告を出す。**turn の終わりの判定に使うのは Stop と
// UserPromptSubmit（`<task-notification>`）だけなので、道具の hook が溜まって
// あふれても判定は壊れない。stall の時計は受け口とは無関係に OnHook が直接進めるため、
// 捨てても「生きていることの確認」は失われない（設計 3-21）。
const hookChanSize = 256

// maxTrackedSubagents は「走っている」と覚えておく subagent の件数の上限である。
//
// **hook の中身は外部入力である**（設計 3-2 / 3-23）。`agent_id` を作り変えた
// `SubagentStart` を何万件でも送れるので、上限が無いと1つの run のメモリが際限なく膨らむ。
//
// **上限に達したら、そこから先は覚えない**（`SubagentStop` を待たずに捨てる）。
// **覚えなかったぶんは「走っていない」側に倒れる。**倒す向きはこちらでなければならない。
// 逆に倒すと、作り話の `SubagentStart` を送るだけで引き渡しを永久に足止めできる。
const maxTrackedSubagents = 64

// maxSubagentLabelRunes は通知に載せる subagent の名前1つあたりの長さの上限（文字数）である。
//
// **`agent_id` も `agent_type` も外部入力であり、そのまま issue のコメントへ載る。**
const maxSubagentLabelRunes = 48

// backgroundTaskTypeSubagent は `background_tasks[].type` が subagent であることを表す値である。
//
// **実測で出ている値は `subagent` と `shell` と `monitor` の3つである**
// （docs/evidence/hooks_probe_20260817.jsonl と docs/evidence/artifact_watch_20261126.md）。
const backgroundTaskTypeSubagent = "subagent"

// backgroundTaskTypeMonitor は `background_tasks[].type` が monitor であることを表す値である。
//
// **Monitor ツールの監視と Artifact の監視の両方が、この値で届く**
// （docs/evidence/artifact_watch_20261126.md の実測）。
const backgroundTaskTypeMonitor = "monitor"

// artifactWatchPrefix は、Artifact の監視の `description` の先頭である（issue #357。設計 3-2）。
//
// **Claude Code 自身が付ける文である。**publish が張った監視でも、`ArtifactComments` で
// 張った監視でも、先頭は同じである（**末尾は違う**。`(auto-armed on publish)` と
// `(watch requested)`）。Claude Code がこの文を変えると見分けが外れ、以前と同じ
// 「待ち続ける」に戻る（今より悪くはならない）。
const artifactWatchPrefix = "live updates for artifact "

// artifactWatchLabel は、Artifact の監視をログと引き渡しの通知に載せるときの表示名である。
//
// **`description` は載せない。**中に非公開の Artifact の URL が入り、引き渡しの通知は
// issue のコメントへ載る。
const artifactWatchLabel = "artifact-watch"

// waitsForTurnEnd は、その処理が終わるまで turn の終わりを待つかを返す
// （設計 3-2 の「待つ処理」。issue #357）。
//
// **待たないのは Artifact の監視だけである。**Claude Code が publish のときに自動で張り、
// **自分からは終わらない**ので、待つと `background_tasks` が空の `Stop` が二度と来ない。
// Monitor ツールの監視・subagent・`run_in_background` の Bash は、終わればいずれ
// 空の `Stop` が来るので待つ。
//
// **見分けは3つの条件が揃ったときだけである。**種類（`monitor`）だけでは
// Monitor ツールの監視と区別できず、`command` の有無だけでも区別できない
// （Monitor ツールの `ws` の監視は `command` を持たない）。
//
// t: 判定する処理。
// 戻り値: 待つなら true。
func waitsForTurnEnd(t hookserver.BackgroundTask) bool {
	isArtifactWatch := t.Type == backgroundTaskTypeMonitor && t.Command == "" &&
		strings.HasPrefix(t.Description, artifactWatchPrefix)
	return !isArtifactWatch
}

// waitingBackgroundTasks は、待つ処理の件数を数える（設計 3-2）。
//
// tasks: 受け取った `background_tasks`。
// 戻り値: 待つ処理の件数。
func waitingBackgroundTasks(tasks []hookserver.BackgroundTask) int {
	n := 0
	for _, t := range tasks {
		if waitsForTurnEnd(t) {
			n++
		}
	}
	return n
}

// backgroundTaskLabel は、ログと引き渡しの通知に載せる表示名を返す（設計 3-81b）。
//
// **`subagent` なら `agent_type`、`shell` と Monitor ツールの監視なら `command` である**
// （docs/evidence/ の2つの記録）。**待たない処理（Artifact の監視）は固定の名前にする**
// （`description` に非公開の Artifact の URL が入っているため）。
//
// t: 表示名を作る処理。
// 戻り値: 表示名（均していない）。
func backgroundTaskLabel(t hookserver.BackgroundTask) string {
	if !waitsForTurnEnd(t) {
		return artifactWatchLabel
	}
	if t.AgentType != "" {
		return t.AgentType
	}
	return t.Command
}

// formatBackgroundTask は `<type>(<id>) <label>` の1行を作る（設計 3-81b / 3-23）。
//
// **均すのはここである。**`id` も `type` も `command` も hook から来る外部入力であり、
// 戻り値はそのままログと issue のコメントへ載る。
//
// taskType: 種類。
// id: 識別子。
// label: 表示名。
// 戻り値: 1行。
func formatBackgroundTask(taskType, id, label string) string {
	name := sanitizeSubagentField(taskType)
	if name == "" {
		name = "background"
	}
	line := name + "(" + sanitizeSubagentField(id) + ")"
	if l := sanitizeSubagentField(label); l != "" {
		line += " " + l
	}
	return line
}

// formatWaitingTasks は、届いた申告のうち待つ処理だけを、`formatBackgroundTask` の形で
// 名前順に並べる（設計 3-2。待ち直しのログに載せる）。
//
// tasks: 届いた `background_tasks`。
// 戻り値: 1行ずつの並び。待つ処理が無ければ nil。
func formatWaitingTasks(tasks []hookserver.BackgroundTask) []string {
	var out []string
	for _, t := range tasks {
		if !waitsForTurnEnd(t) {
			continue
		}
		out = append(out, formatBackgroundTask(t.Type, t.ID, backgroundTaskLabel(t)))
	}
	slices.Sort(out)
	return out
}

// backgroundTaskNote は「まだ走っている」と申告されたバックグラウンド処理1件である
// （設計 3-81）。
//
// **`backgroundSubagents` とは別に持つ。**あちらは設計 3-11 のもので、`type` が
// `subagent` のものだけを取り、`agent_id` から subagent の記録のパスを組み立てるのに使う。
// **`shell` を混ぜると、存在しないパスを人間へ案内することになる。**
// **こちらは設計 3-2 の判定（待つ処理が残っていれば未完了）と同じものを run の終わりでも
// 通すために持つので、種類で絞らない。**Artifact の監視も入る。**待つかどうかは `Waits` で持ち、
// 待たない処理も記録（pane を閉じる前のログ・引き渡しの通知）には載せる**（issue #357）。
type backgroundTaskNote struct {
	// ID は `background_tasks[].id` である。`SubagentStop` の `agent_id` と突き合わせる。
	ID string
	// Type は `background_tasks[].type` である（`subagent` / `shell` / `monitor`）。
	Type string
	// Label は人間が見て何かが分かる文字列である（`backgroundTaskLabel`。`agent_type` か
	// `command`、Artifact の監視は `artifact-watch`）。
	Label string
	// Waits は、終わるまで turn の終わりを待つ処理かどうかである（`waitsForTurnEnd`）。
	Waits bool
}

// runState は run ごとの実行時状態である（設計 3-25 の型定義）。
//
// **プロセスが落ちると消える。**永続化層は作らない（設計 3-4）。
// orchestrator が `map[string]*runState` で持ち、**この map に入っていることが
// 「自分が取った」印であり「実行中」でもある**（設計 3-10 / 3-25。2つの集合を持たない）。
//
// **複数の goroutine が触る。**巡回のループ（stall の判定・照合）と、run ごとの
// turn ループと、hook の配送が同時に触るので、可変のフィールドは mu で守る。
type runState struct {
	// mu は下の可変フィールドを守る。
	mu sync.Mutex

	// ===== 設計 3-25 が定める項目 =====

	// IssueID は project item の ID である（印の map のキーでもある）。
	IssueID string
	// AgentName は herdr の agent 名である。agent.prompt / agent.wait の宛先はこれである。
	AgentName normalize.SafeName
	// PaneID は herdr の pane ID である。pane.close の宛先である。
	PaneID string
	// SessionUUID は Claude Code のセッション UUID である。
	// **起動のたびに新しく採番する**（一度使った UUID は再利用できない。設計 3-3）。
	SessionUUID string
	// PromptID は直前に受けた hook の prompt_id である。
	// **投入時には取れない**ので UserPromptSubmit を受けた時点で入れる（設計 3-25）。
	// 空なら照合しない。
	PromptID string
	// TurnCount は continuo が送ったプロンプトの回数である（設計 3-14）。
	// **Claude Code 自身が投入する `<task-notification>` は数えない。**
	// **枠が明けたときに送る継続の指示は数える**（設計 3-27）。
	TurnCount int
	// RetryCount は stall や起動失敗で積んだリトライの回数である（設計 3-21）。
	RetryCount int
	// BackoffUntil はこの時刻まで再 dispatch しない、という時刻である。ゼロ値なら待たない。
	BackoffUntil time.Time
	// WaitingQuota は枠待ちと判定したことを表す（設計 3-27）。
	// **真の間は stall と turn_timeout の判定を飛ばす。**
	// 外す契機は2つある（枠の resets_at を過ぎたこと／使い切っている枠が無くなったこと）。
	WaitingQuota bool
	// NeedsPrompt は次の turn を送るべき状態であることを表す（設計 3-4 の段5b）。
	// turn ループが拾って agent.prompt を送り、送ったら false へ戻す。
	NeedsPrompt bool
	// StartedAt はこの run が最初の turn を送った時刻である。
	// 「この run が書いたコメント」を前の run のものと区別するのに使う（設計 3-25）。
	StartedAt time.Time
	// LastSeenAt は stall の時計である（設計 3-21）。
	//
	// **これは「最後に hook を受けた時刻」ではない。**hook を1件も受けていなくても、
	// turn を送った時点（beginTurn）・枠待ちを外した時点（clearWaitingQuota）・
	// **`agent_status` が `working` だったのを確かめた時点（noteWorking）**に現在時刻へ進む。
	// **stall の判定にだけ使う。**「最後に hook を受けた時刻」は LastHookAt が持つ。
	//
	// **人間へ見せる打ち切りの文面も、この時計との差を「動かなかった長さ」として出す。**
	// run を作った時点で現在時刻を入れる（ゼロ値のままだと 1970 年からの経過を表示してしまう）。
	LastSeenAt time.Time
	// **`LastRevision` と `RevisionAt` は消えた**（issue #173。実装レビュー1周目の MEDIUM）。
	//
	// **書かれるが、決定に使う箇所が1つも無い形で残っていた。**
	// 打ち切りの時計をリセットするのに画面の版を使う形は 2026-09-08 にやめた
	// （実測で、働いている3つの pane が2分間ずっと `revision: 1` だった。
	// [docs/spec/turn_end_detect_mechanizm.md](../../docs/spec/turn_end_detect_mechanizm.md) の 3-1）。
	// **写しへ詰める処理も落ちていたので、読み手にはゼロ値だけが見えていた。**
	// **1970 年起点の経過を出す落とし穴になるので、宣言ごと消した。**
	// LastHookAt は最後に hook を実際に受けた時刻である。
	//
	// **進めるのは noteHook だけである。**1件も受けていなければゼロ値のままである。
	// **人間が「エージェントが生きているか」を見る欄はこちらである**（ダッシュボード）。
	// stall の時計（LastSeenAt）と混ぜると、固まったエージェントでも
	// continuo が次の turn を送った瞬間に「0秒前」と表示されてしまう。
	LastHookAt time.Time

	// ===== 設計 3-25 の型に無いが、実装に要る項目 =====

	// Issue は dispatch した時点の issue のスナップショットである。
	// プロンプトの変数展開・表明の対象の解決・コメントの投稿先に使う。
	Issue tracker.Issue
	// LastWrittenState は continuo がこの run のためにカンバンへ最後に書いた Status である。
	//
	// **知らない Status になった issue へ「元は何だったか」を書くために持つ**（設計 3-50）。
	// **書き込みが成功した時点でだけ入れる。**入れるのは着手の段2（running_state）と、
	// 表明どおりに Status を動かしたときである。ゼロ値なら continuo は1度も書いていない。
	LastWrittenState string
	// WorktreePath は worktree の絶対パスである。
	WorktreePath string
	// Base は worktree を作ったときの base である（片付けの手順2b に要る）。
	Base normalize.SafeName
	// SettingsPath は issue ごとの Claude Code の設定ファイルの絶対パスである（設計 3-12）。
	SettingsPath string
	// HerdrWorkspaceID は herdr が開いた workspace の ID である（worktree.remove に要る）。
	HerdrWorkspaceID string
	// TranscriptPath は直近の hook が渡した transcript のパスである（設計 3-15 / 3-25）。
	TranscriptPath string
	// QuotaResetAt は枠待ちを外す時刻である（設計 3-27）。
	QuotaResetAt time.Time
	// WeeklyShortSince は、この run について余裕の無い1週間の枠を最初に見た時刻である
	// （設計 3-27。issue #197）。
	//
	// **枠待ちの印（WaitingQuota）とは切り離して持つ。**
	// 印は5時間の枠に余裕が戻るたびに外れるので（reconcile.go の checkStalls）、
	// **印に紐づけると、外れるたびに0へ戻って経過が永久に伸びない。**
	//
	// **run ごとに持つ。**機械に1つだけ持つと、**枠の余裕が無くなったあとに着手した run を、
	// 1分も待たずに手放すことになる。**この run が余裕の無さを見てからの経過を測る。
	//
	// **写し（runSnapshot）に載せる**（issue #173）。**読むのは巡回と手放しの2箇所で、どちらも写しを通して読む。**
	// **欄を直に読む経路を別に作らないこと。**写しを通さない古い値を正だと思って読む人が出る。
	WeeklyShortSince time.Time
	// MarginCutSent は、この run へレートリミットのマージンを切ったときの切り上げの指示を送ったことを表す
	// （切り上げ済みフラグ。issue #262。設計 3-27a）。
	//
	// **立てるのは、turn ループが切り上げの文面を実際に送れたときだけである。**`buildTurnText` が文面を
	// 返しても、送らずに戻る道（direct chat に入った・待ちのコンテキストが切れた）と、届いたか分からない
	// 一時的な失敗（`turnTransient`）では立てない。**送っていない切り上げを送ったことにすると、
	// push と引き継ぎのコメントを書かせる turn が飛ぶ。**
	//
	// **下ろすのは、turn の終わりの行き先の判定（`decideAfterTurn`）と、新しい試行の始まりと、
	// direct chat に入れたとき・戻したときである。**メモリだけに持つ（continuo を起動し直すと消える）。
	MarginCutSent bool
	// AwaitDestination は、切り上げを終えた run の行き先を turn の終わりに決めきれず、
	// 巡回に決め直させていることを表す（「行き先を待つ」印。issue #262。設計 3-27a）。
	//
	// **立てるのは、1週間の期間で担当を外しうるときである**（リセットまでが待つ上限を超えるか、
	// リセットの時刻を読めない）。このとき turn ループは何も送らずに抜けている。
	// **担当を外すのは今の巡回の手放し（`releaseQuotaWaitExceeded`）で、印の立った run は、そこの3つの待ちを飛ばす。**
	//
	// **下ろすのは、巡回が行き先を決め直したときと、新しい試行の始まりと、direct chat に入れたとき・
	// 戻したときである。**メモリだけに持つ。
	AwaitDestination bool
	// QuotaProbeStateSeq は、手放してよいかを見るときに読んだ
	// herdr の `state_change_seq`（agent の状態が変わるたびに増える連番）である
	// （設計 3-27。issue #173 / #197）。
	//
	// **`revision`（pane の版）を使ってはならない**（issue #173）。
	// **あれは画面を1バイトも見ていない。**herdr が増やすのは
	// **端末タイトルの、装飾を落とした本文が変わったとき**だけである
	// （落とす装飾は点字1文字か `·✢✳✶✻✽◐◓◑◒` の10文字）。
	// **continuo は端末タイトルを設定しない。**書いているのは Claude Code 自身で、
	// **continuo の pane では `<owner>/<repo>#<番号>` を最後まで変えない。**
	// **実測（2026-09-08、herdr 0.8.2）で、働いている3つの pane が2分間ずっと `revision: 1` だった。**
	// **つまり「2回続けて同じ版」は常に真で、判定は実質
	// 「`agent_status` を2回読んだ」だけになっていた。**
	// **30秒あけた2回の読み取りの間に `working` の山が丸ごと入っていても気づけない。**
	//
	// **連番は、その agent の状態が変わったときだけ刻み直される。**
	// herdr は通し番号を全体で1本持つが、書き戻すのは状態が実際に変わった当の terminal だけである
	// （`src/app/actions.rs` の `if change.previous_state != change.state`）。
	// **他の agent が動いても、この agent の値は動かない。**
	// **`idle` と `done` の行き来でも動かない**（違いは「人間がその tab を見たか」で、内部の状態は同じである）。
	//
	// **この項目は、手放しの判定が自分で読んだ連番だけを覚える。**
	// **2回続けて同じなら「その間に状態が1度も変わっていない」である。**
	QuotaProbeStateSeq uint64
	// quotaReleaseUnknownWarned は「担当を確かめられないので見送ります」を
	// 既に1回出したかどうかである（issue #173）。
	//
	// **run ごとに1回だけ出すために持つ。**issue がカンバンから見えなくなった run は
	// 手放しの経路で永久に確かめられず、**毎巡回で出すと既定の30秒間隔で1時間に120行になる。**
	// **理由を読みやすくするのが issue #173 の目的なので、そこを埋めてはならない。**
	//
	// **`beginAttempt` で偽へ戻す。**やり直した attempt では、また1回出してよい。
	quotaReleaseUnknownWarned bool
	// quotaReleaseNotContinuoWarned は「担当continuo の値が continuo の選択肢ではないので見送ります」を
	// 既に1回出したかどうかである（issue #369 実装レビュー4周目）。
	//
	// **`quotaReleaseUnknownWarned` と分ける。**1つを共有すると、先に出したほうが、もう一方を
	// attempt のあいだ丸ごと黙らせる。`beginAttempt` で偽へ戻す。
	quotaReleaseNotContinuoWarned bool
	// paneUnreadableWarned は「画面の状態を読めない」を既に1回出したかである（issue #173）。
	//
	// **`quotaReleaseUnknownWarned` と分ける。**1つを共有すると、
	// **先に出したほうが、もう一方を attempt のあいだ丸ごと黙らせる。**
	paneUnreadableWarned bool
	// quotaReleaseFailedWarned は「担当を手放せませんでした」を既に1回出したかである（issue #173）。
	//
	// **`ClearAssigneeValue` が落ち続ける run は、毎巡回2行の `Warn` を出す**（合計240行）。
	// **この札が消すのは、そのうち1行ぶん**（120行）**である。**
	// **もう1行**（`releaseOwnValue` の側。欄を空にできなかった `Warn`）**は既存のログなので、札を付けていない。**
	quotaReleaseFailedWarned bool
	// QuotaProbeSeen は、上の連番を1度でも読んだかを表す。
	//
	// **連番は0から始まるので、値だけでは「まだ読んでいない」と「0だった」を分けられない。**
	// **初回は必ず「止まっていない」と答える**（そこからどれだけ止まっていたかが分からない）。
	//
	// **起動直後の run を守っているのは、この欄である。**
	// 「連番が0なら偽」の門は `noteQuotaProbe` の本体にある。**そこ1箇所だけである。**
	// **消してはならない。**消すと、連番を返さない herdr の版で
	// **0 と 0 を比べて恒真へ戻る**（`state_change_seq` は `omitempty` である）。
	// **`paneStopped` の側には無い。**8周目に、同じ門を2箇所へ書いていたのをこちらへ寄せた。
	// **`agent_status` が `idle` か `done` を返す時点で、内部の状態は初期値の `Unknown` から
	// 必ず1度は変わっており、連番は1以上である。**
	QuotaProbeSeen bool
	// AfterRunDone は、この run で `workspace_hooks.after_run` を走らせ切ったかを表す
	// （issue #197）。
	//
	// **やり直しのために持つ。**`RunAfterRunOnce` は2回目以降「走らせていない」を返すので、
	// **担当を外すのに失敗して次の巡回でやり直すと、既に push してあるのに
	// 「remote に続きが入っていないことがあります」と issue へ書くことになる。**
	AfterRunDone bool
	// Tokens はこの run が始めてからの累計のトークンである（設計 3-15）。
	//
	// **中身は「いまのセッションの transcript を `requestId` で重複排除して足した値」＋
	// 「それより前のセッションの分（tokensBase）」である。**
	// transcript のファイル名はセッション UUID なので（設計 3-15 の実測）、
	// 再 dispatch で UUID を採り直すと集計の対象ファイルが別物になる。
	// **足しておかないと、ダッシュボードの累計が再 dispatch のたびに巻き戻る。**
	// **ダッシュボード（第9段階）だけが読む。**判断には使わない。
	Tokens TokenUsage
	// tokensBase は前のセッションまでの累計である（セッションを採り直した時点で畳み込む）。
	// **foldTokensBase が Tokens をここへ移し、setTokens がこれに足して Tokens を作る。**
	//
	// **セッションへ `--resume` で復帰したときは畳み込まない**（設計 3-3b）。
	// 復帰すると transcript のファイルは同じままなので、畳み込むと
	// **同じファイルの中身を2回数える。**
	tokensBase TokenUsage
	// TokensAt は Tokens を集計した時刻である。ゼロ値なら一度も集計していない。
	TokensAt time.Time
	// MissingSignal は前回の turn に表明が無かったことを表す（設計 3-25 の第3層）。
	// 真なら次の継続の指示に、表明を促す1文を差し込む。
	MissingSignal bool
	// InvalidSignals は、前回の turn の表明のうち取り得る値に無かったものである
	// （issue #274 の経路2。設計 3-25）。空でなければ、次の継続の指示が
	// 「続けてください」の代わりに、その値と取り得る値の一覧を返す。
	//
	// **メモリの中だけに持つ**（`MissingSignal` と同じ）。身元ファイルにも、立て直しで読む
	// 状態にも書かない。**次の turn の終わりで上書きするまで残す。**継続の指示を組み立てた
	// ときに空へ戻すと、レートリミット明けの送り直しで一覧が落ちる。
	InvalidSignals []statussignal.Invalid
	// Finished は run が終わって印から外したことを表す。
	// turn ループが自分の goroutine を止める判定に使う。
	Finished bool
	// SendFirstPrompt は「次に送る turn は1回目の本文（5-3）である」ことを表す。
	//
	// **会話履歴の有無を表す値ではない**（設計 3-3b）。以前は「いまのセッションに
	// 会話履歴が無い」という1つの値でこの分岐を兼ねていたが、**再着手でセッションへ
	// `--resume` で復帰するようになって、その2つは一致しなくなった。**
	// 復帰した run には会話履歴があるのに、送るのは1回目の本文だからである。
	// **1つの値に2つの意味を持たせると、どちらの意味で書かれた分岐なのかが読めなくなる。**
	//
	// **着手と再着手で真になる**（beginAttempt）。1回目の本文には「issue を読むこと」と
	// 「紐づく PR も読むこと」が入っており、**`In Review` から差し戻された issue で
	// 新しく付いたレビューを読ませられるのは、この本文だけである。**
	//
	// **復元で引き継いだ run は偽である**（設計 3-4 の段5c）。continuo が起動し直された
	// だけで、その worker は前の turn の続きを走らせている最中かもしれない。送るのは
	// **継続の指示（5-4）**である。**turn 数を 1 から数え直すのは打ち切りの計算のためで
	// あって、1回目をやり直すことではない。**
	//
	// **turn を1つ送るたびに偽へ戻す**（beginTurn）。
	SendFirstPrompt bool

	// ===== run の終わり方と worker の世代 =====

	// terminating は「この run を終わらせる処理」が走っている最中であることを表す。
	//
	// **巡回のループが同じ run を続けて終わらせにかかるのを防ぐ。**終わらせる処理は
	// 3-25 の9段（`agent.prompt` を待ち受けつきで呼ぶ）を通ることがあり、既定では最大
	// 1時間返らない。その間に次の巡回が来ても、二重に走らせてはならない。
	//
	// **リトライを積んでバックオフに入る場合は偽へ戻す**（run はまだ続くため）。
	//
	// **書き戻しはこの印を取らない**（設計 3-56）。取らせると「終わらせない持ち主」が
	// できてしまい、この印を見て「終わらせる処理が走っている」と判断する場所が
	// すべて誤判定する。書き戻しは `rewriting` を使う。
	terminating bool
	// rewriting は「カンバンの自動化が動かした Status の書き戻し」が飛んでいる最中である
	// ことを表す（設計 3-56）。
	//
	// **`terminating` とは別の印である。**書き戻しは run を終わらせない。
	// **この印が立っている間は run を手放してはならない。**手放したあとに書き込みが
	// 着地すると、印の消えた issue に「作業中」の Status が書かれ、次の巡回が
	// **同じ worktree に2本目の Claude Code を立てる。**
	rewriting bool
	// rewriteDone は、飛んでいる書き戻しが終わったときに閉じるチャネルである。
	// **`rewriting` が偽のときは nil である。**
	rewriteDone chan struct{}
	// terminalWaiting は、書き戻しの終わりを待っている「終わらせる処理」の本数である
	// （設計 3-56）。
	//
	// **1本でも待っていれば、新しい書き戻しは始めない。**始めさせると、待っている側が
	// 書き戻しの列に永久に割り込まれる。
	terminalWaiting int
	// workerEpoch は worker（pane と agent）を起こした回数である。
	//
	// **turn ループは自分が起こされたときの世代を覚えておき、それが変わっていたら
	// run を諦めない**（設計 3-21）。巡回の stall 検知が先に run を諦めたあと、まだ
	// `agent.prompt` の待ちに入っていた turn ループが同じ run をもう一度諦めると、
	// RetryCount が2倍の速さで消費される。
	workerEpoch int
	// workerStopped は、いまの世代の worker が既に止められている（pane を閉じた）
	// ことを表す。startRun が新しい worker を起こすたびに偽へ戻す。
	workerStopped bool

	// ===== turn の終わりの判定に使う、turn ごとの状態 =====

	// hookCh は turn の終わりの判定に使う hook の受け口である。
	// **stall の時計とは独立している。**溢れたら捨てて警告を出す。
	hookCh chan hookserver.HookEvent
	// stopSeenAt は「待つ処理が残っていない Stop」（`isEmptyStop`。設計 3-2）を最後に受けた時刻である。
	// turn を送るたびにゼロ値へ戻す。
	stopSeenAt time.Time
	// hookSeenThisTurn は、この turn で hook を1件でも受けたかどうかである。
	// 枠待ちの判定の条件その2（この run から hook が来ていない）に使う（設計 3-27）。
	hookSeenThisTurn bool
	// LastBusyHookAt は、**turn を処理している間にしか出ない** hook を最後に受けた時刻である
	// （設計 3-80b。どれを数えるかは `isBusyHook`）。
	//
	// **起動の確認が「Claude Code は走っている」と判断する唯一の材料である。**
	// **`LastHookAt` では代われない。**あちらは `SessionStart` でも
	// `Notification`（`idle_prompt`）でも進むので、**入力待ちのまま止まった Claude Code まで
	// 「走っている」と読んでしまう。**そうなると `agent.start` のやり直しが1回も起きず、
	// 来ない `Stop` を `claude.turn_timeout_ms`（既定1時間）待つことになる。
	//
	// **turn をまたいで持ち越す。**`beginTurn` では戻さない。見るのは着手の段10 だけであり、
	// **そこは「この起動の確認を始めてから届いたか」を時刻の比較で決めている。**
	LastBusyHookAt time.Time
	// runningSubagents は、いま走っている subagent である（キー: `agent_id`、値: `agent_type`）。
	//
	// **`blocked` で esc を送る前に「走っているものがあるか」を見るためだけに持つ**
	// （設計 3-11 の「走っている subagent を待ってから esc を送る」）。
	// **turn の終わりの判定には使わない。**判定は `Stop` の `background_tasks` である（設計 3-2）。
	//
	// **`SubagentStart` で足し、`SubagentStop` で外す。**turn を送るたび（`beginTurn`）と、
	// 「待つ処理が残っていない `Stop`」（`isEmptyStop`）を受けたときに空へ戻す。
	// **戻さないと、`SubagentStop` を1件取りこぼしただけで印が永久に残る。**
	runningSubagents map[string]string
	// backgroundSubagents は、直近の `Stop` / `SubagentStop` が申告した走行中の subagent である
	// （キー: `background_tasks[].id`、値: `agent_type`）。
	//
	// **`runningSubagents` と足し合わせて使う**（設計 3-11）。**片方だけでは足りない。**
	// 親が subagent を待っている間は `Stop` が1度も来ないので `background_tasks` が空のままであり、
	// 逆に `SubagentStart` を取りこぼすと `runningSubagents` が空のままになる。
	//
	// **`id` と `agent_id` は突き合わせられる**（設計 1-3。`SubagentStart.agent_id` /
	// `Stop.background_tasks[].id` / `SubagentStop.agent_id` は named subagent 15件すべてで
	// 同じ文字列だった）。だから2つを1つの集合にまとめてよい。
	//
	// **`type` が `subagent` のものだけを入れる。**`shell` のものは、この節が扱う
	// 「サブエージェントを止めた」の話ではない。
	//
	// **`SubagentStop` を受けたら、その `agent_id` をここからも外す**（`noteSubagentStop`）。
	// **`SubagentStop` 自身が `background_tasks` を持ってきて、いま終わったその subagent を
	// `status` が `running` のまま載せてくるためである**（実測記録1件で確認）。
	// **turn を送るときと「待つ処理が残っていない `Stop`」（`isEmptyStop`）でも空へ戻すが、
	// `blocked` で終わる turn にはどちらも来ない。**
	backgroundSubagents map[string]string
	// backgroundTasks は、直近の `Stop` / `SubagentStop` が申告した走行中の処理である
	// （設計 3-81）。**種類で絞らない。**`shell`（`run_in_background` の Bash）も
	// Artifact の監視（`Waits` が偽）も入る。
	//
	// **`backgroundSubagents` とは目的が違う。**あちらは設計 3-11 のもので、
	// esc を送る前に「走っている subagent があるか」を見るのと、記録のパスを組み立てるのに使う。
	// **こちらは run を終える前に「turn の終わりと同じ判定」を1度通すために持つ。**
	// **待つかどうかは、件数ではなく `Waits` が真の件数で決める**（`waitingBackgroundTaskCount`。
	// 設計 3-2。issue #357）。
	//
	// **空へ戻るのは、turn を送るときと、本当に空の申告を受けたときである。**待つ処理が無くて
	// Artifact の監視だけが残る `Stop` では、その申告で入れ替わったまま残る
	// （待たないが、記録には載せるため）。`SubagentStop` の `agent_id` でも外す。
	//
	// **件数は `maxTrackedSubagents` で切る。**hook は外部入力である（設計 3-2 / 3-23）。
	backgroundTasks []backgroundTaskNote
	// handoffSubagents は **esc を送った時点で**走っていた subagent である（設計 3-11）。
	// キーと値は `runningSubagents` と同じ（`agent_id` → `agent_type`）。
	//
	// **引き渡しの通知は、理由の文面も【調べるところ】もここから作る。**
	// 通知を投稿するのは esc の数百ミリ秒あとであり、その間に `SubagentStop` が届くと、
	// **「N 件を止めました」と書きながら、記録は1件も載らない**が起きる。
	// **どちらも同じ時点で数える。**
	handoffSubagents map[string]string
	// handoffSubagentsFrozen は handoffSubagents に値を入れ終えたかどうかである。
	//
	// **0件で凍結した場合と、1度も凍結していない場合を区別するために持つ。**
	// 偽のあいだ（`blocked` 以外の引き渡し）は、いま走っているものをそのまま使う。
	handoffSubagentsFrozen bool
	// escClosedToolPrompt は、作業の途中で確認の画面に止まり、continuo が esc で閉じたことを表す
	// （`blockedScreen.escMayLookLikeRejection` が真のときだけ。種類がツールの権限の確認・AskUserQuestion・
	// 見分けられなかったもので、読み直して確認の画面でなくなっていなかったとき。設計 3-11。issue #347）。
	//
	// **esc で閉じたツールの確認は会話に「The user doesn't want to proceed with this tool use」を、
	// AskUserQuestion は「User declined to answer questions」を残す。**
	// 同じ会話へ続けて送る「コメントを書いてください」（`buildCommentRequestPrompt`）に、
	// 人間の拒否ではないと添えるために持つ。**起動の道では立てない**（そこから書かせ直しへは届かない）。
	// **run と一緒に消える。**人間が direct chat で引き取ったときは下ろす（`abortTerminalForHuman`）。
	escClosedToolPrompt bool
	// turnLoopRunning は turn ループの goroutine が走っているかどうかである。
	// **同じ run に2本目を立てない**ための印である。
	turnLoopRunning bool
	// awaitTurnEnd は「turn を送らずに、走っている turn の終わりを待つ」ことを表す。
	//
	// **復元で `agent_status` が `working` の run を引き継いだときに立てる**
	// （設計 3-4 の段5a2）。立てないと、その run の turn ループが1本も起きず、
	// `Stop` hook を誰も読まないまま claude.turn_timeout_ms まで放置される。
	// 巡回が拾って turn ループを起こし、起こしたら偽へ戻す。
	awaitTurnEnd bool
	// directChatMode は「人間が pane で直接エージェントと話している」ことを表す（設計 3-83）。
	//
	// **立っているあいだ、continuo はこの run に手を出さない。**turn を送らず、
	// 表明も読まず、stall 検知の対象にもせず、**`pane.close` を1回も呼ばない。**
	//
	// **印を持つ run が direct chat へ入る入口は3つある**（設計 3-83b）。巡回の段1・用意の段3・
	// 復元の段5a。**下ろすのは巡回の段2 と、手を離す経路の段1 である**（設計 3-83h）。
	directChatMode bool
	// directChatPauseCtx は、direct chat へ入ったときに終わるコンテキストである（設計 3-83）。
	//
	// **turn ループはこれで herdr の待ちだけを打ち切る。**`workerStopCtx` を流用しては
	// ならない。あちらは「continuo が pane を閉じた」という意味で、`selfStoppedTurn` が
	// その印を見て失敗の扱いを変える。**混ぜると、pane が生きているのに
	// 「自分で止めた」と記録される。**
	//
	// **`directChatMode` と同じ mutex の中で入れ替える。**turn ループが読むのは起動時の1回
	// だけなので、下ろすのと張り直すのが割れると、次に入ったときにどちらの ctx が
	// 切られるかが実行のたびに変わる。
	directChatPauseCtx    context.Context
	directChatPauseCancel context.CancelFunc
	// preparing は「direct chat の pane を用意している最中」の記録である（設計 3-83d の用意の段1）。
	//
	// **立てるのは用意の段1、下ろすのは用意の段3 だけである。**
	// **立っているあいだ、巡回は印の出し入れだけを行い、後始末は用意の段3 に任せる**
	// （設計 3-83b の段1〜段5）。用意の段2 が使っている pane を巡回が閉じないためである。
	//
	// **判定は `o.mu` の中で行う**（設計 3-83b の段2）。巡回の段2 と用意の段3 が
	// 同じロックの中で読み書きするので、非同期に立つ値を巡回が読む隙間ができない。
	// **値そのものは `rs.mu` が守る**（ロックの順は `o.mu` → `rs.mu`）。
	preparing bool
	// preparingSeenState は、用意中に巡回が見た Status である（設計 3-83b の段2）。
	// **巡回ごとに上書きする。**`direct_chat_state` を見たときも書く。
	preparingSeenState string
	// preparingSeenAt は preparingSeenState を見た時刻である。
	// **用意の段3 は、自分の取り直しとこれの新しいほうで判定する**（設計 3-83d）。
	preparingSeenAt time.Time
	// startedPaneID は `agent.start` が成功した pane の ID である（設計 3-83f。判断票6周目）。
	//
	// **打ち切りの終え方を決めるためだけに持つ。**`PaneID` が空でなく、これと一致するときだけ
	// 「その pane で Claude Code が起動済み」と読む。**着手の段8 と `ensureAgentComment` の段4 は
	// `agent.start` の前に `PaneID` を立てるので、`PaneID` だけでは Claude Code が居るかを決められない。**
	// **復元で引き取った run は、引き取った pane の ID を入れる**（`Adopt`）。
	startedPaneID string
	// closedRecord は、この run の「閉じた記録」（設計 3-85。issue #246）の持ち越しである。
	//
	// **立てるのは2か所だけである。**報告の書かせ直しの段2（`ensureAgentComment`）が、
	// 記録を書く代わりに「保留」を立てる。pane を閉じ損ねたときは「閉じ損ねた」を立てる
	// （保留は捨てる。Claude Code が生きたまま記録を付けないため）。
	// **下ろすのは、その run の次の閉じ方である**（保留なら書いて下ろす。`settleClosedRecord`）。
	// 「閉じ損ねた」は、閉じ損ねた pane（`failedPaneIDs`）が全部無くなったときに下ろす。
	closedRecord closedRecordState
	// failedPaneIDs は、この run が閉じ損ねた pane の ID である（設計 3-85d）。
	//
	// **run 全体の「閉じ損ねた」だけで持つと、やり直しのあいだ一度も下りない。**
	// 巡回は run が受け持っている worktree を見ないので、閉じ損ねた pane は run が終わるまで誰も閉じない。
	// **次に pane を閉じるときに、ここにある pane をもう一度閉じてみる**（`settleClosedRecord`）。
	failedPaneIDs []string
	// directExitToTerminal は「direct chat から `terminal_states` へ直接抜けた」印である（設計 3-83g）。
	//
	// **立っていたら `ensureAgentComment` は入口で抜ける。**人間が Claude Code を終了させてから
	// `Done` へ動かすのは人間が名指しした出口であり、書かせに行くと終了させたものを
	// `--resume` で立て直すことになる。**direct chat へ入るときに下ろす**（設計 3-83b の段1。
	// 打ち切りで run が続いたあと、後の正常な終わりで成果のコメントの確認を飛ばさないため）。
	directExitToTerminal bool
	// busyCheckBeforeSend は「次の turn を送る直前に、応答を書いている最中かを見る」印である
	// （設計 3-83b の段4・3-83g）。
	//
	// **direct chat から作業中の Status へ戻した run にだけ立てる。**立っていたら turn ループは
	// 送る直前に `agent.get` を1本投げ、`working` なら送らずに turn の終わりを待つ。
	// 人間が話しかけた直後に戻すと、そこへ投げた指示が人間の turn と混ざるためである。
	busyCheckBeforeSend bool
	// externalMoveSince は「continuo が意図していない Status へ外から動かされている」と
	// 最初に見た時刻である（設計 3-50 / 3-74）。ゼロ値なら、いまは continuo が
	// 意図した Status（`active_states` のいずれか）である。
	//
	// **猶予の起点である。**巡回のたびに入れ直すと猶予が永久に切れないので、
	// 既に入っているときは触らない。`active_states` に戻ったら消す。
	externalMoveSince time.Time
	// handoffCheckedAt は、走っている最中に担当を最後に確かめ直した時刻である（設計 3-77c）。
	//
	// **ゼロ値なら1度も確かめていない。**確かめるのは巡回ごとと、毎回の turn の終わりと、再開の前である
	// （issue #369。前の版の `recheck_interval_ms` は消した）。
	handoffCheckedAt time.Time
	// handoffMoved は引き継ぎの印である（issue #369。計画の「前の担当（run があるとき）」）。
	//
	// **担当continuo の欄が他の continuo の選択肢になった・空で自分の hold が外れたと分かった run に立つ。**
	// 立っている run は、turn の終わりに表明を読まず、Status を書かない（Status を書く本体の頭で止める）。
	// **欄が自分の選択肢へ戻ったときだけ下ろす**（`tryUnmarkHandoff`）。
	handoffMoved bool
	// handoffMovedTo は、印を付けたときの担当continuo の値である（ログに出す）。
	handoffMovedTo string
	// handoffPushPending は、次の turn として push を頼む文面を送る印である。
	handoffPushPending bool
	// handoffPushSent は、push を頼む turn を送ったかである（**1度だけ送る**）。
	handoffPushSent bool
	// handoffAcquiredHere は、この run を着手するときに continuo がこの issue の
	// 担当continuo の値を書いたかである（設計 3-77c）。
	//
	// **着手を取りやめたときに、書いた担当continuo の値を空にし戻すために持つ。**残すと、
	// **着手しなかった issue をほかの機械が `idle_timeout_ms`（既定18時間）触らない。**
	// **人間が付けた担当を引き取った run では偽である**（消し戻してはならない）。
	handoffAcquiredHere bool
	// gateHeld は、この run を着手するときに関門が書いた hold である（NeedHold。書いていなければゼロ値）。
	// 着手を取りやめるときに取り下げてよい hold を決める（releaseStrayHold。issue #369 実装レビュー3周目）。
	gateHeld handoff.Hold
	// externalMoveKind は externalMoveSince がどの種類の動かされ方を数えているかである
	// （設計 3-74）。**種類が変わったら起点を切り直すために持つ。**
	//
	// **同時には起きないが、順に起きる。**知らない Status で9分待った run が、続けて
	// 自動化に `Done` へ動かされることがある。起点を繰り越すと、そこから測る猶予が
	// 残り1分しかない。**別の理由で止まりかけたのだから、猶予は最初から数え直す。**
	externalMoveKind externalMoveKind
	// automatedRewrites は、対応表（`tracker.automated_state_rewrite`）のキーの Status を
	// 書き戻した回数である（設計 3-56）。**キーは動かされた先の Status（小文字にして前後の空白を落としたもの）。**
	// **動かしたのが自動化か人間かは問わず、同じ枠で数える**（設計 3-54。issue #299）。
	//
	// **上限を持たないと止まらない。**書き戻した直後に自動化がまた動く組み合わせがあると、
	// continuo とカンバンが同じ issue の Status を押し合い続ける。
	automatedRewrites map[string]int
	// automatedRewriteFailures は、書き戻しが**カンバンを1ミリも動かせないまま終わった**回数である
	// （設計 3-56）。キーは automatedRewrites と同じ作り方である。
	//
	// **押し合いの上限とは別に数える。**カンバンが動かなかったぶんは押し合いの枠を返すので、
	// **返すだけだと「毎回失敗する書き込みを永久に打ち続ける」ことになる。**
	// 人間が戻す先の選択肢をカンバンから消した場合がそれである。
	// **カンバンが目的の Status になったら 0 に戻す。**
	// **上限に達したまま時間が経ったときも 0 に戻す**（`expireAutomatedRewriteFailures`）。
	// 戻さないと「続けて何回」を数えているつもりで、**通信が回復しても永久に拒む。**
	automatedRewriteFailures map[string]int
	// automatedRewriteFailedAt は、その Status について最後に「戻せなかった」を数えた時刻である
	// （設計 3-56）。キーは automatedRewrites と同じ作り方である。
	//
	// **「続けて何回」を時間で切り直すために持つ。**
	automatedRewriteFailedAt map[string]time.Time
	// automatedRewriteHandedOff は、その Status とその理由について「ここからは人間へ渡す」と
	// 既にログへ出したかである（設計 3-56）。
	//
	// **キーは Status だけでは足りない。**人間へ渡る道は「押し合いの上限」と
	// 「戻せない失敗の上限」の2本あり、**Status だけで数えると、先に起きたほうが
	// もう片方のログを永久に黙らせる。**理由もキーに入れる（`automatedHandoffKey`）。
	//
	// **出すのは1度だけである。**上限に達したあとも巡回は30秒ごとに同じ判定へ来るので、
	// 毎回出すと猶予のあいだに同じ行が20回ほど流れ、他の行が埋もれる。
	automatedRewriteHandedOff map[string]bool
	// workerStopCtx は「この世代の worker を止めた」ことを turn ループへ伝える経路である
	// （設計 3-51）。
	//
	// **止める側が turn ループへ「待つのをやめろ」と伝える手段である。**これが無いと、
	// continuo が自分で pane を閉じた1秒後に `agent.prompt` が
	// `agent is no longer running` で落ち、**自分のせいの失敗が外の障害のように WARN で出る。**
	// **worker の世代ごとに作り直す**（beginAttempt）。
	workerStopCtx context.Context
	// workerStopCancel は workerStopCtx を終わらせる。stopWorker が呼ぶ。
	workerStopCancel context.CancelFunc
	// handoffPosted は引き渡しの通知を投稿済みであることを表す。
	//
	// **1つの run について1件だけにする。**failure_state へ落とす経路（finishRunClaimed）と
	// コメントを書かせられなかった経路（failCommentRecovery）が続けて走ると、
	// 理由の違う通知が2件並ぶ。
	handoffPosted bool
}

// clearStopSeen は「待つ処理が残っていない Stop」（`isEmptyStop`）を受けた記録を消す。
//
// **`<task-notification>` を受けて turn が続くと分かったときに呼ぶ**（設計 3-2）。
// 消さないと、次の待ち直しで前の Stop をそのまま turn の終わりと取り違える。
func (rs *runState) clearStopSeen() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.stopSeenAt = time.Time{}
}

// newRunState は runState を組み立てる。
//
// issueID: project item の ID。
// issue: dispatch する時点の issue のスナップショット。
// now: いまの時刻（LastSeenAt の初期値。ゼロ値のままだと即座に stall と
// 判定され、人間へ見せる経過時間も 1970 年起点になる）。
// 戻り値: 組み立てた runState。
func newRunState(issueID string, issue tracker.Issue, now time.Time) *runState {
	stopCtx, stopCancel := context.WithCancel(context.Background())
	// **direct chat の ctx は必ずここで張る**（設計 3-83）。張り忘れると turn ループの
	// `context.AfterFunc(nil, …)` が panic する。
	humanCtx, humanCancel := context.WithCancel(context.Background())
	return &runState{
		IssueID:               issueID,
		Issue:                 issue,
		LastSeenAt:            now,
		hookCh:                make(chan hookserver.HookEvent, hookChanSize),
		workerStopCtx:         stopCtx,
		workerStopCancel:      stopCancel,
		directChatPauseCtx:    humanCtx,
		directChatPauseCancel: humanCancel,
	}
}

// snapshot は巡回のループから安全に読める形で、判定に使う値の写しを返す。
//
// **ポインタをそのまま渡して外から触らせない。**巡回のループと turn ループが
// 同時に触るためである。
//
// 戻り値: 判定に使う値の写し。
func (rs *runState) snapshot() runSnapshot {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return runSnapshot{
		IssueID:          rs.IssueID,
		Identifier:       rs.Issue.Identifier,
		AgentName:        rs.AgentName,
		PaneID:           rs.PaneID,
		SessionUUID:      rs.SessionUUID,
		TurnCount:        rs.TurnCount,
		RetryCount:       rs.RetryCount,
		BackoffUntil:     rs.BackoffUntil,
		WaitingQuota:     rs.WaitingQuota,
		QuotaResetAt:     rs.QuotaResetAt,
		WeeklyShortSince: rs.WeeklyShortSince,
		MarginCutSent:    rs.MarginCutSent,
		AwaitDestination: rs.AwaitDestination,
		LastSeenAt:       rs.LastSeenAt,
		LastHookAt:       rs.LastHookAt,
		LastBusyHookAt:   rs.LastBusyHookAt,
		StartedAt:        rs.StartedAt,
		WorktreePath:     rs.WorktreePath,
		Base:             rs.Base,
		SettingsPath:     rs.SettingsPath,
		TranscriptPath:   rs.TranscriptPath,
		HerdrWorkspaceID: rs.HerdrWorkspaceID,
		Finished:         rs.Finished,
		SendFirstPrompt:  rs.SendFirstPrompt,
		State:            rs.Issue.State,
		Title:            rs.Issue.Title,
		URL:              issueURL(rs.Issue),
		Tokens:           rs.Tokens,
		TokensAt:         rs.TokensAt,
		DirectChatMode:   rs.directChatMode,
		hookSeenThisTurn: rs.hookSeenThisTurn,
	}
}

// runSnapshot は runState の値の写しである。巡回のループが判定に使う。
type runSnapshot struct {
	IssueID          string
	Identifier       string
	AgentName        normalize.SafeName
	PaneID           string
	SessionUUID      string
	TurnCount        int
	RetryCount       int
	BackoffUntil     time.Time
	WaitingQuota     bool
	QuotaResetAt     time.Time
	WeeklyShortSince time.Time
	// MarginCutSent は、切り上げの指示を送ったか（切り上げ済みフラグ。issue #262）である。
	MarginCutSent bool
	// AwaitDestination は「行き先を待つ」印が立っているか（issue #262）である。
	AwaitDestination bool
	LastSeenAt       time.Time
	LastHookAt       time.Time
	// LastBusyHookAt は、**turn を処理している間にしか出ない** hook を最後に受けた時刻である。
	//
	// **`LastSeenAt` の代わりに、手放しの無音の門が見る**（issue #173）。
	// **`LastSeenAt` は `clearWaitingQuota` も進めるので、5時間の枠が明けるたびに
	// その門が再武装してしまう。**こちらは `noteHook` が忙しい hook を受けたときだけ進む。
	LastBusyHookAt   time.Time
	StartedAt        time.Time
	WorktreePath     string
	Base             normalize.SafeName
	SettingsPath     string
	TranscriptPath   string
	HerdrWorkspaceID string
	Finished         bool
	SendFirstPrompt  bool
	State            string
	Title            string
	URL              string
	// DirectChatMode は「人間が pane で直接続けている」ことを表す（設計 3-83）。
	// **stall の判定はこれが真の run を飛ばす。**
	DirectChatMode   bool
	Tokens           TokenUsage
	TokensAt         time.Time
	hookSeenThisTurn bool
}

// beginTurn は turn を1つ送る直前の状態にする（設計 3-14）。
//
// **TurnCount を増やすのはここだけである。**continuo が送った回数だけを数えるので、
// Claude Code 自身が投入する `<task-notification>` では増えない。
//
// now: いまの時刻。
// 戻り値: 増やしたあとの TurnCount。
func (rs *runState) beginTurn(now time.Time) int {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.TurnCount++
	rs.NeedsPrompt = false
	// 1回目の本文（5-3）を送るのは、新しいセッションの最初の turn だけである。
	// 2回目からは継続の指示（5-4）に切り替える（設計 3-8 / `SPEC.md` 7.1）。
	rs.SendFirstPrompt = false
	rs.stopSeenAt = time.Time{}
	rs.hookSeenThisTurn = false
	// **前の turn の subagent を持ち越さない**（設計 3-11）。持ち越すと、次の turn で
	// `blocked` になったときに「走っている」と誤って判定し、猶予いっぱい待たされる。
	rs.resetSubagentsLocked()
	rs.LastSeenAt = now
	if rs.StartedAt.IsZero() {
		rs.StartedAt = now
	}
	// 受け口に前の turn の残りが溜まっていると、次の turn の判定を誤らせる。
	for {
		select {
		case <-rs.hookCh:
		default:
			return rs.TurnCount
		}
	}
}

// noteHook は hook を1件受けたことを記録する（stall の時計をリセットする。設計 3-21）。
//
// **turn の終わりの判定には使わない。**判定は hookCh を読む側が行う。
//
// **`LastHookAt` を進めるのはこの関数だけである。**枠待ちの間は stall の時計
// （`LastSeenAt`）を止めるが、**受けた事実そのものは必ず記録する。**
//
// ev: 受けた hook。
// now: 受けた時刻。
func (rs *runState) noteHook(ev hookserver.HookEvent, now time.Time) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.hookSeenThisTurn = true
	rs.LastHookAt = now
	// **turn を処理している間にしか出ない hook だけを「走っている証拠」に使う**（設計 3-80b）。
	// **入力待ちのまま止まった Claude Code でも出るものを混ぜてはならない。**
	// 混ぜると、そこで `ErrStartupBusy` へ倒れて `agent.start` のやり直しが1回も起きず、
	// **来ない `Stop` を `claude.turn_timeout_ms`（既定1時間）待つことになる。**
	if isBusyHook(ev) {
		rs.LastBusyHookAt = now
	}
	if !rs.WaitingQuota {
		// 枠待ちの間は時計を止める（LastSeenAt を進めない。設計 3-27）。
		// **枠待ち中は hook が来ないので、ここに来ること自体がまれである。**
		rs.LastSeenAt = now
	}
	if ev.TranscriptPath != "" {
		rs.TranscriptPath = ev.TranscriptPath
	}
	if ev.HookEventName == hookUserPromptSubmit && ev.PromptID != "" {
		// 投入時には取れないので、UserPromptSubmit を受けた時点で入れる（設計 3-25）。
		rs.PromptID = ev.PromptID
	}
	if ev.BackgroundTasks != nil {
		// **`background_tasks` は Claude Code 自身の申告である**（設計 1-7 / 3-2）。
		// **中身をそのまま覚え直す**（差分ではない）。
		//
		// **手元の実測記録では `Stop` 4件と `SubagentStop` 1件にだけ入っていた**
		// （[docs/evidence/hooks_probe_20260817.jsonl](../../docs/evidence/hooks_probe_20260817.jsonl)
		// の14件。`SessionStart` / `UserPromptSubmit` / `PreToolUse` / `PostToolUse` /
		// `SubagentStart` には無い）。**記録は1回ぶんなので、他の hook に入らないとは言い切れない。**
		// だから hook の種類では絞らず、**入っていたら読む。**
		//
		// **その `SubagentStop` は、いま終わった subagent を `status` が `running` のまま
		// 載せていた。**だから `noteSubagentStop` が明示的に外す（`OnHook` はこちらを先に呼ぶ）。
		rs.setBackgroundSubagentsLocked(*ev.BackgroundTasks)
	}
	if isEmptyStop(ev) {
		rs.stopSeenAt = now
		// **待つ処理が残っていないのは「走っている subagent が1つも無い」ことである**
		// （設計 3-2）。**Claude Code 自身が数えたものなので、こちらの数え方より確かである。**
		// `SubagentStop` を取りこぼしていても、ここで印が残り続けないようにする。
		//
		// **`backgroundTasks` は空へ戻さない。**上の `setBackgroundSubagentsLocked` が、
		// この `Stop` の申告（待たない処理＝ Artifact の監視だけ、または空）で入れ替えて
		// いる。**戻すと、道連れの記録から Artifact の監視が消える**（issue #357）。
		rs.runningSubagents = nil
		rs.backgroundSubagents = nil
	}
}

// noteSubagentStart は subagent が走り始めたことを覚える（設計 3-11）。
//
// **`agent_id` が空なら覚えない。**`SubagentStop` と対にできず、外す手立てが無くなる。
// **上限に達していたら、新しいものは覚えない**（`maxTrackedSubagents`）。
//
// agentID: `SubagentStart` の `agent_id`。
// agentType: `SubagentStart` の `agent_type`。通知に載せる名前に使う。
func (rs *runState) noteSubagentStart(agentID, agentType string) {
	if agentID == "" {
		return
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.runningSubagents == nil {
		rs.runningSubagents = make(map[string]string, 1)
	}
	if _, known := rs.runningSubagents[agentID]; !known && len(rs.runningSubagents) >= maxTrackedSubagents {
		return
	}
	rs.runningSubagents[agentID] = agentType
}

// noteSubagentStop は subagent が終わったことを覚える（設計 3-11）。
//
// **2つの集合の両方から外す。**走行中かどうかは `runningSubagents` と
// `backgroundSubagents` を足し合わせて決めるので（`runningSubagentsLocked`）、
// **片方だけ外しても「走行中」のままである。**
//
// **`backgroundSubagents` を外す必要があるのは、`SubagentStop` 自身が
// `background_tasks` を持ってくるからである。**実測記録の `SubagentStop` 1件は、
// **いま終わったその subagent を `status` が `running` のまま載せていた**
// （[docs/evidence/hooks_probe_20260817.jsonl](../../docs/evidence/hooks_probe_20260817.jsonl)）。
// `OnHook` は `noteHook`（= `background_tasks` を覚え直す）を先に呼ぶので、
// **ここで外さないと、いま終わったものが走行中として残る。**
// `backgroundSubagents` が空へ戻るのは「turn を送るとき」と
// 「待つ処理が残っていない `Stop`」（`isEmptyStop`）を受けたときだけであり、
// **`blocked` で終わる turn にはどちらも来ない。**
//
// agentID: `SubagentStop` の `agent_id`。空なら何もしない。
func (rs *runState) noteSubagentStop(agentID string) {
	if agentID == "" {
		return
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	delete(rs.runningSubagents, agentID)
	delete(rs.backgroundSubagents, agentID)
	// **`backgroundTasks` からも外す**（設計 3-81）。**外さないと、片方が
	// 「1件も走っていない」と答えているのに、run を終える前の判定だけが
	// 「走っている」と答え続ける。**件数を別に持たないのも同じ理由である（issue #357）。
	rs.backgroundTasks = slices.DeleteFunc(rs.backgroundTasks, func(t backgroundTaskNote) bool {
		return t.ID == agentID
	})
}

// setBackgroundSubagentsLocked は `background_tasks` の申告を覚え直す（設計 1-7 / 3-2）。
//
// **差分ではなく、丸ごと入れ替える。**`background_tasks` はその時点で走っているものの
// 一覧であり、載っていないものは走っていない。
//
// **`type` が `subagent` のものだけを入れる**（`shell` は扱わない。フィールドの実測値は
// docs/evidence/hooks_probe_20260817.jsonl にある）。
// **`status` では絞らない。**設計 3-2 の判定は「待つ処理が残っていれば未完了」で、
// `status` を見ない。
//
// **件数に上限を置く**（`maxTrackedSubagents`）。hook は外部入力である（設計 3-2 / 3-23）。
//
// **呼び出し側が `rs.mu` を持っていること。**
//
// tasks: 受け取った `background_tasks`。
func (rs *runState) setBackgroundSubagentsLocked(tasks []hookserver.BackgroundTask) {
	rs.setBackgroundTasksLocked(tasks)
	if len(tasks) == 0 {
		rs.backgroundSubagents = nil
		return
	}
	got := make(map[string]string, len(tasks))
	for _, t := range tasks {
		if t.Type != backgroundTaskTypeSubagent || t.ID == "" {
			continue
		}
		if _, known := got[t.ID]; !known && len(got) >= maxTrackedSubagents {
			break
		}
		got[t.ID] = t.AgentType
	}
	if len(got) == 0 {
		rs.backgroundSubagents = nil
		return
	}
	rs.backgroundSubagents = got
}

// resetSubagentsLocked は走っている subagent の印を全部下ろす。
//
// **呼び出し側が `rs.mu` を持っていること。**turn を送るとき（`beginTurn`）に呼ぶ。
// **待つ処理が残っていない `Stop` では呼ばない**（`noteHook`）。呼ぶと、待たない処理
// （Artifact の監視）が記録から消える（issue #357）。
//
// **`handoffSubagents` は下ろさない。**あちらは「esc を送った時点で走っていた」を
// 凍結したものであり、**そのあと何が起きても変わってはならない。**
func (rs *runState) resetSubagentsLocked() {
	rs.runningSubagents = nil
	rs.backgroundSubagents = nil
	rs.backgroundTasks = nil
}

// setBackgroundTasksLocked は `background_tasks` の申告を、種類で絞らずに覚え直す
// （設計 3-81）。
//
// **差分ではなく、丸ごと入れ替える。**`background_tasks` はその時点で走っているものの
// 一覧であり、載っていないものは走っていない（設計 1-7 / 3-2）。
//
// **`type` で絞らない。**run を終える前の判定は、turn の終わりの判定
// （設計 3-2 の「待つ処理が残っていれば未完了」）と同じでなければならない。
// **待つかどうかは `waitsForTurnEnd` の結果を `Waits` に入れて持つ。**待たないのは
// Artifact の監視だけで、待たないものも記録のために残す（issue #357）。
// **`shell`（`run_in_background` の Bash）も入れる。**
//
// **`status` では絞らない。**待つかどうかは `type` と `command` と `description` だけで決まり、
// `status` は見ない（設計 3-2）。
//
// **件数に上限を置く**（`maxTrackedSubagents`）。hook は外部入力である（設計 3-2 / 3-23）。
// **上限まで詰めるときは、待つ要素を先に詰める。**待たない要素（Artifact の監視）で上限が
// 埋まって、待つ要素が押し出されると、turn の終わりの判定と食い違う。
// **`id` が空のものは覚えない。**`SubagentStop` で外す手立てが無くなる。
//
// **呼び出し側が `rs.mu` を持っていること。**
//
// tasks: 受け取った `background_tasks`。
func (rs *runState) setBackgroundTasksLocked(tasks []hookserver.BackgroundTask) {
	if len(tasks) == 0 {
		rs.backgroundTasks = nil
		return
	}
	out := make([]backgroundTaskNote, 0, min(len(tasks), maxTrackedSubagents))
	seen := make(map[string]struct{}, len(tasks))
	// **待つ要素を先に、待たない要素をあとに詰める**（上の doc）。
	for _, waits := range []bool{true, false} {
		for _, t := range tasks {
			if t.ID == "" || waitsForTurnEnd(t) != waits {
				continue
			}
			if _, known := seen[t.ID]; known {
				continue
			}
			if len(out) >= maxTrackedSubagents {
				break
			}
			seen[t.ID] = struct{}{}
			out = append(out, backgroundTaskNote{
				// **`ID` は均さない。**`SubagentStop` の `agent_id` は均されずに届くので
				// （`OnHook` は `cwd` と `transcript_path` しか検査しない）、**ここで均すと
				// backtick や制御文字を含む `id`・48文字を超える `id` が二度と外れなくなる。**
				// `backgroundSubagents` は「1件も走っていない」と答えているのに、
				// こちらだけ「走っている」と答え続ける。**均すのは載せるときである。**
				ID:    t.ID,
				Type:  t.Type,
				Label: backgroundTaskLabel(t),
				Waits: waits,
			})
		}
	}
	if len(out) == 0 {
		rs.backgroundTasks = nil
		return
	}
	rs.backgroundTasks = out
}

// runningBackgroundTasks は、いま「走っている」と申告されている処理の名前を並べて返す
// （設計 3-81）。
//
// **待つ処理を先に並べ、待たない処理（Artifact の監視）をあとに並べる。**その中は名前順である。
// 同じ状態なら同じ文面が出るようにするためで、そのままの順だと申告の順に引きずられる。
// **待つ処理を先に置くのは、引き渡しの通知の上限（`handoffBackgroundTaskLimit`）で、
// 道連れになった処理が Artifact の監視に席を取られないようにするためである**（issue #357）。
//
// **均すのはここである**（設計 3-23）。`id` も `type` も `command` も hook から来る
// 外部入力であり、**この戻り値はそのままログと issue のコメントへ載る。**
// **控えのほうは生のまま持つ**（`SubagentStop` の `agent_id` と突き合わせるため）。
//
// 戻り値: `<type>(<id>) <label>` の形の並び。1件も無ければ nil。
func (rs *runState) runningBackgroundTasks() []string {
	return append(rs.backgroundTaskLines(true), rs.backgroundTaskLines(false)...)
}

// waitingBackgroundTaskList は、控えのうち待つ処理だけを並べて返す（設計 3-2。待ち直しのログに載せる）。
//
// 戻り値: `<type>(<id>) <label>` の形の並び。待つ処理が無ければ nil。
func (rs *runState) waitingBackgroundTaskList() []string {
	return rs.backgroundTaskLines(true)
}

// waitingBackgroundTaskCount は、控えのうち待つ処理の件数を返す（設計 3-81。issue #357）。
//
// **件数を別に持たず、控えから数える。**`noteSubagentStop` が控えから外せば、
// ここも一緒に減る。
//
// 戻り値: 待つ処理の件数。
func (rs *runState) waitingBackgroundTaskCount() int {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	n := 0
	for _, t := range rs.backgroundTasks {
		if t.Waits {
			n++
		}
	}
	return n
}

// backgroundTaskLines は、控えのうち `Waits` が waits と同じものを、名前順に並べて返す。
//
// waits: 待つ処理を並べるなら true、待たない処理を並べるなら false。
// 戻り値: 1行ずつの並び。1件も無ければ nil。
func (rs *runState) backgroundTaskLines(waits bool) []string {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	var out []string
	for _, t := range rs.backgroundTasks {
		if t.Waits != waits {
			continue
		}
		out = append(out, formatBackgroundTask(t.Type, t.ID, t.Label))
	}
	slices.Sort(out)
	return out
}

// markEscClosedToolPrompt は「作業の途中の確認の画面を continuo が esc で閉じた」印を立てる（issue #347）。
func (rs *runState) markEscClosedToolPrompt() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.escClosedToolPrompt = true
}

// clearEscClosedToolPrompt は印を下ろす（人間が direct chat で引き取ったとき。issue #347）。
func (rs *runState) clearEscClosedToolPrompt() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.escClosedToolPrompt = false
}

// escClosedToolPromptMarked は印が立っているかを返す（issue #347）。
//
// 戻り値: 立っていれば true。
func (rs *runState) escClosedToolPromptMarked() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.escClosedToolPrompt
}

// freezeHandoffSubagents は「esc を送る時点で走っていた subagent」を凍結する（設計 3-11）。
//
// **esc を送る直前に1回だけ呼ぶ。**引き渡しの通知は、理由の文面（`blockedHandoffReason`）も
// 【調べるところ】の記録（`postHandoffComment`）も、ここで凍結した集合から作る。
// **2度呼んでも上書きするだけなので、同じ run で2回引き渡されることは無い**
// （引き渡しは `currentWorker` で1回に絞られている）。
//
// 戻り値: 凍結した subagent の名前の並び（名前順）。1件も走っていなければ nil。
func (rs *runState) freezeHandoffSubagents() []string {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.handoffSubagents = rs.runningSubagentsLocked()
	rs.handoffSubagentsFrozen = true
	return subagentLabels(rs.handoffSubagents)
}

// isBusyHook は「turn を処理している間にしか出ない hook」かを判定する（設計 3-80b）。
//
// **入力待ちのまま止まった Claude Code でも出るものを、2つ外す。**
//
//	SessionStart  … **起動しただけで出る**
//	Notification  … `idle_prompt` は **turn が終わったあとの無音を 60.040〜60.058 秒で破る**
//	                （12/12 の実測。設計 1-2）。`herdr.startup_timeout_ms` の既定
//	                （60000ミリ秒）と**ほぼ同時に飛ぶ**ので、起動の確認のいちばん危ない
//	                ところで当たる。**`permission_prompt` も数えない**（下）
//
// **`permission_prompt` も数えない理由。**turn は走っているが、**この判定へ来るのは
// herdr が agent を登録していないときだけである。**登録していないので `agent.get` は
// `blocked` を返せず、esc を送る道（設計 3-11）へ入れない。
// **数えると、人間が確認の画面に答えるまで来ない `Stop` を
// `claude.turn_timeout_ms`（既定1時間）待つことになる。**
// **数えなければ `herdr.startup_timeout_ms`（既定60秒）で人間へ渡る。**
//
// **残る6つ**（`UserPromptSubmit` / `PreToolUse` / `PostToolUse` / `SubagentStart` /
// `SubagentStop` / `Stop`）**は、turn を処理している間にしか出ない。**
// **`Stop` を数えるのは、turn が終わった直後でも「たったいま走っていた」ことの証拠だからである。**
// そのときは `stopSeenAt` が既に入っているので、待ちに入ってもすぐ抜ける。
//
// ev: 判定する hook。
// 戻り値: turn を処理している間にしか出ないものなら true。
func isBusyHook(ev hookserver.HookEvent) bool {
	switch ev.HookEventName {
	case hookSessionStart:
		return false
	case hookNotification:
		// **`permission_prompt` も数えない。**turn は走っているが、
		// **この判定へ来るのは herdr が agent を登録していないときだけである。**
		// 登録していないので `agent.get` は `blocked` を返せず、esc を送る道
		// （設計 3-11）へ入れない。**数えると、人間が確認の画面に答えるまで
		// 来ない `Stop` を `claude.turn_timeout_ms`（既定1時間）待つことになる。**
		// **数えなければ `herdr.startup_timeout_ms`（既定60秒）で人間へ渡る。**
		return false
	default:
		return true
	}
}

// lastBusyHookAt は、turn を処理している間にしか出ない hook を最後に受けた時刻を返す
// （設計 3-80b）。
//
// **起動の確認だけが使う。**「Claude Code が走っているか」を、herdr に頼らずに答える。
//
// 戻り値: 最後に受けた時刻。1件も受けていなければゼロ値。
func (rs *runState) lastBusyHookAt() time.Time {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.LastBusyHookAt
}

// blockedHandoff は「確認の画面で止まったまま人間へ渡そうとしている」かを返す（設計 3-81）。
//
// **`freezeHandoffSubagents` を呼んだかどうかで判定する。**呼ぶのは `blocked` の道
// （`turnLoop` の `turnBlocked`）だけであり、esc を送る直前に1度だけ通る。
//
// **run を終える前にバックグラウンド処理を待つかどうかの判定に使う。**
// **確認の画面で止まった Claude Code は新しい `Stop` を出さない**ので、
// 申告は待っても1件も減らない。**待つと引き渡しが遅れるだけである。**
//
// **hook の新しさだけでは弾けない。**この道では権限の確認の `Notification` が
// 直前に届いており、`LastHookAt` は真新しい。
//
// 戻り値: `blocked` の道で引き渡そうとしていれば true。
func (rs *runState) blockedHandoff() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.handoffSubagentsFrozen
}

// handoffSubagentsLocked は引き渡しの通知が使う subagent の集合を返す（設計 3-11）。
//
// **凍結してあるならそれを返す。**凍結していない引き渡し（stall / 知らない Status など）では
// いま走っているものをそのまま返す。
//
// **呼び出し側が `rs.mu` を持っていること。**
//
// 戻り値: `agent_id` から `agent_type` への対応。1件も無ければ nil。
func (rs *runState) handoffSubagentsLocked() map[string]string {
	if rs.handoffSubagentsFrozen {
		return rs.handoffSubagents
	}
	return rs.runningSubagentsLocked()
}

// subagentLabels は subagent の集合を、通知へ載せてよい名前の並びに直す。
//
// **並びは名前順である。**同じ状態なら同じ文面が出るようにするためで、
// map の走査順のままだと引き渡しの通知が呼ぶたびに入れ替わる。
//
// running: `agent_id` から `agent_type` への対応。
// 戻り値: `<agent_type>(<agent_id>)` の形の並び。1件も無ければ nil。
func subagentLabels(running map[string]string) []string {
	if len(running) == 0 {
		return nil
	}
	out := make([]string, 0, len(running))
	for id, typ := range running {
		out = append(out, formatSubagentLabel(typ, id))
	}
	slices.Sort(out)
	return out
}

// runningSubagentsLocked は2つの申告を足し合わせて返す（設計 3-11）。
//
// **どちらかが「動いている」と言っているなら、動いていると扱う。**
//
//	`SubagentStart` から `SubagentStop` まで … 親が subagent を待っている間はこちらだけが持つ
//	直近の `Stop` の `background_tasks`      … `SubagentStart` を取りこぼしたときはこちらが拾う
//
// **同じ `agent_id` なら同じものである**（設計 1-3）。名前は `SubagentStart` 側を優先する。
//
// **呼び出し側が `rs.mu` を持っていること。**
//
// 戻り値: `agent_id` から `agent_type` への対応。1件も走っていなければ nil。
func (rs *runState) runningSubagentsLocked() map[string]string {
	if len(rs.runningSubagents) == 0 && len(rs.backgroundSubagents) == 0 {
		return nil
	}
	out := make(map[string]string, len(rs.runningSubagents)+len(rs.backgroundSubagents))
	for id, typ := range rs.backgroundSubagents {
		out[id] = typ
	}
	for id, typ := range rs.runningSubagents {
		out[id] = typ
	}
	return out
}

// runningSubagentList は、**いま**走っている subagent の名前を並べて返す（設計 3-11）。
//
// **凍結したものではなく、その瞬間の値である。**esc を送る前の待ち
// （`waitForRunningSubagents`）が、終わったかどうかを覗くために呼ぶ。
//
// 戻り値: `<agent_type>(<agent_id>)` の形の並び（名前順）。1件も走っていなければ nil。
func (rs *runState) runningSubagentList() []string {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return subagentLabels(rs.runningSubagentsLocked())
}

// handoffSubagentIDs は、引き渡しの通知に載せる subagent の `agent_id` を並べて返す
// （設計 3-11）。
//
// **記録の置き場所を組み立てるために使う**（`SubagentTranscriptsFor`）。
// **`agent_id` は外部入力のままである。**パスの部品に使ってよいかは、使う側が
// `safeAgentID` で確かめる。
//
// **凍結してあるならその集合を使う**（`freezeHandoffSubagents`）。**理由の文面と
// 同じ時点で数えるためである。**凍結していない引き渡しでは、いま走っているものを使う。
//
// **並びは名前順である。**呼ぶたびに順番が入れ替わると、通知の文面が毎回変わる。
//
// 戻り値: `agent_id` の並び。1件も無ければ nil。
func (rs *runState) handoffSubagentIDs() []string {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	running := rs.handoffSubagentsLocked()
	if len(running) == 0 {
		return nil
	}
	out := make([]string, 0, len(running))
	for id := range running {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// formatSubagentLabel は subagent の名前を、issue のコメントへ載せてよい形に直す。
//
// agentType: `agent_type`。空なら `subagent` とする。
// agentID: `agent_id`。
// 戻り値: `<agent_type>(<agent_id>)` の形の名前。
func formatSubagentLabel(agentType, agentID string) string {
	name := sanitizeSubagentField(agentType)
	if name == "" {
		name = "subagent"
	}
	return name + "(" + sanitizeSubagentField(agentID) + ")"
}

// sanitizeSubagentField は hook から来た文字列を、コメントへ載せてよい1行に均す。
//
// **`agent_type` も `agent_id` も hook から来る外部入力である**（設計 3-2 / 3-23）。
// **backtick と制御文字を落とし、長さを切る。**落とさないと、引き渡しの通知の
// code span を抜け出して、issue へ好きな Markdown を書き込める。
//
// s: 元の文字列。
// 戻り値: 均した文字列（`maxSubagentLabelRunes` 文字まで）。
func sanitizeSubagentField(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if r == '`' || unicode.IsControl(r) {
			continue
		}
		if n >= maxSubagentLabelRunes {
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

// stopSeen は「待つ処理が残っていない Stop」（`isEmptyStop`。設計 3-2）を受けているかを返す。
//
// 戻り値の1つ目: 受けた時刻。
// 戻り値の2つ目: 受けていれば true。
func (rs *runState) stopSeen() (time.Time, bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.stopSeenAt, !rs.stopSeenAt.IsZero()
}

// setTokens は transcript から集計したトークンを記録する（設計 3-15）。
//
// **判断には使わない。**ダッシュボード（第9段階）が読むためだけに持つ。
// 集計は turn の終わりに1回だけ行うので、**HTTP の要求ごとに transcript を開き直さない。**
//
// **前のセッションの分（tokensBase）を足してから入れる。**usage は「いまのセッションの
// transcript 1ファイルの合計」であり、そのまま入れると再 dispatch のたびに累計が巻き戻る。
//
// usage: いまのセッションの transcript から集計したトークン。
// now: 集計した時刻。
func (rs *runState) setTokens(usage TokenUsage, now time.Time) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.Tokens = rs.tokensBase.Add(usage)
	rs.TokensAt = now
}

// setWaitingQuota は枠待ちの印を立てる（設計 3-27）。
//
// **LastSeenAt は進めない。**進めると、枠が明けたあとに「最後に動いていた時刻」が
// 分からなくなる。
//
// resetAt: 枠が明ける時刻。
func (rs *runState) setWaitingQuota(resetAt time.Time) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.WaitingQuota = true
	rs.QuotaResetAt = resetAt
}

// noteWeeklyShort は、余裕の無い1週間の枠を見たかどうかを記録する（設計 3-27。issue #197）。
//
// **既に立っている時刻を上書きしない。**上書きすると経過が永久に伸びない。
// **余裕の無い1週間の枠が1つも無くなったらゼロへ戻す。**戻さないと、枠が空いたあとも
// 古い時刻が残り、**次に余裕が無くなった run を1分も待たずに手放す。**
//
// **枠待ちの印の出し入れとは無関係に動かす。**印は5時間の枠が明けるたびに外れる。
//
// **起点は返さない**（issue #173）。**読むのは写し（`runSnapshot.WeeklyShortSince`）からである。**
// **返すと、それを正として使う2人目が現れ、写しから読む側と食い違う。**
//
// short: 余裕の無い1週間の枠があるか。
// now: いまの時刻。
func (rs *runState) noteWeeklyShort(short bool, now time.Time) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !short {
		rs.WeeklyShortSince = time.Time{}
		return
	}
	if rs.WeeklyShortSince.IsZero() {
		rs.WeeklyShortSince = now
	}
}

// noteQuotaProbe は、手放しの判定が読んだ状態の連番を控え、止まっているかを返す
// （設計 3-27。issue #173 / #197）。
//
// **2回続けて同じ連番なら「その間に状態が1度も変わっていない」である。**
// **初回は必ず偽を返す。**そこからどれだけ止まっていたかが分からないためである。
//
// **`revision` から替えた**（issue #173）。**理由は `QuotaProbeStateSeq` の説明にある。**
//
// seq: いま読んだ `state_change_seq`。
// 戻り値: 前に読んだ連番と同じなら true。
// 戻り値の2つ目は「この呼び出しが1回目の観測だったか」である（issue #173）。
//
// **2つ目の戻り値は `paneStopped` が読む**（issue #173）。
// **あちらは `stopped, stopped || first` を返す。**2つ目が真だと、その run は
// **`checkStalls` の `releasing` の集合へ入り、その巡回では打ち切られない。**
//
// **1回目を守るのが要る理由。**手放しは2回続けて同じ連番を見ないと成立しない。
// **1回目と2回目のあいだの1巡回で打ち切られると、手放しは永久に成立しない。**
// **この行を「どこも読んでいない」と思って消してはならない。**
//
// **守るのは1回目だけである。**2回目以降も守ると、状態が往復する run
// （巡回のたびに `idle` → `working` → `idle`）**が永久に守られ、
// 手放されもせず打ち切られもせず、pane とスロットを握ったまま残る。**
func (rs *runState) noteQuotaProbe(seq uint64) (bool, bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	// **連番が 0 なら「読めなかった」として扱う**（issue #173）。
	//
	// **`state_change_seq` は `omitempty` である。**欄を返さない herdr の版では、
	// **全 agent が 0 として読まれる。**そのまま比べると「2回続けて同じ」が常に成り立ち、
	// **判定は `revision` のときと同じ恒真へ戻る。**
	// **herdr 0.8.2 は返す**（実測。1378 / 1382 / 1384）が、**返さない版と見分けられない。**
	//
	// **返す版では、この枝へ来ない。**`agent_status` が `idle` か `done` を返す時点で、
	// **内部の状態は初期値の `Unknown` から必ず1度は変わっており、連番は1以上である。**
	// **だから、ここで落ちるのは「返さない版」だけである。**
	// **連番が 0 なら、何も覚えずに「まだ」と答える。**
	// **この門は、いまここ1箇所だけである。**8周目に `paneStopped` の側の写しを消した
	// （[internal/orchestrator/reconcile.go](reconcile.go) の `paneStopped`。
	// 呼ぶ側が先に効いて、こちらが死にコードになっていた）。
	// **だからここを「重複だ」と思って消してはならない。**消すと、連番を返さない版で
	// **`idle` か `done` の run が全部「止まった」と読まれ、confirm もせずに
	// `after_run` を走らせ、担当を外し、pane を閉じる。**
	// **`revision` で踏んだ穴と同じ形である**（issue #173）。
	if seq == 0 {
		return false, false
	}
	first := !rs.QuotaProbeSeen
	same := rs.QuotaProbeSeen && rs.QuotaProbeStateSeq == seq
	rs.QuotaProbeStateSeq = seq
	rs.QuotaProbeSeen = true
	return same, first
}

// clearPaneUnreadableWarned は「画面の状態を読めない」の札を下ろす（issue #173）。
//
// **`agent.get` が読めたときに呼ぶ。****下ろさないと、attempt の序盤の1回の失敗が、
// その attempt のあいだ**（長いものは20時間ある）**この文言を丸ごと黙らせる。**
func (rs *runState) clearPaneUnreadableWarned() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.paneUnreadableWarned = false
}

// clearQuotaReleaseUnknownWarned は「いまの担当を確かめられない」の札を下ろす（issue #173）。
//
// **担当を確かめられたときに呼ぶ。****下ろさないと、attempt の序盤の1回の失敗が、
// その attempt のあいだ**（長いものは20時間ある）**この文言を丸ごと黙らせる。**
//
// **`quotaReleaseFailedWarned` には、これに当たる関数を置いていない。**
// **あの札が立つのは「担当を外せなかった」ときで、外せた次の瞬間にこの run は終わる。**
// **下ろす先が無い。**
func (rs *runState) clearQuotaReleaseUnknownWarned() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.quotaReleaseUnknownWarned = false
}

// noteQuotaReleaseUnknown は「担当を確かめられないので見送ります」を出してよいかを返す
// （issue #173）。
//
// **1回目だけ真を返す。**2回目からは偽である。
// **`beginAttempt` が偽へ戻すので、やり直した attempt では また1回出せる。**
//
// 戻り値: この attempt で初めてなら true。
func (rs *runState) noteQuotaReleaseUnknown() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.quotaReleaseUnknownWarned {
		return false
	}
	rs.quotaReleaseUnknownWarned = true
	return true
}

// noteQuotaReleaseNotContinuo は「担当continuo の値が continuo の選択肢ではないので見送ります」を
// 出してよいかを返す（issue #369 実装レビュー4周目。札は `noteQuotaReleaseUnknown` と分ける）。
//
// 戻り値: この attempt で初めてなら true。
func (rs *runState) noteQuotaReleaseNotContinuo() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.quotaReleaseNotContinuoWarned {
		return false
	}
	rs.quotaReleaseNotContinuoWarned = true
	return true
}

// clearQuotaReleaseNotContinuoWarned は「continuo の選択肢ではない」の札を下ろす（値が選択肢でなくなくなったとき）。
func (rs *runState) clearQuotaReleaseNotContinuoWarned() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.quotaReleaseNotContinuoWarned = false
}

// notePaneUnreadable は「画面の状態を読めない」を出してよいかを返す（issue #173）。
//
// **`noteQuotaReleaseUnknown` と札を分ける。**1つを共有すると、
// **先に出したほうが、もう一方を attempt のあいだ丸ごと黙らせる。**
//
// 戻り値: この attempt で初めてなら true。
func (rs *runState) notePaneUnreadable() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.paneUnreadableWarned {
		return false
	}
	rs.paneUnreadableWarned = true
	return true
}

// noteQuotaReleaseFailed は「担当を手放せませんでした」を出してよいかを返す（issue #173）。
//
// **`ClearAssigneeValue` が落ち続ける run は、毎巡回2行の `Warn` を出す**
// （既定の30秒間隔で1時間に240行）。**この札が消すのは、そのうち120行である。**
// **もう1行**（`releaseOwnValue` の側。欄を空にできなかった `Warn`）**は既存のログなので、
// 枠の話のために触らない。**
//
// 戻り値: この attempt で初めてなら true。
func (rs *runState) noteQuotaReleaseFailed() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.quotaReleaseFailedWarned {
		return false
	}
	rs.quotaReleaseFailedWarned = true
	return true
}

// markAfterRunDone は `workspace_hooks.after_run` を走らせ切ったことを覚える（issue #197）。
func (rs *runState) markAfterRunDone() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.AfterRunDone = true
}

// afterRunDone は `workspace_hooks.after_run` を走らせ切ったかを返す（issue #197）。
func (rs *runState) afterRunDone() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.AfterRunDone
}

// clearWaitingQuota は枠待ちの印を外し、stall の時計を動かし直す（設計 3-27）。
//
// now: いまの時刻。
func (rs *runState) clearWaitingQuota(now time.Time) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.WaitingQuota = false
	rs.QuotaResetAt = time.Time{}
	// **打ち切りの時計は進めるが、手放しの側の門はここで再武装させたくない**（issue #173）。
	//
	// **進めるのは、枠待ちのあいだ止めていた時計を、明けた時点から測り直すためである。**
	// **止めた時点からの経過をそのまま使うと、明けた瞬間に閾値を超えて打ち切られる。**
	//
	// **`WeeklyShortSince` は消さない**（下の説明）。
	// **手放しの上限は、そちらの経過で測る。**
	// **`LastSeenAt` を進めると手放しの無音の門が1時間ぶん再武装するが、
	// 5時間の枠が明けるたびにそれが起きても、1週間の枠の経過は `WeeklyShortSince` が持ち続ける。**
	rs.LastSeenAt = now
	// **余裕の無い1週間の枠を最初に見た時刻は、ここでは消さない**（設計 3-27。issue #197）。
	// **消す契機は「1週間の枠に余裕が戻ったこと」だけである。**
	//
	// **ここで消すと、5時間の枠が明けるたびに0へ戻る。**
	// 標識を外す時刻は種別を選ばないので、**5時間の枠のほうが早く明ければその時刻になる。**
	// **`weekly_wait_limit_minutes: 300`（既定）を設定した人の待ち時間が、
	// 「5時間の枠の残り＋`claude.turn_timeout_ms`」ぶん超過する。**
	// **既定値では約6時間の超過になり、上限が1度も効かないこともある。**
	//
	// 消すのは `noteWeeklyShort(false, …)` である。**巡回のたびに、印の有無によらず呼ぶ。**
}

// noteWorking は「agent が working だった」ことを記録し、打ち切りの時計を進める
// （issue #173。[docs/spec/turn_end_detect_mechanizm.md](../../docs/spec/turn_end_detect_mechanizm.md) の 4-1）。
//
// **打ち切りの判定は `revision`（pane の版）を見るのをやめた。**
// **あれは画面を1バイトも見ておらず、continuo の pane では永久に動かない**
// （実測で、働いている3つの pane が2分間ずっと `revision: 1` だった）。
// **そのため「画面が動いているので待ち続けます」の枝は1度も発火していなかった。**
//
// **`agent_status` が `working` なら、長い1回のツール呼び出しの最中でもそう返る。**
// **「1つの指示に何時間かかっても打ち切らない」という約束を果たす唯一の信号である。**
//
// **`LastRevision` と `RevisionAt` は消した**（2026-09-08）。
// **判定に使わない値を控え続けると、次に読む人が「まだ版で測っている」と読む。**
//
// now: いまの時刻。
func (rs *runState) noteWorking(now time.Time) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.LastSeenAt = now
}

// markFinished は run が終わったことを記録する。turn ループはこれを見て止まる。
func (rs *runState) markFinished() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.Finished = true
}

// isFinished は run が終わっているかを返す。
func (rs *runState) isFinished() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.Finished
}

// setNeedsPrompt は「次の turn を送るべき」を立てる（設計 3-4 の段5c / 3-8）。
//
// **turn ループを起こせなかったときに立て直すのにも使う。**古い turn ループが
// `agent.prompt` の待ち受けから戻っていないと2本目は立てられないので、
// 黙って捨てずにこれを立て、次の巡回で起こし直す。
func (rs *runState) setNeedsPrompt() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.NeedsPrompt = true
}

// markStartedIfZero は、まだ入っていなければ「この run が働き始めた時刻」を入れる。
//
// **`beginTurn` を通らない道のためにある**（設計 3-80）。`ErrStartupBusy` で
// 「Claude Code は走っている」と判断した run は、1回目の turn を送らずに待ちへ入るので、
// **`beginTurn` の中の代入を通らない。**
//
// **入れないと、成果のコメントを確かめる網が黙って外れる。**
// `ensureAgentComment` は `StartedAt` がゼロ値の run を「1回も turn を送っていないので
// 書かせる材料が無い」として抜ける（設計 3-25）。**「走っている」と判断した直後に
// 「1回も送っていない」と言うことになり、前提が正面から食い違う。**
//
// **復元が引き継いだ run も同じ手当てをしている**（`Adopt` が引き継いだ時刻を入れる）。
//
// now: 入れる時刻。
func (rs *runState) markStartedIfZero(now time.Time) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.StartedAt.IsZero() {
		rs.StartedAt = now
	}
}

// setAwaitTurnEnd は「turn を送らずに turn の終わりを待つ」を立てる（設計 3-4 の段5a2）。
func (rs *runState) setAwaitTurnEnd() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.awaitTurnEnd = true
}

// takeAwaitTurnEnd は awaitTurnEnd が立っていれば下ろして true を返す。
//
// 戻り値: 立っていたら true。
func (rs *runState) takeAwaitTurnEnd() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.awaitTurnEnd {
		return false
	}
	rs.awaitTurnEnd = false
	return true
}

// takeHandoffPost は引き渡しの通知をこの run で初めて投稿するかを返す。
//
// **投稿してよいのは1回だけである。**2回目以降は偽を返す。
//
// 戻り値: 投稿してよければ true。
func (rs *runState) takeHandoffPost() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.handoffPosted {
		return false
	}
	rs.handoffPosted = true
	return true
}

// takeNeedsPrompt は NeedsPrompt が立っていれば下ろして true を返す。
//
// 戻り値: 立っていたら true。
func (rs *runState) takeNeedsPrompt() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.NeedsPrompt {
		return false
	}
	rs.NeedsPrompt = false
	return true
}

// setMissingSignal は「前回の turn に表明が無かった」を記録する（設計 3-25 の第3層）。
//
// missing: 表明が無ければ true。
func (rs *runState) setMissingSignal(missing bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.MissingSignal = missing
}

// missingSignal は「前回の turn に表明が無かった」かを返す。
func (rs *runState) missingSignal() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.MissingSignal
}

// setInvalidSignals は、前回の turn の表明のうち取り得る値に無かったものを記録する
// （issue #274。設計 3-25）。
//
// invalid: 取り得る値に無かった表明の並び。1件も無ければ nil を渡す（前の turn の分を消す）。
func (rs *runState) setInvalidSignals(invalid []statussignal.Invalid) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.InvalidSignals = slices.Clone(invalid)
}

// invalidSignals は、前回の turn の表明のうち取り得る値に無かったものの写しを返す。
func (rs *runState) invalidSignals() []statussignal.Invalid {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return slices.Clone(rs.InvalidSignals)
}

// addRetry はリトライを1つ積み、バックオフの期限を入れる（設計 3-21）。
//
// **バックオフ中も印には残す**（外すと30秒後の巡回で即座に拾い直され、バックオフが効かない）。
//
// now: いまの時刻。
// backoff: 待つ長さ。
// 戻り値: 積んだあとのリトライ回数。
func (rs *runState) addRetry(now time.Time, backoff time.Duration) int {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.RetryCount++
	rs.BackoffUntil = now.Add(backoff)
	return rs.RetryCount
}

// clearBackoff はバックオフの期限を消す（再 dispatch に入るとき。設計 3-25）。
//
// **RetryCount はそのままにする。**
func (rs *runState) clearBackoff() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.BackoffUntil = time.Time{}
}

// issue は issue のスナップショットの写しを返す。
//
// **直接フィールドを読ませない。**巡回のループ（照合で書き換える）と turn ループと
// 監視の読み取りが同時に触るためである。
//
// 戻り値: issue の写し。
func (rs *runState) issue() tracker.Issue {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.Issue
}

// setIssue は issue のスナップショットを差し替える（ID 指定で取り直したとき）。
//
// issue: 取り直した issue。
func (rs *runState) setIssue(issue tracker.Issue) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.Issue = issue
}

// setLastWrittenState は continuo がカンバンへ書いた Status を控える（設計 3-50）。
//
// **書き込みが成功したときだけ呼ぶ。**知らない Status になった issue へ
// 「元は何だったか」を書くための唯一の材料である。
//
// state: 書き込んだ Status 名。
func (rs *runState) setLastWrittenState(state string) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.LastWrittenState = state
}

// lastWrittenState は continuo がカンバンへ最後に書いた Status を返す。
//
// 戻り値: 書いた Status 名。1度も書いていなければ空文字。
func (rs *runState) lastWrittenState() string {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.LastWrittenState
}

// externalMoveKind は「外から動かされた」の種類である（設計 3-74）。
//
// **猶予の起点を種類ごとに切り直すために持つ。**種類が変わったのに起点を繰り越すと、
// 前の種類で待った時間ぶんだけ、次の猶予が短くなる。
type externalMoveKind int

const (
	// externalMoveNone は「外から動かされていない」を表す（起点はゼロ値）。
	externalMoveNone externalMoveKind = iota
	// externalMoveUnknownState は continuo が知らない Status へ動かされたことを表す（設計 3-50）。
	externalMoveUnknownState
	// externalMoveOwnHandoff は continuo 自身が引き渡しの Status を書き、turn の終わりの
	// 経路がまだ処理中であることを表す（設計 3-74c）。
	externalMoveOwnHandoff externalMoveKind = iota + 100
	// externalMoveAutomatedHandoff はカンバンの自動化が終端・引き渡しの Status を書いたことを
	// 表す（設計 3-74）。
	externalMoveAutomatedHandoff
)

// noteExternalMove は「continuo が意図していない Status へ外から動かされている」と見た
// 時刻を控え、その起点を返す（設計 3-50 / 3-74）。
//
// **同じ種類が続くあいだ、起点は最初に見たときのまま据え置く。**巡回のたびに入れ直すと、
// 猶予が永久に切れない。
//
// **種類が変わったら起点を切り直す。**知らない Status で待っていた run が、続けて自動化に
// `Done` へ動かされることがある。**別の理由で止まりかけたのだから、猶予は最初から数え直す。**
//
// now: いまの時刻。
// kind: 何を数えているか（externalMoveNone を渡してはならない）。
// 戻り値: 猶予の起点（この種類を最初に見た時刻）。
func (rs *runState) noteExternalMove(now time.Time, kind externalMoveKind) time.Time {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.externalMoveSince.IsZero() || rs.externalMoveKind != kind {
		rs.externalMoveSince = now
		rs.externalMoveKind = kind
	}
	return rs.externalMoveSince
}

// clearExternalMove は「外から動かされている」という記録を消す。
//
// **`active_states` に戻ったときに呼ぶ。**消さないと、次に外から動かされたときに、
// 前回の起点で猶予を測ってしまう。
func (rs *runState) clearExternalMove() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.externalMoveSince = time.Time{}
	rs.externalMoveKind = externalMoveNone
}

// markHandoffChecked は、担当を確かめ直したことにして時計だけを進める（設計 3-77c）。
//
// **着手したときに呼ぶ。**担当continuo になった直後に確かめ直しても答えは分かりきっており、
// **turn の終わりごとに issue を1件取り直すリクエストが増えるだけである。**
//
// now: いまの時刻。
func (rs *runState) markHandoffChecked(now time.Time) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.handoffCheckedAt = now
}

// markHandoffMoved は引き継ぎの印を付ける（issue #369）。
//
// to: 印を付けたときの担当continuo の値（ログに出す）。
// 戻り値: 新しく付けたら true（既に付いていたら偽）。
func (rs *runState) markHandoffMoved(to string) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.handoffMoved {
		return false
	}
	rs.handoffMoved = true
	rs.handoffMovedTo = to
	return true
}

// handoffState は引き継ぎの印の状態を返す（issue #369）。
//
// 戻り値の1つ目: 印が付いているか。
// 戻り値の2つ目: push を頼む turn を次に送る印が立っているか。
// 戻り値の3つ目: push を頼む turn を送ったか。
func (rs *runState) handoffState() (moved, pushPending, pushSent bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.handoffMoved, rs.handoffPushPending, rs.handoffPushSent
}

// handoffMarked は引き継ぎの印が付いているかを返す（issue #369）。
//
// **Status を書く本体の頭と、`applySignals` の書き込みの直前に見る。**
func (rs *runState) handoffMarked() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.handoffMoved
}

// handoffMovedValue は、印を付けたときの担当continuo の値を返す（ログに出す）。
func (rs *runState) handoffMovedValue() string {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.handoffMovedTo
}

// clearHandoffMoved は引き継ぎの印を下ろす（欄が自分の選択肢へ戻ったとき。issue #369）。
//
// **push を頼む turn を送ったあとは下ろさない。**送ったあとは、その turn の終わりで手を離す道しか無い。
//
// 戻り値: 下ろしたら true。
func (rs *runState) clearHandoffMoved() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.handoffMoved || rs.handoffPushSent {
		return false
	}
	rs.handoffMoved = false
	rs.handoffMovedTo = ""
	rs.handoffPushPending = false
	return true
}

// setHandoffPushPending は、次の turn として push を頼む文面を送る印を立てる（issue #369）。
//
// **送ったあとは立てない**（1度だけ送る）。
func (rs *runState) setHandoffPushPending() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.handoffPushSent {
		return
	}
	rs.handoffPushPending = true
}

// takeHandoffPushPending は push を頼む文面を送る印が立っていれば下ろし、送ったことにして true を返す。
//
// **下ろすのと「送った」を立てるのを同じロックで行う。**2本の turn ループが居ても、送るのは1度だけである。
func (rs *runState) takeHandoffPushPending() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.handoffPushPending || rs.handoffPushSent {
		return false
	}
	rs.handoffPushPending = false
	rs.handoffPushSent = true
	return true
}

// refundTurn は、いま数えた turn を1つ戻す（push を頼む turn を `max_dispatch_turns` に数えない。issue #369）。
func (rs *runState) refundTurn() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.TurnCount > 0 {
		rs.TurnCount--
	}
}

// awaitingTurnEnd は「turn を送らずに turn の終わりを待つ」が立っているかを返す（下ろさない）。
func (rs *runState) awaitingTurnEnd() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.awaitTurnEnd
}

// setHandoffAcquired は、着手のときに担当continuo の値を書いたかどうかを覚える（設計 3-77c）。
//
// acquired: この巡回で担当continuo の値を書いたなら true。
func (rs *runState) setHandoffAcquired(acquired bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.handoffAcquiredHere = acquired
}

// setGateHold は、着手の関門が書いた hold を覚える（書いていなければゼロ値）。
func (rs *runState) setGateHold(h handoff.Hold) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.gateHeld = h
}

// gateHold は、着手の関門が書いた hold を返す（書いていなければゼロ値）。
func (rs *runState) gateHold() handoff.Hold {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.gateHeld
}

// handoffAcquired は、着手のときに担当continuo の値を書いたかどうかを返す（設計 3-77c）。
//
// 戻り値: この run のために担当continuo の値を書いていれば true。
func (rs *runState) handoffAcquired() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.handoffAcquiredHere
}

// handoffNeverChecked は、この run の担当を1度も確かめていないかを返す（設計 3-77c）。
//
// **復元した run と、この機能より前に着手した run がそれである。**
// **turn を送る前に1回だけ確かめる。**確かめずに送ると、担当が移っていても丸ごと1回ぶん働く。
//
// 戻り値: 1度も確かめていなければ true。
func (rs *runState) handoffNeverChecked() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.handoffCheckedAt.IsZero()
}

// rewriteClaim は「自動化が動かした Status を書き戻す」1回ぶんの確保である（設計 3-56）。
//
// **枠を取った側だけが返せる形にしてある。**枠を Status 名だけで返す作りにすると、
// **巡回の goroutine と turn ループが同じ Status について同時に取ったとき、
// 片方の失敗がもう片方の枠を返してしまう。**返った枠は次の巡回がまた取れるので、
// **カンバンが実際に動いた回数が上限を超える。**逆に、同じ失敗の経路を2度通ると
// **1回の確保で2回ぶん返し、押し合いの数え方が壊れる。**
//
// **`release` は何度呼んでも1回しか返さない**（`sync.Once`）。
// **nil に対して呼んでも安全である**（確保できなかったときの後始末を分岐で書かずに済む）。
type rewriteClaim struct {
	// rs は枠を取った run である。
	rs *runState
	// state は自動化が書いた Status 名（確保したときの綴りのまま）。
	state string
	// once は「返すのは1回だけ」を守る。
	once sync.Once
}

// release は確保した書き戻しの1回ぶんを返す（設計 3-56）。
//
// **カンバンが1ミリも動かなかったときに呼ぶ。**通信が失敗した・item がもう見えない・
// 既にその値だった・`terminal_states` に入っていたので書かなかった、のいずれかである。
//
// **返さないと、押し合いが1度も起きていない run が止まる。**枠は
// 「continuo が戻すたびに、同じ issue の Status が動かされ直している」ことを数えるためにあり
// （動かし直しているのがカンバンの自動化か人間かは問わない。設計 3-56）、
// **押し合いはカンバンが動いたときにだけ起きる。**GitHub への書き込みが3回続けて
// 失敗しただけで上限に達すると、**その run はそこから書き戻しをやめ、次に対応表のキーの
// Status へ動かされた時点で worker ごと止まる。**
func (c *rewriteClaim) release() {
	if c == nil {
		return
	}
	c.once.Do(func() { c.rs.releaseAutomatedRewrite(c.state) })
}

// claimAutomatedRewrite は「自動化が動かした Status を書き戻す」1回ぶんを確保する
// （設計 3-56）。
//
// **確保できたときだけ handle を返し、その場で1回ぶん数える。**巡回は30秒ごとに走るので、
// 数える前に書きに行くと、書き込みが終わる前の巡回が同じ書き戻しを何本も立てる。
//
// **数えるのは Status ごとである。**自動化が `In Progress` と `Done` の両方を書く運用で、
// 片方の回数がもう片方を食い潰さないようにする。
//
// state: 自動化が書いた Status 名（前後の空白と大文字小文字は無視して数える）。
// limit: 1つの Status につき書き戻してよい回数。
// 戻り値の1つ目: 確保できたら handle。上限に達していたら nil。
// 戻り値の2つ目: この Status をこれまでに書き戻した回数（確保した分を含まない）。
func (rs *runState) claimAutomatedRewrite(state string, limit int) (*rewriteClaim, int) {
	key := strings.ToLower(strings.TrimSpace(state))
	rs.mu.Lock()
	defer rs.mu.Unlock()
	done := rs.automatedRewrites[key]
	if done >= limit {
		return nil, done
	}
	if rs.automatedRewrites == nil {
		rs.automatedRewrites = map[string]int{}
	}
	rs.automatedRewrites[key] = done + 1
	return &rewriteClaim{rs: rs, state: state}, done
}

// releaseAutomatedRewrite は枠を1つ返す。**呼ぶのは `rewriteClaim.release` だけである。**
//
// **0 より下へは減らさない。**確保していないのに返す呼び出しがあっても、
// 上限の意味が壊れないようにする。
//
// state: 自動化が書いた Status 名（claimAutomatedRewrite に渡したものと同じ）。
func (rs *runState) releaseAutomatedRewrite(state string) {
	key := strings.ToLower(strings.TrimSpace(state))
	rs.mu.Lock()
	defer rs.mu.Unlock()
	done := rs.automatedRewrites[key]
	if done <= 0 {
		return
	}
	rs.automatedRewrites[key] = done - 1
}

// noteAutomatedRewriteFailure は「書き戻したが、カンバンは1ミリも動かなかった」を数える
// （設計 3-56）。
//
// **押し合いの枠とは別に数える。**枠は失敗のたびに返るので、
// **返すだけでは、毎回失敗する書き込みを永久に打ち続ける run ができる。**
//
// state: 自動化が書いた Status 名。
// add: 数える回数。**待っても直らない失敗では上限をそのまま渡す**（1回で人間へ渡すため）。
// now: いまの時刻（「続けて何回」を時間で切り直すために控える）。
// 戻り値: 数えたあとの回数。
func (rs *runState) noteAutomatedRewriteFailure(state string, add int, now time.Time) int {
	key := strings.ToLower(strings.TrimSpace(state))
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.automatedRewriteFailures == nil {
		rs.automatedRewriteFailures = map[string]int{}
	}
	if rs.automatedRewriteFailedAt == nil {
		rs.automatedRewriteFailedAt = map[string]time.Time{}
	}
	rs.automatedRewriteFailures[key] += add
	rs.automatedRewriteFailedAt[key] = now
	return rs.automatedRewriteFailures[key]
}

// clearAutomatedRewriteFailures は「戻せなかった」回数を 0 に戻す（設計 3-56）。
//
// **カンバンが目的の Status になったときに呼ぶ。**一度でも戻せたのなら、
// それまでの失敗は一時的なものだったということである。
//
// state: 自動化が書いた Status 名。
func (rs *runState) clearAutomatedRewriteFailures(state string) {
	key := strings.ToLower(strings.TrimSpace(state))
	rs.mu.Lock()
	defer rs.mu.Unlock()
	delete(rs.automatedRewriteFailures, key)
	delete(rs.automatedRewriteFailedAt, key)
}

// expireAutomatedRewriteFailures は「戻せなかった」回数を、最後の失敗から時間が経っていれば
// 0 に戻す（設計 3-56）。
//
// **数えているのは「続けて何回」である。**成功で 0 に戻す道はあるが、
// **上限に達した run は書き戻しそのものをやめるので、その道へは二度と入れない。**
// **通信が回復しても永久に拒み続ける**ことになるので、時間でも切り直す。
//
// **巡回のたびに打ち直すのとは違う。**打ち直す間隔が30秒から `after` へ伸びる。
//
// state: 自動化が書いた Status 名。
// now: いまの時刻。
// after: 最後の失敗からこれだけ経っていたら 0 に戻す。
// 戻り値: 0 に戻したら true。
func (rs *runState) expireAutomatedRewriteFailures(state string, now time.Time, after time.Duration) bool {
	key := strings.ToLower(strings.TrimSpace(state))
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.automatedRewriteFailures[key] <= 0 {
		return false
	}
	last, ok := rs.automatedRewriteFailedAt[key]
	if !ok || now.Sub(last) < after {
		return false
	}
	delete(rs.automatedRewriteFailures, key)
	delete(rs.automatedRewriteFailedAt, key)
	return true
}

// automatedRewriteFailureCount は「戻せなかった」回数を返す（設計 3-56）。
//
// state: 自動化が書いた Status 名。
// 戻り値: 続けて戻せなかった回数。
func (rs *runState) automatedRewriteFailureCount(state string) int {
	key := strings.ToLower(strings.TrimSpace(state))
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.automatedRewriteFailures[key]
}

// automatedHandoffReason は「自動化が動かした Status を、なぜ人間へ渡すのか」である
// （設計 3-56）。
//
// **理由ごとに数える。**Status だけで数えると、先に起きたほうがもう片方のログを
// 永久に黙らせる（**人間には、起きているうちの1つしか見えなくなる**）。
type automatedHandoffReason string

const (
	// handoffByPushback は「書き戻すたびに動かされ直して、上限に達した」である。
	// **動かし直したのがカンバンの自動化か人間かは問わない**（設計 3-54。issue #299）。
	handoffByPushback automatedHandoffReason = "押し合いの上限"
	// handoffByFailures は「書き戻しがカンバンを1ミリも動かせないまま上限に達した」である。
	handoffByFailures automatedHandoffReason = "戻せない失敗の上限"
)

// noteAutomatedRewriteHandoff は「ここからは人間へ渡す」を**最初の1回だけ**真で返す
// （設計 3-56）。
//
// **巡回は30秒ごとに同じ判定へ来る。**毎回ログに出すと、猶予のあいだに同じ行が
// 20回ほど流れて他の行が埋もれる。**対応表に無かったときの分岐が1行も出さないのと
// 同じ理由である**（案内は issue のコメントに書く）。
//
// **数えるのは Status と理由の組である。**Status だけで数えると、
// 押し合いで先に1度出したあとに「戻せない失敗」が起きても、その行が出ない。
//
// state: 自動化が書いた Status 名。
// reason: 人間へ渡す理由。
// 戻り値: この Status とこの理由の組で初めて人間へ渡すなら true。
func (rs *runState) noteAutomatedRewriteHandoff(state string, reason automatedHandoffReason) bool {
	key := strings.ToLower(strings.TrimSpace(state)) + "\x00" + string(reason)
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.automatedRewriteHandedOff[key] {
		return false
	}
	if rs.automatedRewriteHandedOff == nil {
		rs.automatedRewriteHandedOff = map[string]bool{}
	}
	rs.automatedRewriteHandedOff[key] = true
	return true
}

// turnLoopActive は turn ループの goroutine が走っているかを返す（設計 3-50）。
//
// **「turn が動いている」の判定はこれである。**turn ループは turn を送ってから
// `Stop` hook を読み、表明を読んで Status を動かすところまでを1本で回す。
// **その goroutine が居る間は、エージェントの表明がこれから届きうる。**
//
// 戻り値: turn ループが走っていれば true。
func (rs *runState) turnLoopActive() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.turnLoopRunning
}

// markWorkerStopped は「この世代の worker を止めた」ことを記録し、
// turn ループへ「待つのをやめろ」と伝える（設計 3-51）。
//
// **`pane.close` を呼ぶ前に呼ぶこと。**閉じたあとに伝えると、turn ループは先に
// `agent is no longer running` を受け取り、**continuo 自身が止めたせいの失敗を
// 外の障害として印字する。**
func (rs *runState) markWorkerStopped() {
	rs.mu.Lock()
	rs.workerStopped = true
	cancel := rs.workerStopCancel
	rs.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// workerStopped は、いまの世代の worker を continuo 自身が止めたかを返す。
//
// **turn ループはこれを見て、自分のせいの失敗を WARN にしない**（設計 3-51）。
//
// 戻り値: 止めていれば true。
func (rs *runState) stoppedByContinuo() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.workerStopped
}

// resetStallClock は stall 検知の時計を、いまから数え直させる（設計 3-83）。
//
// **呼ぶ場面は2つある。**direct chat を抜けた瞬間と、バックオフが明けた run を拾い直す瞬間（`redispatch`）である。
// **どちらも、前の時計のまま同じ巡回の `checkStalls` に読まれると、指示を送る前に打ち切られる。**
//
// **direct chat を抜けた瞬間に呼ぶ。**呼ばないと、**人間が3時間黙って話していただけで
// 「画面が止まっている」と読まれ、戻した巡回で pane が閉じ `failure_state` が書かれる。**
// **指示を1回も送る前に、である**（`checkStalls` は `reconcileRunning` の直後に走る）。
//
// now: いまの時刻。
func (rs *runState) resetStallClock(now time.Time) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.LastSeenAt = now
}

// clearSendFirstPrompt は「次の turn は1回目の本文（5-3）である」印を下ろす（設計 3-83）。
//
// **direct chat の用意でだけ呼ぶ。**着手の段5b（`beginAttempt`）がこの印を立て、
// 下ろすのは段11 を通る `beginTurn` だけである。**direct chat は段11 を踏まないので、
// 明示的に下ろさないと立ったまま残る。**
//
// **残ると何が起きるか。**人間が continuo へ返した最初の turn で、
// **「この issue を読むこと」「紐づく PR も読むこと」から始まる1回目の本文が送られる。**
// 人間が pane で積み上げた誘導を、エージェントが最初からやり直す。
func (rs *runState) clearSendFirstPrompt() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.SendFirstPrompt = false
}

// enterDirectChatMode は「人間が pane で直接続けている」印を立てる（設計 3-83）。
//
// **turn ループへ「待つのをやめろ」と伝える。**伝えないと、`agent.prompt` の待ち受けは
// `claude.turn_timeout_ms`（既定1時間）まで返らず、その間に人間が話しかけると
// turn の終わりとして処理されてしまう。
//
// **pane は閉じない。**`markWorkerStopped` と混ぜてはならない（あちらは pane を閉じた印である）。
//
// 戻り値: この呼び出しで初めて立てたら true。既に立っていたら false
// （**巡回のたびに同じログを出さないためである**）。
func (rs *runState) enterDirectChatMode() bool {
	rs.mu.Lock()
	if rs.directChatMode {
		rs.mu.Unlock()
		return false
	}
	rs.directChatMode = true
	// **「直接抜けた」印は、入るときに下ろす**（設計 3-83b の段3）。打ち切りで run が続いたあと、
	// 後の正常な終わりで成果のコメントの確認を飛ばさないためである。
	rs.directExitToTerminal = false
	// **切り上げ済みフラグと「行き先を待つ」印も下ろす**（issue #262）。人間が話している最中に、
	// 担当が外れたり、人間と話した turn の終わりを切り上げの turn として読んだりしないためである。
	rs.MarginCutSent = false
	rs.AwaitDestination = false
	cancel := rs.directChatPauseCancel
	rs.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return true
}

// leaveDirectChatMode はdirect chat の印を下ろし、次に入るためのコンテキストを張り直す（設計 3-83）。
//
// **印を下ろすのと張り直すのを同じ mutex の中で行う。**割れると、素早く往復したときに
// turn ループが読む ctx が「既に切れているもの」か「これから切るもの」かが実行のたびに変わる。
//
// 戻り値: この呼び出しで初めて下ろしたら true。立っていなければ false。
func (rs *runState) leaveDirectChatMode() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.directChatMode {
		return false
	}
	rs.directChatMode = false
	if rs.directChatPauseCancel != nil {
		// **切れたままの ctx を捨てる前に必ず cancel を呼ぶ**（context のリークを防ぐ）。
		rs.directChatPauseCancel()
	}
	rs.directChatPauseCtx, rs.directChatPauseCancel = context.WithCancel(context.Background())
	// **捨てるもの3つを、印を下ろすのと同じ区間で捨てる**（設計 3-83i）。
	rs.discardTurnBoundaryLocked()
	// **turn の終わりを待つ印も下ろす**（設計 3-83g）。direct chat へ入る前の turn ループが
	// 一時的な失敗で立てたものが残ると、戻したあと `wakeRuns` が送る印より先にこれを取り、
	// 指示を送らずに待つだけの turn ループを起こす（約1時間後に stall で打ち切られる）。
	// **応答を書いている最中かは、送る直前の確認（`busyCheckBeforeSend`）が受け持つ。**
	rs.awaitTurnEnd = false
	// **戻したときも、切り上げ済みフラグと「行き先を待つ」印を下ろす**（issue #262）。
	// 戻したあとの turn は、そのときの使用率で切り上げさせるかを決め直す（`buildTurnText`）。
	rs.MarginCutSent = false
	rs.AwaitDestination = false
	return true
}

// discardTurnBoundaryLocked は、turn の終わりの判定へ持ち込んではならない3つを捨てる（設計 3-83i）。
//
// **`rs.mu` を持ったまま呼ぶこと。**
//
//	最後に Stop を見た時刻     … direct chat の間も受け口へ流さない門より手前で記録されている
//	この turn で hook を見たか  … 同じ手前で記録されている。枠待ちの判定を誤らせる
//	受け口に溜まった hook      … direct chat へ入る前に届いたものが残っている
//
// **1つだけ捨てる形にしてはならない。**次に読む人が、残りを「意図して残した」と読む。
// **捨てるのは入る前の分だけである。**抜けたあとに届く hook は、捨てたあとに入ってくる。
func (rs *runState) discardTurnBoundaryLocked() {
	rs.stopSeenAt = time.Time{}
	rs.hookSeenThisTurn = false
	for {
		select {
		case <-rs.hookCh:
		default:
			return
		}
	}
}

// beginPreparing は「direct chat の pane を用意している最中」の記録を立てる（設計 3-83d の用意の段1）。
func (rs *runState) beginPreparing() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.preparing = true
	rs.preparingSeenState = ""
	rs.preparingSeenAt = time.Time{}
}

// notePreparingSeen は、用意中の run について巡回が見た Status を記録する（設計 3-83b の段2）。
//
// **`o.mu` を持ったまま呼ぶこと。**用意の段3 の判定と同じロックの中で行う。
//
// state: 巡回が取り直した Status。
// at: 見た時刻。
// 戻り値: 用意中なら true（呼び出し側は、この run の後始末を用意の段3 に任せる）。
func (rs *runState) notePreparingSeen(state string, at time.Time) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.preparing {
		return false
	}
	rs.preparingSeenState = state
	rs.preparingSeenAt = at
	return true
}

// finishPreparing は「用意中」の記録を下ろし、巡回がその間に見た Status を返す（設計 3-83d の用意の段3）。
//
// **`o.mu` を持ったまま呼ぶこと。**
//
// 戻り値の1つ目: 巡回が最後に見た Status（見ていなければ空文字）。
// 戻り値の2つ目: それを見た時刻（見ていなければゼロ値）。
func (rs *runState) finishPreparing() (string, time.Time) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.preparing = false
	return rs.preparingSeenState, rs.preparingSeenAt
}

// isPreparing は「direct chat の pane を用意している最中」かを返す。
func (rs *runState) isPreparing() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.preparing
}

// setStartedPane は、その pane で `agent.start` が成功したことを控える（設計 3-83f。判断票6周目）。
//
// paneID: `agent.start` が成功した pane の ID。
func (rs *runState) setStartedPane(paneID string) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.startedPaneID = paneID
}

// takePaneClosed は、pane を閉じようとした結果を控え、閉じた記録の持ち越しと合わせて
// 「いま閉じた記録を書くべきか」の材料を返す（設計 3-85。issue #246）。
//
// **閉じられたなら `startedPaneID` を空に戻す。**pane の ID が使い回されたときに、
// 起動していない pane を起動済みと読まないためである。
// **閉じ損ねたなら保留を捨て、「閉じ損ねた」を残し、その pane の ID を控える。**
// 控えた pane が全部無くなるまで、この run は記録を書かない（`forgetFailedPane`）。
//
// paneID: 閉じようとした pane の ID。空なら閉じる pane が無かった。
// closed: 閉じられた（か、その pane は既に無かった）なら true。paneID が空なら見ない。
// 戻り値の1つ目: 閉じた pane で `agent.start` が済んでいたなら true。
// **控えていた最後の閉じ損ねた pane をいま閉じたときも true**（そこで Claude Code が動いていたかもしれない）。
// 戻り値の2つ目: いまの持ち越しの状態（閉じ損ねた pane が残っていれば `closedRecordCloseFailed`）。
func (rs *runState) takePaneClosed(paneID string, closed bool) (bool, closedRecordState) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if paneID == "" {
		return false, rs.closedRecord
	}
	if !closed {
		rs.closedRecord = closedRecordCloseFailed
		if !slices.Contains(rs.failedPaneIDs, paneID) {
			rs.failedPaneIDs = append(rs.failedPaneIDs, paneID)
		}
		return false, rs.closedRecord
	}
	started := paneID == rs.startedPaneID
	if started {
		rs.startedPaneID = ""
	}
	if rs.dropFailedPaneLocked(paneID) {
		started = true
	}
	return started, rs.closedRecord
}

// failedPanes は、この run が閉じ損ねた pane の ID の写しを返す（設計 3-85d）。
//
// 戻り値: 閉じ損ねた pane の ID。無ければ空。
func (rs *runState) failedPanes() []string {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return slices.Clone(rs.failedPaneIDs)
}

// forgetFailedPane は、閉じ損ねた pane がもう無いことを控える（設計 3-85d）。
//
// **最後の1枚が無くなったら「閉じ損ねた」を下ろす。**
//
// paneID: 閉じられた（か、もう無かった）pane の ID。
// 戻り値: 閉じ損ねた pane が1枚も残っていなければ true。
func (rs *runState) forgetFailedPane(paneID string) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.dropFailedPaneLocked(paneID)
	return len(rs.failedPaneIDs) == 0
}

// dropFailedPaneLocked は、閉じ損ねた pane の控えから paneID を外す。rs.mu を持って呼ぶ。
//
// paneID: 外す pane の ID。
// 戻り値: 外したことで閉じ損ねた pane が1枚も残らなくなり、「閉じ損ねた」を下ろしたなら true。
func (rs *runState) dropFailedPaneLocked(paneID string) bool {
	i := slices.Index(rs.failedPaneIDs, paneID)
	if i < 0 {
		return false
	}
	rs.failedPaneIDs = slices.Delete(rs.failedPaneIDs, i, i+1)
	if len(rs.failedPaneIDs) > 0 || rs.closedRecord != closedRecordCloseFailed {
		return false
	}
	rs.closedRecord = closedRecordNone
	return true
}

// setClosedRecord は閉じた記録の持ち越しを差し替える（設計 3-85）。
//
// **「閉じ損ねた」は上書きしない。**閉じ損ねた Claude Code が生きているかもしれないあいだ、
// この run は記録を書かない。下ろすのは `dropFailedPaneLocked` だけである。
//
// state: 新しい状態。
func (rs *runState) setClosedRecord(state closedRecordState) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.closedRecord == closedRecordCloseFailed {
		return
	}
	rs.closedRecord = state
}

// paneState は、打ち切りの終え方を決めるための pane の状態を返す（設計 3-83f）。
//
// 戻り値の1つ目: いまの `PaneID`（空なら、この run の `stopWorker` が閉じたあとである）。
// 戻り値の2つ目: その pane で `agent.start` が済んでいれば true。
func (rs *runState) paneState() (string, bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.PaneID, rs.PaneID != "" && rs.PaneID == rs.startedPaneID
}

// setDirectExitToTerminal は「direct chat から `terminal_states` へ直接抜けた」印を立てる（設計 3-83g）。
func (rs *runState) setDirectExitToTerminal() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.directExitToTerminal = true
}

// exitedDirectlyToTerminal は「direct chat から `terminal_states` へ直接抜けた」かを返す（設計 3-83g）。
func (rs *runState) exitedDirectlyToTerminal() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.directExitToTerminal
}

// setBusyCheckBeforeSend は「送る直前に応答を書いている最中かを見る」印を立てる（設計 3-83g）。
func (rs *runState) setBusyCheckBeforeSend() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.busyCheckBeforeSend = true
}

// takeBusyCheckBeforeSend は「送る直前に応答を書いている最中かを見る」印を下ろして返す（設計 3-83g）。
//
// 戻り値: 立っていたら true。
func (rs *runState) takeBusyCheckBeforeSend() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	was := rs.busyCheckBeforeSend
	rs.busyCheckBeforeSend = false
	return was
}

// inDirectChatMode はdirect chat かどうかを返す（設計 3-83）。
//
// 戻り値: 人間が引き取っていれば true。
func (rs *runState) inDirectChatMode() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.directChatMode
}

// directChatPauseContext は、direct chat へ入ったときに終わるコンテキストを返す（設計 3-83）。
//
// **turn ループは起動時に1回だけ読む。**読んだあとに `leaveDirectChatMode` が張り直しても、
// その turn ループが見張るのは読んだ時点のものである（新しい turn ループが新しいものを読む）。
//
// 戻り値: direct chat へ入ったときに終わるコンテキスト。
func (rs *runState) directChatPauseContext() context.Context {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.directChatPauseCtx
}

// workerStopContext は「この世代の worker を止めた」ときに終わるコンテキストを返す。
//
// **turn ループはこれで待ちを打ち切る**（設計 3-51）。
//
// 戻り値: 止めたときに終わるコンテキスト。
func (rs *runState) workerStopContext() context.Context {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.workerStopCtx
}

// setIssueState は issue のスナップショットの Status だけを差し替える。
//
// **段2 で running_state を書いたあとに呼ぶ**（設計 3-16 の段-1 が状態ごとの上限を
// running_state のバケツで数えるため）。
//
// state: 書き込んだ Status。
func (rs *runState) setIssueState(state string) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.Issue.State = state
}

// setWorkspaceInfo は worktree を用意した結果を入れる（着手の段3）。
//
// path: worktree の絶対パス。
// base: worktree を作ったときの base。
// workspaceID: herdr の workspace の ID。
func (rs *runState) setWorkspaceInfo(path string, base normalize.SafeName, workspaceID string) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.WorktreePath = path
	rs.Base = base
	rs.HerdrWorkspaceID = workspaceID
}

// setSettingsPath は issue ごとの設定ファイルのパスを入れる（着手の段5）。
//
// path: 設定ファイルの絶対パス。
func (rs *runState) setSettingsPath(path string) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.SettingsPath = path
}

// setSessionUUID はこの run が使うセッション UUID を入れる（着手の段5b）。
//
// uuid: 新しく採番した UUID、または `--resume` で復帰する既存の UUID（設計 3-3b）。
// **新しく採番したものを使い回してはならない**（設計 3-3）。
func (rs *runState) setSessionUUID(uuid string) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.SessionUUID = uuid
}

// sessionUUID はこの run が使っているセッション UUID を返す。
func (rs *runState) sessionUUID() string {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.SessionUUID
}

// setPaneID は使う pane の ID を入れる（着手の段8。continuo が新しく開いた pane は、着手の段3 の直後にも入れる）。
//
// paneID: herdr の pane ID。
func (rs *runState) setPaneID(paneID string) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.PaneID = paneID
}

// setAgentName は herdr の agent 名を入れる（着手の段9）。
//
// name: agent 名。
func (rs *runState) setAgentName(name normalize.SafeName) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.AgentName = name
}

// agentName は herdr の agent 名を返す。
func (rs *runState) agentName() normalize.SafeName {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.AgentName
}

// foldTokensBase は、ここまでの累計トークンを「前のセッションまでの分」へ畳み込む
// （設計 3-15）。
//
// **セッションを新しく採番した直後にだけ呼ぶこと。**transcript のファイル名は
// セッション UUID なので、採り直すと集計の対象ファイルが別物になり、そこから集計した値には
// 前のセッションの分が入っていない。**畳み込まないと、ダッシュボードの累計が巻き戻る。**
//
// **`--resume` で復帰したときは呼んではならない。**復帰しても transcript のファイルは
// 同じままである（実測: 2026-08-26。復帰の前後で hook が渡す `transcript_path` が一致した）。
// **呼ぶと、同じファイルの中身を2回数える。**
func (rs *runState) foldTokensBase() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.tokensBase = rs.Tokens
}

// beginAttempt は新しい試行（着手・再着手）を始めることを記録する。
//
// **worker の世代を1つ進め、「終わらせる処理が走っている」印と「worker を止めた」印を
// 外し、`SendFirstPrompt` を立てる。**起動するセッションを決めた直後に呼ぶこと。
//
// **`SendFirstPrompt` を立てるのは、着手も再着手も1回目の本文（5-3）から始めるからである**
// （設計 3-3b）。**セッションへ復帰した再着手でもそうする。**`In Review` から差し戻された
// issue では人間が PR にレビューを書いており、**「issue を読むこと」「紐づく PR も読むこと」が
// 入っているのは1回目の本文だけだからである。**継続の指示（5-4）にはそれが無い。
//
// **新しいセッションを採番した場合だけ、累計トークンを tokensBase へ畳み込む。**
// 復帰した場合の transcript は同じファイルなので、畳み込むと二重に数える（foldTokensBase）。
//
// resumed: 既存のセッションへ `--resume` で復帰する場合は真。新しく採番したなら偽。
// 戻り値: 新しい worker の世代。turn ループはこれを覚えて `currentWorker` に渡す。
func (rs *runState) beginAttempt(resumed bool) int {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !resumed {
		rs.tokensBase = rs.Tokens
	}
	rs.workerEpoch++
	rs.workerStopped = false
	rs.terminating = false
	rs.SendFirstPrompt = true
	// **`after_run` を走らせ切った覚えも、ここで戻す**（issue #197）。
	//
	// **戻さないと、やり直した attempt の `after_run` が1回も走らない。**
	// worktree の側の「1回だけ」の印は `Prepare` の中の `BeginRun` が消すので、
	// **`RunAfterRunOnce` は「まだ走らせていない」を返す。**
	// **ところが `runAfterRunOK` は、この欄が立っていると `RunAfterRunOnce` を呼ばずに真を返す。**
	// **成果を出したのは、やり直したほうの attempt である。**
	// 利用者が書いた `git push` が走らないまま「実行済みです。remote の続きから」と issue へ書き、
	// **次に拾う機械には、push されていない commit が見えない**（この機械の worktree には残る）。
	rs.AfterRunDone = false
	// **手放しの観測も忘れる**（issue #173）。
	//
	// **やり直した attempt は、新しい agent と新しい pane である。**
	// **前の attempt で控えた連番を、新しい pane の値と比べる意味は無い。**
	// **attempt をまたいで持ち越すものは、ここで全部戻すのが筋である。**
	//
	// **「欄を返さない herdr の版で恒真へ戻る」経路は、ここが塞いでいるのではない。**
	// **`noteQuotaProbe` が、比べる前に「連番が 0 なら偽」で落としている**
	// （2026-09-09 に、その門を `noteQuotaProbe` の本体へ入れた。
	// それまでは `paneStopped` にしか無く、この文と食い違っていた）。
	// **そちらを消すと、この2行があっても穴は開く。**
	rs.QuotaProbeSeen = false
	rs.QuotaProbeStateSeq = 0
	// **「担当を確かめられない」の1回きりの Warn も戻す**（issue #173）。
	rs.quotaReleaseUnknownWarned = false
	rs.quotaReleaseNotContinuoWarned = false
	rs.paneUnreadableWarned = false
	rs.quotaReleaseFailedWarned = false
	// **「1週間の枠の余裕が無くなった時刻」も忘れる**（issue #173）。
	//
	// **やり直した attempt は、新しい agent と新しい pane である。**
	// **前の attempt が何時間も前に控えた時刻を持ち越すと、
	// リセット時刻を読めない枠では、その差が最初から上限を超えている。**
	// **新しい pane が2巡回だけ静かにしていれば、1分も待たずに手放すことになる。**
	// **新しく始めた run はこの欄がゼロ値なので、そちらと揃える。**
	rs.WeeklyShortSince = time.Time{}
	// **切り上げ済みフラグと「行き先を待つ」印も忘れる**（issue #262）。やり直した attempt は、
	// 最初の turn でそのときの使用率から切り上げさせるかを決め直す（`buildTurnText`）。
	rs.MarginCutSent = false
	rs.AwaitDestination = false
	// **「止めた」の合図も作り直す**（設計 3-51）。前の世代のものを使い回すと、
	// 既に終わっているコンテキストを新しい turn ループへ渡すことになり、
	// 最初の turn を送る前に待ちが打ち切られる。
	if rs.workerStopCancel != nil {
		rs.workerStopCancel()
	}
	rs.workerStopCtx, rs.workerStopCancel = context.WithCancel(context.Background())
	return rs.workerEpoch
}

// workerGeneration はいまの worker の世代を返す（turn ループが起こされたときに覚える）。
func (rs *runState) workerGeneration() int {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.workerEpoch
}

// currentWorker は、その turn ループが起こした worker が今も現役かを返す（設計 3-21）。
//
// **turn ループはこれが偽なら run を諦めない。**巡回の stall 検知が先に run を諦めて
// pane を閉じた直後、まだ `agent.prompt` の待ちに入っていた turn ループが同じ run を
// もう一度諦めると、**RetryCount が2倍の速さで消費され、`failure_state` への書き込みと
// 引き渡しコメントの投稿が二重になる。**
//
// epoch: その turn ループが起こされたときの worker の世代。
// 戻り値: 世代が変わっておらず、worker もまだ止められていなければ true。
func (rs *runState) currentWorker(epoch int) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	// **`terminating` も見る**（issue #197）。
	// **終わらせる処理が走っている最中に、turn ループが新しい指示を送ってはならない。**
	// 1週間の枠の上限で手放す経路は、印を取ってから `after_run`（利用者の `git push`）と
	// GitHub への書き込みで最大90秒かかる。**その間に5時間の枠が明けると、
	// 待ちループが枠待ちを解いて指示を送り、push の最中に worktree が書き換わる。**
	// **書きかけの木を push したうえで、そのあと殺されることになる。**
	return !rs.Finished && !rs.workerStopped && !rs.terminating && rs.workerEpoch == epoch
}

// terminalBusy は「この run は、もう終わりに向かっているか」を読むだけで返す（issue #173）。
//
// **印を立てない。**`beginTerminal` で確かめると、立てた印を turn ループが見て
// **500ms 待つ**ことになる（`turn.go` の `terminatingPollInterval`）。
//
// 戻り値: 終わっている・終わらせている最中・書き戻しが飛んでいる、のどれかなら true。
func (rs *runState) terminalBusy() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.Finished || rs.terminating || rs.rewriting
}

// workerRetired は「この turn ループは、もう二度と回してはならないか」を返す（issue #173）。
//
// **`currentWorker` との違いは `terminating` を見ないことである。**
//
// **`terminating` は一時的な印である。**終わらせる処理が走っている最中だけ立ち、
// **見送って `endTerminal` を呼べば下りる。**
// **turn ループがそれで抜けてしまうと、見送ったあとに指示を送る者がいなくなる。**
// **立て直す経路も無い**（`startTurnLoop` を呼ぶのは、着手と、`NeedsPrompt` か `AwaitTurnEnd` が立った run を起こす巡回の `wakeRuns` だけである。turn ループが自分で抜けた run は、どちらにも当たらない）。
//
// **`Finished` / `workerStopped` / 世代の食い違いは、そうではない。**
// **どれも「この goroutine の役目は終わった」という取り返しのつかない印である。**
//
// epoch: この goroutine が回している worker の世代。
// 戻り値: 二度と回してはならないなら true。
func (rs *runState) workerRetired(epoch int) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.Finished || rs.workerStopped || rs.workerEpoch != epoch
}

// terminalGate は `beginTerminal` が印を確保できたかどうかと、確保できなかった理由である
// （設計 3-56）。
//
// **理由を返さないと、呼び出し側が「終わりに向かっている」と「書き戻しが飛んでいる」を
// 取り違える。**取り違えると、誰も終わらせていない run の turn ループが抜けて宙に浮くか、
// 終わらせる処理が黙って戻って Status も引き渡しのコメントも出なくなる。
type terminalGate int

const (
	// terminalClaimed は印を確保できたことを表す。
	terminalClaimed terminalGate = iota
	// terminalTaken は、既に別の「終わらせる処理」が走っている（または run が終わっている）
	// ことを表す。**呼び出し側は何もせずに戻ってよい。**その run は終わりに向かっている。
	terminalTaken
	// terminalRewriting は、自動化が動かした Status の書き戻しが飛んでいることを表す。
	// **run はまだ続いている。**待てば印は取れる（`claimTerminal`）。
	terminalRewriting
)

// beginTerminal は「この run を終わらせる処理」を1本に絞る。
//
// **巡回のループから終わらせるときは、印を同期で確保してから goroutine を起こす。**
// 終わらせる処理は 3-25 の9段（`agent.prompt` を待ち受けつきで呼ぶ）を通ることがあり、
// **既定では最大1時間返らない。**印が無いと、次の巡回が同じ run をもう一度終わらせにかかる。
//
// **書き戻しが飛んでいる間は確保させない**（設計 3-56）。確保させて run を手放すと、
// あとから着地する書き込みが印の消えた issue を「作業中」にし、次の巡回が
// **同じ worktree に2本目の Claude Code を立てる。**
// **ただしそれは `terminalTaken` とは別の答えである。**巡回のループから呼ぶ経路は
// 次の巡回でやり直せばよいので待たずに戻ってよいが、**turn ループのように
// 「自分が終わらせなければ誰も終わらせない」経路は `claimTerminal` で待つこと。**
//
// 戻り値: 確保できたら terminalClaimed。確保できなければその理由。
func (rs *runState) beginTerminal() terminalGate {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.terminating || rs.Finished {
		return terminalTaken
	}
	if rs.rewriting {
		return terminalRewriting
	}
	rs.terminating = true
	return terminalClaimed
}

// claimTerminal は「この run を終わらせる処理」の印を、**書き戻しの終わりを待ってから**
// 確保する（設計 3-56）。
//
// **「自分が終わらせなければ誰も終わらせない」経路が使う。**turn ループの
// `finishRun` / `failRun` / `abandonRun` がそれである。**待たずに戻ると、turn の上限に
// 達した run が Status も動かさず、引き渡しのコメントも出さず、印も外れないまま残る。**
//
// **待っている間は新しい書き戻しを始めさせない**（`terminalWaiting`）。
// 始めさせると、待っている側が書き戻しの列に永久に割り込まれる。
//
// **巡回のループから同期で呼んではならない**（設計 3-8）。待つ長さは書き込み1回ぶんである。
//
// ctx: 待ちを打ち切るコンテキスト。**終わっていたら印を取らずに偽を返す**
// （止められた run は次の起動で引き継ぐ。設計 3-4）。
// 戻り値: 確保できたら true。
func (rs *runState) claimTerminal(ctx context.Context) bool {
	rs.mu.Lock()
	rs.terminalWaiting++
	rs.mu.Unlock()
	defer func() {
		rs.mu.Lock()
		rs.terminalWaiting--
		rs.mu.Unlock()
	}()

	for {
		switch rs.beginTerminal() {
		case terminalClaimed:
			return true
		case terminalTaken:
			return false
		}
		done := rs.rewriteInFlight()
		if done == nil {
			// 直前に終わった。取り直す。
			continue
		}
		select {
		case <-done:
		case <-ctx.Done():
			return false
		}
	}
}

// rewriteInFlight は、飛んでいる書き戻しの完了を知らせるチャネルを返す（設計 3-56）。
//
// 戻り値: 書き戻しが飛んでいれば、終わったときに閉じるチャネル。飛んでいなければ nil。
func (rs *runState) rewriteInFlight() <-chan struct{} {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.rewriteDone
}

// rewriteGate は `beginRewrite` が印を確保できたかどうかと、確保できなかった理由である
// （設計 3-56）。
type rewriteGate int

const (
	// rewriteClaimed は書き戻しの印を確保できたことを表す。
	rewriteClaimed rewriteGate = iota
	// rewriteBusy は、別の書き戻しが既に飛んでいることを表す。**run はまだ続いている。**
	// 呼び出し側は書き戻しを諦めてよいが、**run を終わったことにしてはならない。**
	rewriteBusy
	// rewriteEnding は、この run が終わりに向かっている（または終わっている）ことを表す。
	rewriteEnding
)

// beginRewrite は「自動化が動かした Status の書き戻し」を1本に絞る（設計 3-56）。
//
// **終わらせる処理が走っている run へは書かない。**印が消えたあとに「作業中」の Status を
// 書くと、次の巡回が**同じ worktree に2本目の Claude Code を立てる。**
// **終わらせる処理が書き戻しの終わりを待っている場合も同じ扱いにする**
// （`terminalWaiting`）。その run はもう終わりに向かっている。
//
// **確保したら必ず `endRewrite` で返すこと。**返さないと、待っている
// `claimTerminal` が永久に返らない。
//
// 戻り値: 確保できたら rewriteClaimed。確保できなければその理由。
func (rs *runState) beginRewrite() rewriteGate {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.terminating || rs.Finished || rs.terminalWaiting > 0 {
		return rewriteEnding
	}
	if rs.rewriting {
		return rewriteBusy
	}
	rs.rewriting = true
	rs.rewriteDone = make(chan struct{})
	return rewriteClaimed
}

// endRewrite は書き戻しの印を返す（設計 3-56）。
//
// **`beginRewrite` が rewriteClaimed を返したときだけ呼ぶこと。**
func (rs *runState) endRewrite() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.rewriting {
		return
	}
	rs.rewriting = false
	close(rs.rewriteDone)
	rs.rewriteDone = nil
}

// isTerminating は「この run を終わらせる処理」が走っている最中かを返す。
//
// **`wakeRuns` が見る。**終わらせている run へ続きの指示を送ると、終わらせる処理
// （`ensureAgentComment`・`after_run`・`pane.close`）と並んで turn が走る。
//
// 戻り値: 終わらせる処理が印を持っていれば true。
func (rs *runState) isTerminating() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.terminating
}

// endTerminal は「終わらせる処理」の印を外す。
//
// **run がまだ続く場合にだけ呼ぶ**（リトライを積んでバックオフに入ったとき）。
// 外さないと、次の stall の閾値でリトライが1つも積まれず、人間へ渡されないまま止まる。
func (rs *runState) endTerminal() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.terminating = false
}

// setMarginCutSent は切り上げ済みフラグを立てる（issue #262。設計 3-27a）。
//
// **turn ループが切り上げの文面を実際に送れたときだけ呼ぶ**（`MarginCutSent` の説明）。
func (rs *runState) setMarginCutSent() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.MarginCutSent = true
}

// takeMarginCutSent は切り上げ済みフラグを読んで下ろす（issue #262。設計 3-27a）。
//
// **turn の終わりの行き先の判定（`decideAfterTurn`）が、どの枝に当たっても下ろすので、読むと同時に下ろす。**
//
// 戻り値: 立っていたなら true。
func (rs *runState) takeMarginCutSent() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	sent := rs.MarginCutSent
	rs.MarginCutSent = false
	return sent
}

// setAwaitDestination は「行き先を待つ」印を立てる（issue #262。設計 3-27a）。
//
// 戻り値: この呼び出しで初めて立てたら true（ログを1回だけ出すため）。
func (rs *runState) setAwaitDestination() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.AwaitDestination {
		return false
	}
	rs.AwaitDestination = true
	return true
}

// clearAwaitDestination は「行き先を待つ」印を下ろす（issue #262。設計 3-27a）。
//
// 戻り値: 立っていたなら true（ログを1回だけ出すため）。
func (rs *runState) clearAwaitDestination() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.AwaitDestination {
		return false
	}
	rs.AwaitDestination = false
	return true
}
