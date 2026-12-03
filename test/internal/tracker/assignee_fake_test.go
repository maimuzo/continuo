package tracker_test

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/maimuzo/continuo/internal/tracker"
)

// このファイルは、担当continuo の欄を持つカンバンを覚えて答える偽の GraphQL である（issue #369）。
//
// **選択肢を書く mutation の振る舞いは、2026-12-02 にテスト用のカンバンで測ったものに合わせる**
// （issue #369 の本文の「測ったこと」）。
//   - 渡した `id` の選択肢は、同じ `id` のまま残る（値も残る）
//   - `id` の無い選択肢は、新しい `id` で作られる
//   - 渡されなかった選択肢は消え、その値を持っていた item は空になる
//     （`id` を添えずに足すと、既存の選択肢が全部作り直されて値が全部消える、を再現する）
//   - 渡した `id` がもう無ければ、誤りを返す（実機でどうなるかは測っていない。計画では
//     「断られる」前提で、読み直して1回だけ書き直す）

// fakeAssigneeOption は偽の選択肢である。
type fakeAssigneeOption struct {
	ID, Name, Color, Description string
}

// fakeAssigneeField は偽の欄である。
type fakeAssigneeField struct {
	ID        string
	Name      string
	DataType  string
	CreatedAt string
	Options   []fakeAssigneeOption
}

// fakeAssigneeItem は偽の item である。
type fakeAssigneeItem struct {
	ID          string
	IssueNodeID string
	Repo        string
	Number      int
	// Values は欄の ID から選択肢の ID への写像である。
	Values map[string]string
}

// fakeAssigneeBoard は担当continuo の欄を持つ偽のカンバンである。
type fakeAssigneeBoard struct {
	mu        sync.Mutex
	ProjectID string
	Fields    []*fakeAssigneeField
	Items     []*fakeAssigneeItem
	// PageSize は全部の item を読む問い合わせの1ページの件数である（0 なら100）。
	PageSize int
	// RefuseUpdate が真なら、選択肢を書く mutation を常に断る（GHES で書けない、の再現）。
	RefuseUpdate bool
	// RefuseCreate が真なら、欄を作る mutation を常に断る。
	RefuseCreate bool
	// BeforeUpdate は選択肢を書く mutation を受けたとき、適用する前に呼ばれる（n は何回目か）。
	// 別の continuo が先に書いた、を作るのに使う。
	BeforeUpdate func(b *fakeAssigneeBoard, n int)
	// AfterUpdate は選択肢を書く mutation を適用したあとに呼ばれる。
	// 別の continuo が古い一覧で後から書いた、を作るのに使う。
	AfterUpdate func(b *fakeAssigneeBoard, n int)
	// FailSetFor は、値を書く mutation を断る item の ID である。
	FailSetFor map[string]bool

	nextID  int
	updates int
	// UpdateInputs は選択肢を書く mutation が受け取った選択肢の一覧（呼ばれた順）である。
	UpdateInputs [][]map[string]any
	// Calls は受け取った問い合わせの種別（呼ばれた順）である。
	Calls []string
}

// newID は偽の ID を採番する。
func (b *fakeAssigneeBoard) newID(prefix string) string {
	b.nextID++
	return fmt.Sprintf("%s%d", prefix, b.nextID)
}

// fieldByID は欄を ID で引く。
func (b *fakeAssigneeBoard) fieldByID(id string) *fakeAssigneeField {
	for _, f := range b.Fields {
		if f.ID == id {
			return f
		}
	}
	return nil
}

// fieldByName は名前で欄を引く（一覧で先のもの。`fieldValueByName` の真似）。
func (b *fakeAssigneeBoard) fieldByName(name string) *fakeAssigneeField {
	for _, f := range b.Fields {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// item は item を ID で引く。
func (b *fakeAssigneeBoard) item(id string) *fakeAssigneeItem {
	for _, it := range b.Items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

// RemoveOption は選択肢を外し、その値を持つ item を空にする（別の continuo か人間が外した、の再現）。
// **呼ぶ側がロックを持っていること**（BeforeUpdate / AfterUpdate の中で呼ぶ）。
func (b *fakeAssigneeBoard) RemoveOption(fieldID, optionID string) {
	f := b.fieldByID(fieldID)
	if f == nil {
		return
	}
	kept := f.Options[:0:0]
	for _, o := range f.Options {
		if o.ID != optionID {
			kept = append(kept, o)
		}
	}
	f.Options = kept
	for _, it := range b.Items {
		if it.Values[fieldID] == optionID {
			delete(it.Values, fieldID)
		}
	}
}

// ValueOf は item の値（選択肢の名前）を返す。空なら空文字。
func (b *fakeAssigneeBoard) ValueOf(itemID, fieldID string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.item(itemID)
	f := b.fieldByID(fieldID)
	if it == nil || f == nil {
		return ""
	}
	id := it.Values[fieldID]
	for _, o := range f.Options {
		if o.ID == id {
			return o.Name
		}
	}
	return ""
}

// OptionIDs は欄の選択肢の ID を一覧の順に返す。
func (b *fakeAssigneeBoard) OptionIDs(fieldID string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	f := b.fieldByID(fieldID)
	if f == nil {
		return nil
	}
	var out []string
	for _, o := range f.Options {
		out = append(out, o.ID)
	}
	return out
}

// OptionNames は欄の選択肢の名前を一覧の順に返す。
func (b *fakeAssigneeBoard) OptionNames(fieldID string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	f := b.fieldByID(fieldID)
	if f == nil {
		return nil
	}
	var out []string
	for _, o := range f.Options {
		out = append(out, o.Name)
	}
	return out
}

// respond は1件の GraphQL リクエストに答える（newFakeGraphQLServer へ渡す）。
func (b *fakeAssigneeBoard) respond(_ int, req capturedRequest) fakeGraphQLResponse {
	b.mu.Lock()
	defer b.mu.Unlock()
	q := req.Query
	switch {
	case strings.Contains(q, "createProjectV2Field"):
		b.Calls = append(b.Calls, "create")
		return b.create(req.Variables)
	case strings.Contains(q, "updateProjectV2Field("):
		b.Calls = append(b.Calls, "update_options")
		return b.update(req.Variables)
	case strings.Contains(q, "clearProjectV2ItemFieldValue"):
		b.Calls = append(b.Calls, "clear")
		return b.setValue(req.Variables, true)
	case strings.Contains(q, "updateProjectV2ItemFieldValue"):
		b.Calls = append(b.Calls, "set")
		return b.setValue(req.Variables, false)
	case strings.Contains(q, "assigneeFields: fields("):
		b.Calls = append(b.Calls, "fields")
		return dataResponse(b.fieldsPayload())
	case strings.Contains(q, "assigneeItems: items("):
		b.Calls = append(b.Calls, "items")
		return dataResponse(b.itemsPayload(req.Variables))
	case strings.Contains(q, "assigneeNodes: nodes("):
		b.Calls = append(b.Calls, "by_ids")
		return b.byIDsPayload(req.Variables)
	}
	b.Calls = append(b.Calls, "unknown")
	return gqlError("UNKNOWN", "偽の GraphQL が知らない問い合わせです")
}

// gqlError は GraphQL の誤りの応答を作る。
func gqlError(typ, msg string) fakeGraphQLResponse {
	return fakeGraphQLResponse{Body: map[string]any{
		"data":   nil,
		"errors": []any{map[string]any{"type": typ, "message": msg}},
	}}
}

func (b *fakeAssigneeBoard) fieldsPayload() map[string]any {
	nodes := []any{}
	for _, f := range b.Fields {
		dt := f.DataType
		if dt == "" {
			dt = "SINGLE_SELECT"
		}
		typename := "ProjectV2SingleSelectField"
		if dt != "SINGLE_SELECT" {
			typename = "ProjectV2Field"
		}
		n := map[string]any{"__typename": typename, "id": f.ID, "name": f.Name, "dataType": dt}
		if f.CreatedAt != "" {
			n["createdAt"] = f.CreatedAt
		}
		if typename == "ProjectV2SingleSelectField" {
			opts := []any{}
			for _, o := range f.Options {
				opts = append(opts, map[string]any{
					"id": o.ID, "name": o.Name, "color": o.Color, "description": o.Description,
				})
			}
			n["options"] = opts
		}
		nodes = append(nodes, n)
	}
	// Status の欄も並べておく（名前で絞っていることを確かめる）。
	nodes = append(nodes, map[string]any{
		"__typename": "ProjectV2SingleSelectField", "id": "PVTSSF_status", "name": "Status",
		"dataType": "SINGLE_SELECT", "options": []any{map[string]any{"id": "s1", "name": "Ready"}},
	})
	return map[string]any{"repositoryOwner": map[string]any{"projectV2": map[string]any{
		"id": b.ProjectID, "assigneeFields": map[string]any{"nodes": nodes},
	}}}
}

func (b *fakeAssigneeBoard) itemPayload(it *fakeAssigneeItem) map[string]any {
	var value any
	if f := b.fieldByName(tracker.AssigneeFieldName); f != nil {
		if id, ok := it.Values[f.ID]; ok {
			for _, o := range f.Options {
				if o.ID == id {
					value = map[string]any{
						"__typename": "ProjectV2ItemFieldSingleSelectValue",
						"optionId":   o.ID, "name": o.Name, "field": map[string]any{"id": f.ID},
					}
				}
			}
		}
	}
	return map[string]any{
		"__typename":    "ProjectV2Item",
		"id":            it.ID,
		"assigneeValue": value,
		"content": map[string]any{
			"__typename": "Issue", "id": it.IssueNodeID, "number": it.Number,
			"repository": map[string]any{"nameWithOwner": it.Repo},
		},
	}
}

func (b *fakeAssigneeBoard) itemsPayload(vars map[string]any) map[string]any {
	size := b.PageSize
	if size <= 0 {
		size = 100
	}
	start := 0
	if after, _ := vars["after"].(string); after != "" {
		start, _ = strconv.Atoi(after)
	}
	end := start + size
	if end > len(b.Items) {
		end = len(b.Items)
	}
	nodes := []any{}
	for _, it := range b.Items[start:end] {
		nodes = append(nodes, b.itemPayload(it))
	}
	hasNext := end < len(b.Items)
	var cursor any
	if hasNext {
		cursor = strconv.Itoa(end)
	}
	return map[string]any{"repositoryOwner": map[string]any{"projectV2": map[string]any{
		"assigneeItems": map[string]any{
			"pageInfo": map[string]any{"hasNextPage": hasNext, "endCursor": cursor},
			"nodes":    nodes,
		},
	}}}
}

func (b *fakeAssigneeBoard) byIDsPayload(vars map[string]any) fakeGraphQLResponse {
	raw, _ := vars["ids"].([]any)
	nodes := []any{}
	missing := false
	for _, v := range raw {
		id, _ := v.(string)
		it := b.item(id)
		if it == nil {
			nodes = append(nodes, nil)
			missing = true
			continue
		}
		nodes = append(nodes, b.itemPayload(it))
	}
	body := map[string]any{"data": map[string]any{"assigneeNodes": nodes}}
	if missing {
		body["errors"] = []any{map[string]any{"type": "NOT_FOUND", "message": "Could not resolve to a node"}}
	}
	return fakeGraphQLResponse{Body: body}
}

// readOptionInputs は mutation の `options` 変数を読む。
func readOptionInputs(vars map[string]any) []map[string]any {
	raw, _ := vars["options"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, v := range raw {
		m, _ := v.(map[string]any)
		out = append(out, m)
	}
	return out
}

func (b *fakeAssigneeBoard) create(vars map[string]any) fakeGraphQLResponse {
	if b.RefuseCreate {
		return gqlError("FORBIDDEN", "Resource not accessible by integration")
	}
	name, _ := vars["name"].(string)
	f := &fakeAssigneeField{ID: b.newID("PVTSSF_a"), Name: name, CreatedAt: "2026-12-03T00:00:00Z"}
	for _, in := range readOptionInputs(vars) {
		f.Options = append(f.Options, fakeAssigneeOption{
			ID: b.newID("opt"), Name: str(in["name"]), Color: str(in["color"]), Description: str(in["description"]),
		})
	}
	b.Fields = append(b.Fields, f)
	return dataResponse(map[string]any{"createProjectV2Field": map[string]any{
		"projectV2Field": map[string]any{"id": f.ID},
	}})
}

func (b *fakeAssigneeBoard) update(vars map[string]any) fakeGraphQLResponse {
	b.updates++
	n := b.updates
	inputs := readOptionInputs(vars)
	b.UpdateInputs = append(b.UpdateInputs, inputs)
	if b.BeforeUpdate != nil {
		b.BeforeUpdate(b, n)
	}
	if b.RefuseUpdate {
		return gqlError("", "Argument 'id' on InputObject 'ProjectV2SingleSelectFieldOptionInput' is not defined")
	}
	fieldID, _ := vars["fieldId"].(string)
	f := b.fieldByID(fieldID)
	if f == nil {
		return gqlError("NOT_FOUND", "Could not resolve to a node with the global id of "+fieldID)
	}
	byID := map[string]fakeAssigneeOption{}
	for _, o := range f.Options {
		byID[o.ID] = o
	}
	var next []fakeAssigneeOption
	for _, in := range inputs {
		id := str(in["id"])
		if id != "" {
			if _, ok := byID[id]; !ok {
				return gqlError("", "The single select option Id does not belong to the field: "+id)
			}
		} else {
			id = b.newID("opt")
		}
		next = append(next, fakeAssigneeOption{
			ID: id, Name: str(in["name"]), Color: str(in["color"]), Description: str(in["description"]),
		})
	}
	keep := map[string]bool{}
	for _, o := range next {
		keep[o.ID] = true
	}
	f.Options = next
	// **渡されなかった選択肢の値は消える。**
	for _, it := range b.Items {
		if id, ok := it.Values[fieldID]; ok && !keep[id] {
			delete(it.Values, fieldID)
		}
	}
	if b.AfterUpdate != nil {
		b.AfterUpdate(b, n)
	}
	return dataResponse(map[string]any{"updateProjectV2Field": map[string]any{
		"projectV2Field": map[string]any{"id": fieldID},
	}})
}

func (b *fakeAssigneeBoard) setValue(vars map[string]any, clear bool) fakeGraphQLResponse {
	itemID := str(vars["itemId"])
	fieldID := str(vars["fieldId"])
	it := b.item(itemID)
	f := b.fieldByID(fieldID)
	if it == nil || f == nil {
		return gqlError("NOT_FOUND", "item か欄が見つかりません")
	}
	if b.FailSetFor[itemID] {
		return gqlError("", "偽の GraphQL が値の書き込みを断りました")
	}
	if it.Values == nil {
		it.Values = map[string]string{}
	}
	if clear {
		delete(it.Values, fieldID)
		return dataResponse(map[string]any{"clearProjectV2ItemFieldValue": map[string]any{
			"projectV2Item": map[string]any{"id": itemID},
		}})
	}
	optionID := str(vars["optionId"])
	found := false
	for _, o := range f.Options {
		if o.ID == optionID {
			found = true
		}
	}
	if !found {
		return gqlError("", "選択肢が見つかりません: "+optionID)
	}
	it.Values[fieldID] = optionID
	return dataResponse(map[string]any{"updateProjectV2ItemFieldValue": map[string]any{
		"projectV2Item": map[string]any{"id": itemID},
	}})
}

// str は any から文字列を取り出す（無ければ空文字）。
func str(v any) string {
	s, _ := v.(string)
	return s
}

// newAssigneeAdapter は偽のカンバンへ向いた Adapter を作る（Bootstrap は通さない。担当continuo の
// 欄の関数は Bootstrap に頼らない）。
func newAssigneeAdapter(t *testing.T, b *fakeAssigneeBoard) (*tracker.Adapter, *fakeGraphQLServer) {
	t.Helper()
	fs := newFakeGraphQLServer(t, b.respond)
	a, err := tracker.NewAdapter(testTrackerConfig(), fs.URL(), "test-token", nil, nil, nil)
	if err != nil {
		t.Fatalf("NewAdapter が失敗した: %v", err)
	}
	return a, fs
}
