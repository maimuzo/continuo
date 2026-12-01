#!/bin/sh
# 手元の置き場の実装の判断票が、公開された判断票（issue・開いた pull request）から続いているかを確かめ、置き場を揃える
# （「posting-review-verdict」の「pull request ができる前の判断票」）。find-verdict.sh・post-verdict.sh・publish-verdict.sh が叩く。
#
# 使い方:
#   sh verdict-sync.sh PRREPO=<owner/repo> ISSUE_URL=<issue の URL> ISSUE_REPO=<owner/repo> HEAD=<branch>
#
#   PRREPO=  pull request を出すリポジトリ。省くか空なら ISSUE_REPO と同じ
#   HEAD=    push 先の branch の名前。省くか空なら、いまの branch
#   RETARGET=1  人間の指示で push 先（PRREPO か HEAD）が本当に変わったとき。控えを新しい値に替える
#
# 置き場は、worktree の git の管理ディレクトリの continuo-review-verdicts/ である（commit に混ざらない）。
#   <番号>.md          pull request のコメントと同じ本文（1コメント1ファイル）
#   <番号>.issued      issue へ貼った（または issue から取り込んだ）ときの本文の cksum
#   base               この置き場が続いている公開された判断票（「issue か pr:<コメントの ID>:<最後の周>」。無ければ空）
#   cycle              この置き場を始めたときの、この branch の最後に終わった pull request の時刻（GitHub の時刻。無ければ 0）。
#                      あとから別のものが終われば新しくなる（開き直しで古くなっても、置き場は捨てない）
#   target             この置き場を始めたときの PRREPO と HEAD（書き忘れで別の branch と比べ、置き場を捨てないため）
#   superseded/        使わなくなった判断票
#   published-<番号>/  pull request へ貼り終えた判断票
#
# 新旧は、手元の時計でも周の番号でも決めない（2台が別々に進めると、どちらも当てにならない）。
# **公開された判断票の最新（P）から手元が続いていれば手元が正、続いていなければ P が正である。**
#   P は、開いた pull request の判断票の最後の1件。無ければ、issue の判断票の最後の1件のうち、
#   この branch の最後に終わった（マージか close の）pull request より後に書かれたもの。
#   書いた人の立場が OWNER / MEMBER / COLLABORATOR か、自分のものだけを見る。
#
# 出力は最後の1行が次のどれか。終了コードは常に 0。手元の絶対パスは出さない。
#   OPENPR=<番号か空> WINNER=<pr か local か none> FILE=<置き場の最後の番号か空> ROUND=<最後の周>
#   ERR <理由>

PRREPO=
ISSUE_URL=
ISSUE_REPO=
HEAD=
RETARGET=
for a in "$@"; do
  case "$a" in
    PRREPO=*) PRREPO=${a#PRREPO=} ;;
    ISSUE_URL=*) ISSUE_URL=${a#ISSUE_URL=} ;;
    ISSUE_REPO=*) ISSUE_REPO=${a#ISSUE_REPO=} ;;
    HEAD=*) HEAD=${a#HEAD=} ;;
    RETARGET=*) RETARGET=${a#RETARGET=} ;;
    *) echo "ERR 知らない引数があります: ${a%%=*}"; exit 0 ;;
  esac
done
[ -n "$PRREPO" ] || PRREPO=$ISSUE_REPO
[ -n "$HEAD" ] || HEAD=$(git branch --show-current 2>/dev/null)
fail() { echo "ERR $1"; exit 0; }
[ -n "$ISSUE_URL" ] && [ -n "$ISSUE_REPO" ] || fail "ISSUE_URL= と ISSUE_REPO= が要ります"
[ -n "$HEAD" ] || fail "branch の名前が分かりません"
case "$ISSUE_REPO" in *[!A-Za-z0-9._/-]*) fail "ISSUE_REPO= の形が違います" ;; esac
GITDIR=$(git rev-parse --absolute-git-dir 2>/dev/null) || GITDIR=
[ -n "$GITDIR" ] || fail "git の worktree の中で叩いてください"
DIR=$GITDIR/continuo-review-verdicts
mkdir -p "$DIR/superseded" 2>/dev/null || fail "判断票の置き場に書けません"

# 他人の fork の同じ名前の branch から出た pull request は数えない。
# PRREPO が issue のリポジトリと違うときは、issue のリポジトリの branch から出たものを数える
# （GitHub は、それを isCrossRepository と言う）。
PRS=$(gh pr list --repo "$PRREPO" --head "$HEAD" --state all --limit 100 --json number,isCrossRepository,headRepository,headRepositoryOwner,mergedAt,closedAt \
  --jq '.[] | select((.isCrossRepository | not) or ((.headRepositoryOwner.login + "/" + .headRepository.name) == "'"$ISSUE_REPO"'")) | "\(.number) \(.mergedAt // .closedAt // "open")"' 2>/dev/null) \
  || fail "gh pr list が失敗しました"
OPENPR=$(printf '%s\n' "$PRS" | awk '$2 == "open" { print $1; exit }')
# 最後に終わった pull request の時刻（GitHub の時刻どうしで比べる）。
END=$(printf '%s\n' "$PRS" | awk '$2 != "" && $2 != "open" { print $2 }' | LC_ALL=C sort | tail -n 1)
CYCLE=${END:-0}

round_of() {
  awk '/^<details>/ { exit }
    /^[|] *[0-9]+周目 *[|]/ { n = $0; sub(/^[|] */, "", n); sub(/周目.*/, "", n); r = n + 0 }
    END { print r + 0 }' "$1"
}
norm() { tr -d '\r' | sed -e 's/[[:space:]]*$//' | awk 'NF { f = 1 } f { l[++c] = $0 } NF { last = c } END { for (i = 1; i <= last; i++) print l[i] }'; }
local_files() { ls "$DIR" 2>/dev/null | sed -n 's/^\([0-9][0-9]*\)\.md$/\1/p' | sort -n; }
next_file() {
  n=$(ls "$DIR" "$DIR/superseded" "$DIR"/published-* 2>/dev/null | sed -n 's/^\(.*-\)\{0,1\}\([0-9][0-9]*\)\.md$/\2/p' | sort -n | tail -n 1)
  awk -v n="${n:-0}" 'BEGIN { printf "%02d", n + 1 }'
}
put_state() { printf '%s\n' "$2" 2>/dev/null > "$DIR/.state.tmp" && mv "$DIR/.state.tmp" "$DIR/$1" || fail "判断票の置き場に書けません"; }
# 置き場のファイルを全部 superseded/ へ移す。
retire() {
  t=$(date -u +%Y%m%dT%H%M%SZ)
  for n in $(local_files); do
    mv "$DIR/$n.md" "$DIR/superseded/$t-$n.md" || fail "判断票の置き場を整理できません"
    [ ! -f "$DIR/$n.issued" ] || mv "$DIR/$n.issued" "$DIR/superseded/$t-$n.issued"
  done
}

# $1 が $2 より新しい時刻か。
newer() { [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | LC_ALL=C sort | tail -n 1)" = "$1" ]; }
if [ -n "$(local_files)" ] && [ -f "$DIR/target" ] && [ "$(cat "$DIR/target")" != "$PRREPO $HEAD" ]; then
  if [ "$RETARGET" = 1 ]; then
    put_state target "$PRREPO $HEAD"
    put_state cycle "$CYCLE"
  else
    fail "この置き場を始めたときと PRREPO= か HEAD= が違います。書き忘れでなく、人間の指示で push 先が変わったときは RETARGET=1 を足します"
  fi
fi
# 前の回（終わった pull request の前）に始めた置き場は使わない。
if [ -n "$(local_files)" ] && newer "$CYCLE" "$(cat "$DIR/cycle" 2>/dev/null || echo 0)"; then
  retire
  put_state base ''
fi
[ -n "$(local_files)" ] || { put_state cycle "$CYCLE"; put_state target "$PRREPO $HEAD"; }

# 公開された判断票の最新（P）の「ID 最後の周」を出す。
CANDIDATES='[.comments[] | select((.viewerDidAuthor or .authorAssociation == "OWNER" or .authorAssociation == "MEMBER" or .authorAssociation == "COLLABORATOR") and ((.body // "") | test("^[ \t\r\n]*<!-- code-review-result -->[ \t\r\n]*<!-- continuo:agent -->")))] | .[-1:][] | (.body | gsub("\r"; "") | split("\n<details>")[0]) as $h | (($h | [split("\n")[] | capture("^[|] *(?<n>[0-9]+)周目 *[|]") | .n | tonumber] | last) // 0) as $r | "\(.url | split("#issuecomment-")[1]) \($r) \(.createdAt)"'
P=
if [ -n "$OPENPR" ]; then
  LINE=$(gh pr view "$OPENPR" --repo "$PRREPO" --json comments --jq "$CANDIDATES" 2>/dev/null) || fail "gh pr view が失敗しました"
  [ -z "$LINE" ] || P="pr $LINE"
fi
if [ -z "$P" ]; then
  LINE=$(gh issue view "$ISSUE_URL" --json comments --jq "$CANDIDATES" 2>/dev/null) || fail "gh issue view が失敗しました"
  if [ -n "$LINE" ]; then
    at=${LINE##* }
    if [ -z "$END" ] || [ "$(printf '%s\n%s\n' "$END" "$at" | LC_ALL=C sort | tail -n 1)" = "$at" ]; then P="issue $LINE"; fi
  fi
fi

W=none
if [ -n "$P" ]; then
  set -- $P
  KIND=$1; PID=$2; PROUND=$3
  KEY="$KIND:$PID:$PROUND"
  BASE=$(cat "$DIR/base" 2>/dev/null)
  # 公開された判断票を人が消したときなど、一覧の最後が、手元が続いているものより古い（ID が小さい）なら、手元が正である。
  OLDER=
  case "$BASE" in
    "$KIND":*)
      BID=${BASE#*:}; BID=${BID%%:*}
      [ -n "$(local_files)" ] && [ "$PID" -lt "$BID" ] 2>/dev/null && OLDER=1
      ;;
  esac
  if [ -n "$OLDER" ]; then
    :
  elif [ "$BASE" != "$KEY" ] || { [ "$KIND" = issue ] && [ -z "$(local_files)" ]; }; then
    REPO=$ISSUE_REPO
    [ "$KIND" = pr ] && REPO=$PRREPO
    TMP=$(mktemp "$DIR/.sync.XXXXXX" 2>/dev/null) || fail "判断票の置き場に書けません"
    # gh api は失敗すると誤りの JSON を標準出力へ出すので、終了コードと、先頭の印と周の番号の両方を確かめる。
    RAW=$(gh api "repos/$REPO/issues/comments/$PID" --jq .body 2>/dev/null) || RAW=
    printf '%s\n' "$RAW" | norm > "$TMP"
    if ! head -n 3 "$TMP" | tr '\n' ' ' | grep -Eq '^[[:space:]]*<!-- code-review-result -->[[:space:]]*<!-- continuo:agent -->' \
      || [ "$(round_of "$TMP")" != "$PROUND" ]; then
      mv "$TMP" "$DIR/superseded/unreadable"
      fail "公開された判断票を読めませんでした"
    fi
    # 置き場の中に同じ本文が在れば、貼ったあとに控える前に落ちただけなので、そこから続いている。
    same=
    for n in $(local_files); do
      # 件数だけの版（公開範囲が違う）は、遷移表と削除の有無が同じなら同じものとする。
      if grep -qx '公開範囲が違うので、件数だけを書いています。' "$TMP"; then
        awk '/^<details>/ { exit } /^- [0-9]+周目で削除:/ { sub(/:.*/, ":") } NF { print }' "$DIR/$n.md" > "$TMP.l"
        awk '/^<details>/ { exit } /^- [0-9]+周目で削除:/ { sub(/:.*/, ":") } NF { print }' "$TMP" > "$TMP.p"
        if cmp -s "$TMP.l" "$TMP.p"; then same=$n; cksum < "$DIR/$n.md" > "$DIR/$n.issued"; fi
        mv "$TMP.l" "$DIR/superseded/last-l"; mv "$TMP.p" "$DIR/superseded/last-p"
      elif norm < "$DIR/$n.md" | cmp -s - "$TMP"; then same=$n; [ "$KIND" != issue ] || cksum < "$DIR/$n.md" > "$DIR/$n.issued"; fi
    done
    if [ -z "$same" ]; then
      retire
      if [ "$KIND" = issue ]; then
        n=$(next_file)
        cp "$TMP" "$DIR/.put.tmp" && mv "$DIR/.put.tmp" "$DIR/$n.md" || fail "判断票の置き場に書けません"
        cksum < "$DIR/$n.md" > "$DIR/$n.issued"
      fi
    fi
    mv "$TMP" "$DIR/superseded/last-compared"
    put_state base "$KEY"
  fi
fi
LAST=$(local_files | tail -n 1)
ROUND=0
if [ -n "$LAST" ]; then
  W=local
  ROUND=$(round_of "$DIR/$LAST.md")
elif [ -n "$P" ]; then
  W=pr
  ROUND=$PROUND
fi
echo "OPENPR=$OPENPR WINNER=$W FILE=$LAST ROUND=$ROUND"
