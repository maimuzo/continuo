#!/bin/sh
# 担当が自分の continuo のままかを確かめる（「starting-run」の「段1. 担当が自分のままかを確かめる」の見本）。
#
# 使い方: sh check-assignee.sh <issue の URL> <自分の continuo の ULID> <カンバンの持ち主> <カンバンの番号>
#
# **担当は、カンバンの「担当continuo」の欄の値で決まる。**issue の assignee は人間の担当者を表すので読まない。
# 値が自分の選択肢（名前が ULID そのものか、`_<ULID>` で終わる）なら自分の担当である。
# 値が continuo の選択肢ではない（末尾が ULID の形でない。人間が足した選択肢など）なら、本体も印を動かさず
# run を続けるので、いまの担当のまま進める（continuo 本体の `valueOwner` と `tracker.OptionULID` と同じ判定）。
#
# 値が空か、別の continuo の選択肢なら、issue の hold（`<!-- continuo:hold -->` で始まるコメント）と
# released（`<!-- continuo:released -->`）を読み、いちばん新しい hold が自分の continuo のもので、
# それより後にその hold を `from` に持つ released が無いかを見る。
# 数える印は、JSON に `owner_id`（26文字の ULID）を持ち（released は `from` も）、
# 自分のログイン名か、立場（REST の `author_association`）が OWNER・MEMBER・COLLABORATOR の人が書いたものだけ。
# `owner_id` の無い印（前の版が書いたもの）は数えない。
#
# **読むだけで、何も書かない。**jq は `gh` の `--jq` を使う（単体の jq を入れていない機械でも動く）。
#
# 出力は次のどれか1行。終了コードは見ない（どの場合も 0 で終わる）。
#   担当は自分です。進めます
#   担当continuo は空ですが、いちばん新しい hold は自分のものです。進めます
#   担当continuo は空で、hold もありません。進めます
#   担当continuo の値 <値> は continuo の選択肢ではありません。いまの担当のまま進めます
#   担当が外れました（担当continuo が空で、いちばん新しい hold が自分のものではありません）。push しません
#   担当が外れました（担当continuo が空で、自分の hold は外されています）。push しません
#   担当が移りました。いちばん新しい hold は自分のものです（push してよい）。担当continuo は <値> です
#   担当が移りました。いちばん新しい hold は自分のものではありません（push しない）。担当continuo は <値> です
#   確かめられませんでした（…）
# 出た文ごとにすることは、starting-run の SKILL.md の段1 の表と「担当が移ったとき」（道1 と道2 の手順は references/handover.md）にある。

# **文字の範囲（`[!0-9A-Z]` など）をバイトで比べる。**bash 3.2 は UTF-8 のロケールで範囲を緩く解釈するので、
# 範囲に入らない文字を通してしまう。長さ（`${#…}`）と `?` もバイトで数え、本体（Go の len）と揃える。
LC_ALL=C
export LC_ALL

FIELD='担当continuo'

# Crockford の base32（本体の `tracker.IsULID` と同じ。I・L・O・U を含まない）。
CROCKFORD='0123456789ABCDEFGHJKMNPQRSTVWXYZ'

# option_ulid は、選択肢の名前の末尾が continuo の ULID の形かを返す（本体の `tracker.OptionULID` と同じ判定）。
# 名前が ULID そのものか、2文字以上の頭の最後が `_` で、そのあとの26文字が ULID の形なら 0。
# 0 を返したときは、取り出した ULID が `_tail` に入っている。
# $1: 選択肢の名前。
option_ulid() {
  _name=$1
  _tail=${_name#"${_name%??????????????????????????}"}
  [ "${#_tail}" -eq 26 ] || return 1
  case "$_tail" in *[!"$CROCKFORD"]*) return 1 ;; esac
  _head=${_name%"$_tail"}
  case "$_head" in
    '' | ?*_) return 0 ;;
  esac
  return 1
}

# fail は「確かめられませんでした」の1行を出して終わる。
# $1: 理由。
fail() {
  echo "確かめられませんでした（${1}）"
  exit 0
}

[ "$#" -ge 4 ] || fail "引数が足りません。<issue の URL> <自分の continuo の ULID> <カンバンの持ち主> <カンバンの番号> の4つを渡してください"
URL=$1
ULID=$2
BOARD_OWNER=$3
BOARD_NUMBER=$4

# 引数の形を確かめる。**jq の式へ埋め込むので、許す文字を絞る。**
case "$ULID" in
  '' | *[!0-9A-Z]*) fail "自分の continuo の ULID の形が違います: ${ULID}" ;;
esac
[ "${#ULID}" -eq 26 ] || fail "自分の continuo の ULID の形が違います: ${ULID}"
case "$BOARD_OWNER" in
  '' | *[!A-Za-z0-9-]*) fail "カンバンの持ち主の形が違います: ${BOARD_OWNER}" ;;
esac
case "$BOARD_NUMBER" in
  '' | *[!0-9]*) fail "カンバンの番号の形が違います: ${BOARD_NUMBER}" ;;
esac

# issue の URL を分ける（https://<ホスト>/<owner>/<repo>/issues/<番号>）。
case "$URL" in
  https://*/*/*/issues/*) ;;
  *) fail "issue の URL の形が違います: ${URL}" ;;
esac
REST=${URL#https://}
HOST=${REST%%/*}; REST=${REST#*/}
OWNER=${REST%%/*}; REST=${REST#*/}
REPO=${REST%%/*}; REST=${REST#*/}
REST=${REST#issues/}
NUM=${REST%%[/#?]*}
case "$HOST" in '' | *[!A-Za-z0-9.:-]*) fail "issue の URL の形が違います: ${URL}" ;; esac
case "$OWNER" in '' | *[!A-Za-z0-9-]*) fail "issue の URL の形が違います: ${URL}" ;; esac
case "$REPO" in '' | *[!A-Za-z0-9._-]*) fail "issue の URL の形が違います: ${URL}" ;; esac
case "$NUM" in '' | *[!0-9]*) fail "issue の URL の形が違います: ${URL}" ;; esac

ME=$(gh api --hostname "$HOST" user --jq .login) || ME=
case "$ME" in
  '' | *[!A-Za-z0-9_.\[\]-]*) fail "自分のログイン名を取れません" ;;
esac
ME_LOWER=$(printf '%s' "$ME" | tr 'A-Z' 'a-z')
BOARD_OWNER_LOWER=$(printf '%s' "$BOARD_OWNER" | tr 'A-Z' 'a-z')

# 担当continuo の欄の値を読む。
# 出すもの: カンバンにこの issue が無ければ `NOITEM`、在れば `V:<値>`（空なら `V:`）。
QUERY='query($owner: String!, $repo: String!, $num: Int!) {
  repository(owner: $owner, name: $repo) {
    issue(number: $num) {
      projectItems(first: 50) {
        nodes {
          project { number owner { ... on User { login } ... on Organization { login } } }
          fieldValueByName(name: "'"$FIELD"'") { ... on ProjectV2ItemFieldSingleSelectValue { name } }
        }
      }
    }
  }
}'
VALUE=$(gh api graphql --hostname "$HOST" -f query="$QUERY" -f owner="$OWNER" -f repo="$REPO" -F num="$NUM" \
  --jq '[.data.repository.issue.projectItems.nodes[]?
         | select(.project.number == '"$BOARD_NUMBER"'
                  and ((.project.owner.login // "") | ascii_downcase) == "'"$BOARD_OWNER_LOWER"'")]
        | if length == 0 then "NOITEM"
          else "V:" + ((.[0].fieldValueByName.name // "") | gsub("[\\r\\n\\t]"; " "))
          end') || fail "${FIELD} の欄を読めません"
case "$VALUE" in
  NOITEM) fail "カンバン ${BOARD_OWNER} の ${BOARD_NUMBER} 番に、この issue が見つかりません" ;;
  V:*) VALUE=${VALUE#V:} ;;
  *) fail "${FIELD} の欄を読めません" ;;
esac

# **自分の選択肢かは、option_ulid で取り出した ULID と比べて決める**（本体の `tracker.OptionBelongsTo` と同じ）。
# 末尾の一致（`*"_$ULID"`）で比べると、頭が `_` だけの `_<ULID>` を自分と認めてしまう。本体は認めない。
if [ -n "$VALUE" ] && option_ulid "$VALUE" && [ "$_tail" = "$ULID" ]; then
  echo "担当は自分です。進めます"
  exit 0
fi

# continuo の選択肢ではない値。本体は印を動かさず run を続ける（handover.go の observeAssignee の `case set`）。
if [ -n "$VALUE" ] && ! option_ulid "$VALUE"; then
  echo "担当continuo の値 ${VALUE} は continuo の選択肢ではありません。いまの担当のまま進めます"
  exit 0
fi

# hold と released を読む（古い順）。1件につき1行で、`<種類> <ULID> <投稿者> <立場>` を出す。
# 種類は hold か released。ULID は hold なら owner_id、released なら from。
# owner_id の無い印（前の版のもの）と、JSON を読めない印は出さない。
# **owner_id と from の形は、本体の `handoff.IsOwnerID`（英大文字と数字の26文字）と同じに比べる。**
# Crockford の base32 に絞ると、本体が数える印（I・L・O・U を含む owner_id）をこちらだけが飛ばし、
# 「いちばん新しい hold」が本体と食い違う。
MARKS=$(gh api --hostname "$HOST" --paginate "repos/${OWNER}/${REPO}/issues/${NUM}/comments?per_page=100" \
  --jq '.[]
        | (.body // "") as $b
        | ($b | if test("\\A[ \t\r\n]*<!-- continuo:hold -->") then "hold"
                elif test("\\A[ \t\r\n]*<!-- continuo:released -->") then "released"
                else "" end) as $k
        | select($k != "")
        | ($b | try (.[index("{"):rindex("}") + 1] | fromjson) catch null) as $p
        | (if ($p | type) == "object" then $p else {} end) as $o
        | ($o.owner_id // "") as $owner
        | (if $k == "hold" then $owner else ($o.from // "") end) as $id
        | select(($owner | type) == "string" and ($owner | test("^[0-9A-Z]{26}$"))
                 and ($id | type) == "string" and ($id | test("^[0-9A-Z]{26}$")))
        | [$k, $id, ((.user.login // "") | if . == "" then "-" else . end),
           ((.author_association // "") | if . == "" then "-" else . end)]
        | join(" ")') || fail "issue のコメントを読めません"

HOLD=
RELEASED=
UNREADABLE=
while read -r KIND ID LOGIN ASSOC; do
  [ -n "$KIND" ] || continue
  TRUSTED=
  if [ "$(printf '%s' "$LOGIN" | tr 'A-Z' 'a-z')" = "$ME_LOWER" ]; then
    TRUSTED=1
  else
    case "$ASSOC" in
      OWNER | MEMBER | COLLABORATOR) TRUSTED=1 ;;
      - | '') UNREADABLE=1 ;;
    esac
  fi
  [ -n "$TRUSTED" ] || continue
  case "$KIND" in
    hold) HOLD=$ID; RELEASED= ;;
    released) [ "$ID" != "$HOLD" ] || RELEASED=1 ;;
  esac
done <<EOF
$MARKS
EOF

[ -z "$UNREADABLE" ] || fail "印を書いた人の立場を読めません"

if [ -z "$VALUE" ]; then
  if [ -z "$HOLD" ]; then
    # 数えられる hold が1件も無い（前の版で着手した run など）。本体は印を付けずに続ける
    # （handover.go の observeAssignee の `!hold.Found`）。
    echo "担当continuo は空で、hold もありません。進めます"
  elif [ "$HOLD" = "$ULID" ] && [ -z "$RELEASED" ]; then
    echo "担当continuo は空ですが、いちばん新しい hold は自分のものです。進めます"
  elif [ "$HOLD" = "$ULID" ]; then
    echo "担当が外れました（担当continuo が空で、自分の hold は外されています）。push しません"
  else
    echo "担当が外れました（担当continuo が空で、いちばん新しい hold が自分のものではありません）。push しません"
  fi
elif [ "$HOLD" = "$ULID" ] && [ -z "$RELEASED" ]; then
  echo "担当が移りました。いちばん新しい hold は自分のものです（push してよい）。担当continuo は ${VALUE} です"
else
  echo "担当が移りました。いちばん新しい hold は自分のものではありません（push しない）。担当continuo は ${VALUE} です"
fi
exit 0
