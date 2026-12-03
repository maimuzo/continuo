package tracker

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/maimuzo/continuo/internal/i18n"
)

// AssigneeFieldName は、どの continuo がその issue を受け持つかを書くカンバンの欄の名前である
// （issue #369。計画の「決めたこと: 担当continuo の欄」）。
//
// **名前は固定である。**設定で変えられるようにしない。選択肢を書く関数
// （`ApplyAssigneeOptions`）は、欄をこの名前でしか引かない。欄の ID を外から受け取ると、
// Status の欄の ID を渡されたときに Status の選択肢を書き換えてしまう。
const AssigneeFieldName = "担当continuo"

// ulidLength は ULID の文字数である。
const ulidLength = 26

// crockfordBase32 は ULID に使う文字（Crockford の base32 の大文字。I・L・O・U を含まない）である。
const crockfordBase32 = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// IsULID は s が ULID の形（26文字の Crockford base32 の大文字）かを返す。
//
// **先頭の文字の範囲（時刻の上限）までは見ない。**見分けたいのは「選択肢の名前の末尾が
// continuo の識別子の形か」だけであり、時刻として正しいかは問わない。
//
// s: 調べる文字列。
// 戻り値: 26文字で、全部が Crockford base32 の大文字なら true。
func IsULID(s string) bool {
	if len(s) != ulidLength {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !strings.ContainsRune(crockfordBase32, rune(s[i])) {
			return false
		}
	}
	return true
}

// OptionULID は、担当continuo の選択肢の名前から continuo の ULID を取り出す。
//
// 選択肢の名前（表示名）は、`continuo_local_name` があれば `<呼び名>_<ULID>`、無ければ ULID だけである。
// **「同じ ULID か」の判定はこれ1つで行う。**呼び名は表示のためだけにあり、判定に使わない
// （呼び名を変えても担当が外れないようにするため）。
//
// name: 選択肢の名前。
// 戻り値の1つ目: 名前が ULID そのものならその値、`_<ULID>` で終わればその ULID。どちらでもなければ空文字。
// 戻り値の2つ目: ULID を取り出せたら true。
func OptionULID(name string) (string, bool) {
	if IsULID(name) {
		return name, true
	}
	if len(name) > ulidLength+1 && name[len(name)-ulidLength-1] == '_' {
		tail := name[len(name)-ulidLength:]
		if IsULID(tail) {
			return tail, true
		}
	}
	return "", false
}

// OptionBelongsTo は、選択肢の名前が continuo の ULID のものかを返す。
//
// name: 選択肢の名前。
// ulid: continuo の ULID。
// 戻り値: 名前が ulid そのものか、`_<ulid>` で終わるなら true。ulid が ULID の形でなければ false。
func OptionBelongsTo(name, ulid string) bool {
	got, ok := OptionULID(name)
	return ok && IsULID(ulid) && got == ulid
}

// AssigneeOption は担当continuo の欄の選択肢1つである。
//
// **色と説明も持つ。**選択肢を書く mutation は、選択肢ごとに名前・色・説明を要求する。
// 読んだ値をそのまま渡さないと、他の continuo や人間が付けた色と説明を書き換えてしまう。
type AssigneeOption struct {
	// ID は選択肢の ID である。
	ID string
	// Name は選択肢の名前（表示名）である。
	Name string
	// Color は選択肢の色（`GRAY` など。GitHub の enum の綴りのまま）である。
	Color string
	// Description は選択肢の説明である。
	Description string
}

// AssigneeField は担当continuo の欄である。
type AssigneeField struct {
	// ProjectID はカンバンのノード ID である。
	ProjectID string
	// FieldID は欄のノード ID である。
	FieldID string
	// CreatedAt は欄が作られた時刻である。取れなければゼロ値。
	CreatedAt time.Time
	// Options は選択肢である（GitHub が返した順。画面の並び順と同じ）。
	Options []AssigneeOption
}

// OptionByID は選択肢を ID で引く。
//
// id: 選択肢の ID。
// 戻り値: 見つかった選択肢と true。無ければゼロ値と false。
func (f AssigneeField) OptionByID(id string) (AssigneeOption, bool) {
	for _, o := range f.Options {
		if o.ID == id {
			return o, true
		}
	}
	return AssigneeOption{}, false
}

// OptionsOf は ulid の continuo の選択肢を、一覧の順に返す。
//
// ulid: continuo の ULID。
// 戻り値: 名前が ulid そのものか `_<ulid>` で終わる選択肢（一覧の順）。
func (f AssigneeField) OptionsOf(ulid string) []AssigneeOption {
	var out []AssigneeOption
	for _, o := range f.Options {
		if OptionBelongsTo(o.Name, ulid) {
			out = append(out, o)
		}
	}
	return out
}

// AssigneeFieldLookup は担当continuo の欄を引いた結果である。
type AssigneeFieldLookup struct {
	// ProjectID はカンバンのノード ID である（欄が無くても埋まる。欄を作るときに使う）。
	ProjectID string
	// Field は使う欄である。カンバンに欄が無ければ nil。
	//
	// **同じ名前の欄が2つ以上あれば、作られたのがいちばん古いものである。**
	// 2つの continuo が同時に欄を作ったときに、どちらも同じ欄を使うようにするためである。
	Field *AssigneeField
	// DuplicateFieldIDs は、同じ名前で使わなかった欄の ID である（WARN の材料）。
	//
	// **呼ぶ側は、もう1つを消してほしいと WARN に書くこと。**continuo は欄を消さない。
	DuplicateFieldIDs []string
}

// AssigneeItemValue は item 1件の担当continuo の値である。
type AssigneeItemValue struct {
	// ItemID は project item のノード ID である。
	ItemID string
	// IssueNodeID は下敷きの issue（または draft issue）のノード ID である。取れなければ空文字。
	IssueNodeID string
	// Identifier は `<owner>/<repo>#<番号>` の形の識別子である。draft issue は `draft:<item の ID>`。
	// content が読めなければ空文字。
	Identifier string
	// OptionID は値の選択肢 ID である。値が空なら空文字。
	OptionID string
	// OptionName は値の選択肢の名前である。値が空なら空文字。
	OptionName string
	// FromOtherField は、読めた値が使う欄とは別の同じ名前の欄のものだったことを示す。
	//
	// **そのとき OptionID と OptionName は空にしてある。**同じ名前の欄が2つあると、
	// `fieldValueByName` がどちらの値を返すかは GitHub が決める。別の欄の値を
	// 「この欄の値」として扱うと、書き戻しと担当の判定を誤る。
	FromOtherField bool
}

// Empty は値が空かを返す（別の欄の値しか読めなかったときも空として扱わない）。
func (v AssigneeItemValue) Empty() bool {
	return v.OptionID == "" && !v.FromOtherField
}

// AssigneeValues は、担当continuo の欄と、カンバンの全部の item の値である。
type AssigneeValues struct {
	// Lookup は欄を引いた結果である。
	Lookup AssigneeFieldLookup
	// Items は全部の item の値である（カンバンの並び順。Status で絞らない）。
	// 欄が無ければ、値は全部空のまま item だけが並ぶ。
	Items []AssigneeItemValue
}

// assigneeFieldsQueryTemplate は、カンバンの欄を全部読んで担当continuo の欄を探す問い合わせである。
//
// **`field(name:)` で1つだけ引かない。**同じ名前の欄が2つあると、どちらが返るかを GitHub が決める。
// 全部を読んで、作られたのがいちばん古いものを選ぶ（2つの continuo が同時に作ったときに揃える）。
// 1つのカンバンの欄は GitHub の上限で50までなので、`first: 100` で1ページに収まる。
//
// **色と説明も読む。**選択肢を書くときに、読んだ値をそのまま渡す。
const assigneeFieldsQueryTemplate = `
query($login: String!, $number: Int!) {
  repositoryOwner(login: $login) {
    ... on ProjectV2Owner {
      projectV2(number: $number) {
        id
        assigneeFields: fields(first: 100) {
          nodes {
            __typename
            ... on ProjectV2FieldCommon { id name dataType createdAt }
            ... on ProjectV2SingleSelectField { options { id name color description } }
          }
        }
      }
    }
  }
}
`

// assigneeItemFieldsFragment は item 1件の担当continuo の値を読む断片である。
//
// **値がどの欄のものかも読む**（`field { id }`）。同じ名前の欄が2つあるときに、使わない欄の値を
// 取り違えないためである（AssigneeItemValue.FromOtherField）。
const assigneeItemFieldsFragment = `
  id
  assigneeValue: fieldValueByName(name: $fieldName) {
    __typename
    ... on ProjectV2ItemFieldSingleSelectValue {
      optionId
      name
      field { ... on ProjectV2FieldCommon { id } }
    }
  }
  content {
    __typename
    ... on Issue { id number repository { nameWithOwner } }
    ... on DraftIssue { id }
  }
`

// assigneeItemsQueryTemplate はカンバンの全部の item の担当continuo の値を読む問い合わせである。
//
// **Status で絞らない。**選択肢を書く直前の読み直しと、起動時の控えは、Blocked や Done の
// item も含めて全部の値を要る（書いたあとの照合で、消えた選択肢の値を戻すため）。
var assigneeItemsQueryTemplate = `
query($login: String!, $number: Int!, $fieldName: String!, $after: String) {
  repositoryOwner(login: $login) {
    ... on ProjectV2Owner {
      projectV2(number: $number) {
        assigneeItems: items(first: 100, after: $after) {
          pageInfo { hasNextPage endCursor }
          nodes {` + assigneeItemFieldsFragment + `
          }
        }
      }
    }
  }
}
`

// assigneeItemsByIDsQueryTemplate は指定した item の担当continuo の値をまとめて読む問い合わせである。
var assigneeItemsByIDsQueryTemplate = `
query($fieldName: String!, $ids: [ID!]!) {
  assigneeNodes: nodes(ids: $ids) {
    __typename
    ... on ProjectV2Item {` + assigneeItemFieldsFragment + `
    }
  }
}
`

// clearItemFieldValueMutation は item 1件の欄の値を空にする mutation である。
const clearItemFieldValueMutation = `
mutation($projectId: ID!, $itemId: ID!, $fieldId: ID!) {
  clearProjectV2ItemFieldValue(input: { projectId: $projectId, itemId: $itemId, fieldId: $fieldId }) {
    projectV2Item { id }
  }
}
`

// ===== 応答の wire format =====

type rawAssigneeFieldNode struct {
	Typename  string              `json:"__typename"`
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	DataType  string              `json:"dataType"`
	CreatedAt *time.Time          `json:"createdAt"`
	Options   []rawAssigneeOption `json:"options"`
}

// rawAssigneeOption は色と説明も持つ選択肢の応答である（Status の rawOption は名前と ID だけ）。
type rawAssigneeOption struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
}

type assigneeFieldsResponse struct {
	RepositoryOwner *struct {
		ProjectV2 *struct {
			ID             string `json:"id"`
			AssigneeFields *struct {
				Nodes []rawAssigneeFieldNode `json:"nodes"`
			} `json:"assigneeFields"`
		} `json:"projectV2"`
	} `json:"repositoryOwner"`
}

type rawAssigneeValue struct {
	Typename string `json:"__typename"`
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Field    *struct {
		ID string `json:"id"`
	} `json:"field"`
}

type rawAssigneeItem struct {
	Typename      string            `json:"__typename"`
	ID            string            `json:"id"`
	AssigneeValue *rawAssigneeValue `json:"assigneeValue"`
	Content       *struct {
		Typename   string `json:"__typename"`
		ID         string `json:"id"`
		Number     int    `json:"number"`
		Repository *struct {
			NameWithOwner string `json:"nameWithOwner"`
		} `json:"repository"`
	} `json:"content"`
}

type assigneeItemsResponse struct {
	RepositoryOwner *struct {
		ProjectV2 *struct {
			AssigneeItems struct {
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []rawAssigneeItem `json:"nodes"`
			} `json:"assigneeItems"`
		} `json:"projectV2"`
	} `json:"repositoryOwner"`
}

type assigneeItemsByIDsResponse struct {
	AssigneeNodes []*rawAssigneeItem `json:"assigneeNodes"`
}

// ===== 読み取り =====

// LookupAssigneeField はカンバンから担当continuo の欄を引く。
//
// **欄が無くても誤りにしない。**`Field` を nil で返す（作るのは `ApplyAssigneeOptions`）。
// 引けた欄は Adapter に覚えさせ、`SetAssigneeValue` / `ClearAssigneeValue` が使う。
//
// ctx: 呼び出しに適用するコンテキスト。
// 戻り値の1つ目: 引いた結果。同じ名前の欄が2つ以上あれば、作られたのがいちばん古いものを使い、
// ほかの ID を DuplicateFieldIDs に入れる。
// 戻り値の2つ目: カンバンが見つからない、または同じ名前の欄が単一選択でない場合は
// CategoryInvalidConfig の *Error。GraphQL の呼び出しが失敗した場合はそのエラー。
func (a *Adapter) LookupAssigneeField(ctx context.Context) (AssigneeFieldLookup, error) {
	var resp assigneeFieldsResponse
	vars := map[string]any{"login": a.owner, "number": a.projectNumber}
	if err := a.gql.do(ctx, assigneeFieldsQueryTemplate, vars, &resp); err != nil {
		return AssigneeFieldLookup{}, err
	}
	if resp.RepositoryOwner == nil || resp.RepositoryOwner.ProjectV2 == nil {
		return AssigneeFieldLookup{}, &Error{
			Category: CategoryInvalidConfig,
			Message: i18n.T(i18n.KeyTrackerAssigneeFieldProjectNotFound,
				a.owner, a.projectNumber,
			),
		}
	}
	project := resp.RepositoryOwner.ProjectV2
	var candidates []AssigneeField
	order := map[string]int{}
	if project.AssigneeFields != nil {
		for i, n := range project.AssigneeFields.Nodes {
			if n.Name != AssigneeFieldName {
				continue
			}
			if n.Typename != "ProjectV2SingleSelectField" {
				// **同じ名前で単一選択でない欄は、黙って飛ばさない。**飛ばすと continuo が
				// 同じ名前の単一選択の欄を作り、画面に同じ名前の欄が2つ並ぶ。
				return AssigneeFieldLookup{}, &Error{
					Category: CategoryInvalidConfig,
					Message: fmt.Sprintf(
						"カンバンの欄 %q が単一選択（single select）ではありません（種類: %s）。"+
							"その欄の名前を変えるか消してから、continuo を起動し直してください",
						AssigneeFieldName, n.DataType,
					),
				}
			}
			f := AssigneeField{ProjectID: project.ID, FieldID: n.ID}
			if n.CreatedAt != nil {
				f.CreatedAt = *n.CreatedAt
			}
			for _, o := range n.Options {
				f.Options = append(f.Options, AssigneeOption{
					ID: o.ID, Name: o.Name, Color: o.Color, Description: o.Description,
				})
			}
			order[n.ID] = i
			candidates = append(candidates, f)
		}
	}
	if len(candidates) == 0 {
		// **覚えている欄を捨てる**（issue #369 実装レビュー4周目）。人間が欄を消したあとも覚えた ID を使うと、
		// 書き込みが1回断られるまで、消えた欄へ値を書きに行く。
		a.forgetAssigneeField()
		return AssigneeFieldLookup{ProjectID: project.ID}, nil
	}
	// **作られたのがいちばん古いものを使う。**時刻が取れない・同じなら、一覧で先のもの。
	sort.SliceStable(candidates, func(i, j int) bool {
		ci, cj := candidates[i].CreatedAt, candidates[j].CreatedAt
		if !ci.IsZero() && !cj.IsZero() && !ci.Equal(cj) {
			return ci.Before(cj)
		}
		if ci.IsZero() != cj.IsZero() {
			return !ci.IsZero()
		}
		return order[candidates[i].FieldID] < order[candidates[j].FieldID]
	})
	chosen := candidates[0]
	out := AssigneeFieldLookup{ProjectID: project.ID, Field: &chosen}
	for _, c := range candidates[1:] {
		out.DuplicateFieldIDs = append(out.DuplicateFieldIDs, c.FieldID)
	}
	a.rememberAssigneeField(&chosen)
	return out, nil
}

// rememberAssigneeField は引いた欄を Adapter に覚えさせる。
//
// f: 引いた欄（nil なら何もしない）。写しを覚える。
func (a *Adapter) rememberAssigneeField(f *AssigneeField) {
	if f == nil {
		return
	}
	cp := *f
	cp.Options = append([]AssigneeOption(nil), f.Options...)
	a.assigneeMu.Lock()
	a.assigneeField = &cp
	a.assigneeMu.Unlock()
}

// forgetAssigneeField は覚えている欄を捨てる。
//
// **値の書き込みが失敗したら捨てる。**人間が欄を消して作り直すと、覚えている欄の ID では
// 書けなくなる。捨てておけば、次の呼び出しが引き直す。
func (a *Adapter) forgetAssigneeField() {
	a.assigneeMu.Lock()
	a.assigneeField = nil
	a.assigneeMu.Unlock()
}

// knownAssigneeField は覚えている欄を返す。まだ引いていなければ引く。
//
// ctx: 呼び出しに適用するコンテキスト。
// 戻り値の1つ目: 欄。カンバンに欄が無ければ nil。
// 戻り値の2つ目: 引けなかった場合のエラー。
func (a *Adapter) knownAssigneeField(ctx context.Context) (*AssigneeField, error) {
	a.assigneeMu.Lock()
	f := a.assigneeField
	a.assigneeMu.Unlock()
	if f != nil {
		return f, nil
	}
	lookup, err := a.LookupAssigneeField(ctx)
	if err != nil {
		return nil, err
	}
	return lookup.Field, nil
}

// FetchAssigneeValues は担当continuo の欄と、カンバンの全部の item の値を読む。
//
// **Status で絞らない。**ページを送って全部読む（上限は候補の取得と同じ maxItemPages）。
// 選択肢を書く直前の読み直し・書いたあとの照合・起動時の控え（own-items.json）が使う。
//
// ctx: 呼び出しに適用するコンテキスト。
// 戻り値の1つ目: 欄と全部の item の値。欄が無ければ Lookup.Field は nil で、値は全部空である。
// 戻り値の2つ目: 読めなかった場合のエラー（ページ数の上限を超えたら CategoryPagination）。
func (a *Adapter) FetchAssigneeValues(ctx context.Context) (AssigneeValues, error) {
	lookup, err := a.LookupAssigneeField(ctx)
	if err != nil {
		return AssigneeValues{}, err
	}
	fieldID := ""
	if lookup.Field != nil {
		fieldID = lookup.Field.FieldID
	}
	var items []AssigneeItemValue
	after := ""
	for page := 1; ; page++ {
		if page > maxItemPages {
			return AssigneeValues{}, &Error{
				Category: CategoryPagination,
				Message: i18n.T(i18n.KeyTrackerAssigneeFieldTooManyPages,
					maxItemPages,
				),
			}
		}
		var resp assigneeItemsResponse
		vars := map[string]any{
			"login": a.owner, "number": a.projectNumber, "fieldName": AssigneeFieldName,
		}
		if after != "" {
			vars["after"] = after
		} else {
			vars["after"] = nil
		}
		if err := a.gql.do(ctx, assigneeItemsQueryTemplate, vars, &resp); err != nil {
			return AssigneeValues{}, err
		}
		if resp.RepositoryOwner == nil || resp.RepositoryOwner.ProjectV2 == nil {
			return AssigneeValues{}, &Error{
				Category: CategoryInvalidConfig,
				Message: i18n.T(i18n.KeyTrackerAssigneeFieldProjectNotFound,
					a.owner, a.projectNumber,
				),
			}
		}
		conn := resp.RepositoryOwner.ProjectV2.AssigneeItems
		for i := range conn.Nodes {
			items = append(items, mapAssigneeItem(&conn.Nodes[i], fieldID))
		}
		if !conn.PageInfo.HasNextPage {
			break
		}
		if conn.PageInfo.EndCursor == "" {
			return AssigneeValues{}, &Error{
				Category: CategoryPagination,
				Message:  "hasNextPage が真なのに endCursor が空です（provider 側の異常）",
			}
		}
		after = conn.PageInfo.EndCursor
	}
	return AssigneeValues{Lookup: lookup, Items: items}, nil
}

// FetchAssigneeValuesByItemIDs は指定した item の担当continuo の値を、1回の問い合わせでまとめて読む。
//
// **run の無い worktree の欄の値**（身元ファイルの `project_item_id`）を巡回ごとに読むためにある。
// 全部の item を読まずに済む。
//
// **見つからない ID は省く**（`FetchIssuesByIDs` と同じく、消えた ID は「もう見えない」）。
//
// ctx: 呼び出しに適用するコンテキスト。
// itemIDs: 読む project item の ID。空なら問い合わせを送らず、空を返す。
// 戻り値の1つ目: 読めた item の値（順序は保証しない）。欄がカンバンに無ければ、値は全部空である。
// 戻り値の2つ目: 読めなかった場合のエラー。
func (a *Adapter) FetchAssigneeValuesByItemIDs(ctx context.Context, itemIDs []string) ([]AssigneeItemValue, error) {
	if len(itemIDs) == 0 {
		return nil, nil
	}
	field, err := a.knownAssigneeField(ctx)
	if err != nil {
		return nil, err
	}
	fieldID := ""
	if field != nil {
		fieldID = field.FieldID
	}
	var resp assigneeItemsByIDsResponse
	vars := map[string]any{"fieldName": AssigneeFieldName, "ids": itemIDs}
	if err := a.gql.doAllowingNotFound(ctx, assigneeItemsByIDsQueryTemplate, vars, &resp); err != nil {
		return nil, err
	}
	out := make([]AssigneeItemValue, 0, len(itemIDs))
	for _, raw := range resp.AssigneeNodes {
		if raw == nil {
			continue
		}
		if raw.Typename != "" && raw.Typename != "ProjectV2Item" {
			return nil, &Error{
				Category: CategoryResponse,
				Message:  i18n.T(i18n.KeyTrackerAssigneeFieldUnexpectedNode, raw.Typename),
			}
		}
		out = append(out, mapAssigneeItem(raw, fieldID))
	}
	return out, nil
}

// mapAssigneeItem は item 1件の応答を AssigneeItemValue へ直す。
//
// raw: item の応答。
// fieldID: 使う欄の ID。空なら欄の照合をしない（欄が無いので、値はどのみち空である）。
// 戻り値: 正規化した値。
func mapAssigneeItem(raw *rawAssigneeItem, fieldID string) AssigneeItemValue {
	v := AssigneeItemValue{ItemID: raw.ID}
	if c := raw.Content; c != nil {
		v.IssueNodeID = c.ID
		switch c.Typename {
		case "Issue":
			if c.Repository != nil && c.Repository.NameWithOwner != "" && c.Number > 0 {
				v.Identifier = fmt.Sprintf("%s#%d", c.Repository.NameWithOwner, c.Number)
			}
		case "DraftIssue":
			v.Identifier = "draft:" + raw.ID
		}
	}
	if val := raw.AssigneeValue; val != nil && val.OptionID != "" {
		if fieldID != "" && val.Field != nil && val.Field.ID != "" && val.Field.ID != fieldID {
			v.FromOtherField = true
			return v
		}
		v.OptionID = val.OptionID
		v.OptionName = val.Name
	}
	return v
}

// ===== item の値の設定と消去 =====

// SetAssigneeValue は item 1件の担当continuo の値を書く（`updateProjectV2ItemFieldValue`）。
//
// **選択肢そのものは書かない。**値1件だけを書く。欄は最後に引いたもの（無ければ引く）を使う。
//
// ctx: 呼び出しに適用するコンテキスト。
// itemID: project item の ID。
// optionID: 書く選択肢の ID。
// 戻り値: 欄がカンバンに無い・引数が空なら CategoryInvalidConfig の *Error。
// GraphQL の呼び出しが失敗した場合はそのエラー。
func (a *Adapter) SetAssigneeValue(ctx context.Context, itemID, optionID string) error {
	if strings.TrimSpace(itemID) == "" || strings.TrimSpace(optionID) == "" {
		return &Error{Category: CategoryInvalidConfig, Message: "担当continuo の値を書く item か選択肢が空です"}
	}
	field, err := a.knownAssigneeField(ctx)
	if err != nil {
		return err
	}
	if field == nil {
		return &Error{
			Category: CategoryInvalidConfig,
			Message:  i18n.T(i18n.KeyTrackerAssigneeFieldMissingForSet, AssigneeFieldName),
		}
	}
	vars := map[string]any{
		"projectId": field.ProjectID,
		"itemId":    itemID,
		"fieldId":   field.FieldID,
		"optionId":  optionID,
	}
	// **Status を書く mutation と同じ文を使う。**どちらも項目1件の値を書くだけで、選択肢は消えない。
	var resp updateStatusResponse
	if err := a.gql.do(ctx, updateStatusMutation, vars, &resp); err != nil {
		a.forgetAssigneeField()
		return err
	}
	a.logger.Info("担当continuo の値を書き込みました", "item_id", itemID, "option_id", optionID)
	return nil
}

// ClearAssigneeValue は item 1件の担当continuo の値を空にする（`clearProjectV2ItemFieldValue`）。
//
// 期限切れ・着手の取りやめ・1週間の手放しで、自分の値を空にするときに使う（人間の回答で決めた）。
// **呼ぶ側は、消す直前に値を読み直し、まだ消してよい値であることを確かめてから呼ぶこと。**
//
// ctx: 呼び出しに適用するコンテキスト。
// itemID: project item の ID。
// 戻り値: 欄がカンバンに無い・引数が空なら CategoryInvalidConfig の *Error。
// GraphQL の呼び出しが失敗した場合はそのエラー。
func (a *Adapter) ClearAssigneeValue(ctx context.Context, itemID string) error {
	if strings.TrimSpace(itemID) == "" {
		return &Error{Category: CategoryInvalidConfig, Message: "担当continuo の値を空にする item が空です"}
	}
	field, err := a.knownAssigneeField(ctx)
	if err != nil {
		return err
	}
	if field == nil {
		return &Error{
			Category: CategoryInvalidConfig,
			Message:  i18n.T(i18n.KeyTrackerAssigneeFieldMissingForClear, AssigneeFieldName),
		}
	}
	vars := map[string]any{"projectId": field.ProjectID, "itemId": itemID, "fieldId": field.FieldID}
	if err := a.gql.do(ctx, clearItemFieldValueMutation, vars, nil); err != nil {
		a.forgetAssigneeField()
		return err
	}
	a.logger.Info("担当continuo の値を空にしました", "item_id", itemID)
	return nil
}
