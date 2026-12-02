package tracker

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/maimuzo/continuo/internal/i18n"
)

// このファイルは、カンバンの欄の選択肢を書く mutation を呼ぶ、このリポジトリで唯一の場所である
// （issue #369。計画の「決めたこと: 担当continuo の欄」）。
//
// **選択肢を書く mutation は、渡した一覧で選択肢を置き換える。**既存の選択肢の `id` を添えれば、
// その選択肢と設定済みの値は残る。`id` を添えなかった選択肢は作り直されるか消え、
// その値を持っていた item は空になる（2026-12-02 にテスト用のカンバンで測った。issue #369 の本文）。
//
// だから次の3つを守る（test/internal/tracker の no_field_rewrite_test.go がソースを解析して確かめる）。
//   - mutation の文はこのファイルにだけ置き、呼ぶのは ApplyAssigneeOptions の中だけにする
//   - ApplyAssigneeOptions は欄の ID を引数に取らず、AssigneeFieldName で自分で引く
//     （Status の欄の ID を渡されて、Status の選択肢を書き換える道を作らない）
//   - 書く直前に読み直した選択肢を、全部 `id`・`color`・`description` 付きで渡す（optionInputs）

// updateAssigneeOptionsMutation は担当continuo の欄の選択肢を書く mutation である。
//
// **ApplyAssigneeOptions の外から使ってはならない。**
const updateAssigneeOptionsMutation = `
mutation($fieldId: ID!, $options: [ProjectV2SingleSelectFieldOptionInput!]) {
  updateProjectV2Field(input: { fieldId: $fieldId, singleSelectOptions: $options }) {
    projectV2Field { ... on ProjectV2SingleSelectField { id } }
  }
}
`

// createAssigneeFieldMutation は担当continuo の欄を単一選択で作る mutation である。
//
// **作るときに選択肢を1つ以上渡す。**単一選択の欄は、選択肢が無いと作れない。
const createAssigneeFieldMutation = `
mutation($projectId: ID!, $name: String!, $options: [ProjectV2SingleSelectFieldOptionInput!]) {
  createProjectV2Field(input: { projectId: $projectId, dataType: SINGLE_SELECT, name: $name, singleSelectOptions: $options }) {
    projectV2Field { ... on ProjectV2SingleSelectField { id } }
  }
}
`

// defaultAssigneeOptionColor は色の指定が無い選択肢に付ける色である。
const defaultAssigneeOptionColor = "GRAY"

// AssigneeOptionSpec は足す選択肢である。
type AssigneeOptionSpec struct {
	// Name は選択肢の名前（表示名）である。
	Name string
	// Color は色（`GRAY` など）である。空なら GRAY。
	Color string
	// Description は説明である。空でよい。
	Description string
}

// AssigneeOptionChange は選択肢をどう変えるかである。
//
// **欄の ID は持たない。**欄は ApplyAssigneeOptions が名前の定数で引く。
type AssigneeOptionChange struct {
	// Add は足す選択肢である。**同じ名前の選択肢が既に在れば足さない。**
	Add []AssigneeOptionSpec
	// RemoveIDs は外す選択肢の ID である。**呼ぶ側は自分の選択肢だけを渡すこと**
	// （他人の選択肢を外さない。外した選択肢の値を持つ item は空になる）。
	RemoveIDs []string
}

// AssigneeItemFailure は item 1件の値を書けなかった記録である（WARN の材料）。
type AssigneeItemFailure struct {
	// ItemID は project item の ID である。
	ItemID string
	// Identifier は `<owner>/<repo>#<番号>` の形の識別子である（取れなければ空文字）。
	Identifier string
	// Err は書けなかった理由である。
	Err error
}

// AssigneeOptionWrite は ApplyAssigneeOptions が何をしたかである。
type AssigneeOptionWrite struct {
	// Field は書き終えたあとに読み直した欄である。欄が無いままなら nil。
	Field *AssigneeField
	// DuplicateFieldIDs は同じ名前で使わなかった欄の ID である（WARN の材料。LookupAssigneeField と同じ）。
	DuplicateFieldIDs []string
	// Created は欄を作ったかである。
	Created bool
	// Wrote は選択肢を書く mutation を呼んで通ったかである。
	Wrote bool
	// Retried は、渡した `id` が消えていて断られ、読み直して書き直したかである。
	Retried bool
	// Readded は、書いたあとの照合で消えていたので足し直した選択肢である（足し直したあとの ID）。
	// **他の continuo が同時に書いて消えた選択肢である。**WARN の材料にする。
	Readded []AssigneeOption
	// RestoredItems は、足し直した選択肢へ値を戻した item の ID である。
	RestoredItems []string
	// Failures は、値を戻せなかった item である（WARN の材料）。
	Failures []AssigneeItemFailure
}

// AddedOptionID は、書いたあとの欄で name の選択肢の ID を返す。
//
// name: 選択肢の名前。
// 戻り値: 一覧で先に来る、その名前の選択肢の ID。無ければ空文字。
func (w AssigneeOptionWrite) AddedOptionID(name string) string {
	if w.Field == nil {
		return ""
	}
	for _, o := range w.Field.Options {
		if o.Name == name {
			return o.ID
		}
	}
	return ""
}

// ApplyAssigneeOptions は担当continuo の欄の選択肢を書く（足す・外す）。
// **選択肢を書く mutation を呼ぶのは、このリポジトリでこの関数だけである。**
//
// 次の順で進める。
//  1. 欄を名前の定数（AssigneeFieldName）で引き、全部の item の値を読む（Status で絞らない）。
//     欄が無ければ、足す選択肢を持たせて作り（`createProjectV2Field`）、読み直す
//  2. 読んだ選択肢を全部 `id`・`color`・`description` 付きで渡し、足すものを `id` 無しで足し、
//     外すものを渡さない。変えるものが無ければ書かない
//  3. 断られたら読み直し、渡した `id` が消えていれば（別の continuo が先に書いた）、
//     読み直した値で1回だけ書き直す。消えていなければ CategoryFieldWriteRefused で返す
//  4. 書いたあとに読み直し、1 で読んだ選択肢のうち自分が外したもの以外で消えたものを探す。
//     同じ ULID の選択肢（ULID を持たない名前なら同じ名前の選択肢）が1つも残っていないものだけを、
//     名前・色・説明ごと足し直し、1 で読んだときにその選択肢だった item のうち、
//     いまの値が空のものへ値を戻す（読んでから戻すまでに人間が変えた値を上書きしない）
//
// **書くのは起動時と、自分の選択肢が消えていたときだけにすること**（呼ぶ側の決まり）。
//
// ctx: 呼び出しに適用するコンテキスト。
// change: 足す選択肢と外す選択肢。欄の ID は持たない。
// 戻り値の1つ目: 何をしたか。
// 戻り値の2つ目: 欄の作成か選択肢の書き込みを GitHub が断ったら CategoryFieldWriteRefused の *Error
// （呼ぶ側は起動を止め、画面で欄と選択肢を足す手を案内する）。同じ名前の欄が単一選択でなければ
// CategoryInvalidConfig。読み取りの失敗・接続の失敗・レートリミットは元の分類のまま返す。
// **値を戻せなかった item は誤りにせず、Failures に入れて返す。**
func (a *Adapter) ApplyAssigneeOptions(ctx context.Context, change AssigneeOptionChange) (AssigneeOptionWrite, error) {
	a.assigneeWriteMu.Lock()
	defer a.assigneeWriteMu.Unlock()

	// write は選択肢を書く mutation を1回送る。**欄の ID は、直前に名前で引いた欄からしか渡さない。**
	write := func(field *AssigneeField, inputs []map[string]any) error {
		vars := map[string]any{"fieldId": field.FieldID, "options": inputs}
		return a.gql.do(ctx, updateAssigneeOptionsMutation, vars, nil)
	}

	var result AssigneeOptionWrite
	before, err := a.FetchAssigneeValues(ctx)
	if err != nil {
		return result, err
	}
	result.DuplicateFieldIDs = before.Lookup.DuplicateFieldIDs

	if before.Lookup.Field == nil {
		adds := uniqueSpecs(change.Add, nil)
		if len(adds) == 0 {
			// 足すものが無ければ、欄を作らない。
			return result, nil
		}
		if err := a.createAssigneeField(ctx, before.Lookup.ProjectID, adds); err != nil {
			return result, err
		}
		result.Created = true
		before, err = a.FetchAssigneeValues(ctx)
		if err != nil {
			return result, err
		}
		result.DuplicateFieldIDs = before.Lookup.DuplicateFieldIDs
		if before.Lookup.Field == nil {
			return result, &Error{
				Category: CategoryResponse,
				Message:  i18n.T(i18n.KeyTrackerAssigneeOptionsFieldNotFoundAfterCreate, AssigneeFieldName),
			}
		}
		// 2つの continuo が同時に作ると、古いほうの欄を使う。そちらに足す選択肢が無ければ、
		// 下の通常の道で足す（在れば何も書かない）。
	}

	for attempt := 0; ; attempt++ {
		inputs, changed := optionInputs(before.Lookup.Field.Options, change)
		if !changed {
			break
		}
		werr := write(before.Lookup.Field, inputs)
		if werr == nil {
			result.Wrote = true
			a.logger.Info("担当continuo の欄の選択肢を書き込みました",
				"field_id", before.Lookup.Field.FieldID, "選択肢の数", len(inputs))
			break
		}
		if !isRefusalCandidate(werr) {
			return result, werr
		}
		fresh, lerr := a.LookupAssigneeField(ctx)
		if lerr != nil {
			return result, lerr
		}
		if attempt == 0 && fresh.Field != nil && fresh.Field.FieldID == before.Lookup.Field.FieldID &&
			missingPassedIDs(inputs, *fresh.Field) {
			// **渡した `id` が、読んでから書くまでに消えていた**（別の continuo が先に書いた）。
			// 読み直して1回だけ書き直す。
			before, err = a.FetchAssigneeValues(ctx)
			if err != nil {
				return result, err
			}
			if before.Lookup.Field == nil {
				return result, &Error{
					Category: CategoryResponse,
					Message:  i18n.T(i18n.KeyTrackerAssigneeOptionsFieldVanished, AssigneeFieldName),
				}
			}
			result.Retried = true
			continue
		}
		return result, &Error{
			Category: CategoryFieldWriteRefused,
			Message: fmt.Sprintf("欄 %q の選択肢の書き込みを GitHub が断りました"+
				"（GitHub の画面で欄と選択肢を足してください）", AssigneeFieldName),
			Err: werr,
		}
	}

	if !result.Wrote {
		// **選択肢を書いていなければ照合しない。**消えたものがあっても、それはこの呼び出しが
		// 書いたせいではない（読み直しの問い合わせを1本減らす）。
		result.Field = before.Lookup.Field
		return result, nil
	}

	after, err := a.FetchAssigneeValues(ctx)
	if err != nil {
		return result, err
	}
	result.Field = after.Lookup.Field
	result.DuplicateFieldIDs = after.Lookup.DuplicateFieldIDs
	if after.Lookup.Field == nil || after.Lookup.Field.FieldID != before.Lookup.Field.FieldID {
		// 欄そのものが入れ替わった（人間が消した・作り直した）。照合はしない。
		return result, nil
	}

	lost := lostOptions(before.Lookup.Field.Options, *after.Lookup.Field, change.RemoveIDs)
	if len(lost) == 0 {
		return result, nil
	}

	// **消えた選択肢を足し直す。**いまの選択肢は全部 `id` 付きで渡す。
	readd := AssigneeOptionChange{}
	for _, o := range lost {
		readd.Add = append(readd.Add, AssigneeOptionSpec{Name: o.Name, Color: o.Color, Description: o.Description})
	}
	inputs, changed := optionInputs(after.Lookup.Field.Options, readd)
	if changed {
		if werr := write(after.Lookup.Field, inputs); werr != nil {
			if isRefusalCandidate(werr) {
				return result, &Error{
					Category: CategoryFieldWriteRefused,
					Message: fmt.Sprintf("欄 %q の消えた選択肢の足し直しを GitHub が断りました"+
						"（GitHub の画面で選択肢を足してください）", AssigneeFieldName),
					Err: werr,
				}
			}
			return result, werr
		}
		a.logger.Info("担当continuo の欄で消えていた選択肢を足し直しました", "件数", len(lost))
	}

	latest, err := a.FetchAssigneeValues(ctx)
	if err != nil {
		return result, err
	}
	result.Field = latest.Lookup.Field
	if latest.Lookup.Field == nil {
		return result, nil
	}
	known := map[string]bool{}
	for _, o := range after.Lookup.Field.Options {
		known[o.ID] = true
	}
	// 消えた選択肢の古い ID → 足し直した選択肢の新しい ID。
	newIDs := map[string]string{}
	for _, o := range lost {
		for _, n := range latest.Lookup.Field.Options {
			if !known[n.ID] && n.Name == o.Name {
				newIDs[o.ID] = n.ID
				result.Readded = append(result.Readded, n)
				break
			}
		}
	}

	current := map[string]AssigneeItemValue{}
	for _, it := range latest.Items {
		current[it.ItemID] = it
	}
	for _, it := range before.Items {
		newID, ok := newIDs[it.OptionID]
		if !ok {
			continue
		}
		now, seen := current[it.ItemID]
		if !seen || !now.Empty() {
			// **いまの値が空の item だけを戻す。**読んでから戻すまでに人間が変えた値を上書きしない。
			continue
		}
		if serr := a.SetAssigneeValue(ctx, it.ItemID, newID); serr != nil {
			result.Failures = append(result.Failures, AssigneeItemFailure{
				ItemID: it.ItemID, Identifier: it.Identifier, Err: serr,
			})
			continue
		}
		result.RestoredItems = append(result.RestoredItems, it.ItemID)
	}
	return result, nil
}

// createAssigneeField は担当continuo の欄を単一選択で作る。
//
// ctx: 呼び出しに適用するコンテキスト。
// projectID: カンバンのノード ID。
// adds: 作るときに持たせる選択肢（1つ以上）。
// 戻り値: 断られたら CategoryFieldWriteRefused、それ以外の失敗は元の分類のまま。
func (a *Adapter) createAssigneeField(ctx context.Context, projectID string, adds []AssigneeOptionSpec) error {
	if projectID == "" {
		return &Error{Category: CategoryResponse, Message: "カンバンの ID が取れていないので、欄を作れません"}
	}
	inputs := make([]map[string]any, 0, len(adds))
	for _, s := range adds {
		inputs = append(inputs, specInput(s))
	}
	vars := map[string]any{"projectId": projectID, "name": AssigneeFieldName, "options": inputs}
	if err := a.gql.do(ctx, createAssigneeFieldMutation, vars, nil); err != nil {
		if isRefusalCandidate(err) {
			return &Error{
				Category: CategoryFieldWriteRefused,
				Message: fmt.Sprintf("欄 %q の作成を GitHub が断りました"+
					"（GitHub の画面で単一選択の欄 %q を作ってください）", AssigneeFieldName, AssigneeFieldName),
				Err: err,
			}
		}
		return err
	}
	a.logger.Info("担当continuo の欄を作りました", "name", AssigneeFieldName, "選択肢の数", len(inputs))
	return nil
}

// optionInputs は、選択肢を書く mutation に渡す一覧を組み立てる。
//
// **読んだ選択肢を、外すもの以外は全部 `id` 付きで渡す。**`id` を落とすと、その選択肢の値が消える。
//
// current: 書く直前に読んだ選択肢（一覧の順）。
// change: 足す選択肢と外す選択肢。
// 戻り値の1つ目: 渡す一覧（読んだ順のまま、足すものを最後に付ける）。
// 戻り値の2つ目: 読んだものから何か変わるなら true（false なら書かなくてよい）。
func optionInputs(current []AssigneeOption, change AssigneeOptionChange) ([]map[string]any, bool) {
	remove := map[string]bool{}
	for _, id := range change.RemoveIDs {
		remove[id] = true
	}
	inputs := make([]map[string]any, 0, len(current)+len(change.Add))
	var kept []AssigneeOption
	changed := false
	for _, o := range current {
		if remove[o.ID] {
			changed = true
			continue
		}
		kept = append(kept, o)
		inputs = append(inputs, map[string]any{
			"id":          o.ID,
			"name":        o.Name,
			"color":       colorOrDefault(o.Color),
			"description": o.Description,
		})
	}
	for _, s := range uniqueSpecs(change.Add, kept) {
		inputs = append(inputs, specInput(s))
		changed = true
	}
	return inputs, changed
}

// uniqueSpecs は、足す選択肢から、既に在る名前と重複を除く。
//
// adds: 足したい選択肢。
// existing: 既に在る選択肢。
// 戻り値: 名前が空でなく、existing にも前の要素にも無いものだけ（順を保つ）。
func uniqueSpecs(adds []AssigneeOptionSpec, existing []AssigneeOption) []AssigneeOptionSpec {
	seen := map[string]bool{}
	for _, o := range existing {
		seen[o.Name] = true
	}
	var out []AssigneeOptionSpec
	for _, s := range adds {
		if strings.TrimSpace(s.Name) == "" || seen[s.Name] {
			continue
		}
		seen[s.Name] = true
		out = append(out, s)
	}
	return out
}

// specInput は足す選択肢1つを mutation の入力にする（`id` は付けない。GitHub が採番する）。
func specInput(s AssigneeOptionSpec) map[string]any {
	return map[string]any{"name": s.Name, "color": colorOrDefault(s.Color), "description": s.Description}
}

// colorOrDefault は空の色を既定の色にする（mutation は色を必須にしている）。
func colorOrDefault(c string) string {
	if strings.TrimSpace(c) == "" {
		return defaultAssigneeOptionColor
	}
	return c
}

// isRefusalCandidate は、書き込みの失敗が「GitHub が受け付けなかった」ものかを返す。
//
// **GraphQL の誤り（CategoryResponse）と、やり直しても通らない HTTP の誤り（4xx）だけである。**
// 接続の失敗・レートリミット・5xx・認証の誤りは含めない（一時的か、別の案内が要る）。
func isRefusalCandidate(err error) bool {
	if IsCategory(err, CategoryResponse) {
		return true
	}
	var te *Error
	if errors.As(err, &te) && te.Category == CategoryStatus && !te.Retryable {
		return true
	}
	return false
}

// missingPassedIDs は、渡した `id` のうち1つでも、いまの欄に無いものがあるかを返す。
func missingPassedIDs(inputs []map[string]any, field AssigneeField) bool {
	for _, in := range inputs {
		id, _ := in["id"].(string)
		if id == "" {
			continue
		}
		if _, ok := field.OptionByID(id); !ok {
			return true
		}
	}
	return false
}

// lostOptions は、書く前に読んだ選択肢のうち、自分が外したもの以外で消えていて、
// しかも足し直すべきものを返す。
//
// **同じ ULID の選択肢が1つでも残っていれば足し直さない。**持ち主が重複を整理して外したものを
// 戻さないためである。ULID を持たない名前（人間が付けた名前）は、同じ名前が残っていれば足し直さない。
//
// before: 書く前に読んだ選択肢。
// after: 書いたあとに読み直した欄。
// removed: 自分が外した選択肢の ID。
// 戻り値: 足し直す選択肢（before の順。名前の重複は除く）。
func lostOptions(before []AssigneeOption, after AssigneeField, removed []string) []AssigneeOption {
	removedSet := map[string]bool{}
	for _, id := range removed {
		removedSet[id] = true
	}
	remainingULID := map[string]bool{}
	remainingName := map[string]bool{}
	for _, o := range after.Options {
		remainingName[o.Name] = true
		if u, ok := OptionULID(o.Name); ok {
			remainingULID[u] = true
		}
	}
	var out []AssigneeOption
	for _, o := range before {
		if removedSet[o.ID] {
			continue
		}
		if _, ok := after.OptionByID(o.ID); ok {
			continue
		}
		if u, ok := OptionULID(o.Name); ok {
			if remainingULID[u] {
				continue
			}
			remainingULID[u] = true
		} else if remainingName[o.Name] {
			continue
		}
		remainingName[o.Name] = true
		out = append(out, o)
	}
	return out
}

// AssigneeConsolidation は ConsolidateOwnAssigneeOptions が何をしたかである。
type AssigneeConsolidation struct {
	// Kept は残した自分の選択肢である（いまの表示名のもの）。
	Kept AssigneeOption
	// Added は、いまの表示名の選択肢が無かったので足したかである。
	Added bool
	// Reassigned は、残す選択肢へ値を付け替えた item の ID である。
	Reassigned []string
	// Removed は外した自分の選択肢である。
	Removed []AssigneeOption
	// Failures は値を付け替えられなかった item である。**1件でもあれば、どの選択肢も外していない**
	// （呼ぶ側は WARN を出し、次の起動でやり直す）。
	Failures []AssigneeItemFailure
	// Write は選択肢を書いた結果である（足したとき・外したとき。最後に書いたもの）。
	Write *AssigneeOptionWrite
}

// ConsolidateOwnAssigneeOptions は、自分の ULID の選択肢を、いまの表示名の1つにまとめる
// （呼び名を変えたとき・同じ ULID の選択肢が複数あるとき。受け入れ目標の 9）。
//
// **起動時に、消えた自分の選択肢の立て直し（足し直しと控えへの書き戻し）のあとに呼ぶこと。**
// 先に呼ぶと、立て直しで戻すはずの値の行き先を、この整理が外してしまう。
//
// 次の順で進める。
//  1. 自分の選択肢（名前が ulid そのものか `_<ulid>` で終わるもの）を集める。
//     いまの表示名（keep.Name）と同じ名前のものが無ければ足す
//  2. 同じ名前のものが2つ以上あれば、一覧で先に来る1つを残すものに決める
//  3. 値が自分の選択肢で、残すもの以外の item だけを、残すものへ付け替える
//  4. 付け替えがすべて済んでから、残りの自分の選択肢を外して書く。
//     **1件でも付け替えに失敗したら、その回は外さない**（先に外すと、その item の担当が外れる）
//
// **他人の選択肢は外さない。**
//
// ctx: 呼び出しに適用するコンテキスト。
// ulid: 自分の ULID。
// keep: いまの表示名の選択肢（名前・色・説明）。名前は ulid の選択肢でなければならない。
// 戻り値の1つ目: 何をしたか。
// 戻り値の2つ目: 引数が誤っていれば CategoryInvalidConfig、書き込みが断られたら
// CategoryFieldWriteRefused、それ以外は元の分類のまま。**付け替えの失敗は誤りにせず Failures で返す。**
func (a *Adapter) ConsolidateOwnAssigneeOptions(
	ctx context.Context,
	ulid string,
	keep AssigneeOptionSpec,
) (AssigneeConsolidation, error) {
	var result AssigneeConsolidation
	if !IsULID(ulid) || !OptionBelongsTo(keep.Name, ulid) {
		return result, &Error{
			Category: CategoryInvalidConfig,
			Message:  i18n.T(i18n.KeyTrackerAssigneeOptionsKeepNotOwn, keep.Name, ulid),
		}
	}

	lookup, err := a.LookupAssigneeField(ctx)
	if err != nil {
		return result, err
	}
	var keptOpt *AssigneeOption
	if lookup.Field != nil {
		for _, o := range lookup.Field.OptionsOf(ulid) {
			if o.Name == keep.Name {
				cp := o
				keptOpt = &cp
				break
			}
		}
	}
	if keptOpt == nil {
		w, err := a.ApplyAssigneeOptions(ctx, AssigneeOptionChange{Add: []AssigneeOptionSpec{keep}})
		result.Write = &w
		if err != nil {
			return result, err
		}
		result.Added = true
		lookup, err = a.LookupAssigneeField(ctx)
		if err != nil {
			return result, err
		}
		if lookup.Field != nil {
			for _, o := range lookup.Field.OptionsOf(ulid) {
				if o.Name == keep.Name {
					cp := o
					keptOpt = &cp
					break
				}
			}
		}
		if keptOpt == nil {
			return result, &Error{
				Category: CategoryResponse,
				Message:  i18n.T(i18n.KeyTrackerAssigneeOptionsAddedNotFound, keep.Name),
			}
		}
	}
	result.Kept = *keptOpt

	var others []AssigneeOption
	otherIDs := map[string]bool{}
	for _, o := range lookup.Field.OptionsOf(ulid) {
		if o.ID == keptOpt.ID {
			continue
		}
		others = append(others, o)
		otherIDs[o.ID] = true
	}
	if len(others) == 0 {
		return result, nil
	}

	values, err := a.FetchAssigneeValues(ctx)
	if err != nil {
		return result, err
	}
	for _, it := range values.Items {
		if !otherIDs[it.OptionID] {
			continue
		}
		if serr := a.SetAssigneeValue(ctx, it.ItemID, keptOpt.ID); serr != nil {
			result.Failures = append(result.Failures, AssigneeItemFailure{
				ItemID: it.ItemID, Identifier: it.Identifier, Err: serr,
			})
			continue
		}
		result.Reassigned = append(result.Reassigned, it.ItemID)
	}
	if len(result.Failures) > 0 {
		// **付け替えがすべて済んでいないので、外さない。**次の起動でやり直す。
		return result, nil
	}

	change := AssigneeOptionChange{}
	for _, o := range others {
		change.RemoveIDs = append(change.RemoveIDs, o.ID)
	}
	w, err := a.ApplyAssigneeOptions(ctx, change)
	result.Write = &w
	if err != nil {
		return result, err
	}
	result.Removed = others
	return result, nil
}
