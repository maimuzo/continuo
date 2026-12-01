#!/bin/sh
# 手元の置き場・issue・開いた pull request の実装の判断票の新旧を決め、置き場を揃える
# （「posting-review-verdict」の「pull request ができる前の判断票」）。find-verdict.sh と publish-verdict.sh が叩く。
#
# 使い方:
#   sh verdict-sync.sh PRREPO=<owner/repo> ISSUE_URL=<issue の URL> ISSUE_REPO=<owner/repo> HEAD=<branch>
#
#   PRREPO=  pull request を出すリポジトリ。省くか空なら ISSUE_REPO と同じ
#   HEAD=    push 先の branch の名前。省くか空なら、いまの branch
#
# 置き場は、worktree の git の管理ディレクトリの continuo-review-verdicts/ である（commit に混ざらない）。
#   <番号>.md      pull request のコメントと同じ本文（1コメント1ファイル）
#   <番号>.issued  issue へ貼った（または issue から取り込んだ）ときの鍵
#   superseded/    古くなった判断票
#   published-<番号>/  pull request へ貼り終えた判断票
#
# 鍵は（系列、最後の周の番号）である。系列は本文の `<!-- continuo:verdict-series … -->`（無ければ `-`。いちばん古い）。
# issue から取り込んだ判断票は、取り込んだ側で新しい系列にする。同じ系列を2台が別々に進めたとき（前の機械が突然止まり、
# その機械だけが周を進めていたとき）に、周の番号の大きいほうが無条件に勝つのを防ぐため。
# 大きいほうが新しく、同じなら 開いた pull request → 置き場 → issue の順に正とする。
# この branch の最後に終わった（マージか close の）pull request より前の系列は、置き場でも issue でも使わない。
#
# 出力は最後の1行が次のどれか。終了コードは常に 0。
#   OPENPR=<番号か空> WINNER=<pr か local か issue か none> FILE=<番号か空> ROUND=<最後の周> SERIES=<系列か -> MAX=<これより後にする系列か ->
#   ERR <理由>
# 手元の絶対パスは出さない。

PRREPO=
ISSUE_URL=
ISSUE_REPO=
HEAD=
for a in "$@"; do
  case "$a" in
    PRREPO=*) PRREPO=${a#PRREPO=} ;;
    ISSUE_URL=*) ISSUE_URL=${a#ISSUE_URL=} ;;
    ISSUE_REPO=*) ISSUE_REPO=${a#ISSUE_REPO=} ;;
    HEAD=*) HEAD=${a#HEAD=} ;;
    *) echo "ERR 知らない引数があります: ${a%%=*}"; exit 0 ;;
  esac
done
[ -n "$PRREPO" ] || PRREPO=$ISSUE_REPO
[ -n "$HEAD" ] || HEAD=$(git branch --show-current 2>/dev/null)
fail() { echo "ERR $1"; exit 0; }
[ -n "$ISSUE_URL" ] && [ -n "$ISSUE_REPO" ] || fail "ISSUE_URL= と ISSUE_REPO= が要ります"
[ -n "$HEAD" ] || fail "branch の名前が分かりません"
GITDIR=$(git rev-parse --absolute-git-dir 2>/dev/null) || GITDIR=
[ -n "$GITDIR" ] || fail "git の worktree の中で叩いてください"
DIR=$GITDIR/continuo-review-verdicts
mkdir -p "$DIR/superseded" 2>/dev/null || fail "判断票の置き場に書けません"

# 他人の fork の同じ名前の branch から出た pull request は数えない。
# PRREPO が issue のリポジトリと違うときは、issue のリポジトリの branch から出たものを数える
# （GitHub は、それを isCrossRepository と言う）。
case "$ISSUE_REPO" in *[!A-Za-z0-9._/-]*) fail "ISSUE_REPO= の形が違います" ;; esac
PRS=$(gh pr list --repo "$PRREPO" --head "$HEAD" --state all --limit 100 --json number,isCrossRepository,headRepository,headRepositoryOwner,mergedAt,closedAt \
  --jq '.[] | select((.isCrossRepository | not) or ((.headRepositoryOwner.login + "/" + .headRepository.name) == "'"$ISSUE_REPO"'")) | "\(.number) \(.mergedAt // .closedAt // "open")"' 2>/dev/null) \
  || fail "gh pr list が失敗しました"
OPENPR=$(printf '%s\n' "$PRS" | awk '$2 == "open" { print $1; exit }')
# 2026-12-01T02:07:10Z → 20261201T020710Z
END=$(printf '%s\n' "$PRS" | awk '$2 != "" && $2 != "open" { print $2 }' | tr -d ':-' | LC_ALL=C sort | tail -n 1)

# 本文のファイルから「系列 周」を出す。
key_of() {
  awk '/^<details>/ { exit }
    s == "" && /<!-- continuo:verdict-series [0-9TZ]+ -->/ { s = $0; sub(/.*<!-- continuo:verdict-series /, "", s); sub(/ -->.*/, "", s) }
    /^[|] *[0-9]+周目 *[|]/ { n = $0; sub(/^[|] */, "", n); sub(/周目.*/, "", n); r = n + 0 }
    END { printf "%s %06d\n", (s == "" ? "-" : s), r }' "$1"
}
# 終わった回の系列か。
ended() { [ -n "$END" ] && [ "$1" != "$END" ] && [ "$(printf '%s\n%s\n' "$1" "$END" | LC_ALL=C sort | head -n 1)" = "$1" ]; }
# コメントの並びから「系列 周 ID」を出す。書いた人の立場が3つのどれかか、自分のものだけを見る。
CANDIDATES='.comments[] | select((.viewerDidAuthor or .authorAssociation == "OWNER" or .authorAssociation == "MEMBER" or .authorAssociation == "COLLABORATOR") and ((.body // "") | test("^[ \t\r\n]*<!-- code-review-result -->[ \t\r\n]*<!-- continuo:agent -->"))) | (.body | gsub("\r"; "") | split("\n<details>")[0]) as $h | ([$h | capture("<!-- continuo:verdict-series (?<s>[0-9TZ]+) -->") | .s] + ["-"] | .[0]) as $s | (($h | [split("\n")[] | capture("^[|] *(?<n>[0-9]+)周目 *[|]") | .n | tonumber] | last) // 0) as $r | "\($s) \($r) \(.url | split("#issuecomment-")[1])"'

for f in "$DIR"/[0-9]*.md; do
  [ -f "$f" ] || continue
  set -- $(key_of "$f")
  if ended "$1"; then
    n=$(basename "$f" .md)
    mv "$f" "$DIR/superseded/$(date -u +%Y%m%dT%H%M%SZ)-$n.md" || fail "判断票の置き場を整理できません"
    [ ! -f "$DIR/$n.issued" ] || mv "$DIR/$n.issued" "$DIR/superseded/$(date -u +%Y%m%dT%H%M%SZ)-$n.issued"
  fi
done

ISSUE_LINES=$(gh issue view "$ISSUE_URL" --json comments --jq "$CANDIDATES" 2>/dev/null) || fail "gh issue view が失敗しました"
PR_LINES=
if [ -n "$OPENPR" ]; then
  PR_LINES=$(gh pr view "$OPENPR" --repo "$PRREPO" --json comments --jq "$CANDIDATES" 2>/dev/null) || fail "gh pr view が失敗しました"
fi

# 「系列 周(6桁) 順位 種類 参照」を並べ、いちばん新しいものを正とする。
ALL=$({
  printf '%s\n' "$ISSUE_LINES" | while read -r s r id; do
    [ -n "$id" ] || continue
    ended "$s" || printf '%s %06d 1 issue %s\n' "$s" "$r" "$id"
  done
  for f in "$DIR"/[0-9]*.md; do
    [ -f "$f" ] || continue
    printf '%s 2 local %s\n' "$(key_of "$f")" "$(basename "$f" .md)"
  done
  printf '%s\n' "$PR_LINES" | while read -r s r id; do
    [ -n "$id" ] && printf '%s %06d 3 pr %s\n' "$s" "$r" "$id"
  done
} | LC_ALL=C sort)
TOP=$(printf '%s\n' "$ALL" | tail -n 1)
set -- $TOP
S=${1:--}; R=${2:-000000}; W=${4:-none}; REF=$5
# 新しく作る系列は、見えている最新の系列と、最後に終わった pull request の時刻より後にする。
MAX=$(printf '%s\n%s\n' "$S" "${END:--}" | LC_ALL=C sort | tail -n 1)

# 見えている最新の系列より必ず後にした、いまの時刻の系列。
new_series() {
  now=$(date -u +%Y%m%dT%H%M%SZ)
  if [ "$now" != "$MAX" ] && [ "$(printf '%s\n%s\n' "$now" "$MAX" | LC_ALL=C sort | tail -n 1)" = "$now" ]; then printf '%s' "$now"; else printf '%s1' "$MAX"; fi
}
retire() {
  # 正より古い（pull request が正なら同じ鍵も）置き場のファイルを superseded/ へ移す。正が置き場なら、何も移さない。
  for f in "$DIR"/[0-9]*.md; do
    [ -f "$f" ] || continue
    n=$(basename "$f" .md)
    k=$(key_of "$f")
    if [ "$k" = "$S $R" ] && [ "$W" != pr ]; then continue; fi
    t=$(date -u +%Y%m%dT%H%M%SZ)
    mv "$f" "$DIR/superseded/$t-$n.md" || fail "判断票の置き場を整理できません"
    [ ! -f "$DIR/$n.issued" ] || mv "$DIR/$n.issued" "$DIR/superseded/$t-$n.issued"
  done
}
FILE=
case "$W" in
  pr) retire ;;
  issue)
    BODY=$(mktemp "$DIR/.sync.XXXXXX") || fail "判断票の置き場に書けません"
    gh api "repos/$ISSUE_REPO/issues/comments/$REF" --jq .body 2>/dev/null | tr -d '\r' | sed '/[^[:space:]]/,$!d' > "$BODY"
    if [ "$(key_of "$BODY")" != "$S $R" ]; then mv "$BODY" "$DIR/superseded/unreadable"; fail "issue の判断票を読めませんでした"; fi
    retire
    n=$(ls "$DIR" "$DIR/superseded" "$DIR"/published-* 2>/dev/null | sed -n 's/^\(.*-\)\{0,1\}\([0-9][0-9]*\)\.md$/\2/p' | sort -n | tail -n 1)
    FILE=$(awk -v n="${n:-0}" 'BEGIN { printf "%02d", n + 1 }')
    S=$(new_series)
    awk -v s="<!-- continuo:verdict-series $S -->" '
      !d && /^<!-- continuo:verdict-series [0-9TZ]+ -->/ { print s; d = 1; next }
      { print }
    ' "$BODY" > "$BODY.new" || fail "判断票の置き場に書けません"
    if ! grep -q "^<!-- continuo:verdict-series $S -->" "$BODY.new"; then
      awk -v s="<!-- continuo:verdict-series $S -->" '{ print } NR == 3 { print s }' "$BODY" > "$BODY.new"
    fi
    mv "$BODY.new" "$DIR/$FILE.md" || fail "判断票の置き場に書けません"
    mv "$BODY" "$DIR/superseded/adopted-source" 2>/dev/null
    printf '%s %s\n' "$S" "$R" > "$DIR/$FILE.issued"
    ;;
  local) FILE=$REF ;;
esac
echo "OPENPR=$OPENPR WINNER=$W FILE=$FILE ROUND=$(awk -v r="$R" 'BEGIN { print r + 0 }') SERIES=$S MAX=$MAX"
