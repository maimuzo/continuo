# ユースケース: 再起動して実行中のissueを引き継ぐ

## 根拠資料

- `docs/plans/continuo_design.md#3-3`（run を指す識別子。セッション UUID は `--resume` で戻す）
- `docs/plans/continuo_design.md#3-4`（状態は in-memory。再起動時の復元手順の段1 から段9。起動から復元までの順序の段3a と段3b。取り直しに失敗した run と direct chat のカードは pane を閉じない）
- `docs/plans/continuo_design.md#3-27`（usage API と statusline の切り替え・使用率の受け取り方・`quota.json`・statusline取得・statusline を使えないとき）
- `docs/plans/continuo_design.md#3-6`（起動時の検査。落ちても pane を閉じない）
- `docs/plans/continuo_design.md#3-17`（二重起動は flock で防ぐ）
- `docs/plans/continuo_design.md#3-18`（身元ファイルと引き継いだ回数）
- `docs/plans/continuo_design.md#3-19`（落ちている間に届かなかった通知を取り戻す）
- `docs/plans/continuo_design.md#3-23`（hook を受ける socket のパス。前回と違えば引き継がない）
- `docs/plans/continuo_design.md#8-1`（再起動後は引き渡し状態の worker を止めない）
- `docs/plans/continuo_design.md#3-83f`（agent 名を問わず閉じる worktree の集合）
- `docs/plans/continuo_design.md#3-83j`（再起動で direct chat のカードの pane を閉じない）
- `docs/plans/continuo_design.md#3-85c`（引き継がない pane を閉じたら、閉じた記録を書く）
- `docs/plans/continuo_design.md#3-49`（身元を確かめられない worktree の復元と、止まり方）
- `internal/daemon/daemon.go` の `Run`（起動の段1 から段5）、`build`
- `internal/cli/cli.go` の `runMain`（ログの出力先と終了コード）
- `internal/orchestrator/restore.go` の `Restore`、`handleBrokenWorktrees`、`recoverIdentity`、`slugAgrees`、`scanIdentities`、`pathAgrees`、`refetchByIdentities`、`matchPanes`、`closeExtraPanes`、`decideAdoptions`、`decideOne`、`issueAgreesWithPath`、`moveToFailure`、`closePaneInto`
- `internal/orchestrator/orchestrator.go` の `Adopt`、`Run`、`Tick`、`DisableStatusline`
- `internal/orchestrator/turn.go` の `startTurnLoop`
- `internal/orchestrator/directchat.go` の `addToCloseSet`
- `internal/orchestrator/relay.go` の `recordWorkerClosed`、`relayEnabled`
- `internal/orchestrator/statuslinefetch.go` の `PrepareStatusline`、`cleanupStatuslineLeftovers`
- `internal/orchestrator/quota.go` の `loadQuota`
- `internal/workspace/scan.go` の `Scan` と `internal/workspace/identity.go` の `IncrementTakeover`
- `internal/workspace/broken.go` の `ScanBroken`、`PathClueOf`、`NextSteps`
- `internal/lock/lock.go` の `Acquire`

起動時の掃除は `起動時に終わったworktreeと孤児branchを掃除する.rucm.md` に、pane が残っていない run の扱いは `再起動でpaneが残っていないrunを扱う.rucm.md` に書いてある。
起動を終えたあとに常駐を止める流れ（Ctrl+C と SIGTERM）は `巡回が回っているあいだに常駐を止める.rucm.md` に書いてある。

## RUCM

```rucm
USE CASE NAME: 再起動して実行中のissueを引き継ぐ
BRIEF DESCRIPTION: 利用者は落ちた continuo を起動し直す。システムは worktree の身元ファイルとボードと herdr の pane を突き合わせ、前回の run を1件引き継ぐかどうかを決める。システムは hook の socket を listen して逃がし先の hook を読み戻し、引き継ぐと決めた run を印の集合に入れる。システムは起動時の掃除を済ませてから巡回を始める。
PRECONDITION: 前回の continuo のプロセスは終了している。worktree の置き場所に前回の run の worktree が1つある。
PRIMARY ACTOR: 利用者
SECONDARY ACTORS: GitHub Projects v2、herdr、Claude Code
DEPENDENCY: INCLUDE USE CASE 起動時に終わったworktreeと孤児branchを掃除する、INCLUDE USE CASE 再起動でpaneが残っていないrunを扱う
GENERALIZATION: なし

BASIC FLOW:
1. 利用者はシステムに continuo の常駐の開始を要求する。
2. システムは VALIDATES THAT 設定ファイルの読み込みと検証を通る。
3. システムは VALIDATES THAT ロックファイルの flock を取れる。
4. システムは VALIDATES THAT GitHub のトークンを取得して依存を組み立てられる。
5. システムは VALIDATES THAT 起動時の検査をすべて通る。
6. システムは閉じ残しの一覧にある statusline取得用の herdr の workspace を閉じる。
7. システムは rate_limit.source が none でなければ quota.json を読む。
8. システムは rate_limit.source が none でなければ sl.sock の listen を始める。
9. システムは VALIDATES THAT sl.sock の listen の結果で起動を続けられる。
10. システムは worktree の置き場所から身元を確かめられない worktree を探す。
11. システムは身元を確かめられない worktree の身元ファイルを、置き場所と herdr の pane の label とボードから書き直す。
12. システムは VALIDATES THAT 身元を確かめられない worktree が1つも残っていない。
13. システムは worktree の置き場所を4階層まで走査する。
14. システムは worktree の中の身元ファイルを読む。
15. システムは VALIDATES THAT 身元ファイルに project item の ID がある。
16. システムは VALIDATES THAT 身元ファイルが名乗る owner とリポジトリ名が worktree の置き場所の階層と一致する。
17. システムは VALIDATES THAT 同じ project item の ID を名乗る worktree のうち、作成時刻がいちばん新しい worktree である。
18. システムは VALIDATES THAT herdr から pane と agent の一覧を取れる。
19. システムは VALIDATES THAT worktree のパスと cwd が一致する pane がある。
20. システムは VALIDATES THAT ボードを project item の ID 指定で取り直せている。
21. システムは VALIDATES THAT 取り直した結果に身元ファイルの project item がある。
22. システムは VALIDATES THAT 取り直した issue の owner とリポジトリ名が worktree の置き場所の階層と一致する。
23. システムは VALIDATES THAT 取り直した Status が cleanup.on_states に入っていない。
24. システムは VALIDATES THAT 取り直した Status が active_states に入っている。
25. システムは VALIDATES THAT 身元ファイルの socket のパスが、空であるか今回の hook を受ける socket のパスと一致する。
26. システムは VALIDATES THAT agent の一覧に pane に対応する agent 名がある。
27. システムは VALIDATES THAT pane の agent_session か身元ファイルからセッション UUID を取れる。
28. システムは VALIDATES THAT agent_status が idle と done と working と blocked のどれかである。
29. システムは VALIDATES THAT agent_status が blocked でない。
30. システムは VALIDATES THAT 身元ファイルの引き継いだ回数が、0 より大きい agent.max_takeover に達していない。
31. システムは身元ファイルの引き継いだ回数を1つ増やす。
32. IF agent_status が working である THEN
33.   システムは run の実行時状態に turn の終わりを待つ印を入れる。
34. ELSE
35.   システムは run の実行時状態に次の turn を要する印を入れる。
36. ENDIF
37. システムは VALIDATES THAT hook を受ける socket の listen を始められる。
38. システムは逃がし先に溜まった hook を読み戻す。
39. システムは引き継ぐと決めた run を印の集合と実行中の一覧に入れる。
40. システムは印の集合に入れた run の turn 数を 1 から数え直す。
41. システムは溜めた hook の配送を始める。
42. システムは復元を終えたことを記録に残す。
43. INCLUDE USE CASE 起動時に終わったworktreeと孤児branchを掃除する
44. システムは server.port が設定されていればダッシュボードを開く。
45. システムは巡回のループを始める。
46. システムは最初の巡回を回す。
POSTCONDITION: continuo は常駐している。hook を受ける socket は listen している。システムが引き継ぐと決めた run は印の集合に入っている。システムが引き継ぐと決めた run の herdr の pane は閉じていない。システムが引き継ぐと決めた run の branch は残っている。システムが引き継ぐと決めた run の turn 数は 1 から数え直している。最初の巡回は、印を持つ run の担当continuo の欄の値がほかの continuo の選択肢でなければ、次の turn を要する印を持つ run に継続の指示を送る。継続の指示は、使える値でマージンを切った期間が在り Claude Code が動けるなら、切り上げの文面である。最初の巡回は、印を持つ run の担当continuo の欄の値がほかの continuo の選択肢でなければ、turn の終わりを待つ印を持つ run の Stop hook を待つ。

SPECIFIC ALTERNATIVE FLOW 設定の不備:
RFS BASIC FLOW 2
1. システムは利用者に起動できない理由を応答する。
2. ABORT
POSTCONDITION: continuo は常駐していない。システムはロックファイルの flock を取っていない。herdr の pane は閉じていない。理由は標準エラーに出ている。終了コード 1 が返っている。

SPECIFIC ALTERNATIVE FLOW 二重起動:
RFS BASIC FLOW 3
1. システムは利用者に continuo が既に動いていることを応答する。
2. システムは herdr の pane を1つも閉じずに終了する。
3. ABORT
POSTCONDITION: 2つめの continuo のプロセスは終了している。1つめの continuo のプロセスは動いている。herdr の pane は閉じていない。理由は標準エラーに出ている。終了コード 1 が返っている。

SPECIFIC ALTERNATIVE FLOW 依存の組み立ての失敗:
RFS BASIC FLOW 4
1. システムは利用者に依存を組み立てられない理由を応答する。
2. システムは herdr の pane を1つも閉じずに終了する。
3. ABORT
POSTCONDITION: continuo は常駐していない。herdr の pane は閉じていない。worktree は残っている。issue の Status は変わっていない。理由は標準エラーに出ている。終了コード 1 が返っている。

SPECIFIC ALTERNATIVE FLOW 前提の不足:
RFS BASIC FLOW 5
1. システムは利用者に失敗した検査の名前と直し方を応答する。
2. システムは herdr の pane を1つも閉じずに終了する。
3. ABORT
POSTCONDITION: continuo は常駐していない。herdr の pane は閉じていない。worktree は残っている。issue の Status は変わっていない。理由は標準エラーに出ている。終了コード 1 が返っている。

SPECIFIC ALTERNATIVE FLOW 使用率の受け口を開けない:
RFS BASIC FLOW 9
1. システムは利用者に rate_limit.source が statusline なのに sl.sock を開けない理由を応答する。
2. システムは herdr の pane を1つも閉じずに終了する。
3. ABORT
POSTCONDITION: continuo は常駐していない。herdr の pane は閉じていない。worktree は残っている。issue の Status は変わっていない。理由は標準エラーに出ている。終了コード 1 が返っている。

SPECIFIC ALTERNATIVE FLOW 復元できない壊れたworktree:
RFS BASIC FLOW 12
1. システムは利用者に何が起きているかと次に何をすべきかを応答する。
2. システムは VALIDATES THAT 設定の workspace.on_broken_worktree が skip である。
3. システムは壊れた worktree を引き継ぎの候補から外す。
4. RESUME STEP 37
POSTCONDITION: 壊れた worktree は残っている。システムはボードへ1バイトも書いていない。herdr の pane は閉じていない。issue は印の集合に入っていない。

SPECIFIC ALTERNATIVE FLOW 壊れたworktreeでの停止:
RFS 復元できない壊れたworktree 2
1. システムは利用者に壊れた worktree の件数とパスを応答する。
2. システムは herdr の pane を1つも閉じずに終了する。
3. ABORT
POSTCONDITION: continuo は常駐していない。壊れた worktree は残っている。システムはボードへ1バイトも書いていない。herdr の pane は閉じていない。理由は標準エラーに出ている。終了コード 1 が返っている。

SPECIFIC ALTERNATIVE FLOW 項目IDの不在:
RFS BASIC FLOW 15
1. システムは身元ファイルに project item の ID が無いことを記録に残す。
2. システムは worktree を引き継ぎの候補から外す。
3. RESUME STEP 37
POSTCONDITION: worktree は残っている。システムはボードへ1バイトも書いていない。herdr の pane は閉じていない。issue は印の集合に入っていない。

SPECIFIC ALTERNATIVE FLOW 名乗りの食い違い:
RFS BASIC FLOW 16
1. システムは置き場所の階層と身元ファイルの名乗りが食い違ったことを記録に残す。
2. システムは worktree を引き継ぎの候補から外す。
3. RESUME STEP 37
POSTCONDITION: worktree は残っている。システムはボードへ1バイトも書いていない。herdr の pane は閉じていない。issue は印の集合に入っていない。

SPECIFIC ALTERNATIVE FLOW 重複した古いworktree:
RFS BASIC FLOW 17
1. システムは同じ issue の worktree が2つあることを記録に残す。
2. システムは作成時刻が古いほうの worktree を引き継ぎの候補から外す。
3. システムは古いほうの worktree を cwd に持つ herdr の pane を閉じる。
4. RESUME STEP 37
POSTCONDITION: 古いほうの worktree は残っている。古いほうの worktree の herdr の pane は閉じている。システムは Claude Code を閉じた記録のコメントを書いていない。issue の Status は変わっていない。

SPECIFIC ALTERNATIVE FLOW ボードの取り直しの失敗:
RFS BASIC FLOW 20
1. システムは取り直しに失敗したので引き継がないことを記録に残す。
2. システムは herdr の pane を閉じずに残す。
3. システムは worktree を閉じる集合に入れる。
4. RESUME STEP 37
POSTCONDITION: herdr の pane は閉じていない。worktree は残っている。issue の Status は変わっていない。issue は印の集合に入っていない。worktree は閉じる集合に入っている。システムは Claude Code を閉じた記録のコメントを書いていない。

SPECIFIC ALTERNATIVE FLOW 一覧の取得の失敗:
RFS BASIC FLOW 18
1. システムは pane が生きているかどうかの判断を保留する。
2. システムは herdr の pane を1つも閉じない。
3. システムは worktree を閉じる集合に入れる。
4. RESUME STEP 37
POSTCONDITION: herdr の pane は閉じていない。worktree は残っている。issue の Status は変わっていない。issue は印の集合に入っていない。worktree は閉じる集合に入っている。

SPECIFIC ALTERNATIVE FLOW paneの不在:
RFS BASIC FLOW 19
1. システムは VALIDATES THAT hook を受ける socket の listen を始められる。
2. システムは逃がし先に溜まった hook を読み戻す。
3. システムは溜めた hook の配送を始める。
4. INCLUDE USE CASE 再起動でpaneが残っていないrunを扱う
5. RESUME STEP 42
POSTCONDITION: issue は印の集合に入っていない。herdr の pane は1つも閉じていない。continuo は常駐している。

SPECIFIC ALTERNATIVE FLOW pane無しでhookの受け口を開けない:
RFS paneの不在 1
1. システムは利用者に hook を受ける socket の listen を始められない理由を応答する。
2. システムは herdr の pane を1つも閉じずに終了する。
3. ABORT
POSTCONDITION: continuo は常駐していない。herdr の pane は閉じていない。worktree は残っている。issue の Status は変わっていない。理由は標準エラーに出ている。終了コード 1 が返っている。

SPECIFIC ALTERNATIVE FLOW 取り直しでの不在:
RFS BASIC FLOW 21
1. システムは取り直しで project item が見つからないことを記録に残す。
2. システムは herdr の pane と worktree を残す。
3. RESUME STEP 37
POSTCONDITION: herdr の pane は閉じていない。worktree は残っている。システムはボードへ1バイトも書いていない。issue は印の集合に入っていない。

SPECIFIC ALTERNATIVE FLOW issueの取り違え:
RFS BASIC FLOW 22
1. システムは取り直した issue と置き場所の階層が食い違ったことを記録に残す。
2. システムは herdr の pane と worktree を残す。
3. RESUME STEP 37
POSTCONDITION: herdr の pane は閉じていない。worktree は残っている。取り直した issue の Status は変わっていない。issue は印の集合に入っていない。

SPECIFIC ALTERNATIVE FLOW 片付け対象のStatus:
RFS BASIC FLOW 23
1. システムは herdr の pane を閉じる。
2. システムは Claude Code を閉じた記録を issue に1件コメントする。
3. システムは worktree と branch を片付ける。
4. RESUME STEP 37
POSTCONDITION: herdr の pane は閉じている。issue に Claude Code を閉じた記録のコメントが1件増えている。片付けの条件を満たした worktree は消えている。issue の Status は変わっていない。issue は印の集合に入っていない。

SPECIFIC ALTERNATIVE FLOW 作業中でないStatus:
RFS BASIC FLOW 24
1. システムは VALIDATES THAT 取り直した Status が direct_chat_state である。
2. システムは VALIDATES THAT direct chat のカードの pane を引き継ぐ条件がすべて揃っている。
3. システムは身元ファイルの引き継いだ回数を1つ増やす。
4. システムは run の実行時状態に direct chat の印を入れる。
5. RESUME STEP 37
POSTCONDITION: システムは run を引き継ぐと決めている。run の実行時状態は direct chat の印を持っている。herdr の pane は閉じていない。システムは run に指示を1回も送らない。issue の Status は direct_chat_state の選択肢のままである。

SPECIFIC ALTERNATIVE FLOW 引き渡し状態:
RFS 作業中でないStatus 1
1. システムは herdr の pane を閉じずに残す。
2. システムは worktree を残す。
3. RESUME STEP 5
POSTCONDITION: herdr の pane は閉じていない。worktree は残っている。issue の Status は変わっていない。issue は印の集合に入っていない。利用者は pane の中身を読める。

SPECIFIC ALTERNATIVE FLOW directChatの見送り:
RFS 作業中でないStatus 2
1. システムは引き継げない理由を記録に残す。
2. システムは herdr の pane を閉じずに残す。
3. システムは worktree を閉じる集合に入れる。
4. RESUME STEP 5
POSTCONDITION: herdr の pane は閉じていない。worktree は残っている。issue の Status は direct_chat_state の選択肢のままである。システムは issue にコメントを書いていない。issue は印の集合に入っていない。worktree は閉じる集合に入っている。

BOUNDED ALTERNATIVE FLOW 引き継げないpane:
RFS BASIC FLOW 25,26,27,28
1. システムは引き継げない理由を記録に残す。
2. システムは herdr の pane を閉じる。
3. システムは Claude Code を閉じた記録を issue に1件コメントする。
4. RESUME STEP 37
POSTCONDITION: herdr の pane は閉じている。issue に Claude Code を閉じた記録のコメントが1件増えている。worktree は残っている。issue の Status は変わっていない。issue は印の集合に入っていない。

SPECIFIC ALTERNATIVE FLOW 権限の確認での停止:
RFS BASIC FLOW 29
1. システムはボードの issue の Status に failure_state の選択肢を書く。
2. システムは引き渡しの通知を issue に1件コメントする。
3. システムは herdr の pane を閉じる。
4. システムは Claude Code を閉じた記録を issue に1件コメントする。
5. RESUME STEP 37
POSTCONDITION: issue の Status は failure_state の選択肢である。herdr の pane は閉じている。issue に引き渡しの通知のコメントが1件増えている。issue に Claude Code を閉じた記録のコメントが1件増えている。保留中の権限の要求は pane ごと消えている。worktree は残っている。issue は印の集合に入っていない。

SPECIFIC ALTERNATIVE FLOW 引き継ぎの上限:
RFS BASIC FLOW 30
1. システムはボードの issue の Status に failure_state の選択肢を書く。
2. システムは引き渡しの通知を issue に1件コメントする。
3. システムは herdr の pane を閉じる。
4. システムは Claude Code を閉じた記録を issue に1件コメントする。
5. RESUME STEP 37
POSTCONDITION: issue の Status は failure_state の選択肢である。herdr の pane は閉じている。issue に引き渡しの通知のコメントが1件増えている。issue に Claude Code を閉じた記録のコメントが1件増えている。continuo は turn を1回も送っていない。worktree は残っている。issue は印の集合に入っていない。

SPECIFIC ALTERNATIVE FLOW hookの受け口を開けない:
RFS BASIC FLOW 37
1. システムは利用者に hook を受ける socket の listen を始められない理由を応答する。
2. システムは終了のときに herdr の pane を閉じない。
3. ABORT
POSTCONDITION: continuo は常駐していない。システムは終了のときに herdr の pane を閉じていない。システムが引き継ぐと決めた run の herdr の pane は閉じていない。worktree は残っている。システムが引き継ぐと決めた run の身元ファイルは、引き継いだ回数が1つ増えたままである。システムが引き継がないと決めた run に行った扱いは、行ったままである。理由は標準エラーに出ている。終了コード 1 が返っている。
```

## この記述が追うのは、前回の run の worktree 1件である

**言いたいこと。**起動の処理は置き場所の worktree を全件まとめて扱うが、引き継ぐかどうかは worktree ごとに決まる。
この記述は worktree 1件を追い、その1件を引き継がないと決めた経路も、起動を止めない限り基本フローへ戻す。

| 引き継がないと決めたあと、実装が次に行う段 | 戻り先 |
| --- | --- |
| hook を受ける socket の listen（どの worktree の結末のあとでも、`Restore` が1回だけ行う） | ステップ37 |
| pane が無い worktree の扱い（配送の開始のあとに行う。`再起動でpaneが残っていないrunを扱う` を引く）。そのあと復元の終わりの記録 | ステップ42 |

**listen の検査は基本フローのステップ37 の1か所である。**引き継がないと決めた経路もここへ戻るので、
「引き継ぐ run が1件も無い再起動で listen に失敗して起動を止める」経路も `hookの受け口を開けない` に届く。
`paneの不在` だけは、listen・読み戻し・配送の開始のあとに pane の無い worktree の扱いが来るので、基本フローへ戻れない。
同じ listen を代替フローの中で検査し、偽の側を `pane無しでhookの受け口を開けない` に出した。

**ステップ39 と40 は、システムが引き継ぐと決めた run の集まりに対する段である**（`Restore` は引き継ぐと決めた run を順に `Adopt` へ渡す）。
引き継がないと決めた経路では、追っている worktree の run はその集まりに入っていない。
**ステップ39 では、あわせて issue ごとのディレクトリの取り得る値のファイル（`status-signal.json`）を、いまの設定で書き直す**（設計 3-25。issue #274）。
`tracker.status_signal_map` が変わるのは再起動のときだけなので、ここで書き直せば `continuo hook` とシステムは同じ対応表を見る。**書けなくても引き継ぎは止めない**（WARN を出すだけ）ので、段にしていない。

**基本フローの事後条件は、ステップ37 以降へ戻ったどの経路でも成り立つ形で書いた。**
引き継いだ run についての条件は「システムが引き継ぐと決めた run は」で始めてある。引き継がない経路の結果は、それぞれの代替フローの事後条件に書いた。

## 起動を止める失敗

**どれも、理由をログ（標準エラー）へ出して終了コード 1 で終わる。herdr の pane は1つも閉じない。**

| 代替フロー | 実装のどこで止まるか |
| --- | --- |
| 設定の不備 | `Run` の段1。設定ファイルの読み込みと検証、`.continuo_state/` のロックと ULID の解決、送るプロンプトの変数の検査、GraphQL の接続先の検査、hook を受ける socket の置き場所の用意 |
| 二重起動 | `Run` の段2。ロックファイルを開けないときも同じ段で止まる（文言は「既に動いている」ではなく、ロックファイルを開けないことを言う） |
| 依存の組み立ての失敗 | `Run` の段2b（`build`）。`gh` が無い、トークンを取得できない、`rate_limit.source` が `statusline` で `sl.sock` のパスが長すぎる、など |
| 前提の不足 | `Run` の段3（起動時の検査） |
| 使用率の受け口を開けない | `Run` の段3b。`rate_limit.source` が `statusline` で `sl.sock` を開けないときだけ |
| 壊れたworktreeでの停止 | `handleBrokenWorktrees`。`workspace.on_broken_worktree` が `stop`（既定） |
| hookの受け口を開けない、pane無しでhookの受け口を開けない | `Restore` の段5d |

**依存の組み立てと起動時の検査の途中で Ctrl+C を受けたときも、終了コード 1 で終わる**（`依存の組み立ての失敗`・`前提の不足` の経路）。
どちらも外部コマンドと herdr と GitHub を、Ctrl+C で切れる ctx で呼ぶ。切れた ctx では呼び出しが誤りを返し、`Run` はそれを起動の失敗として返す。`巡回が回っているあいだに常駐を止める` の流れ（終了コード 0）にはならない。
身元を確かめられない worktree が在って `workspace.on_broken_worktree` が `stop` のときも、切れた ctx で issue の引き直しが失敗すれば `壊れたworktreeでの停止`（終了コード 1）になる。
取り消し済みの ctx で `exec.CommandContext` が `context canceled` を返すことは、小さなプログラムを走らせて確かめた（2026-10-02）。herdr のクライアントと GraphQL のクライアントが切れた ctx で誤りを返すことは、走らせて確かめていない。

**hook を受ける socket の listen は、引き継がない経路でも同じ1回の呼び出しである。**
始められなければ、どの worktree の結末のあとでも起動を止める。引き継がないと決めたときに済ませた扱い（pane の close・Status の書き込み・コメント）は、そのまま残る。

## 取り直しの失敗を見るのは、pane の有無を見たあとである

**言いたいこと。**ボードの取り直しの要求は、herdr の一覧を取るより前に1回だけ送る（`Restore` の段3）。
**だが、その失敗を見るのは pane の有無を見たあとである**（`decideAdoptions` が pane の有無で振り分け、`decideOne` と `restoreWithoutPane` がそれぞれ失敗を見る）。
だからステップは、一覧（18）、pane の有無（19）、取り直せているか（20）の順に並べた。

| pane | 取り直し | 経路 |
| --- | --- | --- |
| 在る | 失敗 | `ボードの取り直しの失敗`。pane を閉じずに、worktree を閉じる集合へ入れる |
| 無い | 失敗 | `paneの不在` から引いた先の `取り直しの失敗`。閉じる集合へは入れない |
| 一覧を取れない | どちらでも | `一覧の取得の失敗`。候補を全部閉じる集合へ入れる |

## Ctrl+C を見るのは、最初の巡回を回したあとである

**言いたいこと。**`Restore` も `Run` の起動の段も、Ctrl+C や SIGTERM で切れる ctx を自分では1度も見ない。
実装が取り消しを見て後始末へ移るのは、巡回のループが最初の巡回を回したあとの1か所だけである（`internal/orchestrator/orchestrator.go` の `Run`）。
**だから常駐を止める流れは、この記述の代替フローにせず、`巡回が回っているあいだに常駐を止める` に書いた。**
止める流れは起動の続きの段ではなく、巡回が回っているあいだの出来事なので、`INCLUDE USE CASE` でも引いていない。

| いつ停止の要求を受けるか | 何が起きるか |
| --- | --- |
| 依存の組み立て・起動時の検査の途中 | 呼び出しが誤りを返し、終了コード 1 で終わる（上の「起動を止める失敗」） |
| 復元から最初の巡回までの途中（ステップ10 から46） | 受けたことと待たせる理由はすぐ応答する。後ろの段（listen・読み戻し・印に入れる・配送の開始・掃除・ダッシュボード・最初の巡回）は全部通る。そのあとで `巡回が回っているあいだに常駐を止める` の流れへ入る。途中の段の外向きの呼び出しは、切れた ctx で失敗しうる（どれも WARN を出して次の段へ進む失敗である） |
| 巡回が回っているあいだ | `巡回が回っているあいだに常駐を止める` の基本フロー |
| 後始末の途中でもう1回 | `巡回が回っているあいだに常駐を止める` の `停止の連打`（終了コード 130） |

**後始末は pane を閉じない。**起動の途中で引き継がないと決めて閉じた pane は、閉じたままである。

## 最初の巡回は、引き継いだ run の担当を確かめてから起こす

**言いたいこと。**最初の巡回は、turn ループを起こす前に、印を持つ run の担当continuo の欄を1回だけ読む（`wakeRuns` の `handoffLostOnResume`。設計 3-77c）。
1度も確かめていない run にだけ効き、復元で引き継いだ run はそれに当たる。（issue #369 までは `recheck_interval_ms` の設定に関わらず行っていた。いまはこのキーは無い）

| 担当continuo の欄 | 何が起きるか |
| --- | --- |
| この continuo の選択肢、空、読めない | turn ループを起こす。継続の指示を送るか、Stop hook を待つ |
| ほかのアカウント1人 | run を止める。pane を閉じ、印から外す。Status は書かず、コメントも書かず、閉じた記録も書かない。`after_run` も走らせない。worktree は残す |

この分岐は最初の巡回の中で起き、この記述の段はステップ46 で終わるので、段にはしていない。基本フローの事後条件に条件として書いた。
巡回の側の記述は `issueを1件処理する` の `担当が移った` である。

## 引き継ぐかどうかを Status で決める

**取り直した Status で分岐する**（設計 3-4 の段5a）。pane が生きている worktree の表である。

| 取り直した Status | どうするか | 経路 |
| --- | --- | --- |
| cleanup.on_states | pane を閉じ、閉じた記録を書いてから worktree と branch を片付ける | 片付け対象のStatus |
| active_states | 引き継ぐ側。socket のパス・agent 名・セッション UUID・agent_status・引き継いだ回数を見る | 基本フロー |
| direct_chat_state | 引き継ぐ側。direct chat の印を立てて印の集合に入れる。指示は送らない | 作業中でないStatus |
| 引き渡し（In Review / Blocked など、上のどれでもない） | pane も worktree も残す。印には入れない | 引き渡し状態 |
| 取り直しで見つからない | pane も worktree も残す。ログに出す | 取り直しでの不在 |

**判定の順は cleanup.on_states、active_states、direct_chat_state の順である**（`decideOne` の `switch`）。

## 引き継ぐと決めたあとに agent_status で分岐する

**Status だけで決めてはならない**（設計 3-4 の段5a2）。

| agent_status | どうするか |
| --- | --- |
| idle または done | 引き継ぐ。次の turn を要する印を立てる。最初の巡回が継続の指示を送る |
| working | 引き継ぐ。次の turn を要する印を立てず、turn の終わりを待つ印を立てる。最初の巡回が Stop hook を待つ turn ループを起こす |
| blocked | 引き継がない。failure_state へ落として引き渡しの通知を書き、pane を閉じて閉じた記録を書く |
| 上のどれでもない | 引き継がない。pane を閉じて閉じた記録を書く。worktree と Status を残す |

**継続の指示を送るのも Stop hook を待つのも、復元の中ではない。**巡回の `Tick` が turn ループを起こす。

**引き継いだ run にも、切り上げの判定が当たる**（issue #262。設計 3-27a）。最初の巡回が送る継続の指示は、ほかの turn と同じく `buildTurnText` が決めるので、使える値でマージンを切った期間が在り Claude Code が動けるなら、「続けてください」の代わりに切り上げの文面になる。**切り上げの指示を送った印と「行き先を待つ」印はメモリにしか無いので、continuo を起動し直すと消える。**切り上げを済ませていた run にも、切り上げの指示がもう1回届く。Claude Code は済んでいれば何もせずに `working` で終える（turn 1回ぶんの使用率を使う）。**ただし、continuo を立て直した直後は、使用率をまだ読めていないので使える値が無い。**最初の巡回が使用率を読めるまでのあいだに送る継続の指示は「続けてください」である。
だから基本フローはステップ46（最初の巡回を回す）で終え、送ることと待つことは事後条件に書いた。

## pane を閉じる経路と、閉じない経路

**pane を閉じて、閉じた記録（「Claude Code を閉じました」のコメント）を書く経路**（設計 3-85c）。

| 経路 | 理由 |
| --- | --- |
| 引き継げないpane（ステップ25） | hook を受ける socket のパスが前回と違う。身元ファイルにパスが書かれていなければ、この検査は通る |
| 引き継げないpane（ステップ26） | pane に agent 名が無い |
| 引き継げないpane（ステップ27） | セッション UUID を pane からも身元ファイルからも取れない |
| 引き継げないpane（ステップ28） | agent_status を判断できない |
| 権限の確認での停止 | agent_status が blocked。引き渡しの通知も1件書くので、コメントは最大2件増える |
| 引き継ぎの上限 | 引き継いだ回数が `agent.max_takeover` に達した。引き渡しの通知も1件書く。`agent.max_takeover` が 0 以下なら上限を見ない |
| 片付け対象のStatus | Status が cleanup.on_states |

**閉じた記録は、relay が有効で（`claude.permission_mode` が `auto`、`agent.relay_trusted_comments` が真、`tracker.comments.self_marker` が空でない）、
担当continuo の欄の値がほかの continuo の選択肢でないときだけ書く。**pane を閉じ損ねたときは書かない。閉じようとした pane が既に無かったときは書く。
**agent 名は見ない。**再起動のときは Claude Code が動いていたかが分からないので、書き漏らすより書くほうを取る。

**pane を閉じるが、閉じた記録を書かない経路。**

| 経路 | 理由 |
| --- | --- |
| 重複した古いworktree | 同じ issue の worktree が2つあり、作成時刻が古いほうに付いていた pane を閉じる。一覧を取れなかった起動では閉じない |

同じ worktree を cwd に持つ pane が2つ以上あるときは、pane の ID の昇順で1つだけ引き継ぎの相手にして、残りを閉じる（閉じた記録は書かない）。
経路には出していない。引き継ぐかどうかの判断は変わらないためである。

**pane を閉じずに、worktree を閉じる集合へ入れる経路**（設計 3-83f）。
閉じる集合に入った worktree の pane は、印を持たないまま Status が active_states へ戻った巡回が、agent 名を問わず閉じる。

| 経路 | 理由 |
| --- | --- |
| ボードの取り直しの失敗 | Status を読めていないので、direct chat のカードかどうかを知る手立てが無い。pane が生きている worktree だけがここへ来る。pane が無い worktree は `paneの不在` を通り、引いた先の `取り直しの失敗` が集合に入れずに次の巡回へ委ねる |
| 一覧の取得の失敗 | pane があるかどうかが分からない。`restart.orphan_running_action` も動かさない |
| directChatの見送り | direct chat のカードでは、引き継げなくても pane を1枚も閉じない。Status も書かず、通知も書かない |

**directChatの見送りに入る条件**は、基本フローのステップ25 から30 と同じ6つである
（socket のパスが前回と違う、agent 名が無い、セッション UUID を取れない、agent_status が blocked、agent_status を判断できない、引き継いだ回数が上限）。
direct chat の worktree に pane が2枚以上あって agent 名を持つものが1枚も無いときも、引き継がずに全部残して閉じる集合へ入れる（`closeExtraPanes`）。

**pane も worktree も残して、何にも入れない経路。**引き渡し状態、取り直しでの不在、issueの取り違え、名乗りの食い違い、項目IDの不在、復元できない壊れたworktree。

## pane が無い worktree は、配送を始めたあとに扱う

**言いたいこと。**`Restore` は pane の無い worktree を、溜めた hook の配送を始めたあとに扱う（設計 3-4 の段8）。
だから `paneの不在` は listen・読み戻し・配送の開始を代替フローの中に書き、扱いそのものは
`再起動でpaneが残っていないrunを扱う` を引いてから、ステップ42 へ戻す。

**取り直した Status と `restart.orphan_running_action` の値による6通りの扱いは、引いた先の記述が正である。**
どの扱いでも起動は止まらず、run は印の集合に入らない。

## 身元を確かめられない worktree は、復元してから引き継ぎに入る

**言いたいこと。**着手は worktree を作ってから身元ファイルを書く（設計 3-16 の段6〜段9）ので、
**その間で落ちると身元ファイルの無い worktree ができる。**壊れたのではなく書き終える前に
落ちただけなので、**置き場所とボードから組み立て直せる**（設計 3-49）。
**実装はこれを、置き場所の走査（ステップ13）より前に行う**（ステップ10 から12）。

| 手掛かり | 実体 | 書き換えられるか |
| --- | --- | --- |
| 置き場所のパス | `<root>/<host>/<owner>/<repo>/<スラグ>`。スラグに issue の番号が入る | **書き換えられない** |
| herdr の pane の label | `owner/repo/issues/N` | **書き換えられる** |
| ボードの issue | 上の2つで作った `<owner>/<repo>#<番号>` で1件だけ引き直す | — |

**最後に必ず裏を取る。**引き直した issue からスラグを作り直し、目の前のディレクトリ名と
一致することを確かめる。ここを外すと、**pane の label を書き換えるだけで、別の issue の
worktree として復元させられる。**

**復元できなければ `workspace.on_broken_worktree` に従う**（既定は `stop`）。
**どちらの値でも worktree は1バイトも消さない。**
身元を確かめられない worktree が1件も無ければ、ステップ11 は何もしない（herdr も呼ばない）。

## 使用率の受け口は、復元より前に開く

**言いたいこと。**ステップ6 から9 は、起動時の検査のあと・復元の前に置く（設計 3-4 の段3a と段3b）。

| ステップ | なぜ復元より前か |
| --- | --- |
| 6. 閉じ残しの statusline取得用の workspace を閉じる | 残したまま復元の片付けが同じ clone で `worktree.open` をすると、その workspace が issue の親にされ、閉じられなくなる。**`rate_limit.source` によらず閉じる** |
| 7. `quota.json` を読む | 上限の最中に立て直しても、復元した run の枠待ちの判定を効かせるため。`sl.sock` の listen より先に読むのは、届いたばかりの新しい値を読み込みで上書きしないため |
| 8. `sl.sock` の listen を始める | `rate_limit.source` が `oauth_usage_api`（既定）でも `statusline` でも行う |

**ステップ9 の偽の側は、`rate_limit.source` が `statusline` で `sl.sock` を開けないときだけである。**
`oauth_usage_api` で開けないときは WARN を出して起動を続け、statusline を使わずに usage API だけで動く
（`internal/daemon/daemon.go` の `Run` が `DisableStatusline` を呼ぶ。復元が issue ごとの設定ファイルを書く前に呼ぶので、
開いていない `sl.sock` を statusLine に書かない）。`none` のときは開かない。この2つは、ステップ9 の真の側である。
閉じられなかった workspace は一覧に残して起動を続け、`quota.json` が読めなければ捨てて起動を続ける。
**`oauth_usage_api` で `sl.sock` のパスが長すぎるときは、依存の組み立ての段（`build`）が WARN を出し、ステップ8 の listen を始めない。**これもステップ9 の真の側である。`statusline` でパスが長すぎるときは `依存の組み立ての失敗` になる。

## 起動時の掃除は、引き継ぎが終わってから走らせる

**言いたいこと。**先に走らせると、**これから引き継ぐ run の branch を孤児と判定して消す。**
だから掃除はステップ43、印を組み立て終えて復元を終えたあとに置く。

**掃除の中身（設定による3通りと、消してよい branch の3条件）は `起動時に終わったworktreeと孤児branchを掃除する` が正である。**
どの結果でも起動は止まらず、ステップ44 へ進む。

**掃除の対象は、復元の走査で候補に採った worktree と、重複で採らなかった worktree だけである。**
名乗りの食い違い・項目IDの不在・壊れた worktree は対象に入らない。

## 経路に出していない失敗

**どれも WARN を出して、次の段へそのまま進む。**後ろの段が1つも変わらないので、経路には出していない。

| どこで | 何が起きるか |
| --- | --- |
| ステップ31 | 引き継いだ回数を身元ファイルへ書き戻せない。引き継ぎは続ける |
| ステップ38 | 逃がし先の読み戻しに失敗する。起動は続ける |
| ステップ44 | ダッシュボードを開けない。ダッシュボード無しで続ける |
| pane を閉じる段 | pane を閉じられない。閉じた記録を書かない |
| failure_state を書く段 | Status の書き込みが誤りを返す。引き渡しの通知を書かない。書く直前に取り直した Status が terminal_states か direct_chat_state に入っていれば（`protectedStates`）、Status は書かずに引き渡しの通知だけを書く |
| ステップ13 | 置き場所を走査できない。引き継げる run は無いものとして起動を続ける |

## フローチャート

```mermaid
flowchart TD
    BS1["1 利用者はシステムに continuo の常駐の開始を要求する"]
    BS2{"2 設定ファイルの読み込みと検証を通る"}
    BS3{"3 ロックファイルの flock を取れる"}
    BS4{"4 GitHub のトークンを取得して依存を組み立てられる"}
    BS5{"5 起動時の検査をすべて通る"}
    BS6["6 システムは閉じ残しの一覧にある statusline取得用の herdr の workspace を閉じる"]
    BS7["7 システムは rate_limit.source が none でなければ quota.json を読む"]
    BS8["8 システムは rate_limit.source が none でなければ sl.sock の listen を始める"]
    BS9{"9 sl.sock の listen の結果で起動を続けられる"}
    BS10["10 システムは worktree の置き場所から身元を確かめられない worktree を探す"]
    BS11["11 システムは身元を確かめられない worktree の身元ファイルを、置き場所と herdr の pane の label とボードから書き直す"]
    BS12{"12 身元を確かめられない worktree が1つも残っていない"}
    BS13["13 システムは worktree の置き場所を4階層まで走査する"]
    BS14["14 システムは worktree の中の身元ファイルを読む"]
    BS15{"15 身元ファイルに project item の ID がある"}
    BS16{"16 身元ファイルが名乗る owner とリポジトリ名が worktree の置き場所の階層と一致する"}
    BS17{"17 同じ project item の ID を名乗る worktree のうち、作成時刻がいちばん新しい worktree である"}
    BS18{"18 herdr から pane と agent の一覧を取れる"}
    BS19{"19 worktree のパスと cwd が一致する pane がある"}
    BS20{"20 ボードを project item の ID 指定で取り直せている"}
    BS21{"21 取り直した結果に身元ファイルの project item がある"}
    BS22{"22 取り直した issue の owner とリポジトリ名が worktree の置き場所の階層と一致する"}
    BS23{"23 取り直した Status が cleanup.on_states に入っていない"}
    BS24{"24 取り直した Status が active_states に入っている"}
    BS25{"25 身元ファイルの socket のパスが、空であるか今回の hook を受ける socket のパスと一致する"}
    BS26{"26 agent の一覧に pane に対応する agent 名がある"}
    BS27{"27 pane の agent_session か身元ファイルからセッション UUID を取れる"}
    BS28{"28 agent_status が idle と done と working と blocked のどれかである"}
    BS29{"29 agent_status が blocked でない"}
    BS30{"30 身元ファイルの引き継いだ回数が、0 より大きい agent.max_takeover に達していない"}
    BS31["31 システムは身元ファイルの引き継いだ回数を1つ増やす"]
    BS32{"32 IF agent_status が working である THEN"}
    BS33["33 システムは run の実行時状態に turn の終わりを待つ印を入れる"]
    BS35["35 システムは run の実行時状態に次の turn を要する印を入れる"]
    BS37{"37 hook を受ける socket の listen を始められる"}
    BS38["38 システムは逃がし先に溜まった hook を読み戻す"]
    BS39["39 システムは引き継ぐと決めた run を印の集合と実行中の一覧に入れる"]
    BS40["40 システムは印の集合に入れた run の turn 数を 1 から数え直す"]
    BS41["41 システムは溜めた hook の配送を始める"]
    BS42["42 システムは復元を終えたことを記録に残す"]
    BS43[["43 INCLUDE USE CASE 起動時に終わったworktreeと孤児branchを掃除する"]]
    BS44["44 システムは server.port が設定されていればダッシュボードを開く"]
    BS45["45 システムは巡回のループを始める"]
    BS46["46 システムは最初の巡回を回す"]
    A1S1["設定の不備 1 システムは利用者に起動できない理由を応答する"]
    A1S2(["設定の不備 2 ABORT"])
    A2S1["二重起動 1 システムは利用者に continuo が既に動いていることを応答する"]
    A2S2["二重起動 2 システムは herdr の pane を1つも閉じずに終了する"]
    A2S3(["二重起動 3 ABORT"])
    A3S1["依存の組み立ての失敗 1 システムは利用者に依存を組み立てられない理由を応答する"]
    A3S2["依存の組み立ての失敗 2 システムは herdr の pane を1つも閉じずに終了する"]
    A3S3(["依存の組み立ての失敗 3 ABORT"])
    A4S1["前提の不足 1 システムは利用者に失敗した検査の名前と直し方を応答する"]
    A4S2["前提の不足 2 システムは herdr の pane を1つも閉じずに終了する"]
    A4S3(["前提の不足 3 ABORT"])
    A5S1["使用率の受け口を開けない 1 システムは利用者に rate_limit.source が statusline なのに sl.sock を開けない理由を応答する"]
    A5S2["使用率の受け口を開けない 2 システムは herdr の pane を1つも閉じずに終了する"]
    A5S3(["使用率の受け口を開けない 3 ABORT"])
    A6S1["復元できない壊れたworktree 1 システムは利用者に何が起きているかと次に何をすべきかを応答する"]
    A6S2{"復元できない壊れたworktree 2 設定の workspace.on_broken_worktree が skip である"}
    A6S3["復元できない壊れたworktree 3 システムは壊れた worktree を引き継ぎの候補から外す"]
    A6S4["復元できない壊れたworktree 4 RESUME STEP 37"]
    A7S1["壊れたworktreeでの停止 1 システムは利用者に壊れた worktree の件数とパスを応答する"]
    A7S2["壊れたworktreeでの停止 2 システムは herdr の pane を1つも閉じずに終了する"]
    A7S3(["壊れたworktreeでの停止 3 ABORT"])
    A8S1["項目IDの不在 1 システムは身元ファイルに project item の ID が無いことを記録に残す"]
    A8S2["項目IDの不在 2 システムは worktree を引き継ぎの候補から外す"]
    A8S3["項目IDの不在 3 RESUME STEP 37"]
    A9S1["名乗りの食い違い 1 システムは置き場所の階層と身元ファイルの名乗りが食い違ったことを記録に残す"]
    A9S2["名乗りの食い違い 2 システムは worktree を引き継ぎの候補から外す"]
    A9S3["名乗りの食い違い 3 RESUME STEP 37"]
    A10S1["重複した古いworktree 1 システムは同じ issue の worktree が2つあることを記録に残す"]
    A10S2["重複した古いworktree 2 システムは作成時刻が古いほうの worktree を引き継ぎの候補から外す"]
    A10S3["重複した古いworktree 3 システムは古いほうの worktree を cwd に持つ herdr の pane を閉じる"]
    A10S4["重複した古いworktree 4 RESUME STEP 37"]
    A11S1["ボードの取り直しの失敗 1 システムは取り直しに失敗したので引き継がないことを記録に残す"]
    A11S2["ボードの取り直しの失敗 2 システムは herdr の pane を閉じずに残す"]
    A11S3["ボードの取り直しの失敗 3 システムは worktree を閉じる集合に入れる"]
    A11S4["ボードの取り直しの失敗 4 RESUME STEP 37"]
    A12S1["一覧の取得の失敗 1 システムは pane が生きているかどうかの判断を保留する"]
    A12S2["一覧の取得の失敗 2 システムは herdr の pane を1つも閉じない"]
    A12S3["一覧の取得の失敗 3 システムは worktree を閉じる集合に入れる"]
    A12S4["一覧の取得の失敗 4 RESUME STEP 37"]
    A13S1{"paneの不在 1 hook を受ける socket の listen を始められる"}
    A13S2["paneの不在 2 システムは逃がし先に溜まった hook を読み戻す"]
    A13S3["paneの不在 3 システムは溜めた hook の配送を始める"]
    A13S4[["paneの不在 4 INCLUDE USE CASE 再起動でpaneが残っていないrunを扱う"]]
    A13S5["paneの不在 5 RESUME STEP 42"]
    A14S1["pane無しでhookの受け口を開けない 1 システムは利用者に hook を受ける socket の listen を始められない理由を応答する"]
    A14S2["pane無しでhookの受け口を開けない 2 システムは herdr の pane を1つも閉じずに終了する"]
    A14S3(["pane無しでhookの受け口を開けない 3 ABORT"])
    A15S1["取り直しでの不在 1 システムは取り直しで project item が見つからないことを記録に残す"]
    A15S2["取り直しでの不在 2 システムは herdr の pane と worktree を残す"]
    A15S3["取り直しでの不在 3 RESUME STEP 37"]
    A16S1["issueの取り違え 1 システムは取り直した issue と置き場所の階層が食い違ったことを記録に残す"]
    A16S2["issueの取り違え 2 システムは herdr の pane と worktree を残す"]
    A16S3["issueの取り違え 3 RESUME STEP 37"]
    A17S1["片付け対象のStatus 1 システムは herdr の pane を閉じる"]
    A17S2["片付け対象のStatus 2 システムは Claude Code を閉じた記録を issue に1件コメントする"]
    A17S3["片付け対象のStatus 3 システムは worktree と branch を片付ける"]
    A17S4["片付け対象のStatus 4 RESUME STEP 37"]
    A18S1{"作業中でないStatus 1 取り直した Status が direct_chat_state である"}
    A18S2{"作業中でないStatus 2 direct chat のカードの pane を引き継ぐ条件がすべて揃っている"}
    A18S3["作業中でないStatus 3 システムは身元ファイルの引き継いだ回数を1つ増やす"]
    A18S4["作業中でないStatus 4 システムは run の実行時状態に direct chat の印を入れる"]
    A18S5["作業中でないStatus 5 RESUME STEP 37"]
    A19S1["引き渡し状態 1 システムは herdr の pane を閉じずに残す"]
    A19S2["引き渡し状態 2 システムは worktree を残す"]
    A19S3["引き渡し状態 3 RESUME STEP 5"]
    A20S1["directChatの見送り 1 システムは引き継げない理由を記録に残す"]
    A20S2["directChatの見送り 2 システムは herdr の pane を閉じずに残す"]
    A20S3["directChatの見送り 3 システムは worktree を閉じる集合に入れる"]
    A20S4["directChatの見送り 4 RESUME STEP 5"]
    A21S1["引き継げないpane 1 システムは引き継げない理由を記録に残す"]
    A21S2["引き継げないpane 2 システムは herdr の pane を閉じる"]
    A21S3["引き継げないpane 3 システムは Claude Code を閉じた記録を issue に1件コメントする"]
    A21S4["引き継げないpane 4 RESUME STEP 37"]
    A22S1["権限の確認での停止 1 システムはボードの issue の Status に failure_state の選択肢を書く"]
    A22S2["権限の確認での停止 2 システムは引き渡しの通知を issue に1件コメントする"]
    A22S3["権限の確認での停止 3 システムは herdr の pane を閉じる"]
    A22S4["権限の確認での停止 4 システムは Claude Code を閉じた記録を issue に1件コメントする"]
    A22S5["権限の確認での停止 5 RESUME STEP 37"]
    A23S1["引き継ぎの上限 1 システムはボードの issue の Status に failure_state の選択肢を書く"]
    A23S2["引き継ぎの上限 2 システムは引き渡しの通知を issue に1件コメントする"]
    A23S3["引き継ぎの上限 3 システムは herdr の pane を閉じる"]
    A23S4["引き継ぎの上限 4 システムは Claude Code を閉じた記録を issue に1件コメントする"]
    A23S5["引き継ぎの上限 5 RESUME STEP 37"]
    A24S1["hookの受け口を開けない 1 システムは利用者に hook を受ける socket の listen を始められない理由を応答する"]
    A24S2["hookの受け口を開けない 2 システムは終了のときに herdr の pane を閉じない"]
    A24S3(["hookの受け口を開けない 3 ABORT"])
    BS1 --> BS2
    BS2 -- はい --> BS3
    BS2 -- いいえ --> A1S1
    BS3 -- はい --> BS4
    BS3 -- いいえ --> A2S1
    BS4 -- はい --> BS5
    BS4 -- いいえ --> A3S1
    BS5 -- はい --> BS6
    BS5 -- いいえ --> A4S1
    BS6 --> BS7
    BS7 --> BS8
    BS8 --> BS9
    BS9 -- はい --> BS10
    BS9 -- いいえ --> A5S1
    BS10 --> BS11
    BS11 --> BS12
    BS12 -- はい --> BS13
    BS12 -- いいえ --> A6S1
    BS13 --> BS14
    BS14 --> BS15
    BS15 -- はい --> BS16
    BS15 -- いいえ --> A8S1
    BS16 -- はい --> BS17
    BS16 -- いいえ --> A9S1
    BS17 -- はい --> BS18
    BS17 -- いいえ --> A10S1
    BS18 -- はい --> BS19
    BS18 -- いいえ --> A12S1
    BS19 -- はい --> BS20
    BS19 -- いいえ --> A13S1
    BS20 -- はい --> BS21
    BS20 -- いいえ --> A11S1
    BS21 -- はい --> BS22
    BS21 -- いいえ --> A15S1
    BS22 -- はい --> BS23
    BS22 -- いいえ --> A16S1
    BS23 -- はい --> BS24
    BS23 -- いいえ --> A17S1
    BS24 -- はい --> BS25
    BS24 -- いいえ --> A18S1
    BS25 -- はい --> BS26
    BS25 -- いいえ --> A21S1
    BS26 -- はい --> BS27
    BS26 -- いいえ --> A21S1
    BS27 -- はい --> BS28
    BS27 -- いいえ --> A21S1
    BS28 -- はい --> BS29
    BS28 -- いいえ --> A21S1
    BS29 -- はい --> BS30
    BS29 -- いいえ --> A22S1
    BS30 -- はい --> BS31
    BS30 -- いいえ --> A23S1
    BS31 --> BS32
    BS32 -- はい --> BS33
    BS32 -- いいえ --> BS35
    BS33 --> BS37
    BS35 --> BS37
    BS37 -- はい --> BS38
    BS37 -- いいえ --> A24S1
    BS38 --> BS39
    BS39 --> BS40
    BS40 --> BS41
    BS41 --> BS42
    BS42 --> BS43
    BS43 --> BS44
    BS44 --> BS45
    BS45 --> BS46
    A1S1 --> A1S2
    A2S1 --> A2S2
    A2S2 --> A2S3
    A3S1 --> A3S2
    A3S2 --> A3S3
    A4S1 --> A4S2
    A4S2 --> A4S3
    A5S1 --> A5S2
    A5S2 --> A5S3
    A6S1 --> A6S2
    A6S2 -- はい --> A6S3
    A6S2 -- いいえ --> A7S1
    A6S3 --> A6S4
    A6S4 -. "戻る" .-> BS37
    A7S1 --> A7S2
    A7S2 --> A7S3
    A8S1 --> A8S2
    A8S2 --> A8S3
    A8S3 -. "戻る" .-> BS37
    A9S1 --> A9S2
    A9S2 --> A9S3
    A9S3 -. "戻る" .-> BS37
    A10S1 --> A10S2
    A10S2 --> A10S3
    A10S3 --> A10S4
    A10S4 -. "戻る" .-> BS37
    A11S1 --> A11S2
    A11S2 --> A11S3
    A11S3 --> A11S4
    A11S4 -. "戻る" .-> BS37
    A12S1 --> A12S2
    A12S2 --> A12S3
    A12S3 --> A12S4
    A12S4 -. "戻る" .-> BS37
    A13S1 -- はい --> A13S2
    A13S1 -- いいえ --> A14S1
    A13S2 --> A13S3
    A13S3 --> A13S4
    A13S4 --> A13S5
    A13S5 -. "戻る" .-> BS42
    A14S1 --> A14S2
    A14S2 --> A14S3
    A15S1 --> A15S2
    A15S2 --> A15S3
    A15S3 -. "戻る" .-> BS37
    A16S1 --> A16S2
    A16S2 --> A16S3
    A16S3 -. "戻る" .-> BS37
    A17S1 --> A17S2
    A17S2 --> A17S3
    A17S3 --> A17S4
    A17S4 -. "戻る" .-> BS37
    A18S1 -- はい --> A18S2
    A18S1 -- いいえ --> A19S1
    A18S2 -- はい --> A18S3
    A18S2 -- いいえ --> A20S1
    A18S3 --> A18S4
    A18S4 --> A18S5
    A18S5 -. "戻る" .-> BS37
    A19S1 --> A19S2
    A19S2 --> A19S3
    A19S3 -. "戻る" .-> A18S5
    A20S1 --> A20S2
    A20S2 --> A20S3
    A20S3 --> A20S4
    A20S4 -. "戻る" .-> A18S5
    A21S1 --> A21S2
    A21S2 --> A21S3
    A21S3 --> A21S4
    A21S4 -. "戻る" .-> BS37
    A22S1 --> A22S2
    A22S2 --> A22S3
    A22S3 --> A22S4
    A22S4 --> A22S5
    A22S5 -. "戻る" .-> BS37
    A23S1 --> A23S2
    A23S2 --> A23S3
    A23S3 --> A23S4
    A23S4 --> A23S5
    A23S5 -. "戻る" .-> BS37
    A24S1 --> A24S2
    A24S2 --> A24S3
    BS46 --> END(["終了"])
```

## シーケンス図

```mermaid
sequenceDiagram
    actor U as 利用者
    participant S as システム
    participant GH as GitHub Projects v2
    participant H as herdr
    participant CC as Claude Code

    U->>S: continuo の常駐の開始を要求する
    S->>S: 設定ファイルを読み込んで検証する
    S->>S: ロックファイルの flock を取る
    S->>S: 依存を組み立てて起動時の検査を通す
    alt 設定の不備、二重起動、依存の組み立ての失敗、前提の不足
        S-->>U: 理由を応答する
        Note over S: ABORT 終了コード 1。pane は1つも閉じない
    else 検査を通る
        S->>H: 閉じ残しの statusline取得の workspace の close を要求する
        S->>S: quota.json を読んでから sl.sock の listen を始める
        Note over S: source が statusline で sl.sock を開けなければ ABORT
        S->>S: 身元を確かめられない worktree を手掛かりから復元する
        alt 復元できず on_broken_worktree が stop である
            S-->>U: 何が起きているかと次に何をすべきかを応答する
            Note over S: ABORT 終了コード 1。worktree は消さない
        else 残っていない、または skip である
            S->>S: 置き場所を走査して身元ファイルを読む
            S->>GH: project item の ID 指定での取り直しを要求する
            GH-->>S: 現在の Status を応答する
            S->>H: pane と agent の一覧を要求する
            H-->>S: pane の cwd と agent 名と agent_status を応答する
            alt 引き継ぐ
                S->>S: 引き継いだ回数を1つ増やして身元ファイルへ書く
            else 取り直しか一覧の取得に失敗、または direct chat のカードを引き継げない
                S->>S: pane を閉じずに worktree を閉じる集合へ入れる
            else 引き渡し状態、取り直しでの不在、食い違い
                S->>S: pane も worktree も残す
            else 引き継げない pane、権限の確認での停止、引き継ぎの上限、片付け対象の Status
                opt blocked または上限
                    S->>GH: Status への failure_state の書き込みと引き渡しの通知の投稿を要求する
                end
                S->>H: pane の close を要求する
                S->>GH: Claude Code を閉じた記録のコメントの投稿を要求する
            else pane が無い
                Note over S: 配送を始めたあとに、再起動でpaneが残っていないrunを扱う（INCLUDE）
            end
            S->>S: hook を受ける socket の listen を始める
            Note over S: どの結末のあとでも、listen を始められなければ ABORT 終了コード 1
            S->>S: 逃がし先の hook を読み戻す
            S->>S: 引き継ぐと決めた run を印の集合に入れる
            S->>S: 溜めた hook の配送を始める
            S->>S: 復元を終えたことを記録に残す
            S->>S: 起動時に終わったworktreeと孤児branchを掃除する（INCLUDE）
            S->>S: ダッシュボードを開いて巡回のループを始める
            S->>S: 最初の巡回を回す
            opt 次の turn を要する印を持つ run がある
                S->>CC: 継続の指示を送る
            end
            Note over S: 起動を終えたあとの停止は、巡回が回っているあいだに常駐を止める の流れ
        end
    end
```
