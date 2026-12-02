# 実機で確かめるための環境

**言いたいこと。**実機の確認は**専用のカンバンとリポジトリ**で行う。**本番のカンバンは使わない。**
**この環境は消さない。**セッションをまたいで何度も使う。

---

## 何があるか

| 何 | 実体 |
| --- | --- |
| **カンバン** | `<ACCOUNT>` の **project #10**（`https://github.com/users/<ACCOUNT>/projects/10`） |
| **リポジトリ** | `<ACCOUNT>/continuo-e2e`（private） |
| **issue** | `#1 README に1行足す` |
| **ラベル** | `continuo-test`（実機テスト用）／`continuo-test/keep`（土台。消さない） |

**`<ACCOUNT>` はこのリポジトリの owner と同じである。**`gh repo view --json owner --jq .owner.login` で引ける。

**本番のカンバン（project #3）と混同しないこと。**あちらには実データが入っており、検証で書き込んではならない。

## カンバンの識別子

**API で Status を動かすときに要る。**

| 何 | 値 |
| --- | --- |
| project_id | `PVT_kwHNNEjOAYV2fA` |
| Status の field_id | `PVTSSF_lAHNNEjOAYV2fM4YE2aC` |
| issue #1 の item_id | `PVTI_lAHNNEjOAYV2fM4N9wYE` |

**Status の option_id。**

| 名前 | option_id |
| --- | --- |
| Ready | `e26993e4` |
| In Progress | `c520e6b8` |
| In Review | `5980043f` |
| Blocked | `2d4f2a34` |
| Done | `cdd586c4` |

**値が変わったら、次で引き直す。**

```bash
gh project view 10 --owner "$(gh repo view --json owner --jq .owner.login)" --format json --jq '.id'
gh project field-list 10 --owner "$(gh repo view --json owner --jq .owner.login)" --format json \
  --jq '.fields[] | select(.name=="Status") | "field=\(.id)", (.options[] | "  \(.name)=\(.id)")'
gh project item-list 10 --owner "$(gh repo view --json owner --jq .owner.login)" --format json \
  --jq '.items[] | "item=\(.id) \(.title) → \(.status)"'
```

## 使い方

**設定は毎回作り直してよい。**`continuo init` がカンバンから値を引く。

**リリースの前に確かめるときは、このファイルの `continuo`（「終わったあとの片付け」の `abandon` も含む）を、出そうとしている commit からビルドした実行ファイルのパスへ置き換えて叩く。**
PATH の `continuo` は手元に入っている前の版なので、そのまま叩くと出そうとしている版を確かめたことにならない。
ビルドのしかたは [docs/releasing.md](releasing.md) の「実機で issue を1件通す」の「出そうとしている版で回す」にある。

```bash
OWNER="$(gh repo view --json owner --jq .owner.login)"
WORK=~/continuo-e2e-work        # 置き場所は好きにしてよい
mkdir -p "$WORK" && cd "$WORK"

continuo init --project 10 --owner "$OWNER" --force .
```

**worktree の置き場所を本番と分ける。**`workspace.root` を書き換える。

```bash
# WORKFLOW.md の workspace.root を、本番（~/worktrees）以外へ向ける
#   root: ~/continuo-e2e-worktrees
mkdir -p ~/continuo-e2e-worktrees
```

**本番の continuo を動かしたまま回せる。**ロック（`.continuo_state/continuo.lock`）・socket（`<socket の置き場所>/<ULID>/`）・
worktree の ULID の段は、起動したディレクトリごとに分かれるので、分けるための設定は要らない。
**`workspace.root` を分けるのは、本番の continuo が前の版のまま動いているときのためである。**前の版は
`<workspace.root>/<ULID>/…` の worktree を自分の規則に合わない worktree として読みうる。

**`--id` は無くなった。**付けると起動しない。**`claude.hook_bridge` も無くなった。**書いてあると起動を止める。

```bash
continuo .                          # ロックは ./.continuo_state/continuo.lock
continuo abandon <issue の URL> .   # 片付けにも同じディレクトリを渡す
```

**この環境で continuo を起動すると、カンバンに「担当continuo」の欄ができ、その continuo の選択肢が足される。**
選択肢を書く `updateProjectV2Field` は、このカンバンに対してだけ許されている（下の「注意」）。

手順は [docs/releasing.md](releasing.md) の「実機で issue を1件通す」にある。

**Status の割り当ては既定のままで合う。**カンバンの選択肢を `Ready` / `In Progress` / `In Review` /
`Blocked` / `Done` の5つにしてあるので、`continuo setup` を回さなくてよい。

**前提を確かめてから起動する。**

```bash
continuo trust --dry-run .    # 何を許すかを見る
continuo doctor .             # ✗ が0件になること
continuo .                    # 起動（別の端末か背後で）
```

**issue を着手待ちへ動かす。**画面を触らずに API でできる。

```bash
gh project item-edit \
  --id PVTI_lAHNNEjOAYV2fM4N9wYE \
  --project-id PVT_kwHNNEjOAYV2fA \
  --field-id PVTSSF_lAHNNEjOAYV2fM4YE2aC \
  --single-select-option-id e26993e4      # Ready
```

**進み方を見る。**

```bash
gh project item-list 10 --owner "$OWNER" --format json --jq '.items[0] | "\(.title) → \(.status)"'
```

**前の回の作業が残っているときの片付けと、計画の確認で止まったときの手は、[docs/releasing.md](releasing.md) の「実機で issue を1件通す」にある。**
エージェントは計画を書くと了承を訊いて `Blocked` で止まるので、了承を書いてから上の Ready の1行で戻す。

**`In Review` になれば成功である。**手元の実測では、`Ready` から `In Review` まで**2分8秒**だった
（2026-08-25。途中で `agent_prompt_stalled` により1回リトライし、2回目で通った）。

## 終わったあとの片付け

**カンバンもリポジトリもラベルも消さない。**次のセッションで再利用する。

**片付けるのは、その回の実行が作ったものだけである。**

```bash
# continuo を止める（pane は閉じないので、必要なら自分で閉じる）
# このディレクトリで起動したものだけに当てる。ロックファイルを開いているプロセスを lsof で引く
# （continuo はロックファイルを開いたまま flock で握る。子プロセスには引き継がない）。
# pgrep -f でコマンド行だけを見て探さない。引数なしで起動した本番の continuo にも当たる
pid=$(lsof -t ./.continuo_state/continuo.lock 2>/dev/null)
if [ -n "$pid" ]; then
    kill -INT $pid
else
    echo "このディレクトリで起動した continuo は見つかりません（止めていません）"
fi

# worktree と branch と herdr の workspace をまとめて消す
# 起動したディレクトリ（.continuo_state/ のあるところ）を渡す。別のディレクトリを渡すと
# 「このディレクトリの continuo はまだ起動していません」で止まる
continuo abandon https://github.com/<ACCOUNT>/continuo-e2e/issues/1 . --dry-run   # 先に見る
continuo abandon https://github.com/<ACCOUNT>/continuo-e2e/issues/1 .

# カンバンの Status を戻す（Ready へ戻すと、次に起動したとき拾われる）
gh project item-edit --id PVTI_lAHNNEjOAYV2fM4N9wYE --project-id PVT_kwHNNEjOAYV2fA \
  --field-id PVTSSF_lAHNNEjOAYV2fM4YE2aC --single-select-option-id 2d4f2a34   # Blocked（拾わせない）
```

**origin に push された branch は残る。**消すなら次を叩く（**取り消せない**）。

```bash
git -C "$(ghq root)/github.com/<ACCOUNT>/continuo-e2e" push origin --delete continuo/<ACCOUNT>/continuo-e2e/1
```

**issue に付いたコメントも残る。**continuo は消さないので、溜まったら手で消す。

## この環境で確かめられること・確かめられないこと

| 何 | できるか |
| --- | --- |
| issue を着手から `In Review` まで通す | **できる** |
| `continuo abandon` の全経路（`--dry-run` / `--force` / `--park` / `--to`） | **できる**（このカンバンなら書き込んでよい） |
| リトライとバックオフ | **できる**（`agent_prompt_stalled` は実際に起きる） |
| 再起動をまたぐ引き継ぎ | **できる** |
| `EIO` / `EROFS` の経路 | **できない。**root なしに read-only 再マウントや I/O エラーを作れない |

## 注意

- **Claude Code が実際に動く。**定額プランの枠を消費する。**続けて何度も回さない**
- **`updateProjectV2Field` は、このカンバンに対してだけ許される。**本番のカンバンで呼んで既存の選択肢の `id` を渡し漏らすと、**設定済みの Status の値が消える**（`id` を全部添えれば残る。2026-12-02 に、このカンバンで測った。issue #369）。新しい版の continuo は、起動のたびにこのカンバンの「担当continuo」の欄へ選択肢を足す（既存の選択肢を全部 `id` 付きで渡す）
- **`workspace.root` を本番と同じにしない。**同じにすると、本番の worktree と混ざる
- **カンバンの題名が「continuo 動作確認（使い捨て）」のままである。**作ったときの名前で、実際は恒久である。
  変えるときは `gh project edit 10 --owner "$OWNER" --title "..."`
