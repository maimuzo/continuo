package tracker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/maimuzo/continuo/internal/i18n"
)

// このファイルは、コメントの投稿者とリポジトリの関係（`author_association`）を、
// REST の `GET /repos/{owner}/{repo}/issues/comments/{id}` で1件ずつ読む（issue #369。
// 計画の「決めたこと: 担当の判定と印」の「投稿者の立場」）。
//
// **共用のコメントの問い合わせ（commentsQueryTemplate）へ `authorAssociation` を足さない。**
// 持たない GitHub Enterprise Server では、共用の問い合わせごと落ちて、コメントの読み書きが
// 全部止まる（query.go の relayCommentsQueryTemplate の注）。REST は GHES でも立場を返す。
// 問い合わせるのは、自分のログイン名以外が書いた印だけで、結果をコメントの ID で控えるので、
// 1件につき1回で済む。

// issueCommentIDPattern はコメントの URL の末尾の `#issuecomment-<数>` を拾う。
var issueCommentIDPattern = regexp.MustCompile(`#issuecomment-([0-9]+)$`)

// CommentIDFromURL は、コメントの URL（GraphQL の `url`）から REST の数の ID を取り出す。
//
// commentURL: `https://github.com/<owner>/<repo>/issues/<番号>#issuecomment-<数>` の形の URL。
// 戻り値の1つ目: `#issuecomment-` の後ろの数。
// 戻り値の2つ目: 取り出せたら true。
func CommentIDFromURL(commentURL string) (int64, bool) {
	m := issueCommentIDPattern.FindStringSubmatch(strings.TrimSpace(commentURL))
	if m == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// restBaseFromGraphQLEndpoint は GraphQL の接続先から REST API の根の URL を導く。
//
// **宛先の規則は GraphQLEndpointForHost と対になる。**
//
//	https://api.github.com/graphql       … https://api.github.com
//	https://api.<名前>.ghe.com/graphql   … https://api.<名前>.ghe.com
//	https://<ホスト名>/api/graphql（GHES）… https://<ホスト名>/api/v3
//
// 環境変数で差し替えた接続先（テストの偽サーバ）は、末尾の `/graphql` を落とした値を根にする
// （無ければそのまま）。**トークンを載せて送る相手は、GraphQL と同じホストに限られる。**
//
// endpoint: GraphQL の接続先（検査済みのもの）。
// 戻り値: 末尾に `/` を持たない REST の根の URL。
func restBaseFromGraphQLEndpoint(endpoint string) string {
	e := strings.TrimRight(endpoint, "/")
	switch {
	case strings.HasSuffix(e, "/api/graphql"):
		return strings.TrimSuffix(e, "/api/graphql") + "/api/v3"
	case strings.HasSuffix(e, "/graphql"):
		return strings.TrimSuffix(e, "/graphql")
	default:
		return e
	}
}

// CommentAuthorAssociation は、コメントの投稿者とリポジトリの関係（`OWNER` / `MEMBER` /
// `COLLABORATOR` / `CONTRIBUTOR` / `NONE` など。GitHub の綴りのまま）を返す。
//
// **結果はコメントの ID で控える**（プロセスの中だけ）。同じコメントを2度問い合わせない。
// **失敗は控えない。**次の巡回で読み直す。
//
// **呼ぶ側の決まり**（計画の「投稿者の立場」）: 入札・hold・released・進捗報告のうち、
// 自分のログイン名以外が書いたものだけをこれで確かめ、`OWNER`・`MEMBER`・`COLLABORATOR` のものだけ
// 数える。読めなかったコメントが1件でもあれば、その issue ではその回、入札・着手・欄を空にすること・
// 「いちばん新しい hold が自分のものか」の判定をしない（安全な側へ倒す）。
//
// ctx: 呼び出しに適用するコンテキスト。
// owner: issue のリポジトリの持ち主（Issue.Owner）。
// repo: issue のリポジトリ名（Issue.Repo）。
// commentURL: コメントの URL（Comment.URL）。
// 戻り値の1つ目: 立場（大文字の綴り）。
// 戻り値の2つ目: URL から ID を取れない・owner か repo が空なら CategoryInvalidConfig、
// 応答に立場が無ければ CategoryResponse、HTTP の失敗は GraphQL と同じ分類の *Error。
func (a *Adapter) CommentAuthorAssociation(ctx context.Context, owner, repo, commentURL string) (string, error) {
	id, ok := CommentIDFromURL(commentURL)
	if !ok {
		return "", &Error{
			Category: CategoryInvalidConfig,
			Message:  i18n.T(i18n.KeyTrackerCommentAssociationBadURL, commentURL),
		}
	}
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(repo) == "" {
		return "", &Error{Category: CategoryInvalidConfig, Message: "コメントのリポジトリの持ち主か名前が空です"}
	}

	a.associationMu.Lock()
	if v, ok := a.associationCache[id]; ok {
		a.associationMu.Unlock()
		return v, nil
	}
	a.associationMu.Unlock()

	endpoint := fmt.Sprintf("%s/repos/%s/%s/issues/comments/%d",
		a.restBase, url.PathEscape(owner), url.PathEscape(repo), id)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", &Error{Category: CategoryRequest, Message: "REST のリクエストを組み立てられません", Err: err}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if a.gql.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.gql.token)
	}
	resp, err := a.gql.httpClient.Do(req)
	if err != nil {
		return "", &Error{
			Category:  CategoryRequest,
			Message:   i18n.T(i18n.KeyTrackerCommentAssociationRequestFailed, a.restBase),
			Retryable: true,
			Err:       err,
		}
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", &Error{Category: CategoryRequest, Message: "REST の応答本文を読み取れません", Retryable: true, Err: err}
	}
	if err := classifyHTTPStatus(resp, body); err != nil {
		return "", err
	}
	var payload struct {
		AuthorAssociation string `json:"author_association"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", &Error{
			Category: CategoryResponse,
			Message:  i18n.T(i18n.KeyTrackerCommentAssociationUnparsable, truncate(body, 300)),
			Err:      err,
		}
	}
	assoc := strings.ToUpper(strings.TrimSpace(payload.AuthorAssociation))
	if assoc == "" {
		return "", &Error{
			Category: CategoryResponse,
			Message:  i18n.T(i18n.KeyTrackerCommentAssociationMissing, id),
		}
	}

	a.associationMu.Lock()
	if a.associationCache == nil {
		a.associationCache = map[int64]string{}
	}
	a.associationCache[id] = assoc
	a.associationMu.Unlock()
	return assoc, nil
}

// IsTrustedAssociation は、立場が `OWNER`・`MEMBER`・`COLLABORATOR` のどれかかを返す
// （印として数えてよい立場。relay の絞りと同じ3つ）。
//
// association: CommentAuthorAssociation が返した立場。
// 戻り値: 3つのどれかなら true（大文字小文字は無視する）。
func IsTrustedAssociation(association string) bool {
	switch strings.ToUpper(strings.TrimSpace(association)) {
	case "OWNER", "MEMBER", "COLLABORATOR":
		return true
	}
	return false
}
