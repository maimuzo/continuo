# 判断ログ: 成果をpushしてpullrequestを出す

- 対象: `docs/spec/usecases/particular_case/成果をpushしてpullrequestを出す.rucm.md`
- 作成日 / 作成モデル: 2026-10-02 / Claude Opus 5.5
- 参照した根拠資料: `internal/prompt/builtin.md`（3-1 / 3-4 / 3-5 / 3-6 / 6-1 / 6-3 / 7-2 / 7-3 / 7-4）、`docs/plans/continuo_design.md`（5-3w / 5-3za / 5-3zf）、`plugins/continuo-agent-procedures/skills/` の implementing-and-pushing / finishing-pull-request / posting-review-verdict / finishing-run。段を issue #365 に合わせた（Claude Opus 5.5）。出典の `builtin.md` の節番号は、issue #288 より前の1枚の指示書のもの（設計 5-3z の表）

## この記述を作った経緯

`指示書に沿ってissueを1件仕上げる` の経路が、pull request の入口の4通りで掛け算になっていたので、人間の決定（経路が掛け算で増える記述は分ける）に従って、ここへ分けた（issue #110）。

## 判断一覧

| # | 判断対象 | 決定した値 | 合理的決定根拠 | 出典 | 自信 |
| --- | --- | --- | --- | --- | --- |
| 1 | USE CASE NAME | 成果をpushしてpullrequestを出す | 3-4 と 3-5 の2つを含むことを名前に出した。既に在る `本家のリポジトリへPRを出す` は fork から本家へ出す場合の記述で、「PR を出す」だけだと紛れる。こちらは「成果を push して」で始め、`pull request` と綴った | `builtin.md` の 3-4 と 3-5 | 80% |
| 2 | PRIMARY ACTOR | エージェント | push するのも pull request を作るのもエージェントである | `builtin.md` の 3-5 | 90% |
| 3 | 段5 の偽 | `既にあるpullrequestを使う`。`RESUME STEP 8`（旧い版の途中の目印を外す段） | 「開いた pull request が在る: それが行き先です。新しく作りません」。旧い版が作った pull request には途中の目印が残っていることがあるので、その段へ戻す | スキル implementing-and-pushing の「pull request を出す」の段1、スキル finishing-pull-request の段4 | 90% |
| 4 | 段7 の偽を2本にしたこと | `既にあると断られる`（RESUME STEP 8）と `pullrequestを作れない`（ABORT。`blocked`） | 「既にある」と断られたら `blocked` を出さない。ほかの理由で作れなければ、理由を書いて `blocked` を出す。実装の途中では作らないので、以前の `実装の途中で作れない` は消した（issue #365 の人間の指示で、途中の push では pull request を作らず、実装レビューと手元のテストのあとに1回だけ作る） | スキル implementing-and-pushing の「この指示書が決めていないこと」、人間の指示（issue #365 の本文「途中で止まるときと60分ごとの途中経過は、push と issue のコメントだけにする。pull request は完成時に1回だけ作る」「実装レビューも、pull request を作る前に済ませる」） | 90% |
| 5 | 段9（行き先の番号を控える）を置いたこと | 入口が合流する段 | pull request のレビューは、判断票を貼る先の番号が要る。CFG を作る道具は、基本フローが条件ステップで終わると正常に終わる経路を出さないので、合流の段を最後に置いた | `builtin.md` の 3-6、rucm_to_cfg の出力 | 75% |
| 6 | `成果がworktreeの外にある` | 段1 から分岐する任意時点の代替フロー。`RESUME STEP 9` | 2つの条件が両方そろったときだけ、3-4 と 3-5 の代わりに 4-4 に従う。「下の手順はどれも当たりません」なので、担当を確かめる段も、本文を読む段も通らない | `builtin.md` の 3-4 と 3-5 | 80% |
| 7 | `出し方が書かれていない` | 入れ子。`ABORT` | 「書いていなければ、理由を書いて `blocked` を出してください」 | `builtin.md` の 3-5 | 90% |
| 8 | 止まる6つの出口の commit と push の段 | `受け入れ目標を達成できない` だけが push の段を持つ | 担当の2本は段1 で commit 済みで、push しない。`頼まれていない2つ目になる` と `pullrequestを作れない` は段4 で push 済み。`出し方が書かれていない` は branch に commit が無い | スキル implementing-and-pushing の「commit して push する」 | 85% |
| 9 | push 先・題名と本文の渡し方・途中の本文の中身・draft を断られたときの扱い・base を段にしなかったこと | rucm ブロックの外の表に書いた | どれも、終わり方も通る段も変えない | `builtin.md` の 3-4、3-5、6-3、7-3、7-4 | 80% |
| 10 | テストを生成しないこと | 生成しない | Claude Code の中で起きることを、テストから観測する手立てが無い | `scripts/check-rucm.sh` の `[W1]` の説明 | 90% |
| 11 | 段1・段3・段4 に分けたこと（commit・担当・push） | 段1 で commit し、段3 で担当を確かめ、段4 で push する | 「commit したら、push の前に、…担当を確かめます」 | スキル implementing-and-pushing の「commit して push する」の段1 | 90% |
| 12 | 段3 の偽を2本にしたこと | `別の人が担当になっている` と `担当を確かめられない`。どちらも `ABORT` | 「push しないのは、次の3つのときだけです」の2つ目と3つ目である。作業を終える前の push の前なら、どちらも commit の在りかを報告に書いて `blocked` を出す。報告に書くものが違うので2本にした。この記述はここで終わる | `builtin.md` の 3-4 と 3-1 | 85% |
| 13 | 担当者が1人もいない場合と、叩き直しを段にしなかったこと | 段3 の条件の文と、rucm ブロックの外の表に書いた | 「担当者が1人もいないときは、push します」。叩き直した結果は同じ4通りに分かれるだけで、通る段を増やさない | `builtin.md` の 3-4 と 3-1 | 80% |
| 14 | 段7 を「完成の本文の pull request を作れる」にしたこと | 条件ステップ。本文は issue を閉じる行を持つ完成の本文で、途中の目印は付けない。draft で作ることは rucm ブロックの外の表に書いた | 「本文は最初から完成の本文にします」。作るのが完成時の1回だけなので、途中の本文が要らない。draft を断られて `--draft` を外して作った場合も真の側を通すので、条件の文には draft を入れていない | スキル implementing-and-pushing の「pull request を出す」の段3 | 90% |
| 15 | 段8（途中の目印を外す）を1つの段にしたこと | 条件を文の中に書く | 目印は旧い版が作った pull request にだけ付いている。目印が無ければ何もせずに進むだけで、後ろは変わらない。以前の条件ステップと `題名と本文を書き直さない` は消した | スキル finishing-pull-request の「段4. 途中の目印が残っていたら、題名と本文を書き直す」 | 85% |
| 16 | PRECONDITION を「実装のレビューが収まり、手元のテストが全部通っている」にしたこと | 実装のレビューのあとに1回だけ通る記述にした。途中経過と止まるときの push は通らない | issue #365 の人間の指示で、途中の push では pull request を作らず、実装レビューと手元のテストのあとに1回だけ作る。作る前に確かめる2つ（レビューが収まっている・テストが通っている）を、そのまま事前条件にした。偽の側は、取り込む側の段が受ける | スキル implementing-and-pushing の「pull request を出す」の段2、人間の指示（issue #365 の本文「途中で止まるときと60分ごとの途中経過は、push と issue のコメントだけにする。pull request は完成時に1回だけ作る」「実装レビューも、pull request を作る前に済ませる」）、設計 5-3zf | 90% |
| 17 | 止まる担当の2本の POSTCONDITION に、利用者が何をすると次の run が始まるかを書かなかったこと | 書かない | `builtin.md` は、担当で止まったあとに人間が何をするかを書いていない | `builtin.md` の 3-1 | 75% |
| 18 | draft を断られた場合を代替フローにしなかったこと | 段7 の真の側として通し、rucm ブロックの外の表に書いた | 「draft を作れないリポジトリだと断られたときだけ、`--draft` を外して作ります」。作れば pull request が出来て、終わり方も、そのあと通る段も変わらない。代替フローにすると、段8 より後ろの経路がもう1組増える。`指示書に沿ってissueを1件仕上げる` の判断ログの #8 と同じ考え方である | `builtin.md` の 3-5 | 85% |
| 20 | 別のリポジトリへ出したときの `--repo` を段にしなかったこと | rucm ブロックの外の表に書いた | 「7-3 で別のリポジトリへ出したときは、`gh pr view` と `gh pr edit` の `--repo` を、出した先のリポジトリに置き換えてください」。終わり方も通る段も変えない | `builtin.md` の 3-5 と 7-3 | 85% |
| 21 | pull request を作る時点 | 実装レビューと手元のテストのあとの1回 | 「issue #365 の人間の指示で、途中の push では pull request を作らず、実装レビューと手元のテストのあとに1回だけ作る」。先に作ると、直して push するたびに CI が回り、private リポジトリの GitHub Actions の枠が減る | 人間の指示（issue #365 の本文「途中で止まるときと60分ごとの途中経過は、push と issue のコメントだけにする。pull request は完成時に1回だけ作る」「実装レビューも、pull request を作る前に済ませる」）、設計 5-3zf | 95% |
| 22 | 段2（受け入れ目標）を条件ステップにしたこと | 段1 の直後。偽の側は `受け入れ目標を達成できない`（ABORT） | 「pull request を作る前に、…目標を1つずつ見て、この pull request で達成できるかを確かめます」。達成できなければ、push し、判断票を issue へ貼り、報告して `blocked` で止まる | スキル implementing-and-pushing の「pull request を出す」の段0、スキル finishing-run の段3の2 | 85% |
| 23 | 段6（頼まれていない2つ目ではない）を条件ステップにしたこと | 段5 の直後。偽の側は `頼まれていない2つ目になる`（ABORT） | 終わった pull request だけが在り、新しい作業を頼まれていなければ、push だけして `blocked` を出す | スキル implementing-and-pushing の「pull request を出す」の段1 | 85% |
| 24 | push（段4）を、既にあるかの確かめ（段5・段6）より前に置いたこと | 段4 | スキルは確かめを先に書くが、どの枝でも push するので結果は同じである。枝ごとに担当の確かめと push を繰り返すと、担当の2本の代替フローが枝の数だけ増える | スキル implementing-and-pushing の「pull request を出す」の段1・段3 | 75% |
| 25 | branch を issue に結びつける段を置かないこと | 置かない。本文の `Closes` でつなぐ | 結びつけは、向け先が既定の branch でない pull request ではつながらず、既定の branch なら `Closes` で足りる（issue #365 の測定。2026-12-01） | issue #365 の本文の「issue と pull request のリンク」、設計 5-3zf | 90% |
| 26 | 止まる出口に「判断票を issue へ貼る」段を足したこと | push が通った出口だけ | 別の機械が、続きの周から数えるため。push できなければ貼らない。未 push のコードの判断票が残ると、別の機械が違うコードの続きを数える | スキル posting-review-verdict の「pull request ができる前の判断票」 | 85% |
| 27 | 判断票を pull request へ貼る段と draft を外す段を、ここに置かないこと | 取り込む側に置いた | システムプロンプトのフローチャートで、H（push して作る）と P（貼って draft を外す）は別の箱である | `internal/prompt/flow.go` の `FlowNodes` | 85% |

## issue #369 の注

issue #369 で、continuo の担当は GitHub の assignee ではなくカンバンの単一選択の欄「担当continuo」で持つことにした（設計 `docs/plans/continuo_design.md#3-77b`）。あわせて `--id`・`tracker.provider.handoff.recheck_interval_ms`・`tracker.provider.handoff.on_assignee_gate`・`claude.hook_bridge` を消し、状態の置き場所を起動したディレクトリの `.continuo_state/` へ移した（設計 3-17・3-17d）。対の rucm.md はいまの仕様へ直した。**この判断ログの各行は当時の判断として残し、書き換えていない。**行の中の「担当者」「assignee」「この機械のアカウント」は、いまの rucm.md では「担当continuo の欄」「この continuo（ULID）」に当たる。

流れ `別の人が担当になっている` は、`blocked` で止まるのではなく、push してよいと出たときだけ push して `working` で終える形に改めた（設計 3-77c。スキル implementing-and-pushing）。段の数と順は変えていない。
