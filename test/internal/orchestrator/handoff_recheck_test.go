// **走っている最中に担当が移ったときの検査である**（設計 3-77c）。
//
// **担当を外された機械が push すると、新しい担当の機械が書いた続きと衝突する。**
// だから turn の終わりで止める。
package orchestrator_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/normalize"
	"github.com/maimuzo/continuo/internal/orchestrator"
)

// TestHandoffRecheck_担当者が1人もいないだけでは止めない は、止めすぎを防ぐ検査である。
//
// 目的: **「まだ誰も担当していない」と「担当を外された」は見分けられない。**
// 復元した run・この機能より前に着手した run・hold を書けなかった run は、
// どれも担当者が付いていない。**そこで止めると、走っている run が片端から捨てられる。**
// 与える情報: 着手して走っている run と、その最中に担当者を全部消したカンバン。
// 成功条件: turn の終わりで止まらず、次の turn へ進むこと。
func TestHandoffRecheck_担当者が1人もいないだけでは止めない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{
		Mutate: func(cfg *config.Config) {
			// **`recheck_interval_ms` は消した**（issue #369）。担当の確かめ直しは、turn の終わりごとに担当continuo の欄を読み直して行う（verifyHandoff）。
		},
	})
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))

	transcriptDir := t.TempDir()
	path := writeTranscript(t, transcriptDir, "session-1.jsonl", []any{
		typedUserLine("p1", "実装してください"),
		assistantLine("req1", "続けます。\nCONTINUO-STATUS: working", false),
	})

	sent := 0
	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
		sent++
		if sent == 1 {
			// **担当者を全部消す。**入札で外されたのか、そもそも付いていなかったのかは
			// ここからは見分けられない。
			fx.Tracker.SetAssigneeValueByName("PVTI_item188", "")
			fx.Orc.OnHook(stopEvent("session-1", path, "p1"))
		}
		return map[string]any{
			"type":  "agent_prompted",
			"agent": map[string]any{"name": params["target"], "agent_status": "idle", "interactive_ready": true},
		}, nil
	})

	fx.Orc.Tick(context.Background())

	waitFor(t, 10*time.Second, "次の turn が送られる", func() bool {
		return fx.Herdr.CountMethod(herdr.MethodAgentPrompt) >= 2
	})
	if len(fx.Orc.RunningIdentifiers()) != 1 {
		t.Errorf("担当者が消えただけで run を捨てている")
	}
}

// TestHandoffRecheck_復元した_run_は_turn_を送る前に担当を確かめる は、設計 3-77h を確かめる。
//
// 目的: 「作業を再開するとき、issue の担当者を読み直す。担当が自分でなくなっていれば、
// push せずに止まる」。
//
// **turn の終わりで確かめるだけでは遅い。**朝、PC を起動したときに担当が既に移っていると、
// **run を組み立てて turn を1回丸ごと送ってしまう**（`workspace_hooks.after_run` も走る）。
//
// 与える情報: 引き継いだ（＝1度も担当を確かめていない）run と、
// **別の機械が担当者になっている**カンバン。確かめ直す間隔は 0（走行中は確かめない設定）。
// 成功条件: turn が1回も送られず、run が印から外れること。
// **`recheck_interval_ms` が 0 でも、再開の確かめは行われること。**
func TestHandoffRecheck_復元したrunはturnを送る前に担当を確かめる(t *testing.T) {
	fx := newFixture(t, fixtureOptions{
		Mutate: func(cfg *config.Config) {
			// **`recheck_interval_ms` は消した**（issue #369）。担当の確かめ直しは、turn の終わりごとに担当continuo の欄を読み直して行う（verifyHandoff）。
		},
	})
	fx.AllowLog("担当が移ったので")

	issue := sampleIssue(188, "In Progress")
	fx.Tracker.AddIssue(issue)

	node := issueNode(188)
	now := time.Now()
	fx.Tracker.AddCommentBy(node, rivalLogin, handoff.FormatHold(handoff.Hold{
		OwnerID: testOtherULID, Owner: testOtherOption,
		Branch: "continuo/octocat/hello-world/188", At: now,
	}), now)

	// **引き継いだ run として印を付ける。**`NeedsPrompt` を立てるので、
	// 担当を確かめなければ次の巡回で turn が1回送られる。
	if !fx.Orc.Adopt(issue, orchestrator.AdoptedRun{
		AgentName:        normalize.SafeName("continuo-hello-world-188"),
		PaneID:           "w1:p1",
		SessionUUID:      "session-188",
		HerdrWorkspaceID: "w1",
	}, true) {
		t.Fatal("run を引き継げなかった")
	}

	fx.Orc.Tick(context.Background())

	waitFor(t, 10*time.Second, "担当が移った run が止まる", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 0
	})
	if got := fx.Herdr.CountMethod(herdr.MethodAgentPrompt); got != 0 {
		t.Errorf("担当が移っているのに turn を送った: %d 回", got)
	}
	if got := fx.Tracker.StateOf("PVTI_item188"); got != "In Progress" {
		t.Errorf("担当を外された機械がカンバンを書き換えている: Status が %q", got)
	}
}

// TestHandoffRecheck_担当continuoを読めないときは判定しない は、判定の材料が無いまま答えを出さないための検査である
// （設計 3-77c）。
//
// 目的: **turn の終わりごとに、担当continuo の欄を読み直して担当が自分のままかを確かめる**（issue #369。
// verifyHandoff は巡回の写しを使わず、いつも読み直す）。**欄を読めないときは「分からない」であり、止めない側へ倒す。**
// `gh` に一度届かなかっただけで、走っている run を捨てない。
// **読めないのに古い値で答えを出していないことも見る。**turn の終わりの読み直しが「読めない」を
// その item の WARN（`item_id` 付き）として出していれば、古い値ではなく読み直しへ回っている。
//
// 与える情報: 走っている run。1回目の turn の最中に、担当continuo を別の continuo に替え、欄の読み取りを
// 必ず失敗させる。**巡回は回さずに** turn の終わりだけを届ける（巡回の読み取りの WARN と取り違えない）。
// 成功条件: **run が止まらず次の turn が送られること**と、**turn の終わりの読み直しの WARN
// （「担当continuo の値を読めませんでした」に `item_id=PVTI_item188` が付いた行）が出ること。**
func TestHandoffRecheck_担当continuoを読めないときは判定しない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.AllowLog("担当continuo の値を読めませんでした")
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))

	transcriptDir := t.TempDir()
	path := writeTranscript(t, transcriptDir, "session-1.jsonl", []any{
		typedUserLine("p1", "実装してください"),
		assistantLine("req1", "続けます。\nCONTINUO-STATUS: working", false),
	})

	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
		return map[string]any{
			"type":  "agent_prompted",
			"agent": map[string]any{"name": params["target"], "agent_status": "idle", "interactive_ready": true},
		}, nil
	})

	fx.Orc.Tick(context.Background())
	waitFor(t, 10*time.Second, "1回目の turn が送られる", func() bool {
		return fx.Herdr.CountMethod(herdr.MethodAgentPrompt) >= 1
	})

	// **担当は実際には移っているが、読めない。**読めれば止まる状態で、読めないことを確かめる。
	// **巡回は回さない。**回すと巡回の読み取りも同じ文面の WARN を出し、turn の終わりの道を通ったかが分からない。
	fx.Tracker.SetAssigneeValueByName("PVTI_item188", testOtherOption)
	fx.Tracker.SetAssigneeReadError(errors.New("GraphQL が応答しません"))
	fx.Orc.OnHook(stopEvent("session-1", path, "p1"))

	waitFor(t, 10*time.Second, "読めなかったので判定せず、次の turn が送られる", func() bool {
		return fx.Herdr.CountMethod(herdr.MethodAgentPrompt) >= 2
	})
	turnEndWarned := false
	for _, line := range strings.Split(fx.Logs.String(), "\n") {
		if strings.Contains(line, "担当continuo の値を読めませんでした") && strings.Contains(line, "item_id=PVTI_item188") {
			turnEndWarned = true
		}
	}
	if !turnEndWarned {
		t.Errorf("turn の終わりの読み直しで読めなかったことが WARN に出ていない（古い値で答えを出している）:\n%s", fx.Logs.String())
	}
	if len(fx.Orc.RunningIdentifiers()) != 1 {
		t.Errorf("担当continuo を読めなかっただけで run を捨てている")
	}
}
