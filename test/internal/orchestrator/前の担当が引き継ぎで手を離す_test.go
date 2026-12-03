// **前の担当の側の引き継ぎの検査である**（issue #369。計画の「前の担当（run があるとき）」「run の無いとき」）。
//
// 担当continuo の欄が他の continuo の選択肢になったら、前の担当は
//
//	push を頼む turn を1度だけ送る（いちばん新しい hold が自分のもので released が無いとき）
//	その turn の終わりで、表明を読まず Status を書かずに手を離す
//	released を1度だけ書く
//
// **Status は1バイトも書かない。**新しい担当が着手しようとしているカンバンを、前の担当が横から書き換えないためである。
package orchestrator_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/herdr"
)

// handoffPushText は、担当が移ったときに送る push の頼みの冒頭である（実装の定数と同じ文で始まる）。
const handoffPushText = "担当が移りました。commit して push し"

// handoffScenario は、着手した run の turn を数え、送った本文を控える仕掛けである。
type handoffScenario struct {
	fx    *fixture
	mu    sync.Mutex
	texts []string
	// onPrompt は n 回目（1 から）の turn を受けたときに呼ぶ。
	onPrompt func(n int)
}

// newHandoffScenario は、issue 188 を着手させる仕掛けを作る。
//
// transcript には、n 回目の turn の最後の応答として lines[n-1] の表明を書く。
func newHandoffScenario(t *testing.T, mutate func(cfg *config.Config), signals ...string) *handoffScenario {
	t.Helper()
	return newHandoffScenarioOpts(t, fixtureOptions{Mutate: mutate}, signals...)
}

// newHandoffScenarioOpts は newHandoffScenario の、fixture の入力を丸ごと渡す版である（時計を渡すときに使う）。
func newHandoffScenarioOpts(t *testing.T, opts fixtureOptions, signals ...string) *handoffScenario {
	t.Helper()
	fx := newFixture(t, opts)
	fx.AllowLog("担当が移ったので")
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))
	sc := &handoffScenario{fx: fx}
	dir := t.TempDir()
	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
		sc.mu.Lock()
		text, _ := params["text"].(string)
		sc.texts = append(sc.texts, text)
		n := len(sc.texts)
		sc.mu.Unlock()
		if sc.onPrompt != nil {
			sc.onPrompt(n)
		}
		signal := "working"
		if n-1 < len(signals) {
			signal = signals[n-1]
		}
		promptID := "p" + string(rune('0'+n))
		path := writeTranscript(t, dir, "session-1.jsonl", []any{
			typedUserLine(promptID, text),
			assistantLine("req"+promptID, "続けます。\nCONTINUO-STATUS: "+signal, false),
		})
		fx.Orc.OnHook(stopEvent("session-1", path, promptID))
		return map[string]any{
			"type":  "agent_prompted",
			"agent": map[string]any{"name": params["target"], "agent_status": "idle", "interactive_ready": true},
		}, nil
	})
	return sc
}

// sent は送った本文の写しを返す。
func (sc *handoffScenario) sent() []string {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return append([]string(nil), sc.texts...)
}

// pushRequests は push の頼みを送った回数を返す。
func (sc *handoffScenario) pushRequests() int {
	n := 0
	for _, s := range sc.sent() {
		if strings.HasPrefix(s, handoffPushText) {
			n++
		}
	}
	return n
}

// releasedComments は issue 188 に書かれた released の件数を返す。
func (sc *handoffScenario) releasedComments() int {
	return len(sc.fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker))
}

// Test_前の担当_turnの終わりで欄が移っていたらpushを1度だけ頼み表明を読まずに手を離す は、
// turn の終わりで印を付ける道を確かめる。
//
// 目的: turn の終わりに担当continuo を読み直し、他の continuo の値なら、その turn の表明を読まずに push を頼む。
// push を頼んだ turn の終わりでは、表明を読まず、Status を書かずに手を離す。
// 与える情報: 1回目の turn の最中に欄を他の continuo の選択肢へ替える。1回目と2回目の turn は、
// どちらも `CONTINUO-STATUS: review`（読めば In Review へ動く）で終わる。
// 成功条件: 2回目に送った本文が push の頼みであること・3回目は送らないこと・run が印から外れること・
// Status が In Progress のままであること・released が1件だけ書かれること。
func Test_前の担当_turnの終わりで欄が移っていたらpushを1度だけ頼み表明を読まずに手を離す(t *testing.T) {
	sc := newHandoffScenario(t, nil, "review", "review")
	fx := sc.fx
	sc.onPrompt = func(n int) {
		if n == 1 {
			fx.Tracker.SetAssigneeValueByName("PVTI_item188", testOtherOption)
		}
	}

	fx.Orc.Tick(context.Background())

	waitFor(t, 10*time.Second, "run が印から外れる", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 0
	})
	fx.WaitRunsDrained(t, 10*time.Second)
	if got := sc.pushRequests(); got != 1 {
		t.Fatalf("push の頼みを %d 回送った（1回だけのはず）。送った本文: %q", got, sc.sent())
	}
	if got := len(sc.sent()); got != 2 {
		t.Errorf("turn を %d 回送った（2回のはず）", got)
	}
	if got := fx.Tracker.StateOf("PVTI_item188"); got != "In Progress" {
		t.Errorf("担当でない continuo が Status を書いた: %q", got)
	}
	waitFor(t, 15*time.Second, "released が書かれる", func() bool { return sc.releasedComments() >= 1 })
	if got := sc.releasedComments(); got != 1 {
		t.Errorf("released を %d 件書いた（1件のはず）", got)
	}

	// **巡回を回しても、released を書き直さない**（run の無いときの道。released.json に控えてある）。
	fx.Orc.Tick(context.Background())
	fx.Orc.Tick(context.Background())
	fx.WaitRunsDrained(t, 10*time.Second)
	if got := sc.releasedComments(); got != 1 {
		t.Errorf("巡回のたびに released を書き直している: %d 件", got)
	}
	if got := fx.Tracker.StateOf("PVTI_item188"); got != "In Progress" {
		t.Errorf("run の無いときの道が Status を書いた: %q", got)
	}
}

// Test_前の担当_巡回で印を付けたturnの表明は読まない は、巡回で印を付ける道を確かめる。
//
// 目的: 巡回ごとに担当continuo を見て印を付ける。**印を付けたときに走っていた turn の表明は読まない。**
// 与える情報: 1回目の turn の最中に欄を他の continuo の選択肢へ替え、巡回を1回回してから turn を終える。
// 1回目の turn は `CONTINUO-STATUS: blocked`（読めば Blocked へ動く）で終わる。
// 成功条件: Status が In Progress のままであること・push の頼みが1度送られること。
func Test_前の担当_巡回で印を付けたturnの表明は読まない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.AllowLog("担当が移ったので")
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))
	dir := t.TempDir()

	var mu sync.Mutex
	var texts []string
	release := make(chan struct{})
	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
		mu.Lock()
		text, _ := params["text"].(string)
		texts = append(texts, text)
		n := len(texts)
		mu.Unlock()
		signal := "blocked"
		if n > 1 {
			signal = "working"
		}
		promptID := "p" + string(rune('0'+n))
		path := writeTranscript(t, dir, "session-1.jsonl", []any{
			typedUserLine(promptID, text),
			assistantLine("req"+promptID, "止まります。\nCONTINUO-STATUS: "+signal, false),
		})
		go func() {
			if n == 1 {
				<-release
			}
			fx.Orc.OnHook(stopEvent("session-1", path, promptID))
		}()
		return map[string]any{
			"type":  "agent_prompted",
			"agent": map[string]any{"name": params["target"], "agent_status": "idle", "interactive_ready": true},
		}, nil
	})

	fx.Orc.Tick(context.Background())
	waitFor(t, 10*time.Second, "1回目の turn が送られる", func() bool {
		return fx.Herdr.CountMethod(herdr.MethodAgentPrompt) >= 1
	})
	fx.Tracker.SetAssigneeValueByName("PVTI_item188", testOtherOption)
	fx.Orc.Tick(context.Background())
	// **turn の終わりの読み直しを失敗させる。**印を付けたのが巡回であることを確かめるため
	// （読めると turn の終わりの道でも印が付き、巡回の道を外しても緑のままになる。issue #369 実装レビュー4周目）。
	fx.AllowLog("担当continuo の値を読めませんでした")
	fx.Tracker.SetAssigneeReadError(errors.New("担当continuo の欄を読めない"))
	close(release)

	waitFor(t, 10*time.Second, "run が印から外れる", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 0
	})
	fx.WaitRunsDrained(t, 10*time.Second)
	if got := fx.Tracker.StateOf("PVTI_item188"); got != "In Progress" {
		t.Errorf("印を付けた turn の表明を読んで Status を書いた: %q", got)
	}
	mu.Lock()
	defer mu.Unlock()
	pushes := 0
	for _, s := range texts {
		if strings.HasPrefix(s, handoffPushText) {
			pushes++
		}
	}
	if pushes != 1 {
		t.Errorf("push の頼みを %d 回送った（1回のはず）。送った本文: %q", pushes, texts)
	}
}

// Test_前の担当_pushの頼みはmax_dispatch_turnsに数えない は、上限に達した run でも push を頼むことを確かめる。
//
// 目的: push の頼みは `max_dispatch_turns` の判定より前に送り、上限に数えない。上限で failure_state へ落ちると、
// 担当でない continuo が Status を書く。
// 与える情報: `max_dispatch_turns` を 1 にし、1回目の turn の最中に欄を他の continuo の選択肢へ替える。
// 成功条件: 2回目に push の頼みが送られること・Status が In Progress のままであること。
func Test_前の担当_pushの頼みはmax_dispatch_turnsに数えない(t *testing.T) {
	sc := newHandoffScenario(t, func(cfg *config.Config) { cfg.Agent.MaxDispatchTurns = 1 })
	fx := sc.fx
	sc.onPrompt = func(n int) {
		if n == 1 {
			fx.Tracker.SetAssigneeValueByName("PVTI_item188", testOtherOption)
		}
	}

	fx.Orc.Tick(context.Background())
	waitFor(t, 10*time.Second, "run が印から外れる", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 0
	})
	fx.WaitRunsDrained(t, 10*time.Second)
	if got := sc.pushRequests(); got != 1 {
		t.Errorf("上限に達した run で push の頼みを %d 回送った（1回のはず）", got)
	}
	if got := fx.Tracker.StateOf("PVTI_item188"); got != "In Progress" {
		t.Errorf("上限で failure_state へ落とした（担当でない continuo が Status を書いた）: %q", got)
	}
}

// Test_前の担当_期限切れで外されていたらpushを頼まない は、released の付いた hold では頼まないことを確かめる。
//
// 目的: いちばん新しい hold が自分のものでも、そのあとに自分を `from` に持つ released があれば（期限切れで外された）、
// 新しい担当が既に続きを始めているかもしれないので push を頼まない。
// 与える情報: 1回目の turn の最中に、他の continuo が書いた released（from は自分）を足し、欄を他の continuo へ替える。
// 成功条件: 2回目の turn を送らずに run が印から外れること・Status が In Progress のままであること。
func Test_前の担当_期限切れで外されていたらpushを頼まない(t *testing.T) {
	sc := newHandoffScenario(t, nil)
	fx := sc.fx
	sc.onPrompt = func(n int) {
		if n != 1 {
			return
		}
		fx.Tracker.AddCommentBy(issueNode(188), rivalLogin, handoff.FormatReleased(handoff.Released{
			OwnerID: testOtherULID, Owner: testOtherOption, From: testSelfULID,
			Branch: "continuo/octocat/hello-world/188", At: time.Now().Add(time.Second),
		}), time.Now().Add(time.Second))
		fx.Tracker.SetAssigneeValueByName("PVTI_item188", testOtherOption)
	}

	fx.Orc.Tick(context.Background())
	waitFor(t, 10*time.Second, "run が印から外れる", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 0
	})
	fx.WaitRunsDrained(t, 10*time.Second)
	if got := sc.pushRequests(); got != 0 {
		t.Errorf("期限切れで外されたのに push を頼んだ: %d 回", got)
	}
	if got := fx.Tracker.StateOf("PVTI_item188"); got != "In Progress" {
		t.Errorf("担当でない continuo が Status を書いた: %q", got)
	}
}

// Test_前の担当_欄が自分へ戻ったら印を外していつもどおり続ける は、印を外す道を確かめる。
//
// 目的: 欄が自分の選択肢へ戻り、自分の hold が生きていれば印を外し、いつもどおり表明を読む。
// 与える情報: 1回目の turn の最中に欄を他の continuo へ替えて巡回を回し（印が付く）、欄を自分へ戻して
// もう1回巡回を回してから turn を終える。1回目の turn は `CONTINUO-STATUS: review` で終わる。
// 成功条件: push の頼みを送らないこと・表明どおり Status が In Review へ動くこと。
func Test_前の担当_欄が自分へ戻ったら印を外していつもどおり続ける(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.AllowLog("担当が移ったので")
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))
	dir := t.TempDir()

	var mu sync.Mutex
	var texts []string
	release := make(chan struct{})
	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
		mu.Lock()
		text, _ := params["text"].(string)
		texts = append(texts, text)
		n := len(texts)
		mu.Unlock()
		promptID := "p" + string(rune('0'+n))
		path := writeTranscript(t, dir, "session-1.jsonl", []any{
			typedUserLine(promptID, text),
			assistantLine("req"+promptID, "終わりました。\nCONTINUO-STATUS: review", false),
		})
		go func() {
			if n == 1 {
				<-release
			}
			fx.Orc.OnHook(stopEvent("session-1", path, promptID))
		}()
		return map[string]any{
			"type":  "agent_prompted",
			"agent": map[string]any{"name": params["target"], "agent_status": "idle", "interactive_ready": true},
		}, nil
	})

	fx.Orc.Tick(context.Background())
	waitFor(t, 10*time.Second, "1回目の turn が送られる", func() bool {
		return fx.Herdr.CountMethod(herdr.MethodAgentPrompt) >= 1
	})
	fx.Tracker.SetAssigneeValueByName("PVTI_item188", testOtherOption)
	fx.Orc.Tick(context.Background())
	fx.Tracker.SetAssigneeValueByName("PVTI_item188", testSelfOption)
	fx.Orc.Tick(context.Background())
	// **turn の終わりの読み直しを失敗させる。**印を外したのが巡回であることを確かめるため
	// （読めると turn の終わりの道でも印が外れ、巡回の道を外しても緑のままになる。issue #369 実装レビュー4周目）。
	fx.AllowLog("担当continuo の値を読めませんでした")
	fx.Tracker.SetAssigneeReadError(errors.New("担当continuo の欄を読めない"))
	close(release)

	waitFor(t, 10*time.Second, "表明どおり In Review へ動く", func() bool {
		return fx.Tracker.StateOf("PVTI_item188") == "In Review"
	})
	fx.WaitRunsDrained(t, 10*time.Second)
	mu.Lock()
	defer mu.Unlock()
	for _, s := range texts {
		if strings.HasPrefix(s, handoffPushText) {
			t.Errorf("欄が戻ったのに push を頼んだ: %q", texts)
		}
	}
}

// Test_前の担当_pushの頼みの最中に確認の画面で止まってもStatusを書かない は、Status を書く本体の頭で
// 手を離す道へ曲がることを確かめる（`finishRun(failure_state)`）。
//
// 目的: 印の付いた run は、確認の画面で止まったとき（`turnBlocked`）も failure_state を書かず、通知も書かない。
// 与える情報: 1回目の turn の最中に欄を他の continuo へ替え、2回目（push の頼み）を blocked で返す。
// 成功条件: run が印から外れること・Status が In Progress のままであること・引き渡しの通知が無いこと。
func Test_前の担当_pushの頼みの最中に確認の画面で止まってもStatusを書かない(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	fx.AllowLog("担当が移ったので", "確認の画面")
	fx.Tracker.AddIssue(sampleIssue(188, "Ready"))
	dir := t.TempDir()

	var mu sync.Mutex
	n := 0
	fx.Herdr.Handle(herdr.MethodAgentPrompt, func(params map[string]any) (any, *rpcErr) {
		mu.Lock()
		n++
		cur := n
		mu.Unlock()
		text, _ := params["text"].(string)
		if cur == 1 {
			fx.Tracker.SetAssigneeValueByName("PVTI_item188", testOtherOption)
			path := writeTranscript(t, dir, "session-1.jsonl", []any{
				typedUserLine("p1", text),
				assistantLine("req1", "続けます。\nCONTINUO-STATUS: working", false),
			})
			fx.Orc.OnHook(stopEvent("session-1", path, "p1"))
			return map[string]any{
				"type":  "agent_prompted",
				"agent": map[string]any{"name": params["target"], "agent_status": "idle", "interactive_ready": true},
			}, nil
		}
		return map[string]any{
			"type":  "agent_prompted",
			"agent": map[string]any{"name": params["target"], "agent_status": "blocked", "interactive_ready": true},
		}, nil
	})

	fx.Orc.Tick(context.Background())
	waitFor(t, 15*time.Second, "run が印から外れる", func() bool {
		return len(fx.Orc.RunningIdentifiers()) == 0
	})
	fx.WaitRunsDrained(t, 10*time.Second)
	if got := fx.Tracker.StateOf("PVTI_item188"); got != "In Progress" {
		t.Errorf("印の付いた run が Status を書いた: %q", got)
	}
	if got := len(fx.Tracker.HandoffCommentsOf(issueNode(188))); got != 0 {
		t.Errorf("印の付いた run が引き渡しの通知を %d 件書いた", got)
	}
}

// Test_前の担当_runの無いworktreeは手を離してreleasedを1度だけ書く は、run の無いときの道を確かめる。
//
// 目的: run の無い worktree（Blocked で止まっている）の担当continuo が他の continuo の選択肢になったら、
// Status を書かずに released を1度だけ書く。push していない変更があれば worktree を残し、abandon の案内を書く。
// 与える情報: Status が Blocked で、未追跡のファイルが残った worktree と、他の continuo の選択肢の値。
// 成功条件: 巡回を何度回しても released が1件だけであること・本文に `continuo abandon` と issue の URL があること・
// worktree が残ること・Status が Blocked のままであること。
func Test_前の担当_runの無いworktreeは手を離してreleasedを1度だけ書く(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue := sampleIssue(188, "Blocked")
	fx.Tracker.AddIssue(issue)
	wt := prepareWorktree(t, fx, issue, identityOverride{})
	if err := os.WriteFile(filepath.Join(wt.Path, "作りかけ.md"), []byte("途中\n"), 0o600); err != nil {
		t.Fatalf("未追跡のファイルを書けない: %v", err)
	}
	fx.Tracker.SetAssigneeValueByName(issue.ID, testOtherOption)

	tickTimes(fx, 4)
	fx.WaitRunsDrained(t, 10*time.Second)

	released := fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)
	if len(released) != 1 {
		t.Fatalf("released を %d 件書いた（1件のはず）", len(released))
	}
	if !strings.Contains(released[0].Body, "continuo abandon https://github.com/octocat/hello-world/issues/188") {
		t.Errorf("push していない変更が残るのに abandon の案内が無い:\n%s", released[0].Body)
	}
	if !strings.Contains(released[0].Body, `"pushed":"no"`) || !strings.Contains(released[0].Body, `"worktree":"kept"`) {
		t.Errorf("released の JSON に push と worktree の結果が無い:\n%s", released[0].Body)
	}
	if _, err := os.Stat(wt.Path); err != nil {
		t.Errorf("push していない変更が残る worktree を消した: %v", err)
	}
	if got := fx.Tracker.StateOf(issue.ID); got != "Blocked" {
		t.Errorf("担当でない continuo が Status を書いた: %q", got)
	}
}

// Test_前の担当_push済みのworktreeは片付けてreleasedを書く は、片付けの道を確かめる。
//
// 目的: push 済みで手元に変更が無ければ worktree を片付け、released に片付けたことを書く。
// 与える情報: Status が Blocked で、変更の無い worktree と、他の continuo の選択肢の値。
// 成功条件: worktree が消えること・released が1件で `"worktree":"removed"` を持つこと・Status が Blocked のままであること。
func Test_前の担当_push済みのworktreeは片付けてreleasedを書く(t *testing.T) {
	fx := newFixture(t, fixtureOptions{})
	issue := sampleIssue(188, "Blocked")
	fx.Tracker.AddIssue(issue)
	wt := prepareWorktree(t, fx, issue, identityOverride{})
	fx.Tracker.SetAssigneeValueByName(issue.ID, testOtherOption)

	tickTimes(fx, 2)
	fx.WaitRunsDrained(t, 10*time.Second)

	released := fx.Tracker.MarkedHandoffCommentsOf(issueNode(188), config.HandoffReleasedMarker)
	if len(released) != 1 || !strings.Contains(released[0].Body, `"worktree":"removed"`) {
		t.Fatalf("片付けた released が1件ではない: %+v", released)
	}
	if _, err := os.Stat(wt.Path); !os.IsNotExist(err) {
		t.Errorf("worktree が残っている: %v", err)
	}
	if got := fx.Tracker.StateOf(issue.ID); got != "Blocked" {
		t.Errorf("担当でない continuo が Status を書いた: %q", got)
	}
}
