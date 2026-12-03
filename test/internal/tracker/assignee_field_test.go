package tracker_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/maimuzo/continuo/internal/tracker"
)

// ulidA と ulidB は2つの continuo の ULID である（形だけ正しい架空の値）。
const (
	ulidA = "01JF3Z8Q4W5N6P7R8S9T0V1X2Y"
	ulidB = "01JG000000000000000000K7MZ"
)

// boardWithTwoContinuos は、2つの continuo の選択肢と、値の入った item を持つ偽のカンバンを作る。
//
//	欄 PVTSSF_a1: worker1_<A>（optA）・<B>（optB）・人間が付けた名前（optH）
//	item 1 = optA、item 2 = optB、item 3 = optH、item 4 = 空
func boardWithTwoContinuos() *fakeAssigneeBoard {
	return &fakeAssigneeBoard{
		ProjectID: "PVT_test",
		Fields: []*fakeAssigneeField{{
			ID: "PVTSSF_a1", Name: tracker.AssigneeFieldName, CreatedAt: "2026-12-01T00:00:00Z",
			Options: []fakeAssigneeOption{
				{ID: "optA", Name: "worker1_" + ulidA, Color: "BLUE", Description: "A の説明"},
				{ID: "optB", Name: ulidB, Color: "GREEN", Description: ""},
				{ID: "optH", Name: "人間の選択肢", Color: "RED", Description: "人間"},
			},
		}},
		Items: []*fakeAssigneeItem{
			{ID: "item1", IssueNodeID: "I_1", Repo: "octocat/hello-world", Number: 1, Values: map[string]string{"PVTSSF_a1": "optA"}},
			{ID: "item2", IssueNodeID: "I_2", Repo: "octocat/hello-world", Number: 2, Values: map[string]string{"PVTSSF_a1": "optB"}},
			{ID: "item3", IssueNodeID: "I_3", Repo: "octocat/hello-world", Number: 3, Values: map[string]string{"PVTSSF_a1": "optH"}},
			{ID: "item4", IssueNodeID: "I_4", Repo: "octocat/hello-world", Number: 4, Values: map[string]string{}},
		},
	}
}

// TestULID_選択肢の名前からULIDを取り出す は、「同じ ULID か」の判定を確かめる。
//
// 目的: 名前が ULID そのものか `_<ULID>` で終わるときだけ ULID と読むこと。
// 成功条件: 表のとおりに判定すること。
func TestULID_選択肢の名前からULIDを取り出す(t *testing.T) {
	cases := []struct {
		name string
		want string
		ok   bool
	}{
		{ulidA, ulidA, true},
		{"worker1_" + ulidA, ulidA, true},
		{"a-b_" + ulidB, ulidB, true},
		{"worker1" + ulidA, "", false},            // `_` が無い
		{"_" + ulidA, "", false},                  // 呼び名が空（`_<ULID>` だけ）は名前として成り立たない
		{strings.ToLower(ulidA), "", false},       // 小文字
		{"01JF3Z8Q4W5N6P7R8S9T0V1X2I", "", false}, // I は Crockford base32 に無い
		{"01JF3Z8Q4W5N6P7R8S9T0V1X2", "", false},  // 25文字
		{"人間の選択肢", "", false},
	}
	for _, c := range cases {
		got, ok := tracker.OptionULID(c.name)
		if ok != c.ok || got != c.want {
			t.Errorf("OptionULID(%q) = (%q, %v)、期待 (%q, %v)", c.name, got, ok, c.want, c.ok)
		}
	}
	if !tracker.OptionBelongsTo("worker1_"+ulidA, ulidA) || tracker.OptionBelongsTo("worker1_"+ulidA, ulidB) {
		t.Errorf("OptionBelongsTo が ULID の一致を見ていません")
	}
	if !tracker.IsULID(ulidA) || tracker.IsULID("") {
		t.Errorf("IsULID の判定が違います")
	}
}

// TestApplyAssigneeOptions_足しても既存の値が消えない は、受け入れ目標の 6 を確かめる。
//
// 目的: 選択肢を足すとき、既存の選択肢を全部 id・色・説明付きで渡し、値が1件も消えないこと。
// 成功条件: 既存の選択肢の ID が同じまま残り、item の値が変わらず、新しい選択肢が足されていること。
func TestApplyAssigneeOptions_足しても既存の値が消えない(t *testing.T) {
	b := boardWithTwoContinuos()
	a, _ := newAssigneeAdapter(t, b)

	newName := "worker2_01JH000000000000000000ABCD"
	w, err := a.ApplyAssigneeOptions(t.Context(), tracker.AssigneeOptionChange{
		Add: []tracker.AssigneeOptionSpec{{Name: newName}},
	})
	if err != nil {
		t.Fatalf("ApplyAssigneeOptions が失敗しました: %v", err)
	}
	if !w.Wrote || w.Created || w.Retried || len(w.Readded) != 0 {
		t.Errorf("結果が想定と違います: %+v", w)
	}
	if len(b.UpdateInputs) != 1 {
		t.Fatalf("選択肢を書く mutation の回数が 1 ではありません: %d", len(b.UpdateInputs))
	}
	in := b.UpdateInputs[0]
	for i, want := range []map[string]any{
		{"id": "optA", "name": "worker1_" + ulidA, "color": "BLUE", "description": "A の説明"},
		{"id": "optB", "name": ulidB, "color": "GREEN", "description": ""},
		{"id": "optH", "name": "人間の選択肢", "color": "RED", "description": "人間"},
	} {
		for k, v := range want {
			if in[i][k] != v {
				t.Errorf("渡した選択肢 %d の %s = %v、期待 %v", i, k, in[i][k], v)
			}
		}
	}
	if _, has := in[3]["id"]; has || in[3]["name"] != newName || in[3]["color"] != "GRAY" {
		t.Errorf("足す選択肢の入力が違います: %v", in[3])
	}
	if got := b.OptionIDs("PVTSSF_a1"); !slices.Equal(got[:3], []string{"optA", "optB", "optH"}) {
		t.Errorf("既存の選択肢の ID が変わりました: %v", got)
	}
	for item, want := range map[string]string{"item1": "worker1_" + ulidA, "item2": ulidB, "item3": "人間の選択肢", "item4": ""} {
		if got := b.ValueOf(item, "PVTSSF_a1"); got != want {
			t.Errorf("%s の値 = %q、期待 %q", item, got, want)
		}
	}
	if w.AddedOptionID(newName) == "" {
		t.Errorf("足した選択肢の ID が結果に出ていません: %+v", w.Field)
	}

	// **同じものをもう一度足しても書かない。**
	w2, err := a.ApplyAssigneeOptions(t.Context(), tracker.AssigneeOptionChange{
		Add: []tracker.AssigneeOptionSpec{{Name: newName}},
	})
	if err != nil || w2.Wrote || len(b.UpdateInputs) != 1 {
		t.Errorf("既に在る選択肢を足したら書いてしまいました: wrote=%v err=%v 回数=%d", w2.Wrote, err, len(b.UpdateInputs))
	}
}

// TestFakeAssignee_idを落とすと値が消える は、偽の GraphQL が実測の振る舞いを再現していることを確かめる。
//
// 目的: 上のテストが「値が消えない」を確かめられるのは、偽が「id を落とすと消える」を再現しているときだけである。
// 成功条件: id を添えずに選択肢を渡すと、既存の選択肢が作り直され、値が全部空になること。
func TestFakeAssignee_idを落とすと値が消える(t *testing.T) {
	b := boardWithTwoContinuos()
	resp := b.respond(1, capturedRequest{
		Query: "mutation { updateProjectV2Field(input: {}) { projectV2Field { id } } }",
		Variables: map[string]any{"fieldId": "PVTSSF_a1", "options": []any{
			map[string]any{"name": "worker1_" + ulidA, "color": "BLUE", "description": ""},
			map[string]any{"name": ulidB, "color": "GREEN", "description": ""},
			map[string]any{"name": "人間の選択肢", "color": "RED", "description": ""},
			map[string]any{"name": "D", "color": "GRAY", "description": ""},
		}},
	})
	if body, _ := resp.Body.(map[string]any); body["errors"] != nil {
		t.Fatalf("偽が書き込みを断りました: %v", body)
	}
	for _, id := range b.OptionIDs("PVTSSF_a1") {
		if id == "optA" || id == "optB" || id == "optH" {
			t.Errorf("id を添えなかったのに、選択肢 %s が同じ ID で残っています", id)
		}
	}
	for _, item := range []string{"item1", "item2", "item3"} {
		if got := b.ValueOf(item, "PVTSSF_a1"); got != "" {
			t.Errorf("id を添えなかったのに、%s の値が残っています: %q", item, got)
		}
	}
}

// TestApplyAssigneeOptions_渡したidが消えていたら読み直して1回だけ書き直す は、
// 読んでから書くまでに別の continuo が選択肢を外した場合を確かめる。
//
// 成功条件: 1回目が断られ、読み直した一覧（外された選択肢を含まない）で書き直して通ること。残りの値は消えないこと。
func TestApplyAssigneeOptions_渡したidが消えていたら読み直して1回だけ書き直す(t *testing.T) {
	b := boardWithTwoContinuos()
	b.BeforeUpdate = func(b *fakeAssigneeBoard, n int) {
		if n == 1 {
			// 別の continuo（B）が、自分の選択肢を外した。
			b.RemoveOption("PVTSSF_a1", "optB")
		}
	}
	a, _ := newAssigneeAdapter(t, b)
	w, err := a.ApplyAssigneeOptions(t.Context(), tracker.AssigneeOptionChange{
		Add: []tracker.AssigneeOptionSpec{{Name: "worker2_01JH000000000000000000ABCD"}},
	})
	if err != nil {
		t.Fatalf("ApplyAssigneeOptions が失敗しました: %v", err)
	}
	if !w.Retried || !w.Wrote {
		t.Errorf("書き直していません: %+v", w)
	}
	if len(b.UpdateInputs) != 2 {
		t.Fatalf("選択肢を書く mutation の回数が 2 ではありません: %d", len(b.UpdateInputs))
	}
	for _, in := range b.UpdateInputs[1] {
		if in["id"] == "optB" {
			t.Errorf("書き直しで、外された選択肢の id を渡しました: %v", b.UpdateInputs[1])
		}
	}
	// **持ち主が外したものは足し直さない**（1回目の読みで見たが、書き直しの読みで消えている）。
	if len(w.Readded) != 0 {
		t.Errorf("持ち主が外した選択肢を足し直しました: %+v", w.Readded)
	}
	if got := b.ValueOf("item1", "PVTSSF_a1"); got != "worker1_"+ulidA {
		t.Errorf("item1 の値が消えました: %q", got)
	}
}

// TestApplyAssigneeOptions_断られたら書けない誤りを返す は、GHES で書けないときを確かめる。
//
// 成功条件: 選択肢の書き込みが断られ、渡した id が全部残っていれば、CategoryFieldWriteRefused が返ること。
// 欄の作成が断られたときも同じ分類であること。
func TestApplyAssigneeOptions_断られたら書けない誤りを返す(t *testing.T) {
	b := boardWithTwoContinuos()
	b.RefuseUpdate = true
	a, _ := newAssigneeAdapter(t, b)
	_, err := a.ApplyAssigneeOptions(t.Context(), tracker.AssigneeOptionChange{
		Add: []tracker.AssigneeOptionSpec{{Name: ulidA}},
	})
	if !tracker.IsCategory(err, tracker.CategoryFieldWriteRefused) {
		t.Fatalf("断られたのに CategoryFieldWriteRefused が返りません: %v", err)
	}
	if len(b.UpdateInputs) != 1 {
		t.Errorf("断られたのに書き直しました（渡した id は消えていない）: %d 回", len(b.UpdateInputs))
	}

	empty := &fakeAssigneeBoard{ProjectID: "PVT_test", RefuseCreate: true}
	a2, _ := newAssigneeAdapter(t, empty)
	_, err = a2.ApplyAssigneeOptions(t.Context(), tracker.AssigneeOptionChange{
		Add: []tracker.AssigneeOptionSpec{{Name: ulidA}},
	})
	if !tracker.IsCategory(err, tracker.CategoryFieldWriteRefused) {
		t.Fatalf("欄の作成が断られたのに CategoryFieldWriteRefused が返りません: %v", err)
	}
}

// TestApplyAssigneeOptions_照合で消えたものを足し直し空の値だけ戻す は、書いたあとの照合を確かめる。
//
// 与える情報: 自分が書いた直後に、別の continuo が古い一覧で書き、B の選択肢を消した（値も空になった）。
// その直後に人間が item 2 だけを人間の選択肢へ付け替えた。
// 成功条件: B の選択肢を名前・色・説明ごと足し直し、空のままの item だけへ値を戻すこと
// （人間が付け替えた item 2 は上書きしない）。
func TestApplyAssigneeOptions_照合で消えたものを足し直し空の値だけ戻す(t *testing.T) {
	b := boardWithTwoContinuos()
	b.Items = append(b.Items, &fakeAssigneeItem{
		ID: "item5", IssueNodeID: "I_5", Repo: "octocat/hello-world", Number: 5,
		Values: map[string]string{"PVTSSF_a1": "optB"},
	})
	b.AfterUpdate = func(b *fakeAssigneeBoard, n int) {
		if n != 1 {
			return
		}
		b.RemoveOption("PVTSSF_a1", "optB")
		b.item("item2").Values["PVTSSF_a1"] = "optH"
	}
	a, _ := newAssigneeAdapter(t, b)
	w, err := a.ApplyAssigneeOptions(t.Context(), tracker.AssigneeOptionChange{
		Add: []tracker.AssigneeOptionSpec{{Name: "worker2_01JH000000000000000000ABCD"}},
	})
	if err != nil {
		t.Fatalf("ApplyAssigneeOptions が失敗しました: %v", err)
	}
	if len(w.Readded) != 1 || w.Readded[0].Name != ulidB || w.Readded[0].Color != "GREEN" {
		t.Fatalf("消えた選択肢を足し直していません: %+v", w.Readded)
	}
	if got := b.ValueOf("item5", "PVTSSF_a1"); got != ulidB {
		t.Errorf("空になった item5 の値を戻していません: %q", got)
	}
	if got := b.ValueOf("item2", "PVTSSF_a1"); got != "人間の選択肢" {
		t.Errorf("人間が付け替えた item2 の値を上書きしました: %q", got)
	}
	if !slices.Equal(w.RestoredItems, []string{"item5"}) {
		t.Errorf("戻した item が違います: %v", w.RestoredItems)
	}
	// 足し直しの書き込みでも、いまの選択肢を全部 id 付きで渡す。
	last := b.UpdateInputs[len(b.UpdateInputs)-1]
	withID := 0
	for _, in := range last {
		if in["id"] != nil {
			withID++
		}
	}
	if withID != len(last)-1 {
		t.Errorf("足し直しの書き込みで id の無い選択肢が足すもの以外にあります: %v", last)
	}
}

// TestApplyAssigneeOptions_同じULIDが残っていれば足し直さない は、持ち主の整理を戻さないことを確かめる。
//
// 成功条件: 消えた選択肢と同じ ULID の選択肢が残っていれば、足し直さないこと。
func TestApplyAssigneeOptions_同じULIDが残っていれば足し直さない(t *testing.T) {
	b := boardWithTwoContinuos()
	b.Fields[0].Options = append(b.Fields[0].Options, fakeAssigneeOption{ID: "optB2", Name: "renamed_" + ulidB, Color: "GRAY"})
	b.AfterUpdate = func(b *fakeAssigneeBoard, n int) {
		if n == 1 {
			b.RemoveOption("PVTSSF_a1", "optB")
		}
	}
	a, _ := newAssigneeAdapter(t, b)
	w, err := a.ApplyAssigneeOptions(t.Context(), tracker.AssigneeOptionChange{
		Add: []tracker.AssigneeOptionSpec{{Name: "worker2_01JH000000000000000000ABCD"}},
	})
	if err != nil {
		t.Fatalf("ApplyAssigneeOptions が失敗しました: %v", err)
	}
	if len(w.Readded) != 0 || len(b.UpdateInputs) != 1 {
		t.Errorf("同じ ULID の選択肢が残っているのに足し直しました: %+v（書いた回数 %d）", w.Readded, len(b.UpdateInputs))
	}
}

// TestApplyAssigneeOptions_欄が無ければ作る は、欄の作成を確かめる。
//
// 成功条件: 欄が無ければ、足す選択肢を持たせて作り、読み直した欄を返すこと。足すものが無ければ作らないこと。
func TestApplyAssigneeOptions_欄が無ければ作る(t *testing.T) {
	b := &fakeAssigneeBoard{ProjectID: "PVT_test", Items: []*fakeAssigneeItem{{ID: "item1", Repo: "octocat/hello-world", Number: 1}}}
	a, _ := newAssigneeAdapter(t, b)

	w, err := a.ApplyAssigneeOptions(t.Context(), tracker.AssigneeOptionChange{})
	if err != nil || w.Created || len(b.Fields) != 0 {
		t.Fatalf("足すものが無いのに欄を作りました: created=%v err=%v", w.Created, err)
	}

	w, err = a.ApplyAssigneeOptions(t.Context(), tracker.AssigneeOptionChange{
		Add: []tracker.AssigneeOptionSpec{{Name: "worker1_" + ulidA, Description: "continuo"}},
	})
	if err != nil {
		t.Fatalf("ApplyAssigneeOptions が失敗しました: %v", err)
	}
	if !w.Created || w.Field == nil || len(w.Field.Options) != 1 || w.Field.Options[0].Name != "worker1_"+ulidA {
		t.Fatalf("欄を作っていないか、選択肢が違います: %+v", w)
	}
	if len(b.UpdateInputs) != 0 {
		t.Errorf("作った直後に選択肢を書き直しました: %d 回", len(b.UpdateInputs))
	}
	// 作ったあとは値を書ける。
	if err := a.SetAssigneeValue(t.Context(), "item1", w.Field.Options[0].ID); err != nil {
		t.Fatalf("SetAssigneeValue が失敗しました: %v", err)
	}
	if got := b.ValueOf("item1", w.Field.FieldID); got != "worker1_"+ulidA {
		t.Errorf("値が書けていません: %q", got)
	}
}

// TestLookupAssigneeField_同じ名前の欄が2つあれば古いほうを使う は、重複した欄を確かめる。
//
// 成功条件: 作られたのが古いほうを使い、もう1つの ID を WARN の材料として返すこと。
// 単一選択でない同じ名前の欄があれば CategoryInvalidConfig になること。
func TestLookupAssigneeField_同じ名前の欄が2つあれば古いほうを使う(t *testing.T) {
	b := boardWithTwoContinuos()
	b.Fields = append([]*fakeAssigneeField{{
		ID: "PVTSSF_new", Name: tracker.AssigneeFieldName, CreatedAt: "2026-12-02T00:00:00Z",
	}}, b.Fields...)
	a, _ := newAssigneeAdapter(t, b)
	got, err := a.LookupAssigneeField(t.Context())
	if err != nil {
		t.Fatalf("LookupAssigneeField が失敗しました: %v", err)
	}
	if got.Field == nil || got.Field.FieldID != "PVTSSF_a1" {
		t.Fatalf("古いほうの欄を選んでいません: %+v", got.Field)
	}
	if !slices.Equal(got.DuplicateFieldIDs, []string{"PVTSSF_new"}) {
		t.Errorf("WARN の材料が違います: %v", got.DuplicateFieldIDs)
	}

	bad := boardWithTwoContinuos()
	bad.Fields = append(bad.Fields, &fakeAssigneeField{ID: "PVTF_text", Name: tracker.AssigneeFieldName, DataType: "TEXT"})
	a2, _ := newAssigneeAdapter(t, bad)
	if _, err := a2.LookupAssigneeField(t.Context()); !tracker.IsCategory(err, tracker.CategoryInvalidConfig) {
		t.Errorf("単一選択でない同じ名前の欄があるのに CategoryInvalidConfig になりません: %v", err)
	}
}

// TestFetchAssigneeValues_同じ名前の欄が2つならもう1つの欄の値を空と読まない は、値の読み取りが
// 使う欄とは別の同じ名前の欄の値を、使う欄の値と取り違えないことを確かめる（issue #369 実装レビュー2周目）。
//
// 与える情報: 同じ名前の欄が2つ（新しい欄が一覧の先。`fieldValueByName` はそちらの値を返す）。
// item1 は使う（古い）欄に値があり新しい欄に値が無い。item4 は新しい欄にだけ値がある。
// 成功条件: item4 の値が FromOtherField で、選択肢を持たず、空とも読まれない（Empty が偽）こと。
// 新しい欄の値を持たない item は、使う欄の値も見えない（`fieldValueByName` が先の欄を返す）ので空と読むこと。
func TestFetchAssigneeValues_同じ名前の欄が2つならもう1つの欄の値を空と読まない(t *testing.T) {
	b := boardWithTwoContinuos()
	b.Fields = append([]*fakeAssigneeField{{
		ID: "PVTSSF_new", Name: tracker.AssigneeFieldName, CreatedAt: "2026-12-02T00:00:00Z",
		Options: []fakeAssigneeOption{{ID: "optNew", Name: "worker5_" + ulidB}},
	}}, b.Fields...)
	b.Items[3].Values["PVTSSF_new"] = "optNew"
	a, _ := newAssigneeAdapter(t, b)

	vals, err := a.FetchAssigneeValues(t.Context())
	if err != nil {
		t.Fatalf("FetchAssigneeValues が失敗しました: %v", err)
	}
	var item1, item4 *tracker.AssigneeItemValue
	for i := range vals.Items {
		switch vals.Items[i].ItemID {
		case "item1":
			item1 = &vals.Items[i]
		case "item4":
			item4 = &vals.Items[i]
		}
	}
	if item1 == nil || item4 == nil {
		t.Fatalf("item1 か item4 が返りません: %+v", vals.Items)
	}
	// **item1 は使う欄に値があるが、`fieldValueByName` が新しい欄を返すので見えない。**空と読み、
	// もう1つの欄の値とも読まない（新しい欄に値が無いので）。
	if !item1.Empty() || item1.FromOtherField || item1.OptionID != "" {
		t.Errorf("新しい欄に値の無い item1 を空と読みません: %+v", *item1)
	}
	if !item4.FromOtherField {
		t.Errorf("使わない欄の値を FromOtherField と読みません: %+v", *item4)
	}
	if item4.OptionID != "" || item4.OptionName != "" {
		t.Errorf("使わない欄の選択肢を値として読みました: %+v", *item4)
	}
	if item4.Empty() {
		t.Errorf("使わない欄に値がある item を空と読みました（入札の対象になります）: %+v", *item4)
	}

	got, err := a.FetchAssigneeValuesByItemIDs(t.Context(), []string{"item4"})
	if err != nil {
		t.Fatalf("FetchAssigneeValuesByItemIDs が失敗しました: %v", err)
	}
	if len(got) != 1 || !got[0].FromOtherField || got[0].Empty() {
		t.Errorf("ID 指定の読み取りでも使わない欄の値を見分けません: %+v", got)
	}
}

// TestFetchAssigneeValues_全部のitemをページを送って読む は、値の読み取りを確かめる。
//
// 成功条件: 1ページ2件で4件をページ送りで読み切り、値と識別子が正しいこと。
// ID 指定の読み取りは、消えた ID を省いて残りを返すこと。
func TestFetchAssigneeValues_全部のitemをページを送って読む(t *testing.T) {
	b := boardWithTwoContinuos()
	b.PageSize = 2
	a, _ := newAssigneeAdapter(t, b)
	vals, err := a.FetchAssigneeValues(t.Context())
	if err != nil {
		t.Fatalf("FetchAssigneeValues が失敗しました: %v", err)
	}
	if len(vals.Items) != 4 {
		t.Fatalf("item の数が 4 ではありません: %d", len(vals.Items))
	}
	if v := vals.Items[0]; v.ItemID != "item1" || v.OptionID != "optA" || v.Identifier != "octocat/hello-world#1" || v.IssueNodeID != "I_1" {
		t.Errorf("item1 の値が違います: %+v", v)
	}
	if !vals.Items[3].Empty() {
		t.Errorf("item4 が空と読めません: %+v", vals.Items[3])
	}

	got, err := a.FetchAssigneeValuesByItemIDs(t.Context(), []string{"item2", "gone"})
	if err != nil {
		t.Fatalf("FetchAssigneeValuesByItemIDs が失敗しました: %v", err)
	}
	if len(got) != 1 || got[0].ItemID != "item2" || got[0].OptionName != ulidB {
		t.Errorf("ID 指定の読み取りが違います: %+v", got)
	}
}

// TestSetAndClearAssigneeValue は、値の設定と消去を確かめる。
//
// 成功条件: 書いた値が入り、空にすると空になること。Status の欄には触らないこと。
func TestSetAndClearAssigneeValue(t *testing.T) {
	b := boardWithTwoContinuos()
	a, fs := newAssigneeAdapter(t, b)
	if err := a.SetAssigneeValue(t.Context(), "item4", "optA"); err != nil {
		t.Fatalf("SetAssigneeValue が失敗しました: %v", err)
	}
	if got := b.ValueOf("item4", "PVTSSF_a1"); got != "worker1_"+ulidA {
		t.Errorf("値が書けていません: %q", got)
	}
	if err := a.ClearAssigneeValue(t.Context(), "item4"); err != nil {
		t.Fatalf("ClearAssigneeValue が失敗しました: %v", err)
	}
	if got := b.ValueOf("item4", "PVTSSF_a1"); got != "" {
		t.Errorf("値が空になっていません: %q", got)
	}
	for _, r := range fs.Requests() {
		if r.Variables["fieldId"] == "PVTSSF_status" {
			t.Errorf("Status の欄へ書きました: %v", r.Variables)
		}
	}
}

// TestConsolidateOwnAssigneeOptions_同じULIDの選択肢を1つにまとめる は、受け入れ目標の 9 を確かめる。
//
// 与える情報: 自分の ULID の選択肢が3つ（古い呼び名・いまの表示名が2つ）と、他の continuo の選択肢。
// 成功条件: いまの表示名のうち一覧で先のものを残し、他の自分の選択肢の item をそこへ付け替えてから外すこと。
// 他人の選択肢と値には触らないこと。
func TestConsolidateOwnAssigneeOptions_同じULIDの選択肢を1つにまとめる(t *testing.T) {
	b := boardWithTwoContinuos()
	b.Fields[0].Options = append(b.Fields[0].Options,
		fakeAssigneeOption{ID: "optA2", Name: "worker9_" + ulidA, Color: "GRAY"},
		fakeAssigneeOption{ID: "optA3", Name: "worker9_" + ulidA, Color: "GRAY"},
	)
	b.Items[3].Values["PVTSSF_a1"] = "optA3"
	a, _ := newAssigneeAdapter(t, b)

	res, err := a.ConsolidateOwnAssigneeOptions(t.Context(), ulidA, tracker.AssigneeOptionSpec{Name: "worker9_" + ulidA})
	if err != nil {
		t.Fatalf("ConsolidateOwnAssigneeOptions が失敗しました: %v", err)
	}
	if res.Kept.ID != "optA2" || res.Added {
		t.Errorf("残す選択肢が違います: %+v", res)
	}
	if got := b.OptionIDs("PVTSSF_a1"); !slices.Equal(got, []string{"optB", "optH", "optA2"}) {
		t.Errorf("外した結果の選択肢が違います: %v", got)
	}
	for item, want := range map[string]string{"item1": "worker9_" + ulidA, "item4": "worker9_" + ulidA, "item2": ulidB, "item3": "人間の選択肢"} {
		if got := b.ValueOf(item, "PVTSSF_a1"); got != want {
			t.Errorf("%s の値 = %q、期待 %q", item, got, want)
		}
	}
}

// TestConsolidateOwnAssigneeOptions_付け替えに失敗したら外さない は、担当を外さないことを確かめる。
//
// 成功条件: 1件でも付け替えに失敗したら、どの選択肢も外さず、失敗を返すこと。
func TestConsolidateOwnAssigneeOptions_付け替えに失敗したら外さない(t *testing.T) {
	b := boardWithTwoContinuos()
	b.FailSetFor = map[string]bool{"item1": true}
	a, _ := newAssigneeAdapter(t, b)
	res, err := a.ConsolidateOwnAssigneeOptions(t.Context(), ulidA, tracker.AssigneeOptionSpec{Name: "renamed_" + ulidA})
	if err != nil {
		t.Fatalf("ConsolidateOwnAssigneeOptions が失敗しました: %v", err)
	}
	if !res.Added || len(res.Failures) != 1 || len(res.Removed) != 0 {
		t.Fatalf("結果が違います: %+v", res)
	}
	names := b.OptionNames("PVTSSF_a1")
	if !slices.Contains(names, "worker1_"+ulidA) || !slices.Contains(names, "renamed_"+ulidA) {
		t.Errorf("付け替えに失敗したのに古い選択肢を外したか、新しい選択肢がありません: %v", names)
	}
	if got := b.ValueOf("item1", "PVTSSF_a1"); got != "worker1_"+ulidA {
		t.Errorf("item1 の担当が外れました: %q", got)
	}
}

// TestCommentAuthorAssociation_RESTで読みコメントのIDで控える は、投稿者の立場の読み取りを確かめる。
//
// 成功条件: `GET /repos/{owner}/{repo}/issues/comments/{id}` を1度だけ叩き、2度目は控えから返すこと。
// 失敗は控えないこと。URL から ID を取れなければ誤りにすること。
func TestCommentAuthorAssociation_RESTで読みコメントのIDで控える(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("想定外のリクエストです: %s %s", r.Method, r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/repos/octocat/hello-world/issues/comments/123":
			_, _ = w.Write([]byte(`{"id":123,"author_association":"COLLABORATOR"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		}
	}))
	t.Cleanup(srv.Close)
	// **GraphQL の接続先の末尾の `/graphql` を落とした値が REST の根になる。**
	a, err := tracker.NewAdapter(testTrackerConfig(), srv.URL+"/graphql", "test-token", nil, nil, nil)
	if err != nil {
		t.Fatalf("NewAdapter が失敗しました: %v", err)
	}
	url := "https://github.com/octocat/hello-world/issues/7#issuecomment-123"
	for i := 0; i < 2; i++ {
		got, err := a.CommentAuthorAssociation(t.Context(), "octocat", "hello-world", url)
		if err != nil || got != "COLLABORATOR" {
			t.Fatalf("%d 回目: (%q, %v)", i+1, got, err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("同じコメントを %d 回問い合わせました（控えが効いていません）", calls.Load())
	}
	missing := "https://github.com/octocat/hello-world/issues/7#issuecomment-999"
	for i := 0; i < 2; i++ {
		if _, err := a.CommentAuthorAssociation(t.Context(), "octocat", "hello-world", missing); err == nil {
			t.Fatalf("404 なのに誤りになりません")
		}
	}
	if calls.Load() != 3 {
		t.Errorf("失敗を控えています（問い合わせ %d 回、期待 3 回）", calls.Load())
	}
	if _, err := a.CommentAuthorAssociation(t.Context(), "octocat", "hello-world", "https://github.com/x"); !tracker.IsCategory(err, tracker.CategoryInvalidConfig) {
		t.Errorf("ID の無い URL で CategoryInvalidConfig になりません: %v", err)
	}
	if !tracker.IsTrustedAssociation("collaborator") || tracker.IsTrustedAssociation("CONTRIBUTOR") {
		t.Errorf("IsTrustedAssociation の判定が違います")
	}
}
