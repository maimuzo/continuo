package orchestrator_test

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/maimuzo/continuo/internal/tracker"
)

// このファイルは、テスト用トラッカー mock の担当continuo の欄（issue #369）を持つ。
//
// **テストの orchestrator は Instance を渡さないので、自分の ULID は orchestrator の既定
// （testSelfULID）になり、表示名は ULID そのものになる。**

// testSelfULID は、Instance を渡さない orchestrator が名乗る自分の ULID である
// （internal/orchestrator の fallbackSelfULID と同じ値）。
const testSelfULID = "01JTESTC0NT1NV0000000000AA"

// testSelfOption は自分の選択肢の名前である（表示名＝ULID）。
const testSelfOption = testSelfULID

// testOtherULID は、別の continuo の ULID である。
const testOtherULID = "01JTESTANATHER00000000000B"

// testOtherOption は、別の continuo の選択肢の名前である。
const testOtherOption = "other-pc_" + testOtherULID

// testThirdULID は、3つ目の continuo の ULID である。
const testThirdULID = "01JTESTTHE3RD000000000000C"

// testThirdOption は、3つ目の continuo の選択肢の名前である。
const testThirdOption = "third-pc_" + testThirdULID

// fakeAssigneeState は担当continuo の欄の状態である。
type fakeAssigneeState struct {
	// field は欄である。nil なら欄が無い。
	field *tracker.AssigneeField
	// values は item の ID → 選択肢の ID である。
	values map[string]string
	// nextOption は次に作る選択肢の番号である。
	nextOption int
	// readErr は LookupAssigneeField / FetchAssigneeValues* が返すエラーである。
	readErr error
	// fieldWriteErr は ApplyAssigneeOptions が返すエラーである。
	fieldWriteErr error
	// association はコメントの URL → 立場である（無ければコメントの AuthorAssociation、それも無ければ OWNER）。
	association map[string]string
	// associationErr は CommentAuthorAssociation が返すエラーである。
	associationErr error
	// associationCalls は CommentAuthorAssociation が呼ばれた回数である。
	associationCalls int
	// otherField は、値が同じ名前の別の欄にしか入っていない item の ID である（FromOtherField を返す）。
	otherField map[string]bool
	// fetchByIDCount は FetchAssigneeValuesByItemIDs が呼ばれた回数である。
	fetchByIDCount int
	// armedFetch・armedItem・armedName は、FetchAssigneeValuesByItemIDs の armedFetch 回目の呼び出しで、
	// 読む前に1回だけ item の値を name へ替える仕掛けである（ArmValueChangeOnFetch）。0 なら仕掛けていない。
	armedFetch int
	armedItem  string
	armedName  string
}

// FetchByIDCount は FetchAssigneeValuesByItemIDs が呼ばれた回数を返す。
func (ft *fakeTracker) FetchByIDCount() int {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	return ft.assignee.fetchByIDCount
}

// ArmValueChangeOnFetch は、FetchAssigneeValuesByItemIDs の nth 回目（呼ばれた回数の通し番号）の呼び出しで、
// 読む前に1回だけ item の値を name へ替える（読み直しの合間に人間が担当continuo を書き換える窓を作る）。
func (ft *fakeTracker) ArmValueChangeOnFetch(itemID, name string, nth int) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.assignee.armedFetch, ft.assignee.armedItem, ft.assignee.armedName = nth, itemID, name
}

// ensureOptionLocked は名前の選択肢を返す（無ければ作る）。**ft.mu を持って呼ぶ。**
func (ft *fakeTracker) ensureOptionLocked(name string) tracker.AssigneeOption {
	a := &ft.assignee
	if a.field == nil {
		a.field = &tracker.AssigneeField{ProjectID: "PVT_fake", FieldID: "PVTSSF_assignee"}
	}
	for _, o := range a.field.Options {
		if o.Name == name {
			return o
		}
	}
	a.nextOption++
	opt := tracker.AssigneeOption{ID: fmt.Sprintf("OPT_%d", a.nextOption), Name: name, Color: "GRAY"}
	a.field.Options = append(a.field.Options, opt)
	return opt
}

// SetAssigneeValueByName は、人間が画面で担当continuo を選ぶ操作の代わりである（選択肢は名前で指す）。
//
// **空文字なら値を空にする。**選択肢が無ければ作る。
func (ft *fakeTracker) SetAssigneeValueByName(itemID, name string) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.setValueLocked(itemID, name)
}

// SetValueOnPost は、本文が marker で始まるコメントを continuo が書いた直後に、1回だけ item の値を name へ替える。
//
// **書いてから次の読み取りまでのあいだに、人間か別の continuo が値を入れる場面を作るためにある**
// （入札を書いてから締め切りを待つあいだ。issue #369 実装レビュー1周目）。
func (ft *fakeTracker) SetValueOnPost(marker, itemID, name string) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.valueOnPostMarker, ft.valueOnPostItem, ft.valueOnPostName = marker, itemID, name
}

// setValueLocked は SetAssigneeValueByName の本体である（ft.mu を握って呼ぶ）。
func (ft *fakeTracker) setValueLocked(itemID, name string) {
	if ft.assignee.values == nil {
		ft.assignee.values = map[string]string{}
	}
	if name == "" {
		delete(ft.assignee.values, itemID)
		return
	}
	ft.assignee.values[itemID] = ft.ensureOptionLocked(name).ID
}

// AssigneeValueName は item の担当continuo の値（選択肢の名前）を返す。空なら空文字。
func (ft *fakeTracker) AssigneeValueName(itemID string) string {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	return ft.valueNameLocked(itemID)
}

// valueNameLocked は item の値の名前を返す。**ft.mu を持って呼ぶ。**
func (ft *fakeTracker) valueNameLocked(itemID string) string {
	id := ft.assignee.values[itemID]
	if id == "" || ft.assignee.field == nil {
		return ""
	}
	if o, ok := ft.assignee.field.OptionByID(id); ok {
		return o.Name
	}
	return ""
}

// RemoveAssigneeOption は、別の continuo か人間が選択肢を消した状況を作る（その値を持つ item は空になる）。
func (ft *fakeTracker) RemoveAssigneeOption(name string) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	a := &ft.assignee
	if a.field == nil {
		return
	}
	kept := a.field.Options[:0]
	removed := ""
	for _, o := range a.field.Options {
		if o.Name == name {
			removed = o.ID
			continue
		}
		kept = append(kept, o)
	}
	a.field.Options = kept
	for item, id := range a.values {
		if id == removed {
			delete(a.values, item)
		}
	}
}

// SetAssigneeReadError は担当continuo の欄の読み取りが返すエラーを差し替える。
func (ft *fakeTracker) SetAssigneeReadError(err error) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.assignee.readErr = err
}

// SetAssigneeFieldWriteError は ApplyAssigneeOptions が返すエラーを差し替える。
func (ft *fakeTracker) SetAssigneeFieldWriteError(err error) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.assignee.fieldWriteErr = err
}

// SetCommentAssociation はコメントの URL の立場を決める。
func (ft *fakeTracker) SetCommentAssociation(commentURL, association string) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if ft.assignee.association == nil {
		ft.assignee.association = map[string]string{}
	}
	ft.assignee.association[commentURL] = association
}

// SetAssociationError は CommentAuthorAssociation が返すエラーを差し替える。
func (ft *fakeTracker) SetAssociationError(err error) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.assignee.associationErr = err
}

// AssociationCalls は CommentAuthorAssociation が呼ばれた回数を返す。
func (ft *fakeTracker) AssociationCalls() int {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	return ft.assignee.associationCalls
}

// AssigneeOptionNames は欄の選択肢の名前を並びのまま返す（欄が無ければ nil）。
func (ft *fakeTracker) AssigneeOptionNames() []string {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if ft.assignee.field == nil {
		return nil
	}
	out := make([]string, 0, len(ft.assignee.field.Options))
	for _, o := range ft.assignee.field.Options {
		out = append(out, o.Name)
	}
	return out
}

// copyFieldLocked は欄の写しを返す。**ft.mu を持って呼ぶ。**
func (ft *fakeTracker) copyFieldLocked() *tracker.AssigneeField {
	if ft.assignee.field == nil {
		return nil
	}
	f := *ft.assignee.field
	f.Options = append([]tracker.AssigneeOption(nil), ft.assignee.field.Options...)
	return &f
}

// itemValueLocked は item の値を組み立てる。**ft.mu を持って呼ぶ。**
func (ft *fakeTracker) itemValueLocked(issue tracker.Issue) tracker.AssigneeItemValue {
	v := tracker.AssigneeItemValue{ItemID: issue.ID, IssueNodeID: nodeIDOfIssue(issue), Identifier: issue.Identifier}
	if id := ft.assignee.values[issue.ID]; id != "" {
		v.OptionID = id
		v.OptionName = ft.valueNameLocked(issue.ID)
	} else if ft.assignee.otherField[issue.ID] {
		v.FromOtherField = true
	}
	return v
}

// SetAssigneeFromOtherField は、その item の値が同じ名前の別の欄にしか入っていない状態にする
// （使う欄の値は空。読むと FromOtherField が立つ）。
func (ft *fakeTracker) SetAssigneeFromOtherField(itemID string) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	delete(ft.assignee.values, itemID)
	if ft.assignee.otherField == nil {
		ft.assignee.otherField = map[string]bool{}
	}
	ft.assignee.otherField[itemID] = true
}

// LookupAssigneeField は担当continuo の欄と選択肢を返す。
func (ft *fakeTracker) LookupAssigneeField(_ context.Context) (tracker.AssigneeFieldLookup, error) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.record("LookupAssigneeField")
	if ft.assignee.readErr != nil {
		return tracker.AssigneeFieldLookup{}, ft.assignee.readErr
	}
	return tracker.AssigneeFieldLookup{ProjectID: "PVT_fake", Field: ft.copyFieldLocked()}, nil
}

// FetchAssigneeValues は全部の item の値を返す。
func (ft *fakeTracker) FetchAssigneeValues(_ context.Context) (tracker.AssigneeValues, error) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.record("FetchAssigneeValues")
	if ft.assignee.readErr != nil {
		return tracker.AssigneeValues{}, ft.assignee.readErr
	}
	out := tracker.AssigneeValues{Lookup: tracker.AssigneeFieldLookup{ProjectID: "PVT_fake", Field: ft.copyFieldLocked()}}
	for _, issue := range ft.board {
		out.Items = append(out.Items, ft.itemValueLocked(issue))
	}
	return out, nil
}

// FetchAssigneeValuesByItemIDs は名指しした item の値を返す（見えない item は返さない）。
func (ft *fakeTracker) FetchAssigneeValuesByItemIDs(_ context.Context, itemIDs []string) ([]tracker.AssigneeItemValue, error) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.record("FetchAssigneeValuesByItemIDs")
	ft.assignee.fetchByIDCount++
	if ft.assignee.armedFetch != 0 && ft.assignee.fetchByIDCount == ft.assignee.armedFetch {
		ft.setValueLocked(ft.assignee.armedItem, ft.assignee.armedName)
		ft.assignee.armedFetch = 0
	}
	if ft.assignee.readErr != nil {
		return nil, ft.assignee.readErr
	}
	var out []tracker.AssigneeItemValue
	for _, id := range itemIDs {
		for _, issue := range ft.board {
			if issue.ID == id {
				out = append(out, ft.itemValueLocked(issue))
				break
			}
		}
	}
	return out, nil
}

// SetAssigneeValue は item の値をその選択肢にする。
func (ft *fakeTracker) SetAssigneeValue(_ context.Context, itemID, optionID string) error {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.record("SetAssigneeValue")
	if ft.assignErr != nil {
		return ft.assignErr
	}
	if ft.assignee.field == nil {
		return errors.New("担当continuo の欄がありません")
	}
	if _, ok := ft.assignee.field.OptionByID(optionID); !ok {
		return fmt.Errorf("選択肢 %s がありません", optionID)
	}
	if ft.assignee.values == nil {
		ft.assignee.values = map[string]string{}
	}
	ft.assignee.values[itemID] = optionID
	return nil
}

// ClearAssigneeValue は item の値を空にする。
func (ft *fakeTracker) ClearAssigneeValue(_ context.Context, itemID string) error {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.record("ClearAssigneeValue")
	if ft.assignErr != nil {
		return ft.assignErr
	}
	delete(ft.assignee.values, itemID)
	return nil
}

// ApplyAssigneeOptions は選択肢を足す・外す（欄が無ければ作る）。
func (ft *fakeTracker) ApplyAssigneeOptions(_ context.Context, change tracker.AssigneeOptionChange) (tracker.AssigneeOptionWrite, error) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.record("ApplyAssigneeOptions")
	if ft.assignee.fieldWriteErr != nil {
		return tracker.AssigneeOptionWrite{}, ft.assignee.fieldWriteErr
	}
	created := ft.assignee.field == nil
	if created {
		if len(change.Add) == 0 {
			// **本物と同じく、足すものが無ければ欄を作らない。**
			return tracker.AssigneeOptionWrite{}, nil
		}
		ft.assignee.field = &tracker.AssigneeField{ProjectID: "PVT_fake", FieldID: "PVTSSF_assignee"}
	}
	// **本物と同じく、選択肢が変わらなければ書かない（Wrote が偽）**（issue #369 実装レビュー3周目 T5 (b)）。
	// 欄を作ったときは、足す選択肢を作る mutation に載せるので、本物も Wrote を立てない。
	wrote := false
	for _, add := range change.Add {
		before := len(ft.assignee.field.Options)
		ft.ensureOptionLocked(add.Name)
		if !created && len(ft.assignee.field.Options) != before {
			wrote = true
		}
	}
	if len(change.RemoveIDs) > 0 {
		kept := ft.assignee.field.Options[:0]
		for _, o := range ft.assignee.field.Options {
			if !containsString(change.RemoveIDs, o.ID) {
				kept = append(kept, o)
				continue
			}
			wrote = true
		}
		ft.assignee.field.Options = kept
		// **渡さなかった（外した）選択肢の値は、本物の GitHub では消える。**偽でも消す。
		for item, id := range ft.assignee.values {
			if containsString(change.RemoveIDs, id) {
				delete(ft.assignee.values, item)
			}
		}
	}
	return tracker.AssigneeOptionWrite{Field: ft.copyFieldLocked(), Created: created, Wrote: wrote}, nil
}

// ConsolidateOwnAssigneeOptions は自分の ULID の選択肢を keep の名前の1つにまとめる。
func (ft *fakeTracker) ConsolidateOwnAssigneeOptions(_ context.Context, ulid string, keep tracker.AssigneeOptionSpec) (tracker.AssigneeConsolidation, error) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.record("ConsolidateOwnAssigneeOptions")
	if ft.assignee.fieldWriteErr != nil {
		return tracker.AssigneeConsolidation{}, ft.assignee.fieldWriteErr
	}
	kept := ft.ensureOptionLocked(keep.Name)
	var result tracker.AssigneeConsolidation
	result.Kept = kept
	var removeIDs []string
	for _, o := range ft.assignee.field.Options {
		if o.ID != kept.ID && tracker.OptionBelongsTo(o.Name, ulid) {
			removeIDs = append(removeIDs, o.ID)
			result.Removed = append(result.Removed, o)
		}
	}
	for item, id := range ft.assignee.values {
		if containsString(removeIDs, id) {
			ft.assignee.values[item] = kept.ID
		}
	}
	kept2 := ft.assignee.field.Options[:0]
	for _, o := range ft.assignee.field.Options {
		if !containsString(removeIDs, o.ID) {
			kept2 = append(kept2, o)
		}
	}
	ft.assignee.field.Options = kept2
	return result, nil
}

// CommentAuthorAssociation はコメントの投稿者の立場を返す。
func (ft *fakeTracker) CommentAuthorAssociation(_ context.Context, _, _, commentURL string) (string, error) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.record("CommentAuthorAssociation")
	ft.assignee.associationCalls++
	if ft.assignee.associationErr != nil {
		return "", ft.assignee.associationErr
	}
	if a, ok := ft.assignee.association[commentURL]; ok {
		return a, nil
	}
	for _, list := range ft.comments {
		for _, c := range list {
			if c.URL == commentURL && strings.TrimSpace(c.AuthorAssociation) != "" {
				return c.AuthorAssociation, nil
			}
		}
	}
	return "OWNER", nil
}
