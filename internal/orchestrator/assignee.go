package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/maimuzo/continuo/internal/atomicfile"
	"github.com/maimuzo/continuo/internal/handoff"
	"github.com/maimuzo/continuo/internal/i18n"
	"github.com/maimuzo/continuo/internal/instance"
	"github.com/maimuzo/continuo/internal/tracker"
	"github.com/maimuzo/continuo/internal/workspace"
)

// このファイルは、担当continuo の欄（issue #369。計画の「決めたこと: 担当continuo の欄」
// 「担当の判定と印」）を orchestrator から扱う部品を持つ。
//
// **担当は担当continuo の欄の値で決める。**issue の担当者（assignee）は人間の担当者を表し、
// continuo は読みも書きもしない（受け入れ目標の 4）。
//
// 持つもの:
//
//	自分の ULID と表示名           selfID / selfDisplayName
//	自分の選択肢                   PrepareAssigneeField（起動時）/ maintainOwnOption（巡回ごと）
//	値の控え（own-items.json）     loadOwnItems / noteOwnItems / saveOwnItems
//	巡回ごとの値の写し             refreshAssigneeValues / assigneeValueOf / freshAssigneeValue
//	値の書き込み                   setOwnAssigneeValue / releaseOwnValue / clearExpiredValue
//	印の立場の絞り                 trustedCommentViews
//	生きた hold                    holdStateOf
//	released の書き込み            postReleased

// fallbackSelfULID は、Instance を渡されなかったとき（テスト）の自分の ULID である。
//
// **本番では使われない。**daemon は必ず Instance を渡す。
const fallbackSelfULID = "01JTESTC0NT1NV0000000000AA"

// assigneeValuesChunk は、item の値をまとめて読むときの1回の問い合わせの件数の上限である
// （GraphQL の `nodes(ids:)` の上限 100）。
const assigneeValuesChunk = 100

// branchElsewhereWarnInterval は、その issue の branch が別の worktree に出たままのときの WARN を
// 同じ issue で出し直すまでの間隔である（計画の「同じ PC で…」の「同じ issue で1時間に1度」）。
const branchElsewhereWarnInterval = time.Hour

// directChatEmptyLimit は、direct chat のカードの担当continuo が続けて空だったら `failure_state` へ動かす
// 巡回の回数である（計画の「direct chat で欄が空のとき」の「2回続けて」）。
const directChatEmptyLimit = 2

// assigneeBook は担当continuo の欄について orchestrator が持つ状態である。
//
// **mu で守る。**巡回の goroutine と、着手・手放しの goroutine の両方が触る。
// **錠の順は o.mu → assigneeBook.mu だけにする**（逆に取らない）。
type assigneeBook struct {
	mu sync.Mutex
	// ownOptionID は自分の選択肢（いまの表示名のもの。無ければ自分の ULID のどれか）の ID である。
	ownOptionID string
	// values は、この巡回で読んだ item の値である（item の ID → 値）。
	values map[string]tracker.AssigneeItemValue
	// valuesTick は values を読んだ巡回の番号である。**別の巡回の写しは使わない。**
	valuesTick int
	// pollValues は、この巡回の頭で読んだ値そのままである（item の ID → 値）。
	// **values と違い、あとの読み直しや自分の書き込みでは書き換えない。**
	// 「巡回の頭では自分だったのに、着手の直前に読み直すと自分でない」を見分けるのに使う（dispatch.go）。
	pollValues map[string]tracker.AssigneeItemValue
	// ownItems は、値が自分の選択肢だった item の ID の控えである（own-items.json）。
	ownItems map[string]bool
	// ownItemsLoaded は own-items.json を読み込んだかである。
	ownItemsLoaded bool
	// branchElsewhereWarnedAt は、branch が別の worktree に出たままの WARN を最後に出した時刻である（issue の ID ごと）。
	branchElsewhereWarnedAt map[string]time.Time
	// directChatEmpty は、direct chat のカードの担当continuo が続けて空だった巡回の数である（issue の ID ごと）。
	directChatEmpty map[string]int
	// directChatEmptyTick は、directChatEmpty を最後に数えた巡回の番号である（同じ巡回で2度数えない）。
	directChatEmptyTick map[string]int
	// released は、引き継ぎで released を書いた item の控えである（released.json。issue #369）。
	// **自分の新しい hold を書くまで、同じ item へ released を書き直さない。**
	released map[string]releasedEntry
	// releasedLoaded は released.json を読み込んだかである。
	releasedLoaded bool
	// handingOver は、いま手放している最中の item の集合である（同じ item を2本で手放さない）。
	handingOver map[string]bool
	// prepared は、PrepareAssigneeField が最後まで通ったかである。
	// **daemon は復元より前に呼ぶ。**Run の頭はこれが立っていれば呼び直さない。
	prepared bool
	// holdViews は、値が空の issue で読んだ hold の材料（立場で絞ったコメント）の覚えである
	// （issue のノード ID → 覚え。issue #369 実装レビュー4周目 HIGH）。holdStateCached が使う。
	holdViews map[string]holdViewsEntry
	// restorePending は、自分の値を書き戻せなかった控えの item の集合である（issue #369 実装レビュー4周目）。
	// **自分の選択肢が欄に在っても、次の巡回でこの item だけ書き戻しをやり直す。**
	restorePending map[string]bool
	// directChatNotContinuoWarned は、direct chat のカードの値が continuo の選択肢でないことを WARN に出した
	// item の集合である（item ごとに1回。issue #369 実装レビュー4周目）。
	directChatNotContinuoWarned map[string]bool
}

// holdViewsRecheckInterval は、値が空の issue の hold の材料を、issue の更新時刻が変わらなくても読み直すまでの間隔である
// （issue #369 実装レビュー4周目 HIGH）。
//
// **更新時刻が取れない issue では、この間隔だけで読み直しを決める。**hold の期限（生きているか）は覚えた材料から
// 毎回いまの時刻で数え直すので、この間隔は「更新時刻に表れないコメントの変化（立場の読み直しなど）」を拾う上限である。
const holdViewsRecheckInterval = 10 * time.Minute

// holdViewsEntry は holdViews の1件である。
type holdViewsEntry struct {
	// views は立場で絞ったあとのコメントである（AssessHold へ渡す材料）。
	views []handoff.CommentView
	// readAt は読んだ時刻である（o.now()）。
	readAt time.Time
	// updatedAt は読んだときの issue の更新時刻である（取れなければ nil）。
	updatedAt *time.Time
	// commentCount は読んだときの issue のコメントの件数である。
	commentCount int
}

// selfID はこの continuo の ULID を返す。
//
// 戻り値: Instance の ULID。Instance が無ければ（テスト）fallbackSelfULID。
func (o *Orchestrator) selfID() string {
	if o.inst != nil && o.inst.ULID() != "" {
		return o.inst.ULID()
	}
	return fallbackSelfULID
}

// selfDisplayName はこの continuo の表示名（担当continuo の欄とコメントに書く値）を返す。
//
// 戻り値: `<呼び名>_<ULID>` か ULID。
func (o *Orchestrator) selfDisplayName() string {
	if o.inst != nil && o.inst.ULID() != "" {
		return o.inst.DisplayName()
	}
	return instance.DisplayNameFor("", fallbackSelfULID)
}

// valueOwner は、欄の値が指す continuo を返す。
//
// v: item の値。
// 戻り値の1つ目: 値が入っているか（別の同じ名前の欄の値しか読めなかったときも「入っている」とする）。
// 戻り値の2つ目: 値の選択肢が continuo の選択肢ならその ULID。そうでなければ空文字。
func valueOwner(v tracker.AssigneeItemValue) (bool, string) {
	if v.Empty() {
		return false, ""
	}
	if v.FromOtherField {
		// **別の欄の値しか読めなかった。**誰の値かを言えないので、continuo の選択肢ではないものとして扱う
		// （触らない側へ倒す）。
		return true, ""
	}
	id, ok := tracker.OptionULID(v.OptionName)
	if !ok {
		return true, ""
	}
	return true, id
}

// isOwnValue は、欄の値が自分の選択肢かを返す。
func (o *Orchestrator) isOwnValue(v tracker.AssigneeItemValue) bool {
	set, owner := valueOwner(v)
	return set && owner == o.selfID()
}

// ===== 起動時と巡回ごとの、自分の選択肢 =====

// PrepareAssigneeField は、起動時に担当continuo の欄と自分の選択肢を用意する（計画の「選択肢を書く1関数」
// 「自分の選択肢が消されたとき」「呼び名を変えたとき・同じ ULID の選択肢が複数あるとき」）。
//
// 次の順で進める。
//  1. own-items.json を読む
//  2. 消えた自分の選択肢を立て直す（自分の ULID の選択肢が1つも無ければ足し、控えた item のうち空のものへ書き戻す）。
//     **呼び名の整理より先に行う。**先に整理すると、書き戻すはずの値の行き先を外してしまう
//  3. 自分の選択肢を、いまの表示名の1つにまとめる（ConsolidateOwnAssigneeOptions）
//  4. 全部の item の値を読み、値が自分の選択肢の item を控えに足し、他の continuo の選択肢の item を外す
//
// **欄の作成か選択肢の書き込みを GitHub が断ったら、起動を止める誤りを返す。**画面で欄と選択肢を足す手を添える。
//
// ctx: 呼び出しに適用するコンテキスト。
// 戻り値: 起動を止めるべき誤り。読み取りの失敗も起動を止める（担当を判定できないまま巡回を始めない）。
func (o *Orchestrator) PrepareAssigneeField(ctx context.Context) error {
	o.loadOwnItems()
	if _, err := o.rebuildOwnOption(ctx, true); err != nil {
		return o.assigneeStartupError(err)
	}
	keep := tracker.AssigneeOptionSpec{Name: o.selfDisplayName()}
	cons, err := o.tracker.ConsolidateOwnAssigneeOptions(ctx, o.selfID(), keep)
	if err != nil {
		return o.assigneeStartupError(err)
	}
	if len(cons.Failures) > 0 {
		for _, f := range cons.Failures {
			o.logger.Warn("自分の古い選択肢の値を、いまの表示名の選択肢へ付け替えられませんでした"+
				"（古い選択肢は消さずに残し、次の起動でやり直します）",
				"identifier", f.Identifier, "item_id", f.ItemID, "error", f.Err)
		}
	}
	if len(cons.Removed) > 0 {
		names := make([]string, 0, len(cons.Removed))
		for _, r := range cons.Removed {
			names = append(names, r.Name)
		}
		o.logger.Info("同じ ULID の自分の選択肢を、いまの表示名の1つにまとめました",
			"残した選択肢", cons.Kept.Name, "外した選択肢", strings.Join(names, ", "),
			"付け替えた item の数", len(cons.Reassigned))
	}
	if cons.Kept.ID != "" {
		o.assignees.mu.Lock()
		o.assignees.ownOptionID = cons.Kept.ID
		o.assignees.mu.Unlock()
	}
	if cons.Write != nil {
		o.warnOptionWrite(*cons.Write)
	}

	values, err := o.tracker.FetchAssigneeValues(ctx)
	if err != nil {
		return o.assigneeStartupError(err)
	}
	if len(values.Lookup.DuplicateFieldIDs) > 0 {
		o.logger.Warn("同じ名前の担当continuo の欄が2つ以上あります。作られたのがいちばん古いものを使います。"+
			"もう1つは GitHub の画面から消してください",
			"欄の名前", tracker.AssigneeFieldName, "使わない欄", strings.Join(values.Lookup.DuplicateFieldIDs, ", "))
	}
	o.noteOwnItems(values.Items)
	o.logger.Info("担当continuo の欄と自分の選択肢を確かめました",
		"表示名", o.selfDisplayName(), "値が自分の選択肢の item の数", o.ownItemCount())
	o.assignees.mu.Lock()
	o.assignees.prepared = true
	o.assignees.mu.Unlock()
	return nil
}

// assigneeFieldPrepared は、PrepareAssigneeField が最後まで通ったかを返す。
func (o *Orchestrator) assigneeFieldPrepared() bool {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	return o.assignees.prepared
}

// assigneeStartupError は、起動時の欄の用意の誤りを、起動を止める誤りへ直す。
//
// **書き込みを断られたときは、画面で欄と選択肢を足す手を添える**（計画の「GitHub Enterprise Server で書けないとき」）。
func (o *Orchestrator) assigneeStartupError(err error) error {
	if tracker.IsCategory(err, tracker.CategoryFieldWriteRefused) {
		return i18n.Errorf(i18n.KeyOrchestratorAssigneeFieldWriteRefused,
			tracker.AssigneeFieldName, o.selfDisplayName(), err)
	}
	return i18n.Errorf(i18n.KeyOrchestratorAssigneeFieldPrepareFailed, tracker.AssigneeFieldName, err)
}

// maintainOwnOption は、巡回ごとに自分の選択肢が在るかを確かめ、無ければ足し直して、
// 控えた item のうち空のものへ自分の値を書き戻す（計画の「自分の選択肢が消されたとき」）。
//
// **担当の判定と控えの更新より先に呼ぶ。**別の continuo が古い一覧で書いて自分の選択肢を消すと、
// 自分の担当の item が空になり、他の continuo が入札で取りに来る。
//
// **失敗しても巡回は止めない。**WARN を出し、次の巡回でやり直す。
//
// ctx: 呼び出しに適用するコンテキスト。
func (o *Orchestrator) maintainOwnOption(ctx context.Context) {
	o.loadOwnItems()
	if _, err := o.rebuildOwnOption(ctx, false); err != nil {
		o.logger.Warn("担当continuo の欄の自分の選択肢を確かめられませんでした（次の巡回でやり直します）", "error", err)
	}
}

// rebuildOwnOption は、自分の ULID の選択肢が欄に在るかを確かめ、無ければ足して、控えた item へ書き戻す。
//
// ctx: 呼び出しに適用するコンテキスト。
// startup: 起動時なら true（欄が無いときに作るのは起動時だけ）。
// 戻り値の1つ目: 足し直したなら true。
// 戻り値の2つ目: 読み取りか書き込みの誤り。
func (o *Orchestrator) rebuildOwnOption(ctx context.Context, startup bool) (bool, error) {
	lookup, err := o.tracker.LookupAssigneeField(ctx)
	if err != nil {
		return false, err
	}
	self := o.selfID()
	if lookup.Field != nil {
		if own := lookup.Field.OptionsOf(self); len(own) > 0 {
			o.rememberOwnOption(own)
			// **前の巡回で書き戻せなかった item だけ、やり直す**（issue #369 実装レビュー4周目）。
			// 選択肢を足し直した巡回で値を戻せなかったら、次の巡回では選択肢が在るので、ここで拾わないと
			// 二度と書き戻さない（direct chat なら空が2巡回続いて failure_state、通常は hold の期限で他へ渡る）。
			if pending := o.restorePendingIDs(); len(pending) > 0 {
				o.restoreOwnItems(ctx, pending)
			}
			return false, nil
		}
	}
	if lookup.Field == nil && !startup {
		o.logger.Warn("担当continuo の欄がカンバンにありません（continuo を起動し直すと作ります）",
			"欄の名前", tracker.AssigneeFieldName)
		return false, nil
	}
	write, err := o.tracker.ApplyAssigneeOptions(ctx, tracker.AssigneeOptionChange{
		Add: []tracker.AssigneeOptionSpec{{Name: o.selfDisplayName()}},
	})
	if err != nil {
		return false, err
	}
	o.warnOptionWrite(write)
	if write.Field != nil {
		o.rememberOwnOption(write.Field.OptionsOf(self))
	}
	if !startup || o.ownItemCount() > 0 {
		o.logger.Warn("担当continuo の欄に自分の選択肢が無かったので足し直しました（別の continuo か人間が消したと見られます）",
			"表示名", o.selfDisplayName())
	}
	// **足し直した選択肢の書き込みが値を戻せなかった item のうち、控えのものも、書き戻しのやり直しに積む。**
	for _, f := range write.Failures {
		if o.isOwnItem(f.ItemID) {
			o.markRestorePending([]string{f.ItemID})
		}
	}
	o.restoreOwnItems(ctx, o.ownItemIDs())
	return true, nil
}

// rememberOwnOption は自分の選択肢の ID を覚える。いまの表示名と同じ名前のものを優先する。
func (o *Orchestrator) rememberOwnOption(own []tracker.AssigneeOption) {
	if len(own) == 0 {
		return
	}
	id := own[0].ID
	name := o.selfDisplayName()
	for _, opt := range own {
		if opt.Name == name {
			id = opt.ID
			break
		}
	}
	o.assignees.mu.Lock()
	o.assignees.ownOptionID = id
	o.assignees.mu.Unlock()
}

// warnOptionWrite は、選択肢を書いたときに他の continuo の選択肢を足し直したことを WARN に出す。
func (o *Orchestrator) warnOptionWrite(w tracker.AssigneeOptionWrite) {
	if w.Created {
		o.logger.Info("担当continuo の欄を作りました", "欄の名前", tracker.AssigneeFieldName)
	}
	for _, r := range w.Readded {
		o.logger.Warn("選択肢を書いたら、別の continuo か人間の選択肢が消えていたので足し直しました", "選択肢", r.Name)
	}
	for _, f := range w.Failures {
		o.logger.Warn("足し直した選択肢へ item の値を戻せませんでした", "identifier", f.Identifier, "item_id", f.ItemID, "error", f.Err)
	}
	if len(w.DuplicateFieldIDs) > 0 {
		o.logger.Warn("同じ名前の担当continuo の欄が2つ以上あります。もう1つは GitHub の画面から消してください",
			"使わない欄", strings.Join(w.DuplicateFieldIDs, ", "))
	}
}

// restoreOwnItems は、控えた item のうち、いまの値が空のものへ自分の値を書き戻す。
//
// **空の item だけに書く。**読んでから書くまでに人間や他の continuo が選んだ値を上書きしない。
// 限界は計画の「自分の選択肢が消されたとき」にある（人間が空にした item へも書き戻しうる。FAQ が受ける）。
//
// **書き戻せなかった item（値を読めない・hold を読めない・書き込みが断られた）は、やり直しの控え
// （restorePending）に積む**（issue #369 実装レビュー4周目）。次の巡回の rebuildOwnOption が、自分の選択肢が
// 欄に在ってもその item だけやり直す。書き戻せた・書き戻さないと決めた・控えから外れた item は控えから下ろす。
//
// ids: 見る item の ID（控えの全部か、やり直しの控え）。
func (o *Orchestrator) restoreOwnItems(ctx context.Context, ids []string) {
	ids = o.filterOwnItems(ids)
	if len(ids) == 0 {
		return
	}
	optionID := o.ownOptionID()
	if optionID == "" {
		o.markRestorePending(ids)
		return
	}
	values, err := o.fetchValuesChunked(ctx, ids)
	if err != nil {
		o.logger.Warn("自分の担当だった item の値を読めないので、書き戻しは次の巡回でやり直します", "error", err)
		o.markRestorePending(ids)
		return
	}
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		seen[v.ItemID] = true
	}
	for _, id := range ids {
		if !seen[id] {
			// **もう見えない item。**書き戻す先が無いので、やり直しには積まない。
			o.clearRestorePending(id)
		}
	}
	for _, v := range values {
		if !v.Empty() {
			o.clearRestorePending(v.ItemID)
			continue
		}
		// **自分の担当が外れた item には書き戻さない**（issue #369。impl-brief の own-items の決まりと、実装レビュー2周目）。
		// いちばん新しい hold が他の continuo のもの（期限切れで外したあと入札し直した・別の continuo が取った）か、
		// 自分の hold に released が付いていれば、控えから外す。hold が1件も無いときだけ従来どおり書き戻す。
		// 読めなければ書き戻さず、次の巡回で見直す（外されたのに書き戻すと、担当を奪い返すことになる）。
		if restore, known := o.mayRestoreOwnItem(ctx, v); !known {
			o.markRestorePending([]string{v.ItemID})
			continue
		} else if !restore {
			o.clearRestorePending(v.ItemID)
			o.forgetOwnItem(v.ItemID)
			o.logger.Info("いちばん新しい hold が自分のものでないか、自分の hold のあとに released が書かれているので、"+
				"この item へは書き戻さず控えから外します",
				"identifier", v.Identifier)
			continue
		}
		if err := o.tracker.SetAssigneeValue(ctx, v.ItemID, optionID); err != nil {
			o.logger.Warn("自分の担当だった item へ自分の値を書き戻せませんでした（次の巡回でやり直します）",
				"identifier", v.Identifier, "error", err)
			o.markRestorePending([]string{v.ItemID})
			continue
		}
		o.clearRestorePending(v.ItemID)
		o.logger.Info("選択肢が消えて空になった item へ、自分の値を書き戻しました", "identifier", v.Identifier)
	}
}

// markRestorePending は、書き戻しをやり直す item を控える（restoreOwnItems）。
func (o *Orchestrator) markRestorePending(ids []string) {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	if o.assignees.restorePending == nil {
		o.assignees.restorePending = map[string]bool{}
	}
	for _, id := range ids {
		if id != "" {
			o.assignees.restorePending[id] = true
		}
	}
}

// clearRestorePending は、書き戻しのやり直しの控えからその item を下ろす。
func (o *Orchestrator) clearRestorePending(itemID string) {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	delete(o.assignees.restorePending, itemID)
}

// restorePendingIDs は、書き戻しをやり直す item の ID を名前順に返す（控え（own-items.json）から外れたものは落とす）。
func (o *Orchestrator) restorePendingIDs() []string {
	o.assignees.mu.Lock()
	ids := make([]string, 0, len(o.assignees.restorePending))
	for id := range o.assignees.restorePending {
		ids = append(ids, id)
	}
	o.assignees.mu.Unlock()
	sort.Strings(ids)
	return o.filterOwnItems(ids)
}

// filterOwnItems は、ids のうち控え（own-items.json）に載っているものだけを返す。
// **載っていないものは、やり直しの控えからも下ろす**（自分で手放した・他の continuo の値になった item へ書き戻さない）。
func (o *Orchestrator) filterOwnItems(ids []string) []string {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if o.assignees.ownItems[id] {
			out = append(out, id)
			continue
		}
		delete(o.assignees.restorePending, id)
	}
	return out
}

// mayRestoreOwnItem は、値が空になった控えの item へ自分の値を書き戻してよいかを hold から読む（restoreOwnItems から呼ぶ）。
//
//	hold が1件も無い                                         書き戻す（従来どおり）
//	いちばん新しい hold が自分のもので、その後に released が無い  書き戻す（選択肢が消えて空になっただけ）
//	いちばん新しい hold が他の continuo のもの                  書き戻さない（担当を奪う）
//	自分の hold のあとに released がある                       書き戻さない（期限切れで外された・自分で手放した）
//
// 戻り値の1つ目: 書き戻してよいなら true。
// 戻り値の2つ目: 読めたなら true（draft issue・コメントや立場を読めないときは偽）。
func (o *Orchestrator) mayRestoreOwnItem(ctx context.Context, v tracker.AssigneeItemValue) (bool, bool) {
	if v.IssueNodeID == "" {
		return false, false
	}
	owner, repo, ok := splitOwnerRepo(strings.SplitN(v.Identifier, "#", 2)[0])
	if !ok {
		return false, false
	}
	issue := tracker.Issue{
		ID:         v.ItemID,
		Identifier: v.Identifier,
		Owner:      owner,
		Repo:       repo,
		NativeRef:  map[string]any{"issue_node_id": v.IssueNodeID},
	}
	hold, known := o.holdStateOf(ctx, issue)
	if !known {
		return false, false
	}
	return !hold.Found || hold.LatestOwnedBy(o.selfID()), true
}

// ownOptionID は自分の選択肢の ID を返す（まだ分からなければ空文字）。
func (o *Orchestrator) ownOptionID() string {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	return o.assignees.ownOptionID
}

// ensureOwnOptionID は自分の選択肢の ID を返す。まだ分からなければ欄を引いて確かめる（選択肢が無ければ足す）。
//
// **欄は作らない**（issue #369 実装レビュー4周目）。走っている途中に呼ばれるので、起動時でない呼び方
// （rebuildOwnOption の startup が偽）にする。欄を作るのは起動時の PrepareAssigneeField だけである。
// 欄が無ければ選択肢の ID は分からないまま、KeyOrchestratorAssigneeOwnOptionMissing の誤りを返す。
func (o *Orchestrator) ensureOwnOptionID(ctx context.Context) (string, error) {
	if id := o.ownOptionID(); id != "" {
		return id, nil
	}
	if _, err := o.rebuildOwnOption(ctx, false); err != nil {
		return "", err
	}
	id := o.ownOptionID()
	if id == "" {
		return "", i18n.Errorf(i18n.KeyOrchestratorAssigneeOwnOptionMissing)
	}
	return id, nil
}

// ===== own-items.json =====

// ownItemsFile は own-items.json の形である。
type ownItemsFile struct {
	// Items は値が自分の選択肢だった item の ID である（名前順）。
	Items []string `json:"items"`
}

// ownItemsPath は own-items.json の絶対パスを返す。置き場所が分からなければ空文字（控えを持つだけで書かない）。
func (o *Orchestrator) ownItemsPath() string {
	if o.inst != nil {
		return o.inst.Paths().OwnItemsPath()
	}
	if o.stateDir != "" {
		return filepath.Join(o.stateDir, instance.OwnItemsFileName)
	}
	return ""
}

// loadOwnItems は own-items.json を1度だけ読む。読めなければ空の控えから始める（WARN を出す）。
func (o *Orchestrator) loadOwnItems() {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	if o.assignees.ownItemsLoaded {
		return
	}
	o.assignees.ownItemsLoaded = true
	if o.assignees.ownItems == nil {
		o.assignees.ownItems = map[string]bool{}
	}
	path := o.ownItemsPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			o.logger.Warn("own-items.json を読めないので、空の控えから始めます", "path", path, "error", err)
		}
		return
	}
	var f ownItemsFile
	if err := json.Unmarshal(data, &f); err != nil {
		o.logger.Warn("own-items.json を解釈できないので、空の控えから始めます", "path", path, "error", err)
		return
	}
	for _, id := range f.Items {
		if strings.TrimSpace(id) != "" {
			o.assignees.ownItems[id] = true
		}
	}
}

// saveOwnItemsLocked は控えを own-items.json へ書く。**呼ぶ側が assignees.mu を持っていること。**
//
// **一時ファイルへ書いてから差し替える**（CLAUDE.md の「ファイルの書き換え」。atomicfile）。
func (o *Orchestrator) saveOwnItemsLocked() {
	path := o.ownItemsPath()
	if path == "" {
		return
	}
	ids := make([]string, 0, len(o.assignees.ownItems))
	for id := range o.assignees.ownItems {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	data, err := json.MarshalIndent(ownItemsFile{Items: ids}, "", "  ")
	if err != nil {
		return
	}
	if err := atomicfile.Write(path, append(data, '\n'), 0o600); err != nil {
		o.logger.Warn("own-items.json を書けませんでした", "path", path, "error", err)
	}
}

// noteOwnItems は、読んだ item の値で控えを直す（計画の「own-items.json」）。
//
//	値が自分の選択肢        … 控えに足す
//	値が他の continuo の選択肢 … 控えから外す
//	値が空・continuo の選択肢でない … 何もしない（選択肢が消えて空になったのか人間が空にしたのかを見分けられず、外すと書き戻す先を失う）
func (o *Orchestrator) noteOwnItems(values []tracker.AssigneeItemValue) {
	self := o.selfID()
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	if o.assignees.ownItems == nil {
		o.assignees.ownItems = map[string]bool{}
	}
	changed := false
	for _, v := range values {
		set, owner := valueOwner(v)
		if !set || owner == "" || v.ItemID == "" {
			continue
		}
		if owner == self {
			if !o.assignees.ownItems[v.ItemID] {
				o.assignees.ownItems[v.ItemID] = true
				changed = true
			}
			continue
		}
		if o.assignees.ownItems[v.ItemID] {
			delete(o.assignees.ownItems, v.ItemID)
			changed = true
		}
	}
	if changed {
		o.saveOwnItemsLocked()
	}
}

// forgetOwnItem は、その item を控えから外す（自分で欄を空にしたとき・released を書いたとき・片付けたとき）。
//
// itemID: project item の ID。
func (o *Orchestrator) forgetOwnItem(itemID string) {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	if !o.assignees.ownItems[itemID] {
		return
	}
	delete(o.assignees.ownItems, itemID)
	o.saveOwnItemsLocked()
}

// rememberOwnItem は、その item を控えに足す（自分の値を書いたとき）。
func (o *Orchestrator) rememberOwnItem(itemID string) {
	if itemID == "" {
		return
	}
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	if o.assignees.ownItems == nil {
		o.assignees.ownItems = map[string]bool{}
	}
	if o.assignees.ownItems[itemID] {
		return
	}
	o.assignees.ownItems[itemID] = true
	o.saveOwnItemsLocked()
}

// ownItemIDs は控えの item の ID を名前順に返す。
func (o *Orchestrator) ownItemIDs() []string {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	ids := make([]string, 0, len(o.assignees.ownItems))
	for id := range o.assignees.ownItems {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// ownItemCount は控えの件数を返す。
func (o *Orchestrator) ownItemCount() int {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	return len(o.assignees.ownItems)
}

// ===== 巡回ごとの値の写し =====

// refreshAssigneeValues は、この巡回で使う item の値をまとめて読む（候補と走っている run の item）。
//
// **1回の巡回で1回（100件ごとに1本）だけ読む。**候補ごとに読むと、巡回のリクエストが候補の数だけ増える。
// 読めた値で控え（own-items.json）も直す。**読めなければ写しを空にする**（古い写しで判定しない）。
//
// ctx: 呼び出しに適用するコンテキスト。
// tick: この巡回の番号。
// itemIDs: 読む item の ID。
func (o *Orchestrator) refreshAssigneeValues(ctx context.Context, tick int, itemIDs []string) {
	values, err := o.fetchValuesChunked(ctx, uniqueStrings(itemIDs))
	o.assignees.mu.Lock()
	o.assignees.valuesTick = tick
	o.assignees.values = map[string]tracker.AssigneeItemValue{}
	o.assignees.pollValues = map[string]tracker.AssigneeItemValue{}
	if err == nil {
		for _, v := range values {
			o.assignees.values[v.ItemID] = v
			o.assignees.pollValues[v.ItemID] = v
		}
	}
	o.assignees.mu.Unlock()
	if err != nil {
		o.logger.Warn("担当continuo の値を読めませんでした（この巡回では、値を要る判定を issue ごとに読み直します）", "error", err)
		return
	}
	o.noteOwnItems(values)
}

// fetchValuesChunked は item の値を 100件ずつ読む。
func (o *Orchestrator) fetchValuesChunked(ctx context.Context, ids []string) ([]tracker.AssigneeItemValue, error) {
	var out []tracker.AssigneeItemValue
	for start := 0; start < len(ids); start += assigneeValuesChunk {
		end := start + assigneeValuesChunk
		if end > len(ids) {
			end = len(ids)
		}
		vals, err := o.tracker.FetchAssigneeValuesByItemIDs(ctx, ids[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, vals...)
	}
	return out, nil
}

// assigneeValueOf は、その item の担当continuo の値を返す。この巡回の写しにあればそれを、無ければ読む。
//
// ctx: 呼び出しに適用するコンテキスト。
// itemID: project item の ID。
// 戻り値の1つ目: 値（空のこともある）。
// 戻り値の2つ目: 読めたなら true。**偽なら「空」ではなく「分からない」である。**
func (o *Orchestrator) assigneeValueOf(ctx context.Context, itemID string) (tracker.AssigneeItemValue, bool) {
	o.mu.Lock()
	tick := o.tickCount
	o.mu.Unlock()
	o.assignees.mu.Lock()
	if o.assignees.valuesTick == tick && o.assignees.values != nil {
		if v, ok := o.assignees.values[itemID]; ok {
			o.assignees.mu.Unlock()
			return v, true
		}
	}
	o.assignees.mu.Unlock()
	return o.freshAssigneeValue(ctx, itemID)
}

// freshAssigneeValue は、その item の担当continuo の値をいま読み直す（写しを使わない）。
//
// **消す直前・書く直前の読み直しに使う。**
//
// ctx: 呼び出しに適用するコンテキスト。
// itemID: project item の ID。
// 戻り値の1つ目: 値。item が見つからなければ空の値。
// 戻り値の2つ目: 読めたなら true。
func (o *Orchestrator) freshAssigneeValue(ctx context.Context, itemID string) (tracker.AssigneeItemValue, bool) {
	if itemID == "" {
		return tracker.AssigneeItemValue{}, false
	}
	vals, err := o.tracker.FetchAssigneeValuesByItemIDs(ctx, []string{itemID})
	if err != nil {
		o.logger.Warn("担当continuo の値を読めませんでした", "item_id", itemID, "error", err)
		return tracker.AssigneeItemValue{}, false
	}
	for _, v := range vals {
		if v.ItemID == itemID {
			o.assignees.mu.Lock()
			if o.assignees.values != nil {
				o.assignees.values[itemID] = v
			}
			o.assignees.mu.Unlock()
			return v, true
		}
	}
	// **見つからない item は「もう見えない」。**値は空として返す（読めてはいる）。
	return tracker.AssigneeItemValue{ItemID: itemID}, true
}

// describeValue はログに出す値の名前を返す（空なら「空」）。
func describeValue(v tracker.AssigneeItemValue) string {
	switch {
	case v.FromOtherField:
		return "（別の同じ名前の欄の値）"
	case v.Empty():
		return "（空）"
	default:
		return v.OptionName
	}
}

// ===== 値の書き込み =====

// setOwnAssigneeValue は、その issue の担当continuo の値を自分の選択肢にする（入札に勝ったとき）。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// 戻り値: 書けなかった理由。
func (o *Orchestrator) setOwnAssigneeValue(ctx context.Context, issue tracker.Issue) error {
	optionID, err := o.ensureOwnOptionID(ctx)
	if err != nil {
		return err
	}
	if err := o.tracker.SetAssigneeValue(ctx, issue.ID, optionID); err != nil {
		return err
	}
	// **書いた値を巡回の写しへも入れる。**入れないと、同じ巡回のうちに turn の終わりが来たとき、
	// 写しの「空」で担当を判定してしまう。
	o.noteWrittenValue(issue, optionID, o.selfDisplayName())
	o.rememberOwnItem(issue.ID)
	return nil
}

// noteWrittenValue は、自分が書いた担当continuo の値をこの巡回の写し（values）へ入れる。
//
// **pollValues には入れない。**あちらは巡回の頭で読んだ値そのままでなければならない。
//
// issue: 書いた issue。
// optionID: 書いた選択肢の ID。空文字なら値を空にしたことを表す。
// optionName: 書いた選択肢の名前。
func (o *Orchestrator) noteWrittenValue(issue tracker.Issue, optionID, optionName string) {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	if o.assignees.values == nil {
		return
	}
	v := tracker.AssigneeItemValue{ItemID: issue.ID, IssueNodeID: issueNodeID(issue), Identifier: issue.Identifier}
	if optionID != "" {
		v.OptionID = optionID
		v.OptionName = optionName
	}
	o.assignees.values[issue.ID] = v
}

// releaseOwnValue は、自分の担当を手放す（計画の「着手の取りやめ・1週間の手放し」）。
//
// **欄を読み直し、値が自分の選択肢のときだけ欄を空にする。**値が自分の選択肢でなければ欄に触らない。
// **どちらでも released（`owner_id` と `from` に自分の ULID）を書く。**自分の hold を手放したことの知らせであり、
// 入札の回もそこで区切られる（設計 3-77e）。
//
// **欄を読めない・空にできないときは、何も書かずに偽を返す**（いまの「担当continuo を空にできなければ何もしない」と同じ）。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// failurePrefix: 手放せなかったときの警告の頭に付ける語。
// reason: released へ書く理由（`handoff.ReleaseReason…`）。
// 戻り値: 手放せたら true。
func (o *Orchestrator) releaseOwnValue(ctx context.Context, issue tracker.Issue, failurePrefix, reason string) bool {
	nodeID := issueNodeID(issue)
	if nodeID == "" {
		o.logger.Warn(failurePrefix+"、この issue には担当continuo を書けません（draft issue です）",
			"identifier", issue.Identifier)
		return false
	}
	current, ok := o.freshAssigneeValue(ctx, issue.ID)
	if !ok {
		o.logger.Warn(failurePrefix+"、担当continuo の値を読めないので手放しません（次の巡回でやり直します）",
			"identifier", issue.Identifier)
		return false
	}
	if o.isOwnValue(current) {
		if err := o.tracker.ClearAssigneeValue(ctx, issue.ID); err != nil {
			o.logger.Warn(failurePrefix+"、担当continuo の値を空にできません（担当は自分のまま残ります）",
				"identifier", issue.Identifier, "error", err)
			return false
		}
		o.noteWrittenValue(issue, "", "")
	} else {
		o.logger.Info("担当continuo の値が自分の選択肢ではないので、欄には触らずに released だけを書きます",
			"identifier", issue.Identifier, "いまの値", describeValue(current))
	}
	o.forgetOwnItem(issue.ID)
	branch := o.branchNameFor(issue)
	if err := o.postReleased(ctx, nodeID, o.selfID(), branch, reason); err != nil {
		// **担当は既に外れている。**ここで偽を返して呼び出し側を止めてはならない（issue #173）。
		// **ただし書き直し待ちに控える。**released が無いと自分の生きた hold が残り、自分は「空の値＋自分の hold」で
		// 再着手し、他の continuo は idle_timeout のあいだ待たされる。控えのあいだは着手せず、巡回ごとに書き直す。
		o.logger.Warn("担当を手放したことを issue へ書けませんでした"+
			"（書けるまで、この issue には着手せず、巡回ごとに書き直します。"+
			"次に拾う continuo は remote から作り直します。push していない commit は、この機械の worktree にだけ残ります）",
			"identifier", issue.Identifier, "error", err)
		o.notePendingReleased(issue, nodeID, branch, reason)
		return true
	}
	// **書いたことを控える**（issue #369 実装レビュー2周目）。控えないと、次の巡回で run の無い worktree の道が
	// 「自分の hold に released が付いた」を「取られた」と読み、2通目の released を書いて worktree を片付けうる。
	// **種類は released（worktree に触っていない）。**あとで値が他の continuo の選択肢になったら、
	// handOverWorktree が手を離す（issue #369 実装レビュー3周目 HIGH）。
	o.noteReleasedWritten(issue.ID, "", releasedKindReleased)
	return true
}

// postReleased は released のコメントを1件書く（計画の「入札・hold・released」）。
//
// **P3b（前の担当の「run の無いとき」の道）もこれを呼ぶ。**
//
// ctx: 呼び出しに適用するコンテキスト。
// nodeID: 下敷きの GitHub issue のノード ID。
// from: 外された側の continuo の ULID（自分から手放すなら自分の ULID）。
// branch: その担当が使っていた branch の名前。
// reason: 理由（`handoff.ReleaseReason…`。他の continuo を外すときは空）。
// 戻り値: 書けなかった理由。
func (o *Orchestrator) postReleased(ctx context.Context, nodeID, from, branch, reason string) error {
	body := handoff.FormatReleased(handoff.Released{
		OwnerID: o.selfID(),
		Owner:   o.selfDisplayName(),
		From:    from,
		Branch:  branch,
		At:      o.now(),
		Reason:  reason,
	})
	return o.postOwnMarkedComment(ctx, nodeID, body)
}

// ===== 印の立場の絞りと、生きた hold =====

// errAssociationUnreadable は、印を書いた人の立場を読めなかったことを表す。
var errAssociationUnreadable = i18n.Sentinel(i18n.KeyOrchestratorAssociationUnreadable)

// trustedCommentViews は、コメントを判定に渡す形へ写し、立場で絞る（計画の「投稿者の立場」）。
//
// **自分のログイン名以外が書いた入札・hold・released・進捗報告は、REST で立場を確かめ、
// OWNER・MEMBER・COLLABORATOR のものだけを残す。**同じログイン名のものは確かめずに残す。
// **1件でも立場を読めなければ errAssociationUnreadable を返す。**呼ぶ側は、その回はその issue で
// 入札・着手・欄を空にすること・「いちばん新しい hold が自分のものか」の判定をしない（安全な側へ倒す）。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: コメントの issue（リポジトリの持ち主と名前を使う）。
// comments: issue のコメントの全件。
// 戻り値の1つ目: 判定に渡すコメント（立場で落としたものを除く）。
// 戻り値の2つ目: 立場を読めなかったときの誤り。
func (o *Orchestrator) trustedCommentViews(ctx context.Context, issue tracker.Issue, comments []tracker.Comment) ([]handoff.CommentView, error) {
	views := toCommentViews(comments)
	selfLogin := ""
	if viewer, ok := o.viewerIdentity(ctx); ok {
		selfLogin = viewer.Login
	}
	out := make([]handoff.CommentView, 0, len(views))
	for _, v := range views {
		if !handoff.NeedsTrustCheck(v, selfLogin) {
			out = append(out, v)
			continue
		}
		assoc, err := o.tracker.CommentAuthorAssociation(ctx, issue.Owner, issue.Repo, v.URL)
		if err != nil {
			o.logger.Warn("印を書いた人の立場を読めないので、この巡回ではこの issue の担当を判定しません",
				"identifier", issue.Identifier, "コメント", v.URL, "error", err)
			return nil, errAssociationUnreadable
		}
		if !tracker.IsTrustedAssociation(assoc) {
			o.logger.Debug("立場が OWNER・MEMBER・COLLABORATOR でない人の印を数えません",
				"identifier", issue.Identifier, "コメント", v.URL, "立場", assoc)
			continue
		}
		out = append(out, v)
	}
	return out, nil
}

// holdStateOf は、その issue のいちばん新しい hold の状態を読む（計画の「生きた hold」）。
//
// **P3b（引き継ぎの印・push を頼むか・run の無いときの道）が呼ぶ。**
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue。
// 戻り値の1つ目: いちばん新しい hold の状態。
// 戻り値の2つ目: 判定できたなら true（コメントを読めない・立場を読めないときは false。その回は判定しない）。
func (o *Orchestrator) holdStateOf(ctx context.Context, issue tracker.Issue) (handoff.HoldState, bool) {
	views, known := o.trustedHoldViews(ctx, issue)
	if !known {
		return handoff.HoldState{}, false
	}
	return handoff.AssessHold(views, o.now(), o.handoffIdleTimeout()), true
}

// trustedHoldViews は、その issue のコメントを全件読み、立場で絞ったものを返す（holdStateOf と holdStateCached の材料）。
//
// 戻り値の2つ目: 読めたなら true（draft issue・コメントや立場を読めないときは偽）。
func (o *Orchestrator) trustedHoldViews(ctx context.Context, issue tracker.Issue) ([]handoff.CommentView, bool) {
	nodeID := issueNodeID(issue)
	if nodeID == "" {
		return nil, false
	}
	comments, _, err := o.tracker.FetchAllComments(ctx, nodeID, o.cfg.Tracker.Provider.Comments)
	if err != nil {
		o.logger.Warn("hold を確かめるためにコメントを読めませんでした", "identifier", issue.Identifier, "error", err)
		return nil, false
	}
	views, err := o.trustedCommentViews(ctx, issue, comments)
	if err != nil {
		return nil, false
	}
	return views, true
}

// holdStateCached は、holdStateOf と同じ判定を、**値が空の issue を巡回ごとに見る道のために覚えを使って**返す
// （issue #369 実装レビュー4周目 HIGH。設計 3-31・3-77a の「巡回ごとにコメントを全件読まない」）。
//
// **覚えを使う条件。**同じ issue の覚えがあり、issue の更新時刻とコメントの件数が覚えたときと同じで
// （GitHub はコメントが付くと issue の更新時刻を進める）、覚えてから holdViewsRecheckInterval を過ぎていないこと。
// 更新時刻が取れない issue では、件数と時間だけで決める。**hold が生きているか（期限）は、覚えた材料から
// いまの時刻で数え直す**ので、時間が経って期限が切れたことは覚えを使っても見える。
//
// **使うのは、値が空の issue を巡回ごとに見る3つの道だけである**（run の印を付ける observeAssignee・
// run の無い worktree の handOverIdleWorktree・片付けられない worktree の mayMoveForAssignees）。
// 消す・書く・push を頼む直前の判定（verifyHandoff・mayReleaseOwnWork・decideHandoffPush など）は、
// いまどおり holdStateOf で読み直す。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 対象の issue（巡回で取り直したもの。UpdatedAt と CommentCount を使う）。
// 戻り値は holdStateOf と同じ。
func (o *Orchestrator) holdStateCached(ctx context.Context, issue tracker.Issue) (handoff.HoldState, bool) {
	nodeID := issueNodeID(issue)
	if nodeID == "" {
		return handoff.HoldState{}, false
	}
	now := o.now()
	o.assignees.mu.Lock()
	e, ok := o.assignees.holdViews[nodeID]
	o.assignees.mu.Unlock()
	if ok && e.fresh(issue, now) {
		return handoff.AssessHold(e.views, now, o.handoffIdleTimeout()), true
	}
	views, known := o.trustedHoldViews(ctx, issue)
	if !known {
		o.forgetHoldViews(nodeID)
		return handoff.HoldState{}, false
	}
	o.assignees.mu.Lock()
	if o.assignees.holdViews == nil {
		o.assignees.holdViews = map[string]holdViewsEntry{}
	}
	o.assignees.holdViews[nodeID] = holdViewsEntry{
		views: views, readAt: now, updatedAt: issue.UpdatedAt, commentCount: issue.CommentCount,
	}
	o.assignees.mu.Unlock()
	return handoff.AssessHold(views, now, o.handoffIdleTimeout()), true
}

// fresh は、覚えをいまの issue に使ってよいかを返す（holdStateCached の「覚えを使う条件」）。
func (e holdViewsEntry) fresh(issue tracker.Issue, now time.Time) bool {
	if now.Sub(e.readAt) >= holdViewsRecheckInterval || now.Before(e.readAt) {
		return false
	}
	if issue.CommentCount != e.commentCount {
		return false
	}
	switch {
	case issue.UpdatedAt == nil && e.updatedAt == nil:
		return true
	case issue.UpdatedAt == nil || e.updatedAt == nil:
		return false
	}
	return issue.UpdatedAt.Equal(*e.updatedAt)
}

// forgetHoldViews は、その issue の hold の材料の覚えを捨てる。
//
// **捨てる場面。**値が空でなくなったとき（3つの道の呼び出し側）と、この continuo が印のコメントを書いたとき
// （postOwnMarkedComment。書いた直後の巡回で、書く前に取った更新時刻のまま覚えを使わない）。
func (o *Orchestrator) forgetHoldViews(nodeID string) {
	if nodeID == "" {
		return
	}
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	delete(o.assignees.holdViews, nodeID)
}

// ===== 同じ PC で branch が別の worktree に出たまま =====

// branchCheckedOutElsewhere は、その issue の branch が、自分の ULID の下のその issue のパス以外の
// worktree に出ていないかを見る（計画の「同じ PC で、その issue の branch が前の担当の worktree に出たままのとき」）。
//
// **入札・hold・Status を書く前に呼ぶ。**出ていれば、その巡回では見送る（失敗に数えない）。
// WARN は同じ issue で1時間に1度だけ出す。
//
// ctx: 呼び出しに適用するコンテキスト。
// issue: 着手しようとしている issue。
// 戻り値: 出ている（か確かめられない）ので見送るなら true。
func (o *Orchestrator) branchCheckedOutElsewhere(ctx context.Context, issue tracker.Issue) bool {
	if o.ws == nil || issue.Owner == "" || issue.Repo == "" {
		return false
	}
	found, err := o.ws.BranchCheckedOutElsewhere(ctx, toIssueRef(issue))
	if err != nil {
		if errors.Is(err, workspace.ErrCloneNotFound) {
			// **clone がまだ無い。**どの worktree にも出ていない（着手の段で clone を作る）。
			return false
		}
		if o.noteBranchElsewhereWarn(issue.ID) {
			o.logger.Warn("その issue の branch が別の worktree に出ていないかを確かめられないので、この巡回では着手しません"+
				"（この行は同じ issue で1時間に1度だけ出します）",
				"identifier", issue.Identifier, "error", err)
		}
		return true
	}
	if len(found) == 0 {
		return false
	}
	if o.noteBranchElsewhereWarn(issue.ID) {
		for _, c := range found {
			o.logger.Warn("その issue の branch が別の worktree に出たままなので、この巡回では着手しません"+
				"（この行は同じ issue で1時間に1度だけ出します）",
				"identifier", issue.Identifier, "worktree", c.Path, "branch", c.Branch,
				"片付け方", c.Guidance(issueURL(issue)))
		}
	}
	return true
}

// noteBranchElsewhereWarn は、その issue の WARN を出してよいかを返し、出すなら時刻を控える。
func (o *Orchestrator) noteBranchElsewhereWarn(issueID string) bool {
	now := o.now()
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	if o.assignees.branchElsewhereWarnedAt == nil {
		o.assignees.branchElsewhereWarnedAt = map[string]time.Time{}
	}
	if last, ok := o.assignees.branchElsewhereWarnedAt[issueID]; ok && now.Sub(last) < branchElsewhereWarnInterval {
		return false
	}
	o.assignees.branchElsewhereWarnedAt[issueID] = now
	return true
}

// ===== direct chat で欄が空のとき =====

// noteDirectChatEmpty は、direct chat のカードの担当continuo が空だったことを数え、続けて
// directChatEmptyLimit 回に達したかを返す（計画の「direct chat で欄が空のとき」）。
//
// **同じ巡回で2度数えない。**用意の門と巡回の段の両方から呼ばれうる。
//
// **続けて数える。**前に空を数えた巡回が1つ前の巡回でなければ（そのあいだに値を読めなかった・カードが
// direct chat の外にいた・判定しなかった巡回がある）、1から数え直す（issue #369 実装レビュー2周目）。
// 数え直さないと、離れた2回の空で failure_state へ落とす。
//
// issueID: project item の ID。
// 戻り値: 続けて上限に達したら true。
func (o *Orchestrator) noteDirectChatEmpty(issueID string) bool {
	o.mu.Lock()
	tick := o.tickCount
	o.mu.Unlock()
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	if o.assignees.directChatEmpty == nil {
		o.assignees.directChatEmpty = map[string]int{}
		o.assignees.directChatEmptyTick = map[string]int{}
	}
	last, ok := o.assignees.directChatEmptyTick[issueID]
	switch {
	case ok && last == tick:
		// 同じ巡回で既に数えた。
	case ok && last == tick-1:
		o.assignees.directChatEmpty[issueID]++
		o.assignees.directChatEmptyTick[issueID] = tick
	default:
		o.assignees.directChatEmpty[issueID] = 1
		o.assignees.directChatEmptyTick[issueID] = tick
	}
	return o.assignees.directChatEmpty[issueID] >= directChatEmptyLimit
}

// clearDirectChatEmpty は、direct chat のカードの担当continuo が空ではなかった（か読めなかった）ので数えを戻す。
func (o *Orchestrator) clearDirectChatEmpty(issueID string) {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	delete(o.assignees.directChatEmpty, issueID)
	delete(o.assignees.directChatEmptyTick, issueID)
}

// assigneeItemIDsForTick は、この巡回で担当continuo の値を読む item の ID を返す（候補と走っている run）。
func (o *Orchestrator) assigneeItemIDsForTick(candidates []tracker.Issue) []string {
	ids := make([]string, 0, len(candidates))
	for _, c := range candidates {
		ids = append(ids, c.ID)
	}
	o.mu.Lock()
	for id := range o.runs {
		ids = append(ids, id)
	}
	o.mu.Unlock()
	return ids
}

// uniqueStrings は空文字と重複を落とした一覧を返す（順は保つ）。
func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// isOwnItem は、その item が控え（own-items.json）に載っているかを返す。
func (o *Orchestrator) isOwnItem(itemID string) bool {
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	return o.assignees.ownItems[itemID]
}

// assigneeValueInSnapshot は、この巡回の写しにある値を返す（読みに行かない）。
//
// itemID: project item の ID。
// 戻り値の1つ目: 写しの値。
// 戻り値の2つ目: この巡回の写しにあれば true。
func (o *Orchestrator) assigneeValueInSnapshot(itemID string) (tracker.AssigneeItemValue, bool) {
	o.mu.Lock()
	tick := o.tickCount
	o.mu.Unlock()
	o.assignees.mu.Lock()
	defer o.assignees.mu.Unlock()
	if o.assignees.valuesTick != tick || o.assignees.pollValues == nil {
		return tracker.AssigneeItemValue{}, false
	}
	v, ok := o.assignees.pollValues[itemID]
	return v, ok
}

// assigneeValueEmptyInSnapshot は、この巡回の写しで値が空と分かっていて、控えにも載っていないかを返す。
//
// **枠に余裕が無いときに、入札の要る issue だけを先に落とす門が使う**（dispatch.go）。
// 写しに無い（読めなかった）ときは偽を返し、`handoffGate` へ任せる。
// 控えに載っている item は、自分の選択肢が一瞬消えて空になっただけのことがあるので落とさない。
//
// itemID: project item の ID。
func (o *Orchestrator) assigneeValueEmptyInSnapshot(itemID string) bool {
	v, ok := o.assigneeValueInSnapshot(itemID)
	return ok && v.Empty() && !o.isOwnItem(itemID)
}
