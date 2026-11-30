package orchestrator_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/herdr"
	"github.com/maimuzo/continuo/internal/hookserver"
	"github.com/maimuzo/continuo/internal/ratelimit"
)

// idlePrompted は `agent.prompt` の「届いて止まった」応答を作る。
//
// params: 呼び出しの引数。
// 戻り値の1つ目: 応答。
// 戻り値の2つ目: エラー（常に nil）。
func idlePrompted(params map[string]any) (any, *rpcErr) {
	return map[string]any{
		"type":  "agent_prompted",
		"agent": map[string]any{"name": params["target"], "agent_status": "idle", "interactive_ready": true},
	}, nil
}

// TestTurn_待つ処理を数える は、`background_tasks` のどの要素を待つかを、
// turn の終わりの判定を通して確かめる（設計 3-2 の「待つ処理」。issue #357）。
//
// 目的: **Artifact の監視だけは待たず、それ以外は待つこと。**
// 与える情報: 1回目の turn のあとに、`background_tasks` を載せた `Stop` を届ける台本。
// 表明は `review` を書いた transcript にし、その turn が終わったと分かれば `Done` へ動かす。
// 成功条件: 待たない組み合わせでは run が終わり、待つ組み合わせでは待ち直しの記録が残って
// run が生き続けること。
func TestTurn_待つ処理を数える(t *testing.T) {
	shell := hookserver.BackgroundTask{ID: "bmr1ksf9i", Type: "shell", Status: "running", Command: "sleep 45"}
	for _, tc := range []struct {
		name  string
		tasks []hookserver.BackgroundTask
		waits bool
	}{
		{"publishで張ったArtifactの監視だけ", []hookserver.BackgroundTask{artifactWatchTask("a1", artifactWatchOnPublishDescription)}, false},
		{"ArtifactCommentsで張った監視だけ", []hookserver.BackgroundTask{artifactWatchTask("a1", artifactWatchRequestedDescription)}, false},
		{"Monitorツールのコマンドの監視だけ", []hookserver.BackgroundTask{monitorToolTask("m1", "sleep 240; echo done")}, true},
		{"MonitorツールのWebSocketの監視だけ", []hookserver.BackgroundTask{monitorToolTask("m1", "")}, true},
		{"説明の文が違うmonitor", []hookserver.BackgroundTask{artifactWatchTask("a1", "watching deploy events")}, true},
		{"説明の文は同じだがcommandを持つmonitor", []hookserver.BackgroundTask{{
			ID: "m1", Type: "monitor", Status: "running",
			Description: artifactWatchOnPublishDescription, Command: "tail -f log",
		}}, true},
		{"Artifactの監視とshell", []hookserver.BackgroundTask{artifactWatchTask("a1", artifactWatchOnPublishDescription), shell}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t, fixtureOptions{})
			fx.Tracker.AddIssue(sampleIssue(357, "Ready"))
			dir := t.TempDir()
			path := writeTranscript(t, dir, "session-1.jsonl", []any{
				typedUserLine("p1", "実装してください"),
				assistantLine("req1", "終わりました。\nCONTINUO-STATUS: review", false),
			})
			fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
				// **待たない場合の run の終わり**を作るため、表明を読む前に `Done` へ動かす。
				fx.Tracker.SetState("PVTI_item357", "Done")
				fx.Tracker.AddComment("I_node357", "<!-- continuo:agent -->\n実装しました", true, time.Now())
				fx.Orc.OnHook(stopEventWithTasks("session-1", path, "p1", tc.tasks...))
				return idlePrompted(params)
			})

			fx.Orc.Tick(context.Background())
			const waited = "turn の終わりとせずに待ち直します"
			if tc.waits {
				waitFor(t, 10*time.Second, "待ち直しの記録が残る", func() bool {
					return strings.Contains(fx.Logs.String(), waited)
				})
				time.Sleep(500 * time.Millisecond)
				if len(fx.Orc.RunningIdentifiers()) == 0 {
					t.Fatalf("待つ処理が残っているのに run を終わらせた:\n%s", fx.Logs.String())
				}
				// 片付け。待つ処理が終わった `Stop` を流して run を終わらせる。
				fx.Orc.OnHook(stopEvent("session-1", path, "p1"))
			}
			fx.WaitRunsDrained(t, 20*time.Second)
			if !tc.waits && strings.Contains(fx.Logs.String(), waited) {
				t.Errorf("待たない処理なのに待ち直した:\n%s", fx.Logs.String())
			}
		})
	}
}

// TestTurn_settleの窓でもArtifactの監視は待たない は、空の `Stop` のあとの窓に届く
// 「待つ処理が残る `Stop`」と「Artifact の監視だけの `Stop`」を見分けることを確かめる
// （設計 3-2。`turnContinues`）。
//
// 目的: 窓の中でも、**待つ処理のあるものだけを待ち直しの材料にすること。**
// 与える情報: 空の `Stop` のあと、1つ目は Artifact の監視だけの `Stop`、
// 2つ目は Monitor ツールの監視の `Stop`。
// 成功条件: 1つ目では待ち直さずに turn が終わり、2つ目では待ち直すこと。
func TestTurn_settleの窓でもArtifactの監視は待たない(t *testing.T) {
	for _, tc := range []struct {
		name  string
		task  hookserver.BackgroundTask
		waits bool
	}{
		{"Artifactの監視", artifactWatchTask("a1", artifactWatchOnPublishDescription), false},
		{"Monitorツールの監視", monitorToolTask("m1", "sleep 240; echo done"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t, fixtureOptions{Mutate: func(cfg *config.Config) { cfg.Claude.SettleMs = 300 }})
			fx.Tracker.AddIssue(sampleIssue(357, "Ready"))
			dir := t.TempDir()
			path := writeTranscript(t, dir, "session-1.jsonl", []any{
				typedUserLine("p1", "実装してください"),
				assistantLine("req1", "終わりました。\nCONTINUO-STATUS: review", false),
			})
			fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
				fx.Tracker.SetState("PVTI_item357", "Done")
				fx.Tracker.AddComment("I_node357", "<!-- continuo:agent -->\n実装しました", true, time.Now())
				fx.Orc.OnHook(stopEvent("session-1", path, "p1"))
				fx.Orc.OnHook(stopEventWithTasks("session-1", path, "p1", tc.task))
				return idlePrompted(params)
			})

			fx.Orc.Tick(context.Background())
			const waited = "空の Stop のあとにバックグラウンド処理が残ると名乗る Stop を受けたので、turn の終わりとせずに待ち直します"
			if tc.waits {
				waitFor(t, 10*time.Second, "窓の中で待ち直す", func() bool {
					return strings.Contains(fx.Logs.String(), waited)
				})
				if !strings.Contains(fx.Logs.String(), "monitor(m1)") {
					t.Errorf("待ち直しのログに、待っている処理が載っていない:\n%s", fx.Logs.String())
				}
				fx.Orc.OnHook(stopEvent("session-1", path, "p1"))
			}
			fx.WaitRunsDrained(t, 20*time.Second)
			if !tc.waits && strings.Contains(fx.Logs.String(), waited) {
				t.Errorf("Artifact の監視で待ち直した:\n%s", fx.Logs.String())
			}
		})
	}
}

// TestTurn_Artifactの監視が残っても表明がworkingなら継続の指示が届く は、
// Artifact の監視が継続の指示を止めないことを確かめる（issue #357）。
//
// 目的: 待たないのは turn の終わりの判定だけで、**指示は今までどおり送ること。**
// 与える情報: 1回目の turn の終わりに Artifact の監視だけの `Stop` が届き、表明は `working`。
// 成功条件: 2回目の `agent.prompt` が届くこと。
func TestTurn_Artifactの監視が残っても表明がworkingなら継続の指示が届く(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.Tracker.AddIssue(sampleIssue(357, "Ready"))
	dir := t.TempDir()
	path := writeTranscript(t, dir, "session-1.jsonl", []any{
		typedUserLine("p1", "実装してください"),
		assistantLine("req1", "まだ続きます。\nCONTINUO-STATUS: working", false),
	})
	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
		if fx.Herdr.CountMethod(herdr.MethodAgentPrompt) >= 2 {
			fx.Tracker.SetState("PVTI_item357", "Done")
			fx.Tracker.AddComment("I_node357", "<!-- continuo:agent -->\n実装しました", true, time.Now())
		}
		fx.Orc.OnHook(stopEventWithTasks("session-1", path, "p1",
			artifactWatchTask("a1", artifactWatchOnPublishDescription)))
		return idlePrompted(params)
	})

	fx.Orc.Tick(context.Background())
	waitFor(t, 20*time.Second, "継続の指示が届く", func() bool {
		return fx.Herdr.CountMethod(herdr.MethodAgentPrompt) >= 2
	})
	fx.WaitRunsDrained(t, 20*time.Second)
}

// TestTurn_枠待ちのあいだに届いたArtifactの監視だけのStopで終わる は、
// 枠待ちの待ち直し（`afterWaitTimeout`）も同じ判定を使うことを確かめる（issue #357）。
//
// 目的: 枠が明けるのを待たずに、turn の終わりへ進むこと。
// 与える情報: `agent.prompt` が `timeout` で返り、5時間の枠が 100% で、明けるのは10分先。
// 枠待ちのあいだに Artifact の監視だけの `Stop` が届き、`agent.wait` は idle を返す。
// 成功条件: 枠が明ける前に run が終わること。
func TestTurn_枠待ちのあいだに届いたArtifactの監視だけのStopで終わる(t *testing.T) {
	fx := newFixture(t, fixtureOptions{Mutate: func(cfg *config.Config) {
		cfg.RateLimit.Source = ratelimit.SourceStatusline
		cfg.Claude.PollWaitMs = 100
	}})
	feedFreshQuota(fx.Orc, "pane-a", time.Now(), 50, 10)
	fx.Tracker.AddIssue(sampleIssue(357, "Ready"))
	dir := t.TempDir()
	path := writeTranscript(t, dir, "session-1.jsonl", []any{
		typedUserLine("p1", "実装してください"),
		assistantLine("req1", "終わりました。\n\nCONTINUO-STATUS: review", false),
	})
	released := make(chan struct{})
	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(map[string]any) (any, *rpcErr) {
		<-released
		return nil, &rpcErr{Code: herdr.ErrCodeTimeout, Message: "timed out waiting for agent"}
	})

	fx.Orc.Tick(context.Background())
	waitFor(t, 10*time.Second, "1回目の turn が送られる", func() bool {
		return fx.Herdr.CountMethod(herdr.MethodAgentPrompt) > 0
	})
	fx.Orc.OnStatusline(slLine("pane-a", 300, slWin(100, time.Now().Add(10*time.Minute)), nil))
	close(released)
	waitFor(t, 10*time.Second, "枠待ちへ入る", func() bool {
		return fx.Herdr.CountMethod(herdr.MethodAgentWait) > 0
	})

	fx.Tracker.SetState("PVTI_item357", "Done")
	fx.Tracker.AddComment("I_node357", "<!-- continuo:agent -->\n実装しました", true, time.Now())
	fx.Orc.OnHook(stopEventWithTasks("session-1", path, "p1",
		artifactWatchTask("a1", artifactWatchOnPublishDescription)))
	fx.WaitRunsDrained(t, 20*time.Second)
}

// handoffAfterTasks は、`background_tasks` を載せた `Stop` のあと `blocked` で終わる run を流し、
// 引き渡しの通知とログを返す。
//
// t: 呼び出し元のテスト。
// fx: 土台。
// tasks: 載せる要素。
// 戻り値: 引き渡しの通知の本文。
func handoffAfterTasks(t *testing.T, fx *fixture, tasks ...hookserver.BackgroundTask) string {
	t.Helper()
	fx.AllowLog(blockedScreenLog)
	fx.Tracker.AddIssue(sampleIssue(236, "Ready"))
	dir := t.TempDir()
	parent := writeTranscript(t, dir, "session-1.jsonl", []any{typedUserLine("p1", "実装してください")})
	var first atomic.Bool
	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
		if first.CompareAndSwap(false, true) {
			fx.Orc.OnHook(stopEventWithTasks("session-1", parent, "p1", tasks...))
		}
		return map[string]any{
			"type":  "agent_prompted",
			"agent": map[string]any{"name": params["target"], "agent_status": "blocked"},
		}, nil
	})
	fx.Orc.Tick(context.Background())
	waitFor(t, 20*time.Second, "引き渡しの通知が投稿される", func() bool {
		return handoffCommentBody(fx, "I_node236") != ""
	})
	fx.WaitRunsDrained(t, 20*time.Second)
	return handoffCommentBody(fx, "I_node236")
}

// TestFinish_Artifactの監視だけが残るなら待たずに閉じる は、run を終える前の待ちと、
// pane を閉じるときのログの水準を確かめる（設計 3-81b。issue #357）。
//
// 目的: **待たず、WARN も出さず、記録には `artifact-watch` を残すこと。**
// 説明の文（非公開の Artifact の URL が入る）を、ログにも通知にも書かないこと。
// 与える情報: Artifact の監視だけを載せた `Stop` のあと `blocked` になる台本。
// 成功条件: WARN の宣言が無くても fixture の検査に落ちないこと、Info の1行と通知に
// `monitor(a1) artifact-watch` が載ること、URL が1文字も載らないこと。
func TestFinish_Artifactの監視だけが残るなら待たずに閉じる(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	body := handoffAfterTasks(t, fx, artifactWatchTask("a1", artifactWatchOnPublishDescription))

	logs := fx.Logs.String()
	if !strings.Contains(logs, "Artifact の監視を止めて pane を閉じます") {
		t.Errorf("pane を閉じた記録が無い:\n%s", logs)
	}
	if strings.Contains(logs, "pane を閉じる前に待ちます") {
		t.Errorf("待つ処理が無いのに待った:\n%s", logs)
	}
	if !strings.Contains(body, "monitor(a1) artifact-watch") {
		t.Errorf("通知に Artifact の監視が載っていない:\n%s", body)
	}
	for _, text := range []string{logs, body} {
		if strings.Contains(text, "claude.ai/artifact") {
			t.Errorf("Artifact の URL が載っている:\n%s", text)
		}
	}
}

// TestFinish_待つ処理とArtifactの監視が混ざればWARNにし待つ処理を先に並べる は、
// 記録の並びと、ログの水準を確かめる（設計 3-81b。issue #357）。
//
// 目的: 通知の上限（5件）で、道連れになった処理が Artifact の監視に席を取られないこと。
// 与える情報: Artifact の監視5件のあとに shell 1件を載せた `Stop`。
// 成功条件: 通知に shell が載り、Artifact の監視の一部が「ほかに N 件」へ落ちること。WARN が出ること。
func TestFinish_待つ処理とArtifactの監視が混ざればWARNにし待つ処理を先に並べる(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.AllowLog("バックグラウンド処理が残ったまま pane を閉じます")
	tasks := make([]hookserver.BackgroundTask, 0, 6)
	for i := range 5 {
		tasks = append(tasks, artifactWatchTask(fmt.Sprintf("a%d", i), artifactWatchOnPublishDescription))
	}
	tasks = append(tasks, hookserver.BackgroundTask{ID: "zz", Type: "shell", Status: "running", Command: "sleep 45"})
	body := handoffAfterTasks(t, fx, tasks...)

	if !strings.Contains(body, "shell(zz) sleep 45") {
		t.Errorf("道連れになった shell が通知に載っていない（Artifact の監視が席を取った）:\n%s", body)
	}
	if !strings.Contains(body, "ほかに 1 件") {
		t.Errorf("切り捨てた件数が載っていない:\n%s", body)
	}
	if !strings.Contains(fx.Logs.String(), "バックグラウンド処理が残ったまま pane を閉じます") {
		t.Errorf("待つ処理が残っているのに WARN が出ていない:\n%s", fx.Logs.String())
	}
}

// TestFinish_上限を超える申告でも待つ処理を押し出さない は、控えの件数の上限を確かめる
// （設計 3-81b。issue #357）。
//
// 目的: **Artifact の監視で控えの上限（64件）が埋まっても、待つ処理の WARN が消えないこと。**
// 与える情報: Artifact の監視70件のあとに shell 1件を載せた `Stop`。
// 成功条件: 通知に shell が載ること。
func TestFinish_上限を超える申告でも待つ処理を押し出さない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.AllowLog("バックグラウンド処理が残ったまま pane を閉じます")
	tasks := make([]hookserver.BackgroundTask, 0, 71)
	for i := range 70 {
		tasks = append(tasks, artifactWatchTask(fmt.Sprintf("a%02d", i), artifactWatchOnPublishDescription))
	}
	tasks = append(tasks, hookserver.BackgroundTask{ID: "zz", Type: "shell", Status: "running", Command: "sleep 45"})
	if body := handoffAfterTasks(t, fx, tasks...); !strings.Contains(body, "shell(zz) sleep 45") {
		t.Errorf("待つ処理が控えから押し出された:\n%s", body)
	}
}

// TestFinish_SubagentStopがArtifactの監視を持ってきても待たない は、
// `SubagentStop` の申告を通る道を確かめる（設計 3-11 / 3-81）。
//
// 目的: `SubagentStop` が、終わった subagent と Artifact の監視を載せてきても、
// **終わった subagent を待ち続けず、走行中のサブエージェントの印も残らないこと。**
// 与える情報: subagent を載せた `SubagentStop` に Artifact の監視も載せ、`blocked` で終わる台本。
// 成功条件: 「走行中のサブエージェントを止めました」が通知に載らず、待った記録も出ないこと。
func TestFinish_SubagentStopがArtifactの監視を持ってきても待たない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.AllowLog(blockedScreenLog)
	fx.Tracker.AddIssue(sampleIssue(236, "Ready"))
	dir := t.TempDir()
	parent := writeTranscript(t, dir, "session-1.jsonl", []any{typedUserLine("p1", "実装してください")})
	var first atomic.Bool
	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
		if first.CompareAndSwap(false, true) {
			ev := subagentStopWithTasksEvent("session-1", "b2c0e5551ff248a2", "impl", []string{"b2c0e5551ff248a2"})
			tasks := append(*ev.BackgroundTasks, artifactWatchTask("a1", artifactWatchOnPublishDescription))
			ev.BackgroundTasks = &tasks
			fx.Orc.OnHook(ev)
			fx.Orc.OnHook(stopEventWithTasks("session-1", parent, "p1",
				artifactWatchTask("a1", artifactWatchOnPublishDescription)))
		}
		return map[string]any{
			"type":  "agent_prompted",
			"agent": map[string]any{"name": params["target"], "agent_status": "blocked"},
		}, nil
	})
	fx.Orc.Tick(context.Background())
	waitFor(t, 20*time.Second, "引き渡しの通知が投稿される", func() bool {
		return handoffCommentBody(fx, "I_node236") != ""
	})
	fx.WaitRunsDrained(t, 20*time.Second)
	assertNoRunningSubagentNotice(t, handoffCommentBody(fx, "I_node236"))
	if strings.Contains(fx.Logs.String(), "pane を閉じる前に待ちます") {
		t.Errorf("終わった subagent を待った:\n%s", fx.Logs.String())
	}
}
