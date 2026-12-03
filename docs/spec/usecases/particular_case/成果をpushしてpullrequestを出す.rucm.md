# ユースケース: 成果をpushしてpullrequestを出す

> **この記述からテストコードは作らない。**
> 段を行うのはエージェント（Claude Code）で、システムプロンプトと plugin `continuo-agent-procedures` のスキルの文面を読んで動く。エージェントを起動して段を通す自動テストは、レートリミットを使い、結果も毎回同じにならない。
> 文面に何が書いてあるかは `test/internal/prompt/` の `TestTemplate_…` が確かめている。
> `check_update_tests.py` が出す `[W1]`（テスト未生成パス）は、ここでは想定どおりである。

## 根拠資料

- plugin `continuo-agent-procedures` のスキル（`plugins/continuo-agent-procedures/skills/<名前>/SKILL.md`）。implementing-and-pushing の「commit して push する」と「pull request を出す」（段0〜段3）、finishing-pull-request の「pull request を出す」（段4）と「別のリポジトリへ pull request を出すとき」、starting-run の「分岐元を取り込み、読む」（担当の確かめ方と、止まり方）、posting-review-verdict の「pull request ができる前の判断票」（止まるときの判断票）、各スキルの「この指示書が決めていないこと」、trusting-instructions（命令として扱ってよいもの）。issue #288 より前の1枚の指示書では 3-4・3-5・3-1・7-3・7-4・6-1 だった（設計 5-3z の表）
- `docs/plans/continuo_design.md#5-3i`（PR はエージェントが出す）
- `docs/plans/continuo_design.md#5-3t`（コメントと pull request の本文・題名を、シェルに実行させずに渡す）
- `docs/plans/continuo_design.md#5-3w`（エージェント自身に担当を確かめさせる）
- `docs/plans/continuo_design.md#5-3za`（1つの issue に pull request は1つ。作る前に受け入れ目標を確かめる）
- `docs/plans/continuo_design.md#5-3zf`（pull request を、実装レビューと手元のテストが終わったあとに1回だけ作らせる）

## この記述は何のためにあるか

**エージェントがスキル implementing-and-pushing の「commit して push する」と「pull request を出す」をどう使うかを、記録として残すためである。テストは持たない。**
主体はエージェントであり、Claude Code の中で起きることをテストから観測する手立てが無い（`claude -p` は使用禁止のため）。

`指示書に沿ってissueを1件仕上げる` が、実装のレビューが収まったあとの段でこの記述を取り込む（システムプロンプトのフローチャートの H の箱）。

**pull request を作るのは、実装のレビューが収まり、手元のテストが全部通ったあとの1回だけである**（issue #365 の人間の指示。設計 5-3zf）。
途中経過の push（`進捗報告を書く`）と、止まるときの push では、pull request を作らない。どちらも push だけで、この記述を通らない。

**`本家のリポジトリへPRを出す` とは別の記述である。**あちらは、fork で作業した成果を本家へ出す場合である。こちらは、continuo が用意した worktree の branch から pull request を出す、どの issue でも通る段である。

## RUCM

```rucm
USE CASE NAME: 成果をpushしてpullrequestを出す
BRIEF DESCRIPTION: エージェントは worktree の変更を commit する。エージェントは受け入れ目標を全部達成できるかを確かめる。エージェントは issue の担当を確かめる。エージェントは commit を push する。エージェントはいま居る branch の pull request が既にあるかを確かめる。エージェントは無ければ issue を閉じる行を持つ完成の本文の pull request を draft で作る。エージェントは行き先の pull request を控える。
PRECONDITION: エージェントは continuo が用意した worktree と branch で作業している。実装のレビューは収まって終わっている。手元のテストは全部通っている。エージェントは収まった周のあとにコードを変えていない。
PRIMARY ACTOR: エージェント
SECONDARY ACTORS: システム、GitHub、利用者
DEPENDENCY: なし
GENERALIZATION: なし

BASIC FLOW:
1. エージェントは手元の変更を commit する。
2. エージェントは VALIDATES THAT 受け入れ目標を全部達成できる。
3. エージェントは VALIDATES THAT issue の担当continuo の欄の値が自分の continuo の選択肢であるか、欄が空でいちばん新しい hold が自分の continuo のものである。
4. エージェントは commit を push する。
5. エージェントは VALIDATES THAT いま居る branch の open な pull request がまだ無い。
6. エージェントは VALIDATES THAT マージ済みか close 済みの pull request が無いか、その pull request が終わったあとに信頼できる人間が新しい作業を頼んでいる。
7. エージェントは VALIDATES THAT issue を閉じる行を持つ完成の本文の pull request を作れる。
8. エージェントは、行き先の pull request の本文に旧い版が置いた途中の目印の1行が残っていれば、題名と本文を書き直して目印の1行を外す。
9. エージェントは行き先の pull request の番号を控える。
POSTCONDITION: commit は remote に載っている。行き先の pull request が1本ある。pull request の本文に issue を閉じる行がある。pull request の本文に途中の目印は無い。

SPECIFIC ALTERNATIVE FLOW 受け入れ目標を達成できない:
RFS BASIC FLOW 2
1. エージェントは commit を push する。
2. エージェントは、push が通っていて open な pull request が無ければ、手元の置き場の判断票を issue へ貼る。
3. エージェントは、達成できない目標と理由と変えたい形を、報告のコメントとして issue へ書く。
4. エージェントは応答の最後に判断を仰ぐ表明を1行書く。
5. システムはカンバンの issue の Status に blocked の遷移先を書く。
6. ABORT
POSTCONDITION: この run は pull request を作っていない。エージェントは目標を変えていない。commit は remote に載っている。issue に、達成できない目標と理由の報告のコメントがある。issue の Status は blocked の遷移先である。利用者は目標をどうするかをコメントしてから Status を dispatch_state の選択肢へ戻す。

SPECIFIC ALTERNATIVE FLOW 別の人が担当になっている:
RFS BASIC FLOW 3
1. エージェントは、担当の確かめが「いちばん新しい hold は自分のものです（push してよい）」と出たときは push して手元の判断票を issue か pull request へ貼り、そう出なかったとき（「push しない」か「担当が外れました」）は push せずに、push していない commit の branch と短い hash を issue へ書く。
2. エージェントは pull request を新しく作らない。
3. エージェントは、続きに要ることを報告のコメントとして issue へ書き、応答の最後に作業を続ける表明（working）を1行書く。
4. システムは、担当が移った run の turn の終わりなので、表明を読まず、カンバンの issue の Status を書かない。
5. ABORT
POSTCONDITION: エージェントは pull request を新しく作っていない。hold が自分のものだった場合は、commit は remote に載っていて、判断票が貼られている。そうでなかった場合は、push していない commit は worktree の branch に在り、issue にその branch と短い hash がある。issue に続きに要ることの報告のコメントがある。issue の Status は変わっていない。新しい担当は、issue のコメントと remote の branch から続ける。

SPECIFIC ALTERNATIVE FLOW 担当を確かめられない:
RFS BASIC FLOW 3
1. エージェントは commit を push しない。
2. エージェントは、担当を確かめられなかったことと、push していない commit の branch と短い hash を、報告のコメントとして issue へ書く。
3. エージェントは応答の最後に判断を仰ぐ表明を1行書く。
4. システムはカンバンの issue の Status に blocked の遷移先を書く。
5. ABORT
POSTCONDITION: エージェントは push していない。push していない commit は worktree の branch に在る。エージェントは pull request を作っていない。エージェントは判断票を issue へ貼っていない。issue に、担当を確かめられなかったことと commit の在りかの報告のコメントがある。報告のコメントは「担当が移った」と書いていない。issue の Status は blocked の遷移先である。

SPECIFIC ALTERNATIVE FLOW 既にあるpullrequestを使う:
RFS BASIC FLOW 5
1. エージェントは既にある pull request を行き先にする。
2. RESUME STEP 8
POSTCONDITION: pull request は1本のままである。push した内容は既にある pull request に入っている。

SPECIFIC ALTERNATIVE FLOW 頼まれていない2つ目になる:
RFS BASIC FLOW 6
1. エージェントは手元の置き場の判断票を issue へ貼る。
2. エージェントは、2つ目の pull request を作らずに push だけしたことを、報告のコメントとして issue へ書く。
3. エージェントは応答の最後に判断を仰ぐ表明を1行書く。
4. システムはカンバンの issue の Status に blocked の遷移先を書く。
5. ABORT
POSTCONDITION: エージェントは2つ目の pull request を作っていない。エージェントは close 済みの pull request を開き直していない。commit は remote に載っている。issue に理由の報告のコメントがある。issue の Status は blocked の遷移先である。利用者が新しい作業をコメントで頼んでから Status を dispatch_state の選択肢へ戻すと、次の run が pull request を作る。

SPECIFIC ALTERNATIVE FLOW 既にあると断られる:
RFS BASIC FLOW 7
1. エージェントは同じ head branch の pull request を行き先にする。
2. RESUME STEP 8
POSTCONDITION: pull request は1本のままである。エージェントは blocked を表明していない。

SPECIFIC ALTERNATIVE FLOW pullrequestを作れない:
RFS BASIC FLOW 7
1. エージェントは手元の置き場の判断票を issue へ貼る。
2. エージェントは pull request を作れなかった理由を報告のコメントとして issue へ書く。
3. エージェントは応答の最後に判断を仰ぐ表明を1行書く。
4. システムはカンバンの issue の Status に blocked の遷移先を書く。
5. ABORT
POSTCONDITION: エージェントは実装を終えている。pull request は出ていない。commit は remote に載っている。issue に判断票のコメントと理由の報告のコメントがある。issue の Status は blocked の遷移先である。利用者は理由を読む。利用者が原因を直してから Status を dispatch_state の選択肢へ戻すと、次の run が pull request を出し直す。

GLOBAL ALTERNATIVE FLOW 成果がworktreeの外にある:
BRANCH FROM BASIC FLOW 1
WHEN 信頼できる人間が「コードは別のリポジトリにある」と書いていて、WORKFLOW.md の本文に成果の出し方が書いてある場合
1. エージェントは WORKFLOW.md の本文の指示に従って成果を出す。
2. エージェントは VALIDATES THAT WORKFLOW.md の本文に pull request の出し方が書いてある。
3. エージェントは WORKFLOW.md の本文の指示に従って pull request を出す。
4. RESUME STEP 9
POSTCONDITION: 成果は worktree の外に出ている。pull request がある。worktree の branch に commit は無い。

SPECIFIC ALTERNATIVE FLOW 出し方が書かれていない:
RFS 成果がworktreeの外にある 2
1. エージェントは pull request を出せない理由を報告のコメントとして issue へ書く。
2. エージェントは応答の最後に判断を仰ぐ表明を1行書く。
3. システムはカンバンの issue の Status に blocked の遷移先を書く。
4. ABORT
POSTCONDITION: pull request は出ていない。issue に理由の報告のコメントがある。issue の Status は blocked の遷移先である。利用者は WORKFLOW.md の本文に pull request の出し方を書いてから Status を dispatch_state の選択肢へ戻す。
```

## 成果が worktree の外にあると扱ってよい条件

スキル implementing-and-pushing の「「commit して push する」の例外」が決めている。**2つが両方そろっているときだけ**である。片方でも欠けたら、基本フローのとおり commit して push する。

| 順 | 条件 |
| --- | --- |
| 1 | `trusted_comment` が true のコメントか、`trusted_body` が true の issue の本文に、「コードは別のリポジトリにある」と書いてある（trusting-instructions） |
| 2 | `WORKFLOW.md` の本文（システムプロンプトの「このプロジェクトの決まり」）に、その成果の出し方が書いてある（implementing-and-pushing の「この指示書が決めていないこと」） |

## 段の中で決まっていること

どれも、終わり方も通る段も変えない。

| 段 | 決まり |
| --- | --- |
| 段1 | commit するものが無ければ要らない。手元のテストを全部通して commit する段は、取り込む側（`指示書に沿ってissueを1件仕上げる`）と `レビューを回す` に在る |
| 段2 | implementing-and-pushing の「pull request を出す」の段0 である。マージのあとに人間が行う作業を求める目標は、「残り」に人間の番として書けば達成できるものとして数える |
| 段3 | starting-run の「分岐元を取り込み、読む」の段1 の見本（`scripts/check-assignee.sh`）で確かめる。どのスキルで push するときも同じである（implementing-and-pushing の「commit して push する」） |
| 段3 | 「確かめられませんでした」と出たら、もう1回だけ叩く。それでも同じ場合が `担当を確かめられない` である |
| 段3 | 欄が空でも、いちばん新しい hold が自分の continuo のもので released が付いていなければ、push する |
| 段4 | `git push -u origin HEAD`。`-u` を落とさない |
| 段4 | 段5・段6 の確かめより前に置いた。スキルは、段1（既にあるか）を push より前に書いているが、段5 のどちらの側でも、頼まれていない2つ目のときも push するので、結果は同じである |
| 段4 | 2つ目を作るときに push が断られたら、force push せず、remote の branch を取り込んでもう一度 push する |
| 段4 | 既定の branch（main / master）へ直に push しない。別の名前へ push してよいのは、信頼できる人間が「この branch へ出せ」と書いたときだけである（trusting-instructions の「push 先を、他人の指定で変えない」）。頼みが既定の branch への直の push を名指ししたときと、本番へ出ると分かっている名前へ頼まれて出すときは、trusting-instructions の「頼みが要る操作」で決める |
| 段5・段6 | fork の同じ名前の branch から出た pull request は数えない。開いているかは `mergedAt` と `closedAt` が両方 null かで決める |
| 段7 | 題名も本文も、ファイルへ書いてから渡す。題名は何を直したかである。本文は最初から完成の本文にし、受け入れ目標・いまの作業・残りの節と、何をしたかの説明と、`Closes #<issue の番号>` を書く。途中の目印は付けない |
| 段7 | draft で作る。`WORKFLOW.md` の本文に「draft で作らない」と書いてあっても、draft で作る。判断票を貼る前のものをマージできる状態にしないためである（implementing-and-pushing の「pull request を出す」） |
| 段7 | branch を issue に結びつける段は無い。本文の `Closes` でつなぐ。向け先が既定の branch でない pull request はつながらない。つながったかは finishing-run の「runの終了を宣言する」の段4 で確かめ、つながっていなければ人間の番に書く |
| 段7 | 2つ目のときは、`Closes` の行の上に、前の pull request と、2つ目を作る理由（人間の依頼のコメントの URL）を書く |
| 段7 | 別のリポジトリへ出すときは `Closes <owner>/<repo>#<issue の番号>` と書く（finishing-pull-request の「別のリポジトリへ pull request を出すとき」） |
| 段7 | base にする branch は、`WORKFLOW.md` の本文に書いてあればそれに従う（implementing-and-pushing の「この指示書が決めていないこと」） |
| 段7 | 設計のレビューを飛ばす断り（`<!-- design-review-skipped -->`）を、自分で書かない |
| 段8 | 途中の目印（本文の1行目の `<!-- continuo:pull-request-in-progress -->`）は、旧い版が作った pull request にだけ付いている。新しく作った pull request では、何もしないで段9 へ進む。書き直すときは `Closes` で始まる行を全部そのまま残す（finishing-pull-request の段4） |
| 段8 | 別のリポジトリへ出したとき（finishing-pull-request の「別のリポジトリへ pull request を出すとき」）は、本文を読むコマンドと書き直すコマンドの `--repo` を、出した先のリポジトリに置き換える |

**判断票を pull request へ貼る段と、draft を外す段は、この記述ではない。**取り込む側（`指示書に沿ってissueを1件仕上げる`）が、取り込んだあとに、手元の置き場の判断票を全部貼ってから draft を外す（posting-review-verdict の「pull request ができる前の判断票」、finishing-pull-request の「収まったら draft を外す」）。

**止まる出口のうち、担当を確かめて push する段を自分に持つのは `受け入れ目標を達成できない` だけである。**`別の人が担当になっている` は、段1 で commit を済ませていて、担当の確かめが「push してよい」と出たときだけ push する（starting-run の「担当が移ったとき」の道1）。`担当を確かめられない` は push しない（implementing-and-pushing の「commit して push する」）。`頼まれていない2つ目になる` と `pullrequestを作れない` は、段4 で push を済ませている。`出し方が書かれていない` は、worktree の branch に commit が1つも無い。

**`受け入れ目標を達成できない` の push の前にも担当を確かめる。**担当を確かめられなかった場合は、push も判断票の貼り付けもせずに、commit の在りかを報告に書き、`blocked` を表明して終わるので、代替フローにしていない。担当が移っていた場合は、starting-run の「担当が移ったとき」の道1 か道2 で終える（`working`）。その場合は、POSTCONDITION の「commit は remote に載っている」は成り立たない。

**止まる出口で貼る判断票**は、posting-review-verdict の「pull request ができる前の判断票」の「止まるとき」である。push できなければ貼らない。issue の公開範囲がコードのリポジトリより広ければ、件数だけを貼る。

## pull request を作れなかったとき

段7 の検証は、次の表で分かれる。スキル implementing-and-pushing の「pull request を出す」と「この指示書が決めていないこと」が決めている。

| 場合 | 段7 はどう通るか |
| --- | --- |
| draft を作れないリポジトリだと断られた | 真の側。`--draft` を外して作り、段8 へ進む。`--draft` を外すのは、この場合だけである。判断票を貼ったあとに検査を回し直す（取り込む側の段） |
| 「その head branch の pull request は既にある」と断られた | 偽の側。`既にあると断られる`。`blocked` を出さない |
| 差分が無いなど、上の2つ以外の理由で作れなかった | 理由を直せるものなら直して1回やり直す。作れたら真の側。それでも作れなければ偽の側で、`pullrequestを作れない`。理由を書いて `blocked` を出す |

**draft を断られた場合は、代替フローにしていない。**`--draft` を外して作れば pull request が出来て、終わり方も、そのあと通る段も変わらない。代替フローにすると、段8 より後ろの経路がもう1組増える。

## 相互作用

```mermaid
sequenceDiagram
    participant CC as エージェント
    participant GH as GitHub
    participant S as システム
    actor U as 利用者

    alt 成果がこの worktree にある
        CC->>CC: 手元の変更を commit する
        alt 受け入れ目標を全部は達成できない
            CC->>GH: 担当を確かめて push し、判断票を issue へ貼る
            CC->>GH: 達成できない目標と理由を報告のコメントとして issue へ書く
            CC->>S: blocked の表明で turn を終える
            S->>GH: Status に blocked の遷移先を書く
            U->>GH: 目標をどうするかをコメントし、Status を dispatch_state へ戻す
        else 受け入れ目標を全部達成できる
            CC->>GH: issue の担当continuo の欄の値と hold・released のコメントを要求する
            alt 別の人が担当になっている
                CC->>GH: push してよいと出たときだけ push し、続きに要ることを報告のコメントとして issue へ書く
                CC->>S: working の表明で turn を終える
                Note over S: 担当が移った run なので表明を読まず、Status を書かない
            else 担当を確かめられない
                CC->>GH: commit の在りかを報告のコメントとして issue へ書く（push しない）
                CC->>S: blocked の表明で turn を終える
                S->>GH: Status に blocked の遷移先を書く
            else 担当が自分の continuo である
                CC->>GH: commit を push する
                CC->>GH: いま居る branch の pull request を、終わったものも含めて要求する
                alt 開いたものが既にある
                    CC->>CC: 既にある pull request を行き先にする
                else 終わったものだけがあり、新しい作業を頼まれていない
                    CC->>GH: 判断票を issue へ貼り、理由を報告のコメントとして issue へ書く
                    CC->>S: blocked の表明で turn を終える
                    S->>GH: Status に blocked の遷移先を書く
                else 1件も無いか、新しい作業を頼まれている
                    CC->>GH: issue を閉じる行を持つ完成の本文の pull request の作成を draft で要求する（draft を断られたときだけ、draft を外して要求し直す）
                    alt 作れた
                        GH-->>CC: pull request の URL
                    else 同じ head branch の pull request が既にあると断られた
                        CC->>CC: その pull request を行き先にする
                    else それ以外の理由で作れない
                        CC->>GH: 判断票を issue へ貼り、理由を報告のコメントとして issue へ書く
                        CC->>S: blocked の表明で turn を終える
                        S->>GH: Status に blocked の遷移先を書く
                        U->>GH: 原因を直し、Status を dispatch_state へ戻す
                    end
                end
                opt 行き先の本文に、旧い版が置いた途中の目印が残っている
                    CC->>GH: 題名と本文を書き直して、途中の目印の1行を外す
                end
            end
        end
    else 成果がこの worktree の外にある
        CC->>GH: WORKFLOW.md の本文の指示に従って成果と pull request を出す
    end
    CC->>CC: 行き先の pull request の番号を控える
```

## フローチャート

```mermaid
flowchart TD
    BS1["1 エージェントは手元の変更を commit する"]
    BS2{"2 エージェントは VALIDATES THAT 受け入れ目標を全部達成できる"}
    BS3{"3 エージェントは VALIDATES THAT issue の担当continuo の欄の値が自分の continuo の選択肢であるか、欄が空でいちばん新しい hold が自分の continuo のものである"}
    BS4["4 エージェントは commit を push する"]
    BS5{"5 エージェントは VALIDATES THAT いま居る branch の open な pull request がまだ無い"}
    BS6{"6 エージェントは VALIDATES THAT マージ済みか close 済みの pull request が無いか、その pull request が終わったあとに信頼できる人間が新しい作業を頼んでいる"}
    BS7{"7 エージェントは VALIDATES THAT issue を閉じる行を持つ完成の本文の pull request を作れる"}
    BS8["8 エージェントは、行き先の pull request の本文に旧い版が置いた途中の目印の1行が残っていれば、題名と本文を書き直して目印の1行を外す"]
    BS9["9 エージェントは行き先の pull request の番号を控える"]
    A1S1["受け入れ目標を達成できない 1 エージェントは commit を push する"]
    A1S2["受け入れ目標を達成できない 2 エージェントは、push が通っていて open な pull request が無ければ、手元の置き場の判断票を issue へ貼る"]
    A1S3["受け入れ目標を達成できない 3 エージェントは、達成できない目標と理由と変えたい形を、報告のコメントとして issue へ書く"]
    A1S4["受け入れ目標を達成できない 4 エージェントは応答の最後に判断を仰ぐ表明を1行書く"]
    A1S5["受け入れ目標を達成できない 5 システムはカンバンの issue の Status に blocked の遷移先を書く"]
    A1S6(["受け入れ目標を達成できない 6 ABORT"])
    A2S1["別の人が担当になっている 1 エージェントは、担当の確かめが「いちばん新しい hold は自分のものです（push してよい）」と出たときは push して手元の判断票を issue か pull request へ貼り、そう出なかったとき（「push しない」か「担当が外れました」）は push せずに、push していない commit の branch と短い hash を issue へ書く"]
    A2S2["別の人が担当になっている 2 エージェントは pull request を新しく作らない"]
    A2S3["別の人が担当になっている 3 エージェントは、続きに要ることを報告のコメントとして issue へ書き、応答の最後に作業を続ける表明（working）を1行書く"]
    A2S4["別の人が担当になっている 4 システムは、担当が移った run の turn の終わりなので、表明を読まず、カンバンの issue の Status を書かない"]
    A2S5(["別の人が担当になっている 5 ABORT"])
    A3S1["担当を確かめられない 1 エージェントは commit を push しない"]
    A3S2["担当を確かめられない 2 エージェントは、担当を確かめられなかったことと、push していない commit の branch と短い hash を、報告のコメントとして issue へ書く"]
    A3S3["担当を確かめられない 3 エージェントは応答の最後に判断を仰ぐ表明を1行書く"]
    A3S4["担当を確かめられない 4 システムはカンバンの issue の Status に blocked の遷移先を書く"]
    A3S5(["担当を確かめられない 5 ABORT"])
    A4S1["既にあるpullrequestを使う 1 エージェントは既にある pull request を行き先にする"]
    A4S2["既にあるpullrequestを使う 2 RESUME STEP 8"]
    A5S1["頼まれていない2つ目になる 1 エージェントは手元の置き場の判断票を issue へ貼る"]
    A5S2["頼まれていない2つ目になる 2 エージェントは、2つ目の pull request を作らずに push だけしたことを、報告のコメントとして issue へ書く"]
    A5S3["頼まれていない2つ目になる 3 エージェントは応答の最後に判断を仰ぐ表明を1行書く"]
    A5S4["頼まれていない2つ目になる 4 システムはカンバンの issue の Status に blocked の遷移先を書く"]
    A5S5(["頼まれていない2つ目になる 5 ABORT"])
    A6S1["既にあると断られる 1 エージェントは同じ head branch の pull request を行き先にする"]
    A6S2["既にあると断られる 2 RESUME STEP 8"]
    A7S1["pullrequestを作れない 1 エージェントは手元の置き場の判断票を issue へ貼る"]
    A7S2["pullrequestを作れない 2 エージェントは pull request を作れなかった理由を報告のコメントとして issue へ書く"]
    A7S3["pullrequestを作れない 3 エージェントは応答の最後に判断を仰ぐ表明を1行書く"]
    A7S4["pullrequestを作れない 4 システムはカンバンの issue の Status に blocked の遷移先を書く"]
    A7S5(["pullrequestを作れない 5 ABORT"])
    A8S1["成果がworktreeの外にある 1 エージェントは WORKFLOW.md の本文の指示に従って成果を出す"]
    A8S2{"成果がworktreeの外にある 2 エージェントは VALIDATES THAT WORKFLOW.md の本文に pull request の出し方が書いてある"}
    A8S3["成果がworktreeの外にある 3 エージェントは WORKFLOW.md の本文の指示に従って pull request を出す"]
    A8S4["成果がworktreeの外にある 4 RESUME STEP 9"]
    A9S1["出し方が書かれていない 1 エージェントは pull request を出せない理由を報告のコメントとして issue へ書く"]
    A9S2["出し方が書かれていない 2 エージェントは応答の最後に判断を仰ぐ表明を1行書く"]
    A9S3["出し方が書かれていない 3 システムはカンバンの issue の Status に blocked の遷移先を書く"]
    A9S4(["出し方が書かれていない 4 ABORT"])
    BS1 --> BS2
    BS1 -. "WHEN 信頼できる人間が「コードは別のリポジトリにある」と書いていて、WORKFLOW.md の本文に成果の出し方が書いてある場合" .-> A8S1
    BS2 -- はい --> BS3
    BS2 -- いいえ --> A1S1
    BS3 -- はい --> BS4
    BS3 -- いいえ --> A2S1
    BS3 -- いいえ --> A3S1
    BS4 --> BS5
    BS5 -- はい --> BS6
    BS5 -- いいえ --> A4S1
    BS6 -- はい --> BS7
    BS6 -- いいえ --> A5S1
    BS7 -- はい --> BS8
    BS7 -- いいえ --> A6S1
    BS7 -- いいえ --> A7S1
    BS8 --> BS9
    A1S1 --> A1S2
    A1S2 --> A1S3
    A1S3 --> A1S4
    A1S4 --> A1S5
    A1S5 --> A1S6
    A2S1 --> A2S2
    A2S2 --> A2S3
    A2S3 --> A2S4
    A2S4 --> A2S5
    A3S1 --> A3S2
    A3S2 --> A3S3
    A3S3 --> A3S4
    A3S4 --> A3S5
    A4S1 --> A4S2
    A4S2 -. "戻る" .-> BS8
    A5S1 --> A5S2
    A5S2 --> A5S3
    A5S3 --> A5S4
    A5S4 --> A5S5
    A6S1 --> A6S2
    A6S2 -. "戻る" .-> BS8
    A7S1 --> A7S2
    A7S2 --> A7S3
    A7S3 --> A7S4
    A7S4 --> A7S5
    A8S1 --> A8S2
    A8S2 -- はい --> A8S3
    A8S2 -- いいえ --> A9S1
    A8S3 --> A8S4
    A8S4 -. "戻る" .-> BS9
    A9S1 --> A9S2
    A9S2 --> A9S3
    A9S3 --> A9S4
    BS9 --> END(["終了"])
```
