package e2e_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/maimuzo/continuo/internal/config"
	"github.com/maimuzo/continuo/internal/tracker"
)

// fakeGitHub は GitHub の GraphQL API の代わりに使う偽のサーバである。
//
// **本番のカンバン（project #3）へは1リクエストも送らない。**continuo は環境変数
// `CONTINUO_GITHUB_GRAPHQL_ENDPOINT` でここへ向く。
//
// **状態はテスト用gh mock と共有する。**返す中身も書き込む先も board.json であり、
// `gh project item-add` で足した issue はここから見えるし、
// ここで書き換えた Status は次の `gh project item-list` に出る。
type fakeGitHub struct {
	// URL は偽サーバのエンドポイントである。
	URL string
	// BoardPath は読み書きするカンバンの JSON の絶対パスである。
	BoardPath string
	// Queries は受け取ったクエリの種別の記録である。
	Queries *queryLog
	// Assignee は担当continuo の欄の状態である（issue #369）。
	//
	// **カンバンの JSON（board.json）には載せない。**テスト用gh mock は担当continuo の欄を
	// 読み書きしないので、テストのプロセスの中だけで持つ。
	Assignee *fakeAssigneeField
}

// newFakeGitHub はテスト用GraphQL mockを1本立てる。
//
// t: 呼び出し元のテスト。後始末を t.Cleanup に登録する。
// boardPath: 読み書きするカンバンの JSON の絶対パス。
// 戻り値: 起動した偽サーバ。
func newFakeGitHub(t *testing.T, boardPath string) *fakeGitHub {
	t.Helper()
	fg := &fakeGitHub{BoardPath: boardPath, Queries: &queryLog{}, Assignee: &fakeAssigneeField{}}
	srv := httptest.NewServer(http.HandlerFunc(fg.handle))
	t.Cleanup(srv.Close)
	fg.URL = srv.URL
	return fg
}

// handle は1件の GraphQL リクエストに答える。
//
// **応答の組み立てはカンバンのロックを取ったまま行う。**テスト用gh mock（別プロセス）が
// 同時に書き換えていても、途中の状態を返さないようにするためである。
//
// w: 応答の書き出し先。
// r: 受け取ったリクエスト。
func (fg *fakeGitHub) handle(w http.ResponseWriter, r *http.Request) {
	// **REST は GET で来る**（コメントの投稿者の立場。issue #369）。GraphQL は POST だけである。
	if r.Method == http.MethodGet {
		fg.handleREST(w, r)
		return
	}
	var req struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	var (
		kind    string
		data    map[string]any
		gqlErrs []any
	)
	err := withBoardFile(fg.BoardPath, func(b *ghBoard) error {
		// **担当continuo の欄の問い合わせを先に見る**（issue #369）。値を書く mutation は Status と
		// 同じ文なので、欄の ID で見分ける。
		if k, d, e, ok := fg.Assignee.respond(b, req.Query, req.Variables); ok {
			kind, data, gqlErrs = k, d, e
			return nil
		}
		kind, data, gqlErrs = respond(b, req.Query, req.Variables)
		return nil
	})
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"fake board unavailable"}`))
		return
	}
	fg.Queries.note(kind)

	w.Header().Set("Content-Type", "application/json")
	// **errors があるときは data を返さない。**本物の GitHub もそう返す。
	if len(gqlErrs) > 0 {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": nil, "errors": gqlErrs})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

// respond はクエリの種別を判別して応答の data を組み立てる。
//
// **判別はクエリ本文の断片で行う**（internal/tracker/query.go の各テンプレートに対応する）。
//
// b: いまのカンバン。書き込み系のクエリではここを書き換える。
// query: 受け取った GraphQL のクエリ本文。
// vars: 受け取った変数。
// 戻り値の1つ目: クエリの種別（記録に使う名前）。
// 戻り値の2つ目: 応答の data。
// 戻り値の3つ目: 応答の errors（空なら data を返す）。
func respond(b *ghBoard, query string, vars map[string]any) (string, map[string]any, []any) {
	switch {
	case strings.Contains(query, "field(name: $statusField)"):
		// **綴りが違うフィールド名には NOT_FOUND を返す。**本物の GitHub と同じ挙動であり、
		// docs/trying_it_out.md の段2 と段6 が載せている `✗ カンバン` の出力はこれで出る。
		if name, ok := vars["statusField"].(string); ok && name != b.StatusField {
			return "bootstrap", nil, fieldNotFoundErrors(name)
		}
		return "bootstrap", bootstrapPayload(b), nil
	case strings.Contains(query, "workflows(first:"):
		// **カンバンの自動化は1件も無いことにする**（`continuo doctor` の見出し語 `自動化`）。
		// **`workflows` ごと落とすと「読めなかった」になり、`!` が出る。**
		return "workflows", map[string]any{
			"repositoryOwner": map[string]any{
				"projectV2": map[string]any{"workflows": map[string]any{"nodes": []any{}}},
			},
		}, nil
	case strings.Contains(query, "nodes(ids: $ids)"):
		return "by_ids", itemsByIDs(b, vars), nil
	case strings.Contains(query, "items(first: 100"):
		q, _ := vars["q"].(string)
		return "items", itemsByQuery(b, q), nil
	case strings.Contains(query, "updateProjectV2ItemFieldValue"):
		return "update_status", updateStatusPayload(b, vars), nil
	case strings.Contains(query, "comments(first: $first") && strings.Contains(query, "authorAssociation"):
		// **relay 専用の問い合わせ**（設計 3-85。issue #246）。共用の問い合わせと別に数える。
		return "relay_comments", relayCommentsPayload(b, vars), nil
	case strings.Contains(query, "comments(first: $first"):
		return "comments", commentsPayload(b, vars), nil
	case strings.Contains(query, "addComment"):
		return "add_comment", addCommentPayload(b, vars), nil
	case strings.Contains(query, "viewer {"):
		return "viewer", viewerPayload(b), nil
	case strings.Contains(query, "addAssigneesToAssignable"):
		return "add_assignees", changeAssigneesPayload(b, vars, "addAssigneesToAssignable", true), nil
	case strings.Contains(query, "removeAssigneesFromAssignable"):
		return "remove_assignees", changeAssigneesPayload(b, vars, "removeAssigneesFromAssignable", false), nil
	default:
		return "unknown", map[string]any{}, nil
	}
}

// ===== 担当continuo の欄（issue #369） =====

// fakeAssigneeOption は担当continuo の欄の選択肢1つである。
type fakeAssigneeOption struct {
	ID, Name, Color, Description string
}

// fakeAssigneeField は担当continuo の欄の状態である。
//
// **選択肢を書く mutation の振る舞いは、2026-12-02 にテスト用のカンバンで測ったものに合わせる**
// （issue #369 の本文の「測ったこと」）。渡した `id` の選択肢は同じ `id` のまま残り、`id` の無い選択肢は
// 新しい `id` で作られ、渡されなかった選択肢は消えてその値を持つ item が空になる
// （`id` を添えずに足すと、値が全部消える、を再現する）。渡した `id` がもう無ければ誤りを返す。
type fakeAssigneeField struct {
	mu sync.Mutex
	// FieldID は欄の ID である。空なら欄はまだ無い。
	FieldID string
	// Options は選択肢である（並び順が画面の並び順になる）。
	Options []fakeAssigneeOption
	// Values は project item の ID から選択肢の ID への写像である。
	Values map[string]string
	// RefuseWrites が真なら、欄の作成と選択肢の書き込みを断る（GitHub Enterprise Server で書けない、の再現）。
	RefuseWrites bool
	// nextID は ID の採番の連番である。
	nextID int
}

// assigneeFieldPrefix は偽の担当continuo の欄の ID の接頭辞である（Status の欄 `PVTSSF_status` と見分ける）。
const assigneeFieldPrefix = "PVTSSF_assignee"

// respond は担当continuo の欄の問い合わせなら答える（internal/tracker の assignee_field.go と
// assignee_options.go の各問い合わせに対応する）。
//
// b: いまのカンバン（item の一覧に使う。書き換えない）。
// query: 受け取った GraphQL のクエリ本文。
// vars: 受け取った変数。
// 戻り値の1〜3つ目: respond と同じ（種別・data・errors）。
// 戻り値の4つ目: 担当continuo の欄の問い合わせなら true（偽なら他の応答へ回す）。
func (fa *fakeAssigneeField) respond(b *ghBoard, query string, vars map[string]any) (string, map[string]any, []any, bool) {
	fa.mu.Lock()
	defer fa.mu.Unlock()
	if fa.Values == nil {
		fa.Values = map[string]string{}
	}
	switch {
	case strings.Contains(query, "assigneeFields: fields("):
		return "assignee_fields", fa.fieldsPayload(b), nil, true
	case strings.Contains(query, "assigneeItems: items("):
		return "assignee_items", fa.itemsPayload(b), nil, true
	case strings.Contains(query, "assigneeNodes: nodes("):
		return "assignee_by_ids", fa.byIDsPayload(b, vars), nil, true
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

// gqlErr は GraphQL の誤り1件を作る。
func gqlErr(msg string) []any {
	return []any{map[string]any{"message": msg}}
}

// newID は偽の ID を採番する。
func (fa *fakeAssigneeField) newID(prefix string) string {
	fa.nextID++
	return fmt.Sprintf("%s%d", prefix, fa.nextID)
}

// optionByID は選択肢を ID で引く。
func (fa *fakeAssigneeField) optionByID(id string) (fakeAssigneeOption, bool) {
	for _, o := range fa.Options {
		if o.ID == id {
			return o, true
		}
	}
	return fakeAssigneeOption{}, false
}

// fieldsPayload はカンバンの欄の一覧に答える（Status の欄と、在れば担当continuo の欄）。
func (fa *fakeAssigneeField) fieldsPayload(b *ghBoard) map[string]any {
	nodes := []any{map[string]any{
		"__typename": "ProjectV2SingleSelectField", "id": "PVTSSF_status", "name": b.StatusField,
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
		"id": b.ProjectID, "assigneeFields": map[string]any{"nodes": nodes},
	}}}
}

// itemPayload は item 1件の担当continuo の値を組み立てる。
func (fa *fakeAssigneeField) itemPayload(is *ghIssue) map[string]any {
	var value any
	if o, ok := fa.optionByID(fa.Values[is.ItemID]); ok && fa.FieldID != "" {
		value = map[string]any{
			"__typename": "ProjectV2ItemFieldSingleSelectValue",
			"optionId":   o.ID, "name": o.Name, "field": map[string]any{"id": fa.FieldID},
		}
	}
	return map[string]any{
		"__typename": "ProjectV2Item", "id": is.ItemID, "assigneeValue": value,
		"content": map[string]any{
			"__typename": "Issue", "id": is.NodeID, "number": is.Number,
			"repository": map[string]any{"nameWithOwner": is.Repo},
		},
	}
}

// itemsPayload はカンバンの全部の item の値に答える（1ページで返す）。
func (fa *fakeAssigneeField) itemsPayload(b *ghBoard) map[string]any {
	nodes := []any{}
	for _, is := range b.onBoard() {
		nodes = append(nodes, fa.itemPayload(is))
	}
	return map[string]any{"repositoryOwner": map[string]any{"projectV2": map[string]any{
		"assigneeItems": map[string]any{
			"pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil},
			"nodes":    nodes,
		},
	}}}
}

// byIDsPayload は指定した item の値に答える（見つからない ID には null を返す）。
func (fa *fakeAssigneeField) byIDsPayload(b *ghBoard, vars map[string]any) map[string]any {
	raw, _ := vars["ids"].([]any)
	nodes := make([]any, 0, len(raw))
	for _, v := range raw {
		id, _ := v.(string)
		is := b.findIssueByItemID(id)
		if is == nil {
			nodes = append(nodes, nil)
			continue
		}
		nodes = append(nodes, fa.itemPayload(is))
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

// asString は any から文字列を取り出す（無ければ空文字）。
func asString(v any) string {
	s, _ := v.(string)
	return s
}

// create は欄の作成に答える。
func (fa *fakeAssigneeField) create(vars map[string]any) (map[string]any, []any) {
	if fa.RefuseWrites {
		return nil, gqlErr("Resource not accessible by integration")
	}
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
	if fa.RefuseWrites {
		return nil, gqlErr("Argument 'id' on InputObject 'ProjectV2SingleSelectFieldOptionInput' is not defined")
	}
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

// ValueOf は item の担当continuo の値（選択肢の名前）を返す。空なら空文字。
//
// itemID: project item の ID。
func (fa *fakeAssigneeField) ValueOf(itemID string) string {
	fa.mu.Lock()
	defer fa.mu.Unlock()
	if o, ok := fa.optionByID(fa.Values[itemID]); ok {
		return o.Name
	}
	return ""
}

// SetValueByName は人間が画面で担当continuo を選ぶ操作の代わりである（選択肢は名前で指す）。
//
// itemID: project item の ID。
// name: 選択肢の名前。空なら値を空にする。
// 戻り値: その名前の選択肢が無ければ false。
func (fa *fakeAssigneeField) SetValueByName(itemID, name string) bool {
	fa.mu.Lock()
	defer fa.mu.Unlock()
	if fa.Values == nil {
		fa.Values = map[string]string{}
	}
	if name == "" {
		delete(fa.Values, itemID)
		return true
	}
	for _, o := range fa.Options {
		if o.Name == name {
			fa.Values[itemID] = o.ID
			return true
		}
	}
	return false
}

// handleREST は REST の `GET /repos/{owner}/{repo}/issues/comments/{id}` に答える（issue #369）。
//
// **`{id}` はコメントのノード ID `IC_<数>` の数である。**投稿者の立場は、relay 専用の問い合わせと同じく、
// カンバンの持ち主（gh の持ち主）が書いたものを `OWNER`、それ以外を `NONE` とする。
//
// w: 応答の書き出し先。
// r: 受け取ったリクエスト。
func (fg *fakeGitHub) handleREST(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	// repos / {owner} / {repo} / issues / comments / {id}
	if len(parts) != 6 || parts[0] != "repos" || parts[3] != "issues" || parts[4] != "comments" {
		fg.Queries.note("rest_unknown")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		return
	}
	fg.Queries.note("rest_comment")
	want := "IC_" + parts[5]
	var (
		found    bool
		author   string
		boardErr error
		login    string
	)
	boardErr = withBoardFile(fg.BoardPath, func(b *ghBoard) error {
		login = b.Login
		for _, list := range b.Comments {
			for _, c := range list {
				if c.ID == want {
					found, author = true, c.Author
				}
			}
		}
		return nil
	})
	if boardErr != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if !found {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		return
	}
	association := "NONE"
	if author == login {
		association = "OWNER"
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": parts[5], "user": map[string]any{"login": author}, "author_association": association,
	})
}

// TestE2E_偽のGraphQLが担当continuoの欄とRESTの立場に答える は、テスト用GraphQL mock に足した
// 担当continuo の欄と REST の立場を、本物の tracker の部品から叩いて確かめる（issue #369）。
//
// 目的: 後の段（continuo の組み込み）の e2e が、この偽を土台にできること。
// 与える情報: 既に issue が1件載っている偽のカンバン（担当continuo の欄はまだ無い）。
// 成功条件:
//   - 選択肢を足すと欄が作られ、値を書けること
//   - 別の continuo の選択肢を足しても、前の値が残ること（id を渡しているので消えない）
//   - id を添えずに選択肢を渡すと、値が消えること（偽が実測の振る舞いを再現している）
//   - 値を空にできること
//   - REST でコメントの投稿者の立場を読めること
func TestE2E_偽のGraphQLが担当continuoの欄とRESTの立場に答える(t *testing.T) {
	root, err := os.MkdirTemp("", "ce2ea")
	if err != nil {
		t.Fatalf("一時ディレクトリを作れません: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	bd := newBoardFile(t, boardPathIn(root), "octofake", "sandbox")
	fg := newFakeGitHub(t, bd.Path)

	cfg := config.TrackerConfig{
		Kind: tracker.KindGitHubProjectsV2,
		Provider: config.TrackerProviderConfig{
			Owner: "octofake", ProjectNumber: 7, StatusField: "Status", TokenSource: "gh_auth",
		},
	}
	a, err := tracker.NewAdapter(cfg, fg.URL, "test-token", nil, nil, nil)
	if err != nil {
		t.Fatalf("NewAdapter が失敗しました: %v", err)
	}
	ctx := t.Context()
	const nameA = "worker1_01JF3Z8Q4W5N6P7R8S9T0V1X2Y"
	const nameB = "01JG000000000000000000K7MZ"

	w, err := a.ApplyAssigneeOptions(ctx, tracker.AssigneeOptionChange{Add: []tracker.AssigneeOptionSpec{{Name: nameA}}})
	if err != nil || !w.Created {
		t.Fatalf("欄を作れません: created=%v err=%v", w.Created, err)
	}
	if err := a.SetAssigneeValue(ctx, "PVTI_item1", w.AddedOptionID(nameA)); err != nil {
		t.Fatalf("値を書けません: %v", err)
	}
	if got := fg.Assignee.ValueOf("PVTI_item1"); got != nameA {
		t.Fatalf("値が書けていません: %q", got)
	}

	if _, err := a.ApplyAssigneeOptions(ctx, tracker.AssigneeOptionChange{Add: []tracker.AssigneeOptionSpec{{Name: nameB}}}); err != nil {
		t.Fatalf("2つ目の選択肢を足せません: %v", err)
	}
	if got := fg.Assignee.ValueOf("PVTI_item1"); got != nameA {
		t.Fatalf("選択肢を足したら既存の値が消えました: %q", got)
	}
	vals, err := a.FetchAssigneeValues(ctx)
	if err != nil || len(vals.Items) != 1 || vals.Items[0].OptionName != nameA || vals.Items[0].Identifier != "octofake/sandbox#1" {
		t.Fatalf("全部の item の値の読み取りが違います: %+v err=%v", vals.Items, err)
	}

	// **id を添えずに渡すと値が消える**（偽が実測の振る舞いを再現していること）。
	postGraphQL(t, fg.URL, map[string]any{
		"query": "mutation { updateProjectV2Field(input: {}) { projectV2Field { id } } }",
		"variables": map[string]any{"fieldId": vals.Lookup.Field.FieldID, "options": []any{
			map[string]any{"name": nameA, "color": "GRAY", "description": ""},
			map[string]any{"name": nameB, "color": "GRAY", "description": ""},
		}},
	})
	if got := fg.Assignee.ValueOf("PVTI_item1"); got != "" {
		t.Fatalf("id を添えずに渡したのに値が残っています: %q", got)
	}

	if !fg.Assignee.SetValueByName("PVTI_item1", nameB) {
		t.Fatalf("人間の操作の代わりに値を書けません")
	}
	if err := a.ClearAssigneeValue(ctx, "PVTI_item1"); err != nil {
		t.Fatalf("値を空にできません: %v", err)
	}
	if got := fg.Assignee.ValueOf("PVTI_item1"); got != "" {
		t.Fatalf("値が空になっていません: %q", got)
	}

	// REST の立場。カンバンの持ち主が書いたコメントは OWNER である。
	bd.Mutate(t, func(b *ghBoard) {
		b.Comments["I_node1"] = append(b.Comments["I_node1"], ghComment{ID: "IC_41", Body: "x", Author: "octofake"},
			ghComment{ID: "IC_42", Body: "y", Author: "someone-else"})
	})
	for id, want := range map[string]string{"41": "OWNER", "42": "NONE"} {
		got, err := a.CommentAuthorAssociation(ctx, "octofake", "sandbox",
			"https://github.com/octofake/sandbox/issues/1#issuecomment-"+id)
		if err != nil || got != want {
			t.Errorf("コメント %s の立場 = (%q, %v)、期待 %q", id, got, err, want)
		}
	}
	if fg.Queries.Count("rest_comment") != 2 {
		t.Errorf("REST の問い合わせが 2 回ではありません: %d", fg.Queries.Count("rest_comment"))
	}
}
