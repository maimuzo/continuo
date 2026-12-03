package daemon_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// ===== 担当continuo の欄（issue #369） =====
//
// **test/e2e/fakegithub_test.go の偽と同じ振る舞いにする。**起動時の `PrepareAssigneeField` が
// 欄を引き・作り・自分の選択肢を足し・全部の item の値を読むので、ここが答えないと daemon は起動を止める。

// fakeAssigneeOption は担当continuo の欄の選択肢1つである。
type fakeAssigneeOption struct {
	ID, Name, Color, Description string
}

// fakeAssigneeField は担当continuo の欄の状態である。
//
// **選択肢を書く mutation の振る舞いは、2026-12-02 にテスト用のカンバンで測ったものに合わせる**
// （issue #369 の本文の「測ったこと」）。渡した `id` の選択肢は同じ `id` のまま残り、`id` の無い選択肢は
// 新しい `id` で作られ、渡されなかった選択肢は消えてその値を持つ item が空になる。
type fakeAssigneeField struct {
	mu sync.Mutex
	// FieldID は欄の ID である。空なら欄はまだ無い。
	FieldID string
	// Options は選択肢である（並び順が画面の並び順になる）。
	Options []fakeAssigneeOption
	// Values は project item の ID から選択肢の ID への写像である。
	Values map[string]string
	// nextID は ID の採番の連番である。
	nextID int
	// RefuseWrites が真なら、欄の作成と選択肢の書き込みを GraphQL の誤りで断る（GitHub Enterprise Server の古い版の真似）。
	RefuseWrites bool
}

// assigneeFieldPrefix は偽の担当continuo の欄の ID の接頭辞である（Status の欄 `PVTSSF_status` と見分ける）。
const assigneeFieldPrefix = "PVTSSF_assignee"

// gqlErr は GraphQL の誤り1件を作る。
func gqlErr(msg string) []any {
	return []any{map[string]any{"message": msg}}
}

// asString は any から文字列を取り出す（無ければ空文字）。
func asString(v any) string {
	s, _ := v.(string)
	return s
}

// respondAssignee は担当continuo の欄の問い合わせなら答える。
//
// query: 受け取った GraphQL のクエリ本文。
// vars: 受け取った変数。
// 戻り値の1〜3つ目: 種別・data・errors。
// 戻り値の4つ目: 担当continuo の欄の問い合わせなら true（偽なら他の応答へ回す）。
func (fg *fakeGitHub) respondAssignee(query string, vars map[string]any) (string, map[string]any, []any, bool) {
	fa := fg.assignee
	fa.mu.Lock()
	defer fa.mu.Unlock()
	if fa.Values == nil {
		fa.Values = map[string]string{}
	}
	switch {
	case strings.Contains(query, "assigneeFields: fields("):
		return "assignee_fields", fg.assigneeFieldsPayload(), nil, true
	case strings.Contains(query, "assigneeItems: items("):
		return "assignee_items", fg.assigneeItemsPayload(), nil, true
	case strings.Contains(query, "assigneeNodes: nodes("):
		return "assignee_by_ids", fg.assigneeByIDsPayload(vars), nil, true
	case fa.RefuseWrites && (strings.Contains(query, "createProjectV2Field") || strings.Contains(query, "updateProjectV2Field(")):
		return "assignee_write_refused", nil, gqlErr("Field 'createProjectV2Field' doesn't exist on type 'Mutation'"), true
	case strings.Contains(query, "createProjectV2Field"):
		d, e := fa.create(vars)
		return "assignee_create_field", d, e, true
	case strings.Contains(query, "updateProjectV2Field("):
		d, e := fa.update(vars)
		return "assignee_update_options", d, e, true
	case strings.Contains(query, "clearProjectV2ItemFieldValue"):
		d, e := fa.setValue(vars, true)
		return "assignee_clear_value", d, e, true
	case strings.Contains(query, "updateProjectV2ItemFieldValue") &&
		fa.FieldID != "" && vars["fieldId"] == fa.FieldID:
		d, e := fa.setValue(vars, false)
		return "assignee_set_value", d, e, true
	}
	return "", nil, nil, false
}

// newID は偽の ID を採番する。**呼ぶ側が fa.mu を持っていること。**
func (fa *fakeAssigneeField) newID(prefix string) string {
	fa.nextID++
	return fmt.Sprintf("%s%d", prefix, fa.nextID)
}

// optionByID は選択肢を ID で引く。**呼ぶ側が fa.mu を持っていること。**
func (fa *fakeAssigneeField) optionByID(id string) (fakeAssigneeOption, bool) {
	for _, o := range fa.Options {
		if o.ID == id {
			return o, true
		}
	}
	return fakeAssigneeOption{}, false
}

// assigneeFieldsPayload はカンバンの欄の一覧に答える（Status の欄と、在れば担当continuo の欄）。
func (fg *fakeGitHub) assigneeFieldsPayload() map[string]any {
	fa := fg.assignee
	nodes := []any{map[string]any{
		"__typename": "ProjectV2SingleSelectField", "id": "PVTSSF_status", "name": "Status",
		"dataType": "SINGLE_SELECT", "createdAt": "2026-01-01T00:00:00Z", "options": []any{},
	}}
	if fa.FieldID != "" {
		opts := []any{}
		for _, o := range fa.Options {
			opts = append(opts, map[string]any{"id": o.ID, "name": o.Name, "color": o.Color, "description": o.Description})
		}
		nodes = append(nodes, map[string]any{
			"__typename": "ProjectV2SingleSelectField", "id": fa.FieldID, "name": "担当continuo",
			"dataType": "SINGLE_SELECT", "createdAt": "2026-12-03T00:00:00Z", "options": opts,
		})
	}
	return map[string]any{"repositoryOwner": map[string]any{"projectV2": map[string]any{
		"id": "PVT_board", "assigneeFields": map[string]any{"nodes": nodes},
	}}}
}

// assigneeItemPayload は item 1件の担当continuo の値を組み立てる。
func (fg *fakeGitHub) assigneeItemPayload(it *boardItem) map[string]any {
	fa := fg.assignee
	var value any
	if o, ok := fa.optionByID(fa.Values[it.ItemID]); ok && fa.FieldID != "" {
		value = map[string]any{
			"__typename": "ProjectV2ItemFieldSingleSelectValue",
			"optionId":   o.ID, "name": o.Name, "field": map[string]any{"id": fa.FieldID},
		}
	}
	return map[string]any{
		"__typename": "ProjectV2Item", "id": it.ItemID, "assigneeValue": value,
		"content": map[string]any{
			"__typename": "Issue", "id": it.NodeID, "number": it.Number,
			"repository": map[string]any{"nameWithOwner": fg.Owner + "/hello-world"},
		},
	}
}

// assigneeItemsPayload はカンバンの全部の item の値に答える（1ページで返す）。
func (fg *fakeGitHub) assigneeItemsPayload() map[string]any {
	fg.mu.Lock()
	items := fg.sortedItems()
	fg.mu.Unlock()
	nodes := []any{}
	for _, it := range items {
		nodes = append(nodes, fg.assigneeItemPayload(it))
	}
	return map[string]any{"repositoryOwner": map[string]any{"projectV2": map[string]any{
		"assigneeItems": map[string]any{
			"pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil},
			"nodes":    nodes,
		},
	}}}
}

// assigneeByIDsPayload は指定した item の値に答える（見つからない ID には null を返す）。
func (fg *fakeGitHub) assigneeByIDsPayload(vars map[string]any) map[string]any {
	raw, _ := vars["ids"].([]any)
	nodes := make([]any, 0, len(raw))
	for _, v := range raw {
		id, _ := v.(string)
		fg.mu.Lock()
		it, ok := fg.items[id]
		fg.mu.Unlock()
		if !ok {
			nodes = append(nodes, nil)
			continue
		}
		nodes = append(nodes, fg.assigneeItemPayload(it))
	}
	return map[string]any{"assigneeNodes": nodes}
}

// readOptions は mutation の `options` 変数を読む。
func readOptions(vars map[string]any) []map[string]any {
	raw, _ := vars["options"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, v := range raw {
		m, _ := v.(map[string]any)
		out = append(out, m)
	}
	return out
}

// create は欄の作成に答える。
func (fa *fakeAssigneeField) create(vars map[string]any) (map[string]any, []any) {
	if fa.FieldID != "" {
		return nil, gqlErr("Name has already been taken")
	}
	fa.FieldID = fa.newID(assigneeFieldPrefix)
	fa.Options = nil
	for _, in := range readOptions(vars) {
		fa.Options = append(fa.Options, fakeAssigneeOption{
			ID: fa.newID("aopt"), Name: asString(in["name"]), Color: asString(in["color"]),
			Description: asString(in["description"]),
		})
	}
	return map[string]any{"createProjectV2Field": map[string]any{
		"projectV2Field": map[string]any{"id": fa.FieldID},
	}}, nil
}

// update は選択肢の書き込みに答える（**渡されなかった選択肢は消え、その値は空になる**）。
func (fa *fakeAssigneeField) update(vars map[string]any) (map[string]any, []any) {
	if fa.FieldID == "" || vars["fieldId"] != fa.FieldID {
		return nil, gqlErr("Could not resolve to a node with the global id of " + asString(vars["fieldId"]))
	}
	var next []fakeAssigneeOption
	keep := map[string]bool{}
	for _, in := range readOptions(vars) {
		id := asString(in["id"])
		if id != "" {
			if _, ok := fa.optionByID(id); !ok {
				return nil, gqlErr("The single select option Id does not belong to the field: " + id)
			}
		} else {
			id = fa.newID("aopt")
		}
		keep[id] = true
		next = append(next, fakeAssigneeOption{
			ID: id, Name: asString(in["name"]), Color: asString(in["color"]), Description: asString(in["description"]),
		})
	}
	fa.Options = next
	for item, opt := range fa.Values {
		if !keep[opt] {
			delete(fa.Values, item)
		}
	}
	return map[string]any{"updateProjectV2Field": map[string]any{
		"projectV2Field": map[string]any{"id": fa.FieldID},
	}}, nil
}

// setValue は item 1件の値の書き込みと消去に答える。
func (fa *fakeAssigneeField) setValue(vars map[string]any, clear bool) (map[string]any, []any) {
	itemID := asString(vars["itemId"])
	if fa.FieldID == "" || vars["fieldId"] != fa.FieldID {
		return nil, gqlErr("Could not resolve to a field")
	}
	if clear {
		delete(fa.Values, itemID)
		return map[string]any{"clearProjectV2ItemFieldValue": map[string]any{
			"projectV2Item": map[string]any{"id": itemID},
		}}, nil
	}
	optionID := asString(vars["optionId"])
	if _, ok := fa.optionByID(optionID); !ok {
		return nil, gqlErr("The single select option Id does not belong to the field: " + optionID)
	}
	fa.Values[itemID] = optionID
	return map[string]any{"updateProjectV2ItemFieldValue": map[string]any{
		"projectV2Item": map[string]any{"id": itemID},
	}}, nil
}

// AssigneeValueOf は item の担当continuo の値（選択肢の名前）を返す。空なら空文字。
//
// itemID: project item の ID。
func (fg *fakeGitHub) AssigneeValueOf(itemID string) string {
	fa := fg.assignee
	fa.mu.Lock()
	defer fa.mu.Unlock()
	if o, ok := fa.optionByID(fa.Values[itemID]); ok {
		return o.Name
	}
	return ""
}

// handleREST は REST の `GET /repos/{owner}/{repo}/issues/comments/{id}` に答える（issue #369）。
//
// **偽のコメントは全部、持ち主が書いたものとして `OWNER` を返す**（relay 専用の問い合わせと同じ）。
//
// w: 応答の書き出し先。
// r: 受け取ったリクエスト。
func (fg *fakeGitHub) handleREST(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	w.Header().Set("Content-Type", "application/json")
	// repos / {owner} / {repo} / issues / comments / {id}
	if len(parts) != 6 || parts[0] != "repos" || parts[3] != "issues" || parts[4] != "comments" {
		fg.noteQuery("rest_unknown")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		return
	}
	fg.noteQuery("rest_comment")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": parts[5], "user": map[string]any{"login": "agent"}, "author_association": "OWNER",
	})
}

// noteQuery は受け取った問い合わせの種別を記録する。
func (fg *fakeGitHub) noteQuery(kind string) {
	fg.mu.Lock()
	fg.queries = append(fg.queries, kind)
	fg.mu.Unlock()
	fg.timeline.note("gql." + kind)
}
