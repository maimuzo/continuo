#!/bin/sh
# 前の判断票を探し、今回の周の番号を決める（「posting-review-verdict」の「判断票の貼り方」の段0 の見本）。
#
# 使い方:
#   sh find-verdict.sh KIND=計画 PR= PRREPO=<owner/repo> ISSUE_URL=<issue の URL> ISSUE_REPO=<owner/repo>
#
#   KIND=        計画 か 実装
#   PR=          実装の判断票では、実装レビューを回している pull request の番号。計画では空のまま
#   TO=手元      実装の判断票で、開いた pull request がまだ無いとき（PR= は空のまま）
#   HEAD=        TO=手元 のときの、push 先の branch の名前。省くか空なら、いまの branch
#   RETARGET=1   TO=手元 のとき、人間の指示で push 先が変わった最初の1回だけ
#   PRREPO=      その pull request があるリポジトリ。省くか空なら ISSUE_REPO と同じ
#   ISSUE_URL=   この issue の URL
#   ISSUE_REPO=  この issue のリポジトリ（owner/repo）
#
# 出力は次のどれか1行。終了コードは見ない（どの場合も 0 で終わる）。
#   前の判断票はありません。今回は1周目です。…
#   前の判断票があります。今回は N 周目です。…
#   前の判断票はありますが、遷移表を読めません。…
#   開いた pull request があります（番号 …）。…（TO=手元 のときだけ）
#   判断票を探せませんでした（…）。1周目として貼らないでください
# 出た文ごとにすることは、posting-review-verdict の SKILL.md の段0 の表にある。
# 引数が足りない・知らない引数があるときも「判断票を探せませんでした」を出す。

KIND=
PR=
PRREPO=
ISSUE_URL=
ISSUE_REPO=
TO=
HEAD=
RETARGET=
ERR=
for a in "$@"; do
  case "$a" in
    KIND=*) KIND=${a#KIND=} ;;
    PR=*) PR=${a#PR=} ;;
    PRREPO=*) PRREPO=${a#PRREPO=} ;;
    ISSUE_URL=*) ISSUE_URL=${a#ISSUE_URL=} ;;
    ISSUE_REPO=*) ISSUE_REPO=${a#ISSUE_REPO=} ;;
    TO=*) TO=${a#TO=} ;;
    HEAD=*) HEAD=${a#HEAD=} ;;
    RETARGET=*) RETARGET=${a#RETARGET=} ;;
    *) ERR="知らない引数があります: $a" ;;
  esac
done
[ -n "$PRREPO" ] || PRREPO=$ISSUE_REPO
if [ -z "$ERR" ]; then
  case "$KIND" in
    計画 | 実装) ;;
    *) ERR="KIND= は 計画 か 実装 です" ;;
  esac
fi
if [ -z "$ERR" ]; then
  case "$ISSUE_URL|$ISSUE_REPO|$PRREPO|$HEAD" in
    *'<'* | *'>'*) ERR="置き換え語（<…>）が残っています。システムプロンプトの値で埋めてください" ;;
  esac
fi
if [ -z "$ERR" ] && { [ -z "$ISSUE_URL" ] || [ -z "$ISSUE_REPO" ]; }; then
  ERR="ISSUE_URL= と ISSUE_REPO= が要ります"
fi

if [ -z "$ERR" ]; then
  case "$TO|$KIND|$PR" in
    '|'*) ;;
    '手元|実装|') ;;
    手元*) ERR="TO=手元 は KIND=実装 で PR= が空のときだけ使えます" ;;
    *) ERR="TO= は 手元 だけです" ;;
  esac
fi

# 手元の置き場の判断票（まだ pull request が無いとき）。ID は置き場のファイルの番号になる。
if [ -z "$ERR" ] && [ -n "$TO" ]; then
  GOT=$(sh "$(dirname "$0")/verdict-sync.sh" PRREPO="$PRREPO" ISSUE_URL="$ISSUE_URL" ISSUE_REPO="$ISSUE_REPO" HEAD="$HEAD" RETARGET="$RETARGET" | tail -n 1)
  OPENPR=; FILE=; ROUND=
  case "$GOT" in
    OPENPR=*)
      OPENPR=${GOT#OPENPR=}; OPENPR=${OPENPR%% *}
      FILE=${GOT#* FILE=}; FILE=${FILE%% *}
      ROUND=${GOT#* ROUND=}; ROUND=${ROUND%% *}
      ;;
    *) ERR=${GOT#ERR } ; [ -n "$ERR" ] || ERR="置き場を確かめられませんでした" ;;
  esac
  if [ -n "$ERR" ]; then
    echo "判断票を探せませんでした（${ERR}）。1周目として貼らないでください"
  elif [ -n "$OPENPR" ]; then
    echo "開いた pull request があります（番号 ${OPENPR}）。publish-verdict.sh TO=pr を叩いてから、TO= を付けず PR=${OPENPR} で叩き直してください"
  elif [ -z "$FILE" ]; then
    echo "前の判断票はありません。今回は1周目です。段5 は ID= を空のまま、NO=1 で叩きます"
  elif [ "$ROUND" -gt 0 ]; then
    echo "前の判断票があります。今回は $((ROUND + 1)) 周目です。段5 は ID=$FILE NO=$((ROUND + 1)) で叩きます"
  else
    echo "前の判断票はありますが、遷移表を読めません。段5 は ID=$FILE と、あなたが数えている今回の周の番号で叩きます"
  fi
  exit 0
fi

REPO=$ISSUE_REPO
ID=
OWN=
if [ -z "$ERR" ]; then
  if [ "$KIND" = 実装 ]; then
    REPO=$PRREPO
    if [ -z "$PR" ]; then
      ERR="PR= が空です"
    else
      ID=$(gh pr view "$PR" --repo "$PRREPO" --json comments \
        --jq '[.comments[] | select((.viewerDidAuthor or .authorAssociation == "OWNER" or .authorAssociation == "MEMBER" or .authorAssociation == "COLLABORATOR") and ((.body // "") | test("^[ \t\r\n]*<!-- code-review-result -->[ \t\r\n]*<!-- continuo:agent -->")))] | .[-1:][] | (.url | split("#issuecomment-")[1]) + (if .viewerDidAuthor then "" else " other" end)') \
        || ERR="gh pr view が失敗しました"
      # 別のアカウントの機械が貼った判断票は、書き換えずに遷移表を写して新しく貼る（段5 へ OWN=no を渡す）。
      case "$ID" in *' other') OWN=' OWN=no'; ID=${ID% other} ;; esac
    fi
  else
    ID=$(gh issue view "$ISSUE_URL" --json comments \
      --jq '[.comments[] | select(.viewerDidAuthor and ((.body // "") | test("^[ \t\r\n]*<!-- continuo:agent -->[ \t\r\n]*<!-- design-review-result -->")))] | .[-1:][] | .url | split("#issuecomment-")[1]') \
      || ERR="gh issue view が失敗しました"
  fi
fi
if [ -n "$ERR" ]; then
  echo "判断票を探せませんでした（${ERR}）。1周目として貼らないでください"
else
  case "$ID" in
    '' | *[!0-9]*)
      echo "前の判断票はありません。今回は1周目です。段5 は ID= を空のまま、NO=1 で叩きます"
      ;;
    *)
      LAST=$(gh api "repos/$REPO/issues/comments/$ID" --jq .body | tr -d '\r' \
        | awk '/^<details>/ { exit } /^[|] *[0-9]+周目 *[|]/ { n = $0; sub(/^[|] */, "", n); sub(/周目.*/, "", n); last = n + 0 } END { print last + 0 }')
      if [ "$LAST" -gt 0 ]; then
        echo "前の判断票があります。今回は $((LAST + 1)) 周目です。段5 は ID=$ID NO=$((LAST + 1))$OWN で叩きます"
      else
        echo "前の判断票はありますが、遷移表を読めません。段5 は ID=$ID$OWN と、あなたが数えている今回の周の番号で叩きます"
      fi
      ;;
  esac
fi
