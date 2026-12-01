#!/bin/sh
# 手元の置き場の実装の判断票を、pull request か issue へ貼る（「posting-review-verdict」の「pull request ができる前の判断票」）。
#
# 使い方:
#   sh publish-verdict.sh TO=pr PRREPO=<owner/repo> ISSUE_URL=<issue の URL> ISSUE_REPO=<owner/repo> [HEAD=<branch>]
#   sh publish-verdict.sh TO=issue PRREPO=<owner/repo> ISSUE_URL=<issue の URL> ISSUE_REPO=<owner/repo> [HEAD=<branch>]
#
#   TO=pr     開いた pull request へ、置き場のファイルを古い順に貼り、貼り終えたものを published-<番号>/ へ移す。
#             同じ本文の判断票が既に在れば、貼らずに移す。1つでも貼れなければそこで止まり、非 0 で終わる
#   TO=issue  開いた pull request が無いときだけ。issue へ、前に貼ったときから周の進んだファイルだけを、新しいコメントで貼る（書き換えない）。
#             issue の公開範囲がコードのリポジトリ（PRREPO）より広いか読めないときは、件数の表だけを貼る
#   PRREPO=   pull request を出すリポジトリ。省くか空なら ISSUE_REPO と同じ
#   HEAD=     push 先の branch の名前。省くか空なら、いまの branch
#
# 出力（手元の絶対パスは出さない）と終了コード:
#   貼りました（N 件。…）        0
#   貼るものがありません（…）    0
#   貼れませんでした（…）        1
#   引数を直して、もう一度叩いてください（…）  2

TO=
PRREPO=
ISSUE_URL=
ISSUE_REPO=
HEAD=
for a in "$@"; do
  case "$a" in
    TO=*) TO=${a#TO=} ;;
    PRREPO=*) PRREPO=${a#PRREPO=} ;;
    ISSUE_URL=*) ISSUE_URL=${a#ISSUE_URL=} ;;
    ISSUE_REPO=*) ISSUE_REPO=${a#ISSUE_REPO=} ;;
    HEAD=*) HEAD=${a#HEAD=} ;;
    *) echo "引数を直して、もう一度叩いてください（知らない引数があります: ${a%%=*}）"; exit 2 ;;
  esac
done
[ -n "$PRREPO" ] || PRREPO=$ISSUE_REPO
case "$TO" in
  pr | issue) ;;
  *) echo "引数を直して、もう一度叩いてください（TO= は pr か issue です）"; exit 2 ;;
esac
case "$ISSUE_URL|$ISSUE_REPO|$PRREPO|$HEAD" in
  *'<'* | *'>'*) echo "引数を直して、もう一度叩いてください（置き換え語（<…>）が残っています）"; exit 2 ;;
esac
if [ -z "$ISSUE_URL" ] || [ -z "$ISSUE_REPO" ]; then
  echo "引数を直して、もう一度叩いてください（ISSUE_URL= と ISSUE_REPO= が要ります）"; exit 2
fi

GOT=$(sh "$(dirname "$0")/verdict-sync.sh" PRREPO="$PRREPO" ISSUE_URL="$ISSUE_URL" ISSUE_REPO="$ISSUE_REPO" HEAD="$HEAD" | tail -n 1)
case "$GOT" in
  OPENPR=*) ;;
  *) echo "貼れませんでした（${GOT#ERR }）"; exit 1 ;;
esac
OPENPR=${GOT#OPENPR=}; OPENPR=${OPENPR%% *}
WINNER=${GOT#* WINNER=}; WINNER=${WINNER%% *}
DIR=$(git rev-parse --absolute-git-dir)/continuo-review-verdicts
key_of() {
  awk '/^<details>/ { exit }
    s == "" && /<!-- continuo:verdict-series [0-9TZ]+ -->/ { s = $0; sub(/.*<!-- continuo:verdict-series /, "", s); sub(/ -->.*/, "", s) }
    /^[|] *[0-9]+周目 *[|]/ { n = $0; sub(/^[|] */, "", n); sub(/周目.*/, "", n); r = n + 0 }
    END { printf "%s %06d\n", (s == "" ? "-" : s), r }' "$1"
}
FILES=$(ls "$DIR" 2>/dev/null | sed -n 's/^\([0-9][0-9]*\)\.md$/\1/p' | sort -n)
if [ -z "$FILES" ]; then
  if [ "$WINNER" = pr ]; then
    echo "貼るものがありません（pull request の判断票がいちばん新しい）"
  else
    echo "貼るものがありません（判断票がどこにもありません）"
  fi
  exit 0
fi

TMP=$(mktemp)
NEWEST=$(mktemp)
COUNT=0

if [ "$TO" = pr ]; then
  if [ -z "$OPENPR" ]; then echo "貼れませんでした（開いた pull request がありません）"; exit 1; fi
  # 自分が貼った判断票の ID。前に貼ったあと、移す前に落ちたときに、二重に貼らないため。
  IDS=$(gh pr view "$OPENPR" --repo "$PRREPO" --json comments \
    --jq '.comments[] | select(.viewerDidAuthor and ((.body // "") | test("^[ \t\r\n]*<!-- code-review-result -->[ \t\r\n]*<!-- continuo:agent -->"))) | .url | split("#issuecomment-")[1]') \
    || { echo "貼れませんでした（gh pr view が失敗しました）"; exit 1; }
  mkdir -p "$DIR/published-$OPENPR" || { echo "貼れませんでした（置き場に書けません）"; exit 1; }
  for n in $FILES; do
    sed -e 's/[[:space:]]*$//' "$DIR/$n.md" | awk '{ l[NR] = $0 } NF { last = NR } END { for (i = 1; i <= last; i++) print l[i] }' > "$TMP"
    if [ ! -s "$TMP" ]; then echo "貼れませんでした（ファイル $n を読めません。残りは置き場に在ります）"; exit 1; fi
    dup=
    for id in $IDS; do
      RAW=$(gh api "repos/$PRREPO/issues/comments/$id" --jq .body 2>/dev/null) || { echo "貼れませんでした（pull request の判断票 $id を読めず、二重に貼らないか確かめられません）"; exit 1; }
      printf '%s\n' "$RAW" | tr -d '\r' | sed -e 's/[[:space:]]*$//' \
        | awk '{ l[NR] = $0 } NF { last = NR } END { for (i = 1; i <= last; i++) print l[i] }' > "$NEWEST"
      if cmp -s "$TMP" "$NEWEST"; then dup=1; break; fi
    done
    if [ -z "$dup" ]; then
      gh pr comment "$OPENPR" --repo "$PRREPO" --body-file "$DIR/$n.md" || { echo "貼れませんでした（ファイル $n を pull request へ貼れません。残りは置き場に在ります）"; exit 1; }
      COUNT=$((COUNT + 1))
    fi
    mv "$DIR/$n.md" "$DIR/published-$OPENPR/$n.md" || { echo "貼れませんでした（置き場に書けません）"; exit 1; }
    [ ! -f "$DIR/$n.issued" ] || mv "$DIR/$n.issued" "$DIR/published-$OPENPR/$n.issued"
  done
  echo "貼りました（$COUNT 件。pull request ${OPENPR}）"
  exit 0
fi

if [ -n "$OPENPR" ]; then
  echo "貼るものがありません（開いた pull request ${OPENPR} が在ります。TO=pr で貼ります）"
  exit 0
fi

# 公開範囲の広さ。読めなければ 0。
rank() {
  case "$(gh repo view "$1" --json visibility --jq .visibility 2>/dev/null)" in
    PUBLIC) echo 3 ;;
    INTERNAL) echo 2 ;;
    PRIVATE) echo 1 ;;
    *) echo 0 ;;
  esac
}
LIMIT=
if [ "$PRREPO" != "$ISSUE_REPO" ]; then
  I=$(rank "$ISSUE_REPO"); C=$(rank "$PRREPO")
  if [ "$I" = 0 ] || [ "$C" = 0 ] || [ "$I" -gt "$C" ]; then LIMIT=1; fi
fi
for n in $FILES; do
  k=$(key_of "$DIR/$n.md")
  if [ "$(cat "$DIR/$n.issued" 2>/dev/null)" = "$k" ]; then continue; fi
  if [ -n "$LIMIT" ]; then
    # 件数の表だけにする。削除は、中身を伏せて有無だけを残す（収まったかの判定に要る）。
    # 続きを書き足せるように、空の <details> を1つ付ける。
    awk '/^<details>/ { exit }
      /^- [0-9]+周目で削除:/ { sub(/:.*/, ": （中身は公開範囲が違うので書きません）") }
      { print }' "$DIR/$n.md" > "$TMP"
    printf '<details>\n<summary>前の周の中身</summary>\n\n公開範囲が違うので、件数だけを書いています。\n\n</details>\n' >> "$TMP"
  else
    cat "$DIR/$n.md" > "$TMP"
  fi
  gh issue comment "$ISSUE_URL" --body-file "$TMP" || { echo "貼れませんでした（ファイル $n を issue へ貼れません）"; exit 1; }
  printf '%s\n' "$k" > "$DIR/.issued.tmp" && mv "$DIR/.issued.tmp" "$DIR/$n.issued"
  COUNT=$((COUNT + 1))
done
if [ "$COUNT" = 0 ]; then
  echo "貼るものがありません（issue に貼ったものが最新です）"
else
  echo "貼りました（$COUNT 件。issue）"
fi
