// {"RUCM-CFG-SHA256": "19048981682d3ebebb77fa39d23f101bf5f05b5903bff40a2bcea23aed96edac", "SOURCE": "docs/spec/usecases/particular_case/worktreeとbranchを片付ける.cfg.json"}
//
// **ユースケース記述「worktreeとbranchを片付ける」の経路に対応づけたテストである。**
// 関数名の `P001` などは、その記述の経路の番号である。経路の中身は 1行目の SOURCE の CFG に在る。
// **経路の全部には書かない。**同じ経路を別の観点で確かめるテストは、同じ番号を持つ。
// **ここに置くのは、巡回（`reconcileWorktrees`）から入る経路のテストである。**`Manager.Cleanup` を
// 直に呼ぶテストは `test/internal/workspace/` の同じ名前のファイルに在る。
//
// **このファイルには、経路に対応するテストと、そのテストだけが使う補助関数を置く。**
// 経路に対応しないテストと、ほかのファイルと共有する補助関数は、同じディレクトリの別のファイルに在る。
package orchestrator_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/tracker"
)

// deferredNoticePrefix は、片付けを見送った通知の本文の書き出しである。
const deferredNoticePrefix = "worktree を片付けずに残しました"

// leftoverOrphan は、巡回が片付けようとして見送る worktree を1つ作る。
//
// **印を持たない worktree で、Status は `Done`、中に commit していないファイルが在る。**
// 巡回は `cleanup.on_states` に入っているので片付けへ進み、失うものが残っているので見送る。
//
// t: 呼び出し元のテスト。
// fx: fixture。
// number: issue の番号。
// 戻り値の1つ目: issue。
// 戻り値の2つ目: 作った worktree。
func leftoverOrphan(t *testing.T, fx *fixture, number int) (tracker.Issue, preparedWorktree) {
	t.Helper()
	issue := sampleIssue(number, "Done")
	fx.Tracker.AddIssue(issue)
	// **Status は、取り直した値が cleanup.on_states のどれかのときだけ書く。**選択肢の写しが要る。
	fx.Tracker.SetStatusOptions("Ice Box", "Ready", "In Progress", "Blocked", "In Review", "Done", "Direct Chat")
	wt := prepareWorktree(t, fx, issue, identityOverride{})
	if err := os.WriteFile(filepath.Join(wt.Path, "作りかけ.md"), []byte("途中\n"), 0o600); err != nil {
		t.Fatalf("未追跡のファイルを書けない: %v", err)
	}
	// **見送りは、巡回のたびに `Cleanup` が WARN を1行出す。**
	fx.AllowLog("worktree を消さずに残しました")
	return issue, wt
}

// tickTimes は巡回を n 回まわす。
func tickTimes(fx *fixture, n int) {
	for range n {
		fx.Orc.Tick(context.Background())
	}
}

// deferredNoticesOf は、issue に付いた「片付けを見送った通知」だけを返す。
//
// fx: fixture。
// nodeID: issue のノード ID。
// 戻り値: 片付けを見送った通知。
func deferredNoticesOf(fx *fixture, nodeID string) []tracker.Comment {
	var out []tracker.Comment
	for _, c := range fx.Tracker.CommentsOf(nodeID) {
		if strings.Contains(c.Body, deferredNoticePrefix) {
			out = append(out, c)
		}
	}
	return out
}

// {"RUCM-PATH": "P007"}
//
// 目的: 巡回が3回続けて片付けられなかった worktree を、**理由と手順を書いてから Blocked へ動かす**ことを示す
// （issue #359）。閉じた issue のコメントは読まれないので、Status を動かさないと人間が気づかない。
//
// 与える情報: 印を持たない worktree（Status は `Done`。commit していないファイルが在る）。巡回を3回と、あと2回回す。
// 成功条件:
//   - 2回目までは、コメントも Status の変更も無い
//   - 3回目に、理由・項目の名前・問い・選べる道を含む知らせが1件付き、Status が `Blocked` になる
//   - 動かした記録に理由が入る
//   - そのあとの巡回では増えない。worktree は残っている
func Test_worktreeとbranchを片付ける_P007_3回続けて片付かなければBlockedへ動かす(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue, wt := leftoverOrphan(t, fx, 188)

	tickTimes(fx, 2)
	if got := fx.Tracker.CountCall("PostComment"); got != 0 || fx.Tracker.StateOf(issue.ID) != "Done" {
		t.Fatalf("2回目までに知らせている: 投稿 %d 回、Status %q", got, fx.Tracker.StateOf(issue.ID))
	}
	tickTimes(fx, 3)

	if got := fx.Tracker.StateOf(issue.ID); got != "Blocked" {
		t.Fatalf("Status を動かしていない: %q", got)
	}
	notices := deferredNoticesOf(fx, "I_node188")
	if len(notices) != 1 {
		t.Fatalf("知らせが1件ではない: %d 件", len(notices))
	}
	for _, want := range []string{"理由:", "作りかけ.md", "消してよいですか", "Ready", "continuo abandon --force --to Done"} {
		if !strings.Contains(notices[0].Body, want) {
			t.Errorf("知らせに %q が無い:\n%s", want, notices[0].Body)
		}
	}
	moved := false
	for _, c := range fx.Tracker.CommentsOf("I_node188") {
		if strings.Contains(c.Body, "Done → Blocked") && strings.Contains(c.Body, "コミットされていない変更") {
			moved = true
		}
	}
	if !moved {
		t.Errorf("動かした記録に理由が無い")
	}
	if _, statErr := os.Stat(wt.Path); statErr != nil {
		t.Errorf("見送ったのに worktree が消えている: %v", statErr)
	}
}

// {"RUCM-PATH": "P007"}
//
// 目的: 知らせの投稿に失敗しても Status を動かし、**投稿はやり直さない**ことを示す
// （設計 3-85。エラーが返っても、書かれなかったとは限らない）。
//
// 与える情報: 知らせの投稿だけが失敗するトラッカー。巡回を3回回し、投稿を通るように戻してからもう2回回す。
// 成功条件: Status が `Blocked` になり、動かした記録に理由が残り、知らせは付かないこと。WARN に手順が出ること。
func Test_worktreeとbranchを片付ける_P007_知らせに失敗してもStatusを動かしやり直さない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue, _ := leftoverOrphan(t, fx, 188)
	const warn = "片付けられない worktree を issue へ知らせられませんでした"
	fx.AllowLog(warn)
	fx.Tracker.SetPostErrorForMarker(deferredNoticePrefix, errors.New("テストが投稿を失敗させる"))

	tickTimes(fx, 3)
	fx.Tracker.SetPostErrorForMarker("", nil)
	tickTimes(fx, 2)

	if got := fx.Tracker.StateOf(issue.ID); got != "Blocked" {
		t.Fatalf("Status を動かしていない: %q", got)
	}
	if notices := deferredNoticesOf(fx, "I_node188"); len(notices) != 0 {
		t.Errorf("投稿をやり直している: %d 件", len(notices))
	}
	if got := strings.Count(fx.Logs.String(), warn); got != 1 {
		t.Errorf("知らせられなかったことの WARN が1行ではない: %d 行", got)
	}
	if comments := fx.Tracker.CommentsOf("I_node188"); len(comments) != 1 ||
		!strings.Contains(comments[0].Body, "コミットされていない変更") {
		t.Errorf("動かした記録に理由が残っていない: %+v", comments)
	}
}

// {"RUCM-PATH": "P007"}
//
// 目的: 身元ファイルの `project_item_id` が、worktree の置き場所と違うリポジトリの issue を指しているとき、
// **その issue へは投稿しない**ことを示す。**身元ファイルはエージェントが書き換えられる。**
// 照らさないと、無関係の issue にコメントが付く。
//
// 与える情報: 身元ファイルの `project_item_id` を、別のリポジトリの issue（Status は `Done`）へ書き換えた worktree。
// 巡回を2回回す。
// 成功条件:
//   - その issue に、片付けを見送った通知が1件も付かない
//   - 投稿しなかったことの WARN は1行だけである（巡回のたびに繰り返さない）
func Test_worktreeとbranchを片付ける_P007_リポジトリが食い違うissueへは投稿しない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	_, wt := leftoverOrphan(t, fx, 188)
	other := sampleIssue(300, "Done")
	other.Owner = "someone"
	other.Repo = "elsewhere"
	other.Identifier = "someone/elsewhere#300"
	fx.Tracker.AddIssue(other)
	rewriteIdentityItemID(t, fx, wt.Path, other.ID, other.Identifier)
	const warn = "片付けを見送った通知は書きません"
	fx.AllowLog(warn)

	tickTimes(fx, 5)

	if notices := deferredNoticesOf(fx, "I_node300"); len(notices) != 0 {
		t.Errorf("置き場所と違うリポジトリの issue へ投稿している: %d 件", len(notices))
	}
	if notices := deferredNoticesOf(fx, "I_node188"); len(notices) != 0 {
		t.Errorf("身元ファイルが指していない issue へ投稿している: %d 件", len(notices))
	}
	if got := fx.Tracker.StateOf(other.ID); got != "Done" {
		t.Errorf("置き場所と違うリポジトリの issue の Status を動かしている: %q", got)
	}
	if got := strings.Count(fx.Logs.String(), warn); got != 1 {
		t.Errorf("投稿しなかったことの WARN が1行ではない: %d 行", got)
	}
}

// {"RUCM-PATH": "P007"}
//
// 目的: 知らせて動かした worktree に**再着手したら、次の見送りではもう一度知らせる**ことを示す。
// **再着手は新しい run である。**
//
// 与える情報: 3回の巡回で `Blocked` になった worktree。Status を `Ready` へ戻して着手させ、
// エージェントが成果を書いて `review` を表明して終わる。Status を `Done` にして、巡回を2回と、あと1回回す。
// 成功条件: 2回では動かず、3回目に知らせがもう1件付いて `Blocked` になること。
func Test_worktreeとbranchを片付ける_P007_再着手のあとの見送りではもう一度投稿する(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue, _ := leftoverOrphan(t, fx, 188)
	tickTimes(fx, 3)
	if notices := deferredNoticesOf(fx, "I_node188"); len(notices) != 1 {
		t.Fatalf("再着手の前の知らせが1件ではない: %d 件", len(notices))
	}

	// **再着手する。**エージェントは成果を書いて `review` を表明する。
	path := writeTranscript(t, t.TempDir(), "session-1.jsonl", []any{
		typedUserLine("p1", "実装してください"),
		assistantLine("req1", "CONTINUO-STATUS: review", false),
	})
	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
		fx.Tracker.AddComment("I_node188", "<!-- continuo:agent -->\nこの run でやったこと", true, time.Now().Add(time.Hour))
		fx.Orc.OnHook(stopEvent("session-1", path, "p1"))
		return map[string]any{
			"type":  "agent_prompted",
			"agent": map[string]any{"name": params["target"], "agent_status": "idle", "interactive_ready": true},
		}, nil
	})
	fx.Tracker.SetState(issue.ID, "Ready")
	fx.Orc.Tick(context.Background())
	waitFor(t, 20*time.Second, "再着手した run が In Review で終わる", func() bool {
		return fx.Tracker.StateOf(issue.ID) == "In Review"
	})
	fx.WaitRunsDrained(t, 20*time.Second)

	fx.Tracker.SetState(issue.ID, "Done")
	tickTimes(fx, 2)
	if got := fx.Tracker.StateOf(issue.ID); got != "Done" {
		t.Fatalf("再着手のあとに数え直していない: %q", got)
	}
	tickTimes(fx, 1)

	if notices := deferredNoticesOf(fx, "I_node188"); len(notices) != 2 {
		t.Fatalf("再着手のあとの知らせがもう1件付いていない: %d 件", len(notices))
	}
	if got := fx.Tracker.StateOf(issue.ID); got != "Blocked" {
		t.Fatalf("再着手のあとに動かしていない: %q", got)
	}
}
