# ユースケース: issueの担当を入札で決める

## 根拠資料

- `docs/plans/continuo_design.md#3-77-0`（持ち回りで参加者を見分ける値。入札・hold・released は本文の `owner_id`（ULID）、released がどの hold を手放したかは本文の `from`。issue #369）
- `docs/plans/continuo_design.md#3-77`（余裕値の出し方。判定スコア・投稿するかどうか・勝者の決め方・`bid_window_ms`）
- `docs/plans/continuo_design.md#3-77a`（入札のコメントの形と、エージェントへ渡す前に外すこと）
- `docs/plans/continuo_design.md#3-77b`（担当は担当continuo の欄で持ち、期限は hold のコメントで持つ。見えているものと、その扱い。issue #369）
- `docs/plans/continuo_design.md#3-77c`（就業時間を過ぎて PC を落としたとき・担当continuo を書き換えたとき。期限が切れたときに担当が移る先と、そのとき失われるもの、引き継ぎ）
- `docs/plans/continuo_design.md#3-27`（usage API と statusline の切り替え・保管値の規則・新しさの幅・statusline取得）
- `docs/plans/continuo_design.md#3-77i`（値が新しくなければ入札しない。usage API の次の読み取りか statusline取得で値が入ってから入札する）
- `docs/plans/continuo_design.md#3-4f`（巡回は、statusline取得の値が届いた知らせでも回す）
- `docs/plans/continuo_design.md#3-27a`（担当が自分の issue の着手の前に、使える値でマージンを見る。行き先の表）
- `docs/plans/continuo_design.md#3-16`（着手の段の順番。担当が決まったあとに続く段）
- `docs/plans/continuo_design.md#3-77j`（入札を見送った理由を、既定のログの水準で1行出す）
- `internal/ratelimit/ratelimit.go` の `Snapshot`、`Snapshot.AnySelected`、`Snapshot.SelectedKinds`
- `internal/orchestrator/quota.go` の `quotaForBid`、`quotaFreshLocked`、`quotaRefreshInterval`、`OnAPISnapshot`
- `internal/orchestrator/handoff.go` の `handoffGate`、`evaluateBidWith`、`clearExpiredValue`、`bidForIssue`、`postBid`、`undoHandoffAcquire`、`takeHandoffFetch`、`viewerIdentity`
- `internal/orchestrator/assignee.go` の `isOwnValue`、`releaseOwnValue`
- `internal/orchestrator/gate.go` の `noteGate`、`postGateNotice`、`gateNoticedIn`
- `internal/handoff/assess.go` の `Assess`、`LatestHoldFor`、`RoundStart`、`HasBidBy`
- `internal/handoff/handoff.go` の `Evaluate`、`WeeklyPercent`、`Short`、`ShortWeekly`、`ThresholdPercent`、`RoundBids`、`Deadline`、`BidsBefore`、`Winner`
- `internal/orchestrator/dispatch.go` の `dispatchCandidates`、`newWorkBlockedWith`、`logNewWorkBlocked`、`preflight`
- `internal/orchestrator/orchestrator.go` の `Run`、`Tick`、`pollAPI`
- `internal/tracker/query.go` の `rawUserConn`（`assignees` を運んでいる）、`commentsQueryTemplate`、`defaultCommentsPerFetch`、`maxCommentPages`
- `internal/tracker/adapter.go` の `FetchAllComments`、`keepNewestUnmarked`
- `internal/config/default.go` の `Marker`、`SelfMarker`（エージェントへ渡すコメントの目印）
- `internal/tracker/assignee_field.go`・`assignee_options.go`（担当continuo の欄の読み書き）、`internal/tracker/comment_association.go`（印の投稿者の立場）
- 上に挙げた `internal/orchestrator/handoff.go` と `internal/handoff/` の関数は、issue #369 の前の assignee で持つ実装の名前である。担当continuo の欄で判定する実装（issue #369）に合わせて名前が変わりうる

## RUCM

```rucm
USE CASE NAME: issueの担当を入札で決める
BRIEF DESCRIPTION: 巡回タイマーが巡回を起こす。巡回は statusline取得の値が届いた知らせでも起きる。システムは候補の先頭の issue の担当continuo の欄の値を読む。システムは担当continuo の欄が空で生きた hold も無い issue に、枠の余裕値から出した判定スコアを書いた入札のコメントを1件書く。システムは締め切りの前の巡回では担当を決めない。システムは締め切りを過ぎた巡回で今の回の入札を比べ、判定スコアがいちばん大きい入札がこの continuo の入札であれば、担当continuo の欄をこの continuo の表示名にして hold のコメントを1件書く。システムは期限の切れた担当の欄を空にしたときは、担当が外れたことを知らせる released のコメントを1件書く。システムは担当continuo の欄の値がこの continuo の選択肢である issue には入札しない。システムはその issue について、使える値でマージンを切った期間か Claude Code が動けない期間があれば、行き先の表で行き先を決め、Status を failure_state へ戻すか、Claude Code を起動せずに担当を外すか、そのまま着手させて最初の turn で切り上げさせる。どの期間も無ければ、そのまま着手と引き継ぎへ渡す。
PRECONDITION: システムは常駐している。システムはロックファイルの flock を取っている。ボードの Status の選択肢名は設定と一致する。ボードの active_states の Status に issue が1件以上ある。先頭の issue は draft issue ではない。先頭の issue は、呼び出し元の issueを1件処理する が担当の判定より前に行う検査をすべて通っている。担当continuo の欄が空の先頭の issue は、呼び出し元の枠の判定を通っている。同じボードを見張っている continuo が1つ以上ある。システムは起動時に担当continuo の欄に自分の選択肢を足し終えている。
PRIMARY ACTOR: 巡回タイマー
SECONDARY ACTORS: GitHub Projects v2、ほかの continuo
DEPENDENCY: なし
GENERALIZATION: なし

BASIC FLOW:
1. 巡回タイマーはシステムに巡回の開始を要求する。
2. システムはボードから active_states の issue の一覧を、各 issue の担当continuo の欄の値と一緒に取る。
3. システムは VALIDATES THAT 先頭の issue の branch が、この continuo の ULID の下のその issue のパス以外の worktree に出ていない。
4. システムは保管している使用率とマージンから、入札できるかを判定する。
5. システムは gh から自分のログイン名を取る。
6. システムは VALIDATES THAT システムが自分のログイン名を持っている。
7. システムは VALIDATES THAT この巡回でコメントを読んだ issue の数が10件より少ない。
8. システムは GitHub Projects v2 に先頭の issue のコメントの全件を要求する。
9. システムは VALIDATES THAT GitHub Projects v2 が先頭の issue のコメントを応答する。
10. システムは VALIDATES THAT 先頭の issue の担当continuo の欄が空で生きた hold も無いか、欄の値がこの continuo の選択肢で、生きた hold が無いかこの continuo のものである。
11. IF 先頭の issue の担当continuo の欄が空である THEN
12.   IF 今の回の入札にこの continuo の入札が1件も無い THEN
13.     システムは5時間余裕値と1週間余裕値と判定スコアと投稿の時刻を書いた入札のコメントを、入札の印を先頭に置いて issue に1件書く。
14.     システムは VALIDATES THAT GitHub Projects v2 が入札のコメントを受け付ける。
15.   ENDIF
16.   システムは VALIDATES THAT 今の回でいちばん古い入札の投稿の時刻から bid_window_ms 以上たっている。
17.   システムは今の回の入札のうち、締め切りまでに届いた入札を比べる。
18.   システムは VALIDATES THAT 締め切りまでに届いた入札のうち、判定スコアがいちばん大きく、同点の中でいちばん先に投稿された入札が、この continuo の入札である。
19.   システムは GitHub Projects v2 に、先頭の issue の担当continuo の欄をこの continuo の表示名にすることを要求する。
20.   システムは VALIDATES THAT GitHub Projects v2 が担当continuo の欄をこの continuo の表示名にする。
21.   システムはこの continuo の ULID と表示名と branch の名前と時刻を書いた hold のコメントを、hold の印を先頭に置いて issue に1件書く。
22.   システムは VALIDATES THAT GitHub Projects v2 が hold のコメントを受け付ける。
23. ELSE
24.   システムは入札のコメントを1件も書かない。
25.   システムは hold のコメントを1件も書かない。
26.   システムは使える値から、マージンを切った期間と Claude Code が動けない期間を選び、行き先の表で行き先を決める。
27.   システムは VALIDATES THAT 行き先が無いか、行き先が担当を外すで、新しい値でも担当を外すと決まり、Claude Code が動ける。
28. ENDIF
29. システムは先頭の issue を、この continuo が着手または引き継ぎを行う相手として次の段へ渡す。
30. システムはエージェントへ渡すコメントから、入札の印と hold の印と released の印が先頭に付いたコメントを外す。
POSTCONDITION: 先頭の issue の担当continuo の欄の値はこの continuo の選択肢である。担当continuo の欄の値がこの continuo の選択肢だった issue で行き先が担当を外すだったときは、最初の turn で Claude Code に切り上げさせる。担当continuo の欄が空だった issue には、今の回にこの continuo の入札のコメントが1件と hold のコメントが1件ある。期限の切れた担当の欄を空にしてから入札した issue には、GitHub Projects v2 が受け付けた released のコメントが1件増えている。担当continuo の欄の値がこの continuo の選択肢だった issue には、コメントが1件も増えていない。issue の Status は変わっていない。エージェントへ渡す入力に入札の印と hold の印と released の印のコメントは1件も入っていない。

SPECIFIC ALTERNATIVE FLOW マージンを切った担当が自分のissue:
RFS BASIC FLOW 27
1. IF 行き先が担当を外すで、新しい値では担当を外すと決まらない THEN
2.   システムはこの巡回では着手も手放しもしないことを INFO で記録に残す。
3. ELSE
4.   システムは GitHub Projects v2 に先頭の issue を ID で取り直すことを要求する。
5.   IF 先頭の issue を取り直せないか、取り直した issue の Status が着手する Status ではないか、担当continuo の欄の値がこの continuo の選択肢ではない THEN
6.     システムは何もしないことを INFO で記録に残す。
7.   ELSEIF 行き先が担当を外す THEN
8.     システムは GitHub Projects v2 に、先頭の issue の担当continuo の欄を空にすることを要求する。
9.     システムは GitHub Projects v2 に、この continuo の ULID を from に書き、branch の名前と時刻と理由の値 weekly_wait_limit_not_started を書いた released のコメントを、released の印を先頭に置いて issue に1件書くことを要求する。
10.   ELSE
11.     システムは GitHub Projects v2 に、先頭の issue の Status を failure_state へ動かすことを要求する。
12.     IF GitHub Projects v2 が Status を書いた THEN
13.       システムは当てた期間とリセットの時刻を書いた理由のコメントを issue に1件書く。
14.     ENDIF
15.   ENDIF
16. ENDIF
17. システムは Claude Code を起動せずに、先頭の issue を着手の対象から外す。
18. ABORT
POSTCONDITION: システムは Claude Code を起動していない。workspace_hooks.after_run は走っていない。新しい値で担当を外すと決まらなかったときと、取り直した issue が変わっていたときは、担当continuo の欄も Status も変わっておらず、次の巡回が同じ判定をやり直す。行き先が担当を外すだったときは、GitHub Projects v2 が受け付けた場合に担当continuo の欄が空になり、理由の値 weekly_wait_limit_not_started の released のコメントが1件増えていて、Status は着手する Status のままである。行き先が Blocked だったときは、GitHub Projects v2 が Status を書いた場合に Status が failure_state へ動き、理由のコメントが1件増えていて、担当continuo の欄はこの continuo の選択肢のままである。Status を書かなかったときはコメントは増えていない。

SPECIFIC ALTERNATIVE FLOW branchが別のworktreeに出ている:
RFS BASIC FLOW 3
1. システムは先頭の issue の branch が別の worktree に出ているので、この巡回では着手も direct chat の用意も見送ることを記録に残す。
2. IF 同じ issue でこの1時間に WARN を書いていない THEN
3.   システムはその worktree のパスと、前の担当のディレクトリで continuo abandon を叩く片付け方を WARN で記録に残す。
4. ENDIF
5. システムは先頭の issue を着手の対象から外す。
6. ABORT
POSTCONDITION: 担当continuo の欄は変わっていない。入札のコメントと hold のコメントと released のコメントは1件も増えていない。issue にコメントは1件も増えていない。見送りは失敗に数えていない。システムは先頭の issue のコメントを読んでいない。issue の Status は変わっていない。

SPECIFIC ALTERNATIVE FLOW 投稿者を取れない:
RFS BASIC FLOW 6
1. システムは gh の持ち主を取れないので着手しないことを WARN で記録に残す。
2. システムは先頭の issue を着手の対象から外す。
3. ABORT
POSTCONDITION: 担当continuo の欄は変わっていない。issue にコメントは1件も増えていない。システムは先頭の issue のコメントを読んでいない。issue の Status は変わっていない。次の巡回が同じ判定をやり直す。

SPECIFIC ALTERNATIVE FLOW コメントの読み取りの上限:
RFS BASIC FLOW 7
1. システムはコメントの読み取りが巡回の上限に達したことを INFO で記録に残す。
2. システムはこの巡回で残りの候補を1件も見ない。
3. ABORT
POSTCONDITION: 担当continuo の欄は変わっていない。issue にコメントは1件も増えていない。システムは先頭の issue のコメントを読んでいない。issue の Status は変わっていない。次の巡回が候補の先頭から見直す。

SPECIFIC ALTERNATIVE FLOW コメントを読めない:
RFS BASIC FLOW 9
1. システムはコメントを読めないので着手しないことを WARN で記録に残す。
2. システムは先頭の issue を着手の対象から外す。
3. ABORT
POSTCONDITION: 担当continuo の欄は変わっていない。issue にコメントは1件も増えていない。issue の Status は変わっていない。次の巡回が同じ判定をやり直す。

SPECIFIC ALTERNATIVE FLOW 他人の担当:
RFS BASIC FLOW 10
1. システムは VALIDATES THAT 先頭の issue にいちばん新しい hold のコメントがあり、担当continuo の欄が空か、その hold の持ち主の選択肢である。
2. システムは VALIDATES THAT その hold の持ち主を from に持つ released が無く、その hold の時刻と、それより後の進捗報告の最新の時刻の遅いほうから idle_timeout_ms を過ぎている。
3. システムは VALIDATES THAT 消す直前にもう一度読んだ担当continuo の欄の値が、前に読んだ値と同じである。
4. システムは GitHub Projects v2 に先頭の issue の担当continuo の欄を空にすることを要求する。
5. システムは VALIDATES THAT GitHub Projects v2 が先頭の issue の担当continuo の欄を空にする。
6. システムは外された側の表示名と、その hold の最後の進捗報告の時刻を記録に残す。
7. システムは GitHub Projects v2 に、外された側の ULID を from に書き、branch の名前と時刻を書いた released のコメントを、released の印を先頭に置いて issue に1件書くことを要求する。
8. システムは VALIDATES THAT システムが入札に使ってよい使用率を持っていて、5時間余裕値と1週間余裕値がどちらも 0 より大きい。
9. RESUME STEP 12
POSTCONDITION: 先頭の issue の担当continuo の欄は空である。GitHub Projects v2 が released のコメントを受け付けた場合、issue に released の印が先頭に付いたコメントが1件増えている。GitHub Projects v2 が released のコメントを受け付けなかった場合、システムは WARN を記録に残していて、released のコメントは1件も増えていない。担当を外された continuo は、自分の ULID を from に持つ released のコメントがある issue の上から、この branch へ push してはならないことを読める。issue の Status は変わっていない。branch は残っている。

SPECIFIC ALTERNATIVE FLOW 人間が選び直した担当:
RFS 他人の担当 1
1. システムは担当continuo の欄の値が、いちばん新しい hold の持ち主と違う continuo であるか、hold が1件も無いので、欄に触らないことを DEBUG で記録に残す。
2. IF 担当continuo の欄の値がこの continuo の選択肢で、生きた hold がほかの continuo のものである THEN
3.   システムは前の担当の released を待つことを INFO で記録に残す。
4. ENDIF
5. システムは先頭の issue を着手の対象から外す。
6. ABORT
POSTCONDITION: 担当continuo の欄は人間が選んだまま変わっていない。入札のコメントと hold のコメントと released のコメントは1件も増えていない。issue にコメントは1件も増えていない。issue の Status は変わっていない。

SPECIFIC ALTERNATIVE FLOW 期限内の担当:
RFS 他人の担当 2
1. システムはほかの continuo が期限内で担当していることを DEBUG で記録に残す。
2. システムは先頭の issue を着手の対象から外す。
3. システムは入札のコメントを1件も書かない。
4. ABORT
POSTCONDITION: 担当continuo の欄は変わっていない。issue にコメントは1件も増えていない。ボードへは1バイトも書いていない。issue の Status は変わっていない。

BOUNDED ALTERNATIVE FLOW 担当を外せない:
RFS 他人の担当 3,5
1. システムは期限の切れた担当の欄を空にできないか、読み直した値が変わっていたことを WARN で記録に残す。
2. システムは released のコメントを1件も書かない。
3. システムは先頭の issue を着手の対象から外す。
4. ABORT
POSTCONDITION: 担当continuo の欄はこの continuo が空にしていない。issue にコメントは1件も増えていない。issue の Status は変わっていない。次の巡回が同じ判定をやり直す。

SPECIFIC ALTERNATIVE FLOW 外したあと入札できない:
RFS 他人の担当 8
1. システムは入札しない理由を INFO で記録に残す。
2. システムは入札のコメントを1件も書かない。
3. システムは先頭の issue を着手の対象から外す。
4. ABORT
POSTCONDITION: 先頭の issue の担当continuo の欄は空である。GitHub Projects v2 が released のコメントを受け付けた場合、issue に released の印が先頭に付いたコメントが1件増えている。この continuo は入札のコメントを1件も書いていない。issue の Status は変わっていない。入札できる continuo が次の巡回で先頭の issue を拾う。

SPECIFIC ALTERNATIVE FLOW 入札を書けない:
RFS BASIC FLOW 14
1. システムは入札のコメントを書けないことを WARN で記録に残す。
2. システムは先頭の issue を着手の対象から外す。
3. ABORT
POSTCONDITION: 先頭の issue の担当continuo の欄は空である。この continuo は入札のコメントを1件も書いていない。期限の切れた担当の欄を空にしてから来た経路では、GitHub Projects v2 が受け付けた released のコメントが1件増えている。issue の Status は変わっていない。次の巡回が入札をやり直す。

SPECIFIC ALTERNATIVE FLOW 締め切り前:
RFS BASIC FLOW 16
1. システムは締め切りを待つことを DEBUG で記録に残す。
2. システムは担当continuo の欄をこの continuo の表示名にしない。
3. システムは先頭の issue を着手の対象から外す。
4. ABORT
POSTCONDITION: 先頭の issue の担当continuo の欄は空である。今の回にこの continuo の入札のコメントが1件ある。hold のコメントは1件も増えていない。期限の切れた担当の欄を空にしてから来た経路では、GitHub Projects v2 が受け付けた released のコメントが1件増えている。巡回は締め切りを待たずに次の候補へ進んでいる。締め切りを過ぎた後の巡回が勝敗を決める。

SPECIFIC ALTERNATIVE FLOW 入札に負けた:
RFS BASIC FLOW 18
1. システムは判定スコアがいちばん大きい入札を書いた continuo の表示名を記録に残す。
2. システムは担当continuo の欄をこの continuo の表示名にしない。
3. システムは先頭の issue を着手の対象から外す。
4. ABORT
POSTCONDITION: 先頭の issue の担当continuo の欄はこの continuo の選択肢ではない。今の回にこの continuo の入札のコメントが1件ある。hold のコメントは1件も増えていない。期限の切れた担当の欄を空にしてから来た経路では、GitHub Projects v2 が受け付けた released のコメントが1件増えている。issue の Status は変わっていない。

SPECIFIC ALTERNATIVE FLOW 担当continuoを書けない:
RFS BASIC FLOW 20
1. システムは入札に勝ったが担当continuo の欄を書けないことを WARN で記録に残す。
2. システムは hold のコメントを1件も書かない。
3. システムは先頭の issue を着手の対象から外す。
4. ABORT
POSTCONDITION: 先頭の issue の担当continuo の欄は空である。今の回にこの continuo の入札のコメントが1件ある。hold のコメントは1件も増えていない。期限の切れた担当の欄を空にしてから来た経路では、GitHub Projects v2 が受け付けた released のコメントが1件増えている。issue の Status は変わっていない。次の巡回が同じ判定をやり直す。

SPECIFIC ALTERNATIVE FLOW holdを書けない:
RFS BASIC FLOW 22
1. システムは hold のコメントを書けないので着手を見送ることを WARN で記録に残す。
2. システムは GitHub Projects v2 に、先頭の issue の担当continuo の欄を空にすることを要求する。
3. システムは VALIDATES THAT GitHub Projects v2 が先頭の issue の担当continuo の欄を空にする。
4. システムは GitHub Projects v2 に、この continuo の ULID を from に書き、branch の名前と時刻を書いた released のコメントを、released の印を先頭に置いて issue に1件書くことを要求する。
5. システムは先頭の issue を着手の対象から外す。
6. ABORT
POSTCONDITION: システムは先頭の issue に着手していない。hold のコメントは1件も増えていない。先頭の issue の担当continuo の欄は空である。GitHub Projects v2 が消し戻しの released のコメントを受け付けた場合、消し戻しの released のコメントが1件増えている。GitHub Projects v2 が消し戻しの released のコメントを受け付けなかった場合、システムは WARN を記録に残していて、消し戻しの released のコメントは増えていない。期限の切れた担当の欄を空にしてから来た経路では、担当を外したときに GitHub Projects v2 が受け付けた released のコメントも1件増えている。issue の Status は変わっていない。次の巡回が入札をやり直す。

SPECIFIC ALTERNATIVE FLOW 担当continuoを消し戻せない:
RFS holdを書けない 3
1. システムは書いた担当continuo の欄を消し戻せないことを WARN で記録に残す。
2. システムは released のコメントを1件も書かない。
3. システムは先頭の issue を着手の対象から外す。
4. ABORT
POSTCONDITION: システムは先頭の issue に着手していない。先頭の issue の担当continuo の欄はこの continuo の表示名のまま残っている。hold のコメントと消し戻しの released のコメントは1件も増えていない。期限の切れた担当の欄を空にしてから来た経路では、担当を外したときに GitHub Projects v2 が受け付けた released のコメントが1件増えている。issue の Status は変わっていない。次の巡回は担当continuo の欄の値がこの continuo の選択肢である issue として、入札せずに着手へ進む。
```

## 担当は担当continuo の欄で持ち、期限は hold のコメントで持つ

**言いたいこと。**担当continuo の欄（カンバンの単一選択の欄。issue #369）が持ち場の札である。
**欄の値が自分の選択肢（名前が自分の ULID そのものか、`_<自分の ULID>` で終わる選択肢）なら自分の担当である。**
**値が空でも、生きた hold があれば、その持ち主の担当として扱う**（選択肢が一瞬消えて値が空になっても、担当が移らないようにするため）。
**assignee は人間の担当者を表し、continuo は読みも書きもしない**（設計 [3-77b](../../../plans/continuo_design.md)）。

**生きた hold** とは、その issue のいちばん新しい hold（持ち主を問わない）で、それより後にその持ち主を `from` に持つ released が無く、
「その hold の時刻」と「それより後の進捗報告の最新の時刻」の遅いほうから `idle_timeout_ms` を過ぎていないものである。1つの issue に生きた hold は多くて1つである。

| 見えているもの | どこで受けるか | どうするか |
| --- | --- | --- |
| 欄が空で、生きた hold も無い | 基本フローのステップ11 の真の側 | 入札する |
| 欄の値が自分の選択肢で、生きた hold が無いか自分のもの | 基本フローのステップ11 の偽の側 | 入札しない。使える値でマージンを切った期間か Claude Code が動けない期間があれば、`マージンを切った担当が自分のissue` で行き先を決める（issue #262。設計 3-27a の着手の前）。無ければ着手と引き継ぎへ進む |
| 欄が空か hold の持ち主の選択肢で、その hold が生きている | `期限内の担当` | 触らない。**入札もしない** |
| 欄が空か hold の持ち主の選択肢で、その hold が期限切れ | `他人の担当` のステップ3〜9 | 消す直前に欄を読み直し、同じ値なら欄を空にし、released のコメントを1件書くことを要求して入札をやり直す（基本フローのステップ12 の「今の回にこの continuo の入札が在るか」の判定へ戻る） |
| 欄の値が、いちばん新しい hold の持ち主と違う continuo か、hold が1件も無い | `人間が選び直した担当` | 触らない（人間が選んだ値を消さない）。欄の値が自分の選択肢で、生きた hold がほかの continuo のものなら、前の担当の released を待つ |
| この issue の branch が、自分の ULID の下のその issue のパス以外の worktree に出ている | `branchが別のworktreeに出ている` | その巡回では着手も direct chat の用意も見送る。worktree のパスと片付け方を WARN に書く（同じ issue で1時間に1度）。見送りは失敗に数えない |

**入札・hold・released の持ち主は、JSON の `owner_id`（ULID）で比べる。**同じ GitHub アカウントの別の continuo も見分けるためである。
**`owner_id` の無い印（前の版が書いたもの）は数えない。**
**自分のログイン名以外が書いた印は、REST の `author_association` が `OWNER`・`MEMBER`・`COLLABORATOR` のものだけ数える。**
立場を読めなかったコメントが1件でもあれば、その issue ではその回は入札も期限切れで欄を空にすることもしない。

**判定の順番は、読み取りの少ない順である**（呼び出し元の `dispatchCandidates` と、このユースケースの担当の判定）。

| 順 | 何を見るか | どの記述が持つか |
| --- | --- | --- |
| 0 | 別の run の印・閉じ終えていない pane・頼んだ Status・失敗の繰り返し・信頼登録・必須のラベル | `issueを1件処理する`（このユースケースの前提） |
| 1 | 空きスロット | `issueを1件処理する`（このユースケースの前提） |
| 2 | 欄が空の issue に、この continuo が入札できるか（保管値だけで決まる） | `issueを1件処理する` の `枠の余裕なし`（このユースケースの前提） |
| 3 | 着手の直前の検査（信頼登録・worktree の置き場所） | `issueを1件処理する`（このユースケースの前提） |
| 4 | この issue の branch が別の worktree に出ていないか | このユースケースの基本フローのステップ3 |
| 5 | gh のログイン名・コメントを読む数の上限・コメントの全件 | このユースケースの基本フローのステップ5〜9 |

**欄が空の issue を枠で落とす門は、このユースケースより前にある。**
**だから、このユースケースへ来た欄が空の issue は、必ず入札できる。**
**このユースケースの中で枠の判定が効くのは、期限の切れた担当の欄を空にしたあとだけである**（`外したあと入札できない`）。欄の値がある issue は、枠に余裕が無くても呼び出し元の門を通るためである。
コメントを読むのは、ステップ3 を通った issue だけである。**1回の巡回でコメントを読む issue は10件までで、
上限に達した巡回は残りの候補を見ない**（`コメントの読み取りの上限`）。

**人間が選んだ担当を奪わない。**期限切れで欄を空にするのは、欄の値がいちばん新しい hold の持ち主の選択肢（か空）のときだけである。
人間が別の continuo へ選び直した値は消さない（読み直してから消すまでの数秒に人間が書き換えたときだけは消えうる。その知らせとして released を書く）。

（issue #369 までは担当を assignee で持ち、担当者が2人以上のときと hold の無い担当者のときに案内のコメントを書いていた（`tracker.provider.handoff.on_assignee_gate`）。単一選択の欄では2人以上が起きず、人間が選んだ値は continuo が読むだけなので、案内も設定のキーも消した。）

## 期限は hold を書いた時刻からではなく、hold の持ち主の最後の進捗報告から数える

**言いたいこと。**hold のコメントは勝ったとき1件だけ書き、書き直さない。
**期限は「いちばん新しい hold の時刻」と「それより後の進捗報告の最新の時刻」の遅いほうから数える**（`他人の担当` のステップ2）。
**進捗報告はエージェントが書くので持ち主の名前が無い。いちばん新しい hold だけに当てるので、引き継いだ側の進捗報告が前の担当の hold を生かし続けない。**

| 数え方 | 進捗を書き続けている機械はどうなるか |
| --- | --- |
| hold を書いた時刻から数える | 18時間で担当を外される。**書き直しのコメントを定期的に足す羽目になる** |
| **hold より後の最後の進捗報告から数える** | **担当を外されない。**進捗報告がそのまま期限を延ばす |

**だから hold のコメントは1件で足りる。**進捗報告が期限の役を兼ねる。

**数えるのは進捗報告だけである。**進捗報告とは、本文に `<!-- continuo:progress -->` が
入っているコメントのことである（設計 [5-3l](../../../plans/continuo_design.md)）。
**エージェントも continuo も人間も、同じ GitHub アカウントで投稿する。**
**投稿者だけで数えると、人間が無関係なコメントを1件書いただけで期限が18時間先へ延び、
黙り込んだエージェントを別の機械が拾い直せない。**

**進捗報告が1件も無いあいだは、hold のコメントが作られた時刻から数える。**
勝った直後には進捗報告が無いので、下限を置かないとその場で期限切れになる。

**18時間の意味。**終業時に PC を落とした人が翌朝に再開すれば、そのまま続けられる長さである。
**週末や休暇で進捗が止まったら、途中まで進んだ分は捨てて、別の機械が最初からやり直す。**

## 判定スコアの出し方と、投稿しない条件

**言いたいこと。**余裕値は使用率から作る。**使用率は「0% が未使用、100% が使い切り」で、
usage API が返す値と、Claude Code のステータスラインが運ぶ `used_percentage` そのものである**（`internal/ratelimit/ratelimit.go` の `Snapshot`。設計 3-27）。

```
5時間余裕値  = 100 − 5時間の使用率 − 5時間マージン
1週間余裕値  = 100 − 1週間の使用率 − 1週間マージン
判定スコア   = 5時間余裕値 × 2 + 1週間余裕値
```

**1週間の使用率は、1週間全体の枠とモデル別の枠（`weekly_scoped`）のうち、いちばん大きいものを採る**（ステップ4。`internal/handoff/handoff.go` の `WeeklyPercent`）。
**モデル別の枠は最初から `limits` に現れる。**「一定量を使うまで現れない」ではない（issue #199）。
**使っていなければ `percent: 0` で返り、`resets_at` は `null` である**（2026-08-29 の実測。設計 3-15 のサンプル）。
**だから最大を採れば、使っていない枠は自動的に判定へ効かない。**
**モデル別の枠は usage API しか運ばない**（設計 3-77）。`rate_limit.source: statusline` では保管値に入らず、
`oauth_usage_api` で usage API が誤りのあいだは更新されない（保管値に残っている値をそのまま使う）。

**投稿しない条件は2つある。どれも「黙る」だけで、ほかの continuo はこの continuo を待たない。**
**欄が空の issue では、呼び出し元の門がこの2つを先に見て落とす**（`issueを1件処理する` の `枠の余裕なし`）。**このユースケースの中で受けるのは、期限の切れた担当の欄を空にしたあとの判定だけである**（`外したあと入札できない`）。

| 投稿しない条件 | なぜ投稿しないか |
| --- | --- |
| 枠を読めなかった（保管値が無い、または古い） | **読めないと使用率0（＝いちばん暇）に見え、必ず勝ってしまう**。古い値も同じで、正直に読めている機械に必ず勝つ（設計 3-77i） |
| 5時間余裕値と1週間余裕値のどちらかが0以下 | 処理する余裕が無いという意味である。**0 も含める。**マージンをちょうど食い潰した状態であり、そこから着手すると人間のための取り置きへ食い込む |

**呼び出し元の門は、2つとも、既定のログの水準で1行出す**（issue #173。`logNewWorkBlocked`）。
**出すのは巡回につき1回で、枠が実際に落とした最初の issue のところである**（`internal/orchestrator/dispatch.go` の `dispatchCandidates`）。
**欄が空の issue は、この判定で落ちるとコメントを1件も読まれない。**
**期限の切れた担当の欄を空にしたあとで同じ判定に落ちたときは、issue ごとに INFO を1行出す**（`外したあと入札できない`。外したことと released のコメントは残る）。
**以前は担当者（いまの担当continuo の欄）のいない issue で `Debug` にしか出ておらず、利用者からは
「continuo は動いているのに `Ready` の issue が動かない」としか見えなかった。**
**門も1本に揃えた**（人間の決定。2026-09-06。issue #173）。
**以前は `rate_limit.pause_above_percent`（既定95）を見る段がもう1つあったが、
既定（マージン10）では、担当者（いまの担当continuo の欄）のいない issue には余裕値が先に効くので、95%のこちらが効いていたのは、担当が自分の issue の着手だけだった（96%以上で、その巡回の着手を全部やめていた）。キーを消したので、96%以上でも担当が自分の issue は着手するようになった（v0.2.0）。**
**issue #262 からは、担当が自分の issue も、使える値でマージンを切っていれば（マージン0の期間は使用率100なら）着手の前に止まる**（`マージンを切った担当が自分のissue`。`internal/orchestrator/handoff.go` の `ownIssueMarginGate`）。
**いまは余裕値だけが仕事を取るかを決める。**`rate_limit.pause_above_percent` はキーごと消えた。
**statusline取得を開くかの判定も同じ余裕値の線を使う。**

**マージンは `WORKFLOW.md` に持つ。**単位は %。「continuo のために残しておきたい割合」である。
**キーは `tracker.provider.handoff.five_hour_margin_percent` と `tracker.provider.handoff.weekly_margin_percent` である**（既定はどちらも 10）。
**1週間のマージンは、`tracker.provider.handoff.weekly_margin_percent_by_days_until_reset` にリセットまでの残り日数（1〜7）ごとの値を書くと、その日はそちらを使う**（issue #324。残り日数は、その1週間の枠のリセットまでの残りを24時間単位で切り上げた数。全体の枠とモデル別の枠はそれぞれ自分のリセットで数える）。
**`rate_limit` の下ではない。**

## 値が古ければ、usage API か statusline取得で値が入ってから入札する

**言いたいこと。**入札の段は保管値を読むだけで、誰にも問い合わせない。**保管値が新しいときだけ入札する**（設計 3-77i）。欄が空の issue では呼び出し元の門が、期限の切れた担当の欄を空にしたあとでは `他人の担当` のステップ8 が、同じ判定で受ける。
**rucm ブロックの「入札に使ってよい使用率を持っている」は、保管値が新しいことを指す。**`rate_limit.source: none` のときは、使用率を読まずに 0 として扱うので、いつでも持っているものとして通る。
**保管値へ値を入れるのは、巡回の先頭の usage API の読み取り（`rate_limit.source: oauth_usage_api` のとき）と、ステータスラインの行である**（設計 3-27）。

| 何を | どうするか |
| --- | --- |
| 「値が新しい」とは | 新しさの時刻（usage API の成功した応答か、使用率を持つ新しい応答の行を最後に受けた時刻）から新しさの幅を過ぎておらず、保管値のどの期間もリセット時刻を過ぎていないこと（`internal/orchestrator/quota.go` の `quotaFreshLocked`） |
| 新しさの幅 | usage API の直前の試しが成功なら `max(rate_limit.refresh_interval_ms, rate_limit.poll_interval_ms + polling.interval_ms)`。それ以外（`source: statusline`・usage API が誤りで statusline へ切り替えているとき）は `rate_limit.refresh_interval_ms`（既定5分）（`quotaRefreshInterval`） |
| usage API が誤りに変わったとき | 新しさの幅が `rate_limit.refresh_interval_ms` へ縮み、既定ではその時点で古い扱いになって入札を見送る。statusline取得か pane の行で値が入れば再開する（設計 3-77） |
| 値が新しくないとき | その巡回では入札しない（`issueを1件処理する` の `枠の余裕なし`。期限の切れた担当の欄を空にしたあとなら `外したあと入札できない`）。`source: statusline` か、usage API が誤りで切り替えているなら、巡回の最後に開く条件を見て statusline取得を開く（`maybeStartStatuslineFetch`）。usage API が読めているなら、次の読み取り（`rate_limit.poll_interval_ms` ごと）を待つ |
| statusline取得の値が届いたとき | 巡回のループへ知らせ、巡回を1回すぐ回して入札する（設計 3-4f） |
| `rate_limit.source: none` のとき | 枠を見ずに入札する。**「読めなかった」とはみなさない**（`internal/orchestrator/handoff.go` の `evaluateBidWith`）。使用率を 0 として余裕値を出すので、枠の判定は必ず通る |

## 締め切りと勝者の決め方

| 何を | どう決めるか |
| --- | --- |
| **締め切り** | 今の回でいちばん古い入札の投稿の時刻に `bid_window_ms`（既定3分）を足した時刻（`internal/handoff/handoff.go` の `Deadline`）。**巡回の間隔（既定30秒）より十分長く取る。**位相がずれている機械も6回は巡回できる |
| **今の回** | いちばん新しい hold か released のコメントより後に書かれた入札（`RoundStart`）。締め切りから更に `bid_window_ms` を過ぎても担当が決まらなかった回は捨て、そのあとの入札から数え直す（`RoundBids`） |
| **比べる入札** | 今の回の入札のうち、締め切りまでに投稿されたもの（`BidsBefore`） |
| **勝者** | 判定スコアがいちばん大きい入札の continuo（`owner_id` で見分ける） |
| **同点のとき** | **いちばん最初に投稿した continuo。**投稿の時刻も同じなら、`owner_id`（ULID）が辞書順で小さい continuo（`Winner`） |

**巡回は締め切りを待たない**（`internal/orchestrator/handoff.go` の `bidForIssue`）。
入札を書いた巡回は、締め切りの前であれば担当を決めずに次の候補へ進む（`締め切り前`）。
**締め切りは issue のコメントから読めるので、待っていることを記憶に持たない。**
締め切りを過ぎた後の巡回がもう一度同じ issue を見て、今の回に自分の入札が在ることを確かめ（ステップ12 の偽の側）、勝敗を決める。

**入札を書いた巡回がそのまま勝敗を決める場合が2つある**（ステップ12 の真の側からステップ16 を通る）。

| 場合 | 何が起きるか |
| --- | --- |
| `bid_window_ms` が 0 | 締め切りが、いちばん古い入札の投稿の時刻そのものになる。入札を書いた巡回が、届いている入札を比べて勝敗を決める |
| `bid_window_ms` が 0 より大きく、今の回にほかの continuo の入札が既に在り、その入札の締め切りを過ぎている | 締め切りは、いちばん古い入札の投稿の時刻から数える。この continuo がいま書いた入札は締め切りより後なので、比べる入札に入らない（`BidsBefore`）。**入札を書いた巡回で `入札に負けた` へ進む** |

2つ目の場合が起きるのは、勝者が担当continuo の欄を書かないまま、締め切りから更に `bid_window_ms` の猶予がまだ残っているあいだである（猶予を過ぎた回は `RoundBids` が捨てる）。

**勝者は届いた入札だけで決まる。**同じコメントの列を読んだ continuo は同じ勝者に行き着くので、
**欄を書く前にもう一度欄を読み直す段は置かない。**

**入札のたびに新しいコメントを書く。**編集して使い回さない。

## 入札と hold と released のコメントを、エージェントに読ませない

**言いたいこと。**入札はコメントに書くが、**エージェントへ渡す入力には混ぜない**（ステップ30。外すのは、エージェントへ渡すコメントを取る `internal/tracker/adapter.go` の `keepNewestUnmarked` である）。
外すのは `<!-- continuo:bid -->` と `<!-- continuo:hold -->` と `<!-- continuo:released -->` の3つだけで、
**`<!-- continuo:agent -->` と `<!-- continuo:self -->` は今までどおり渡す**
（`internal/config/default.go` の `Marker` と `SelfMarker`）。

**時刻は、その機械のタイムゾーンで書く。**日本で動いていれば `+09:00` を付ける。
**`Z`（協定世界時）に直さない。**人間がログと突き合わせるとき、手元の時計と合っているほうが読みやすい。

**書くコメントの実物。**JSON の `owner_id` は書いた continuo の ULID、`owner` はその表示名である（issue #369）。

入札（勝つかどうかに関わらず、入札するたびに1件）。

```
<!-- continuo:bid -->
{"owner_id":"01JF3Z8Q4W5N6P7R8S9T0V1X2Y","owner":"worker1_01JF3Z8Q4W5N6P7R8S9T0V1X2Y","five_hour": 87, "weekly": 16, "score": 190, "at": "2026-08-29T16:45:00+09:00"}

**worker1_01JF3Z8Q4W5N6P7R8S9T0V1X2Y がこの issue の担当に立候補しています。**上の JSON は、その continuo にレートリミットの枠がどれだけ残っているかです。
**担当は約3分後に自動で決まります。**締め切りまでに届いた入札のうち、枠の余裕がいちばん大きい continuo が担当になります。
```

**JSON の下に、人間が読む2行を置く**（released と同じ形）。
**待ち時間は `bid_window_ms` から出す。**分に切り上げるので、既定の 180000 ミリ秒は「約3分後」になる。
**0 のときは「締め切りを待たずに決まります」と書く。**

hold（勝ったとき1件だけ）。

```
<!-- continuo:hold -->
{"owner_id":"01JF3Z8Q4W5N6P7R8S9T0V1X2Y","owner":"worker1_01JF3Z8Q4W5N6P7R8S9T0V1X2Y","branch":"continuo/octocat/hello-world/188","at":"2026-08-29T18:45:00+09:00"}

**この issue の担当は worker1_01JF3Z8Q4W5N6P7R8S9T0V1X2Y に決まりました。**入札した continuo のうち、レートリミットの枠の余裕がいちばん大きいものです。
**これから branch continuo/octocat/hello-world/188 で作業を始めます。**進捗はこの issue のコメントへ書きます。
```

**branch の名前を組み立てられなかったときは、名前を出さない文へ落とす。**
そのまま差し込むと「これから branch  で作業を始めます」と空白の穴が開く。

released（期限の切れた担当の欄を空にしたとき1件だけ。`他人の担当` のステップ7）。

```
<!-- continuo:released -->
{"owner_id":"01JG4A9R5X6P7Q8S9T0V1W2K7M","owner":"01JG4A9R5X6P7Q8S9T0V1W2K7M","from":"01JF3Z8Q4W5N6P7R8S9T0V1X2Y","branch":"continuo/octocat/hello-world/188","at":"2026-08-30T09:00:00+09:00"}

**この issue の担当continuo は空になりました。次の担当は入札で決め直します。**
**01JF3Z8Q4W5N6P7R8S9T0V1X2Y で走っていた作業は、この branch へ push しないでください。**
```

**入札と hold で足す文に `}` を入れてはならない。**読み取りは最初の `{` と**最後の `}`** の間を
切り出すので、あとに `}` が現れると JSON がそこまで伸びて壊れる。**壊れた入札は数に入らない。**

**`from` は、外された側の `owner_id` である。**released を書くのは、期限切れのときは外した側（他の continuo）なので、
**どの hold を手放したかは `owner_id` では照らせず、`from` で照らす。**
**着手をやめて自分で消し戻すときと、引き継ぎで自分から手放すときは、`owner_id` と同じ値になる。**

**入札にも `owner_id` を書く。**同じ GitHub アカウントの continuo はどれも同じ投稿者になるので、投稿者では見分けられない。
**本文は第三者にも書けるので、自分のログイン名以外が書いた印は、投稿者の立場（REST の `author_association`）が
`OWNER`・`MEMBER`・`COLLABORATOR` のものだけ数える。**

**引き継ぐ continuo は、released には書かない。**外すのは入札をやり直す前なので、
**そのとき勝つ continuo はまだ決まっていない**（外した側が負けることもある）。
**次に誰が担当になったかは、あとから現れる hold のコメントの `owner_id` と担当continuo の欄で読める。**

**持ち回りの判定では、コメントを全部取る**（`internal/tracker/adapter.go` の `FetchAllComments`。ページ送りの上限は `internal/tracker/query.go` の `maxCommentPages`）。
**エージェントへ渡すコメントは、印の付いたものを外してから新しい方の `tracker.provider.comments.max` 件を残す**
（未設定なら `defaultCommentsPerFetch` の50件）。**印の付いたものを数に入れると、入札で押し流されて、エージェントが書いた報告が見えなくなる。**

**hold に branch の名前を入れる理由。**branch の名前は issue から一意に決まる
（`herdr.worktree.branch_template` の既定は
`continuo/{{.issue.owner}}/{{.issue.repo}}/{{.issue.number}}`）ので、
**担当が移っても同じ名前になる。****次の continuo のエージェントは、着手のときに remote の同じ名前の branch を取り込み、前の continuo が push した続きから始められる**（設計 5-3zf。システムが作る worktree は、途中のコードを持たない）。
**それでも書くのは、人間がどこを見ればよいかを issue の上だけで分かるようにするためである。**

## 担当を外したら、外した側が released のコメントを書く

**言いたいこと。**期限切れで欄を空にされた continuo は、**自分の ULID を `from` に持つ released より後に、その branch へ push してはならない**（設計 3-77c）。
**外された側は自分が外されたことを知らない**ので、外した側が issue に書く。

| 外された continuo が、それを知る手立て | いつ効くか |
| --- | --- |
| 作業を再開するときに、担当continuo の欄と、いちばん新しい hold と released を読み直す | 落ちていた機械が翌朝に起動したとき |
| 巡回ごと（既定30秒）と毎回の turn の終わりに、run の issue の欄の値を見る | 走り続けている continuo が、その turn の終わりで止まるとき（`issueを1件処理する` が持つ） |

**どちらも「欄の値が自分の選択肢でない」か「いちばん新しい hold が自分のものでない・自分の hold に released が付いた」ことを見て止まる。**
このときは push を頼まない（新しい担当が既に始めているため）。
released のコメントは、**それを人間が issue の上だけで読めるようにするために書く。**
（issue #369 までは `recheck_interval_ms`（既定1時間）ごとに assignee を読み直していた。このキーは消した。）

## 担当を外した issue の worktree と branch には手を出さない

**言いたいこと。**`他人の担当` が空にするのは**担当continuo の欄だけ**である。
**その continuo の worktree も branch も、この continuo からは触れない**（別の機械のディスクか、別の ULID の置き場所の中にある）。

| 外したあとに残るもの | 次の continuo から見た扱い |
| --- | --- |
| 前の continuo の worktree | **扱わない。**新しい continuo は自分の ULID の置き場所に worktree を作る。同じ PC で同じ branch が前の worktree に出たままなら、`branchが別のworktreeに出ている` で着手を見送る |
| push 済みの commit | **branch の名前が同じなので、エージェントが着手のときに取り込み、その続きから始まる**（設計 5-3zf） |
| push していない commit | **失われる。**だから生きている continuo は進捗のコメントと一緒に push する |
| 会話の文脈 | **引き継げない。**新しいセッションで最初からになる |

## 入札を書いたあとで担当にならなかったら、入札のコメントは残る

**言いたいこと。**入札のコメントは消さない。`締め切り前`・`入札に負けた`・`担当continuoを書けない` のどれで終わっても、
この continuo が書いた入札のコメントは issue に残る。

**残しても害が無い。**入札のコメントには判定スコアと投稿の時刻しか書いていない。
勝者になった continuo が欄を書かないまま止まっても、**hold のコメントが現れない。**
ほかの continuo から見ると「欄が空で生きた hold も無い issue」のままである。
**締め切りから更に `bid_window_ms` を過ぎると、その回の入札は捨てられ、入札がやり直される**（`internal/handoff/handoff.go` の `RoundBids`）。

**hold を書けなかったときだけは、書いた欄を空に戻す**（`holdを書けない`。着手の取りやめ）。
欄の値はあるが hold が無い状態は、ほかの continuo からは `人間が選び直した担当` に見え、期限で外せなくなるためである。
消し戻すときは、`from` にこの continuo の `owner_id` を書いた released のコメントを1件書く。
**欄を空にする要求が失敗したときは、欄を残したまま released を書かずに戻る**（`担当continuoを消し戻せない`）。
**そのときは、欄の値はあるが hold は無い状態のまま残る。**この continuo は次の巡回で「欄の値が自分の選択肢」と読んで着手へ進むが、hold は無いままである。

## 失敗しても先へ進む分岐と、その書き方

**言いたいこと。**失敗しても終わり方が変わらない分岐は、rucm ブロックの段にせず、ここに書く。終わり方かそのあと通る段が変わる分岐は段にした。

| 分岐 | 実装が何をするか | どこに書いたか |
| --- | --- | --- |
| 期限の切れた担当の欄を空にしたあと、released のコメントを書けない | WARN を記録に残して入札へ進む。欄は既に空なので、入札を止めない | `他人の担当` のステップ7 を「書くことを要求する」とし、POSTCONDITION に両方の結果を書いた |
| 上の場合の、今の回の数え方 | 書けなかった released は回の区切りに使わない。回の区切りは古い hold のままになる。**古い hold より後に、この continuo の入札が猶予の内に残っていれば、入札を書かずに締め切りの判定へ進む**（基本フローのステップ12 の偽の側） | `他人の担当` の戻り先を、入札を書く段ではなくステップ12 の判定にした |
| released のコメントを書けた場合の、今の回の数え方 | いま書いた released が回の区切りになる。今の回の入札は0件なので、ステップ12 は必ず真の側へ進む | 同上 |
| hold を書けずに欄を空に戻したあと、released のコメントを書けない | WARN を記録に残す。欄は空のままである | `holdを書けない` のステップ4 を「書くことを要求する」とし、POSTCONDITION に両方の結果を書いた |
| 消す直前に読み直した欄の値が、前に読んだ値と違う（人間が書き換えた） | 欄を空にする要求を出さずに WARN を記録に残す | `他人の担当` のステップ3 の検証にし、`担当を外せない` へ入る2つ目の入口にした（要求を出す段を通らない） |
| 投稿者の立場（`author_association`）を読めなかった印がある | その回は入札も期限切れで欄を空にすることもしない | 上の「担当は担当continuo の欄で持ち」の節 |

## フローチャート

```mermaid
flowchart TD
    BS1["1 巡回タイマーはシステムに巡回の開始を要求する"]
    BS2["2 システムはボードから active_states の issue の一覧を、各 issue の担当continuo の欄の値と一緒に取る"]
    BS3{"3 先頭の issue の branch が、この continuo の ULID の下のその issue のパス以外の worktree に出ていない"}
    BS4["4 システムは保管している使用率とマージンから、入札できるかを判定する"]
    BS5["5 システムは gh から自分のログイン名を取る"]
    BS6{"6 システムが自分のログイン名を持っている"}
    BS7{"7 この巡回でコメントを読んだ issue の数が10件より少ない"}
    BS8["8 システムは GitHub Projects v2 に先頭の issue のコメントの全件を要求する"]
    BS9{"9 GitHub Projects v2 が先頭の issue のコメントを応答する"}
    BS10{"10 先頭の issue の担当continuo の欄が空で生きた hold も無いか、欄の値がこの continuo の選択肢で、生きた hold が無いかこの continuo のものである"}
    BS11{"11 IF 先頭の issue の担当continuo の欄が空である THEN"}
    BS12{"12 IF 今の回の入札にこの continuo の入札が1件も無い THEN"}
    BS13["13 システムは5時間余裕値と1週間余裕値と判定スコアと投稿の時刻を書いた入札のコメントを、入札の印を先頭に置いて issue に1件書く"]
    BS14{"14 GitHub Projects v2 が入札のコメントを受け付ける"}
    BS16{"16 今の回でいちばん古い入札の投稿の時刻から bid_window_ms 以上たっている"}
    BS17["17 システムは今の回の入札のうち、締め切りまでに届いた入札を比べる"]
    BS18{"18 締め切りまでに届いた入札のうち、判定スコアがいちばん大きく、同点の中でいちばん先に投稿された入札が、この continuo の入札である"}
    BS19["19 システムは GitHub Projects v2 に、先頭の issue の担当continuo の欄をこの continuo の表示名にすることを要求する"]
    BS20{"20 GitHub Projects v2 が担当continuo の欄をこの continuo の表示名にする"}
    BS21["21 システムはこの continuo の ULID と表示名と branch の名前と時刻を書いた hold のコメントを、hold の印を先頭に置いて issue に1件書く"]
    BS22{"22 GitHub Projects v2 が hold のコメントを受け付ける"}
    BS24["24 システムは入札のコメントを1件も書かない"]
    BS25["25 システムは hold のコメントを1件も書かない"]
    BS26["26 システムは使える値から、マージンを切った期間と Claude Code が動けない期間を選び、行き先の表で行き先を決める"]
    BS27{"27 行き先が無いか、行き先が担当を外すで、新しい値でも担当を外すと決まり、Claude Code が動ける"}
    BS29["29 システムは先頭の issue を、この continuo が着手または引き継ぎを行う相手として次の段へ渡す"]
    BS30["30 システムはエージェントへ渡すコメントから、入札の印と hold の印と released の印が先頭に付いたコメントを外す"]
    M0S1{"マージンを切った担当が自分のissue 1 IF 行き先が担当を外すで、新しい値では担当を外すと決まらない THEN"}
    M0S2["マージンを切った担当が自分のissue 2 システムはこの巡回では着手も手放しもしないことを INFO で記録に残す"]
    M0S4["マージンを切った担当が自分のissue 4 システムは GitHub Projects v2 に先頭の issue を ID で取り直すことを要求する"]
    M0S5{"マージンを切った担当が自分のissue 5 IF 先頭の issue を取り直せないか、取り直した issue の Status が着手する Status ではないか、担当continuo の欄の値がこの continuo の選択肢ではない THEN"}
    M0S6["マージンを切った担当が自分のissue 6 システムは何もしないことを INFO で記録に残す"]
    M0S7{"マージンを切った担当が自分のissue 7 ELSEIF 行き先が担当を外す THEN"}
    M0S8["マージンを切った担当が自分のissue 8 システムは GitHub Projects v2 に、先頭の issue の担当continuo の欄を空にすることを要求する"]
    M0S9["マージンを切った担当が自分のissue 9 システムは GitHub Projects v2 に、この continuo の ULID を from に書き、branch の名前と時刻と理由の値 weekly_wait_limit_not_started を書いた released のコメントを、released の印を先頭に置いて issue に1件書くことを要求する"]
    M0S11["マージンを切った担当が自分のissue 11 システムは GitHub Projects v2 に、先頭の issue の Status を failure_state へ動かすことを要求する"]
    M0S12{"マージンを切った担当が自分のissue 12 IF GitHub Projects v2 が Status を書いた THEN"}
    M0S13["マージンを切った担当が自分のissue 13 システムは当てた期間とリセットの時刻を書いた理由のコメントを issue に1件書く"]
    M0S17["マージンを切った担当が自分のissue 17 システムは Claude Code を起動せずに、先頭の issue を着手の対象から外す"]
    M0S18(["マージンを切った担当が自分のissue 18 ABORT"])
    A1S1["branchが別のworktreeに出ている 1 システムは先頭の issue の branch が別の worktree に出ているので、この巡回では着手も direct chat の用意も見送ることを記録に残す"]
    A1S2{"branchが別のworktreeに出ている 2 IF 同じ issue でこの1時間に WARN を書いていない THEN"}
    A1S3["branchが別のworktreeに出ている 3 システムはその worktree のパスと、前の担当のディレクトリで continuo abandon を叩く片付け方を WARN で記録に残す"]
    A1S5["branchが別のworktreeに出ている 5 システムは先頭の issue を着手の対象から外す"]
    A1S6(["branchが別のworktreeに出ている 6 ABORT"])
    A2S1["投稿者を取れない 1 システムは gh の持ち主を取れないので着手しないことを WARN で記録に残す"]
    A2S2["投稿者を取れない 2 システムは先頭の issue を着手の対象から外す"]
    A2S3(["投稿者を取れない 3 ABORT"])
    A3S1["コメントの読み取りの上限 1 システムはコメントの読み取りが巡回の上限に達したことを INFO で記録に残す"]
    A3S2["コメントの読み取りの上限 2 システムはこの巡回で残りの候補を1件も見ない"]
    A3S3(["コメントの読み取りの上限 3 ABORT"])
    A4S1["コメントを読めない 1 システムはコメントを読めないので着手しないことを WARN で記録に残す"]
    A4S2["コメントを読めない 2 システムは先頭の issue を着手の対象から外す"]
    A4S3(["コメントを読めない 3 ABORT"])
    A5S1{"他人の担当 1 先頭の issue にいちばん新しい hold のコメントがあり、担当continuo の欄が空か、その hold の持ち主の選択肢である"}
    A5S2{"他人の担当 2 その hold の持ち主を from に持つ released が無く、その hold の時刻と、それより後の進捗報告の最新の時刻の遅いほうから idle_timeout_ms を過ぎている"}
    A5S3{"他人の担当 3 消す直前にもう一度読んだ担当continuo の欄の値が、前に読んだ値と同じである"}
    A5S4["他人の担当 4 システムは GitHub Projects v2 に先頭の issue の担当continuo の欄を空にすることを要求する"]
    A5S5{"他人の担当 5 GitHub Projects v2 が先頭の issue の担当continuo の欄を空にする"}
    A5S6["他人の担当 6 システムは外された側の表示名と、その hold の最後の進捗報告の時刻を記録に残す"]
    A5S7["他人の担当 7 システムは GitHub Projects v2 に、外された側の ULID を from に書き、branch の名前と時刻を書いた released のコメントを、released の印を先頭に置いて issue に1件書くことを要求する"]
    A5S8{"他人の担当 8 システムが入札に使ってよい使用率を持っていて、5時間余裕値と1週間余裕値がどちらも 0 より大きい"}
    A5S9["他人の担当 9 RESUME STEP 12"]
    A6S1["人間が選び直した担当 1 システムは担当continuo の欄の値が、いちばん新しい hold の持ち主と違う continuo であるか、hold が1件も無いので、欄に触らないことを DEBUG で記録に残す"]
    A6S2{"人間が選び直した担当 2 IF 担当continuo の欄の値がこの continuo の選択肢で、生きた hold がほかの continuo のものである THEN"}
    A6S3["人間が選び直した担当 3 システムは前の担当の released を待つことを INFO で記録に残す"]
    A6S5["人間が選び直した担当 5 システムは先頭の issue を着手の対象から外す"]
    A6S6(["人間が選び直した担当 6 ABORT"])
    A7S1["期限内の担当 1 システムはほかの continuo が期限内で担当していることを DEBUG で記録に残す"]
    A7S2["期限内の担当 2 システムは先頭の issue を着手の対象から外す"]
    A7S3["期限内の担当 3 システムは入札のコメントを1件も書かない"]
    A7S4(["期限内の担当 4 ABORT"])
    A8S1["担当を外せない 1 システムは期限の切れた担当の欄を空にできないか、読み直した値が変わっていたことを WARN で記録に残す"]
    A8S2["担当を外せない 2 システムは released のコメントを1件も書かない"]
    A8S3["担当を外せない 3 システムは先頭の issue を着手の対象から外す"]
    A8S4(["担当を外せない 4 ABORT"])
    A9S1["外したあと入札できない 1 システムは入札しない理由を INFO で記録に残す"]
    A9S2["外したあと入札できない 2 システムは入札のコメントを1件も書かない"]
    A9S3["外したあと入札できない 3 システムは先頭の issue を着手の対象から外す"]
    A9S4(["外したあと入札できない 4 ABORT"])
    A10S1["入札を書けない 1 システムは入札のコメントを書けないことを WARN で記録に残す"]
    A10S2["入札を書けない 2 システムは先頭の issue を着手の対象から外す"]
    A10S3(["入札を書けない 3 ABORT"])
    A11S1["締め切り前 1 システムは締め切りを待つことを DEBUG で記録に残す"]
    A11S2["締め切り前 2 システムは担当continuo の欄をこの continuo の表示名にしない"]
    A11S3["締め切り前 3 システムは先頭の issue を着手の対象から外す"]
    A11S4(["締め切り前 4 ABORT"])
    A12S1["入札に負けた 1 システムは判定スコアがいちばん大きい入札を書いた continuo の表示名を記録に残す"]
    A12S2["入札に負けた 2 システムは担当continuo の欄をこの continuo の表示名にしない"]
    A12S3["入札に負けた 3 システムは先頭の issue を着手の対象から外す"]
    A12S4(["入札に負けた 4 ABORT"])
    A13S1["担当continuoを書けない 1 システムは入札に勝ったが担当continuo の欄を書けないことを WARN で記録に残す"]
    A13S2["担当continuoを書けない 2 システムは hold のコメントを1件も書かない"]
    A13S3["担当continuoを書けない 3 システムは先頭の issue を着手の対象から外す"]
    A13S4(["担当continuoを書けない 4 ABORT"])
    A14S1["holdを書けない 1 システムは hold のコメントを書けないので着手を見送ることを WARN で記録に残す"]
    A14S2["holdを書けない 2 システムは GitHub Projects v2 に、先頭の issue の担当continuo の欄を空にすることを要求する"]
    A14S3{"holdを書けない 3 GitHub Projects v2 が先頭の issue の担当continuo の欄を空にする"}
    A14S4["holdを書けない 4 システムは GitHub Projects v2 に、この continuo の ULID を from に書き、branch の名前と時刻を書いた released のコメントを、released の印を先頭に置いて issue に1件書くことを要求する"]
    A14S5["holdを書けない 5 システムは先頭の issue を着手の対象から外す"]
    A14S6(["holdを書けない 6 ABORT"])
    A15S1["担当continuoを消し戻せない 1 システムは書いた担当continuo の欄を消し戻せないことを WARN で記録に残す"]
    A15S2["担当continuoを消し戻せない 2 システムは released のコメントを1件も書かない"]
    A15S3["担当continuoを消し戻せない 3 システムは先頭の issue を着手の対象から外す"]
    A15S4(["担当continuoを消し戻せない 4 ABORT"])
    BS1 --> BS2
    BS2 --> BS3
    BS3 -- はい --> BS4
    BS3 -- いいえ --> A1S1
    BS4 --> BS5
    BS5 --> BS6
    BS6 -- はい --> BS7
    BS6 -- いいえ --> A2S1
    BS7 -- はい --> BS8
    BS7 -- いいえ --> A3S1
    BS8 --> BS9
    BS9 -- はい --> BS10
    BS9 -- いいえ --> A4S1
    BS10 -- はい --> BS11
    BS10 -- いいえ --> A5S1
    BS11 -- はい --> BS12
    BS11 -- いいえ --> BS24
    BS12 -- はい --> BS13
    BS12 -- いいえ --> BS16
    BS13 --> BS14
    BS14 -- はい --> BS16
    BS14 -- いいえ --> A10S1
    BS16 -- はい --> BS17
    BS16 -- いいえ --> A11S1
    BS17 --> BS18
    BS18 -- はい --> BS19
    BS18 -- いいえ --> A12S1
    BS19 --> BS20
    BS20 -- はい --> BS21
    BS20 -- いいえ --> A13S1
    BS21 --> BS22
    BS22 -- はい --> BS29
    BS22 -- いいえ --> A14S1
    BS24 --> BS25
    BS25 --> BS26
    BS26 --> BS27
    BS27 -- はい --> BS29
    BS27 -- いいえ --> M0S1
    BS29 --> BS30
    M0S1 -- はい --> M0S2
    M0S1 -- いいえ --> M0S4
    M0S2 --> M0S17
    M0S4 --> M0S5
    M0S5 -- はい --> M0S6
    M0S5 -- いいえ --> M0S7
    M0S6 --> M0S17
    M0S7 -- はい --> M0S8
    M0S7 -- いいえ --> M0S11
    M0S8 --> M0S9
    M0S9 --> M0S17
    M0S11 --> M0S12
    M0S12 -- はい --> M0S13
    M0S12 -- いいえ --> M0S17
    M0S13 --> M0S17
    M0S17 --> M0S18
    A1S1 --> A1S2
    A1S2 -- はい --> A1S3
    A1S2 -- いいえ --> A1S5
    A1S3 --> A1S5
    A1S5 --> A1S6
    A2S1 --> A2S2
    A2S2 --> A2S3
    A3S1 --> A3S2
    A3S2 --> A3S3
    A4S1 --> A4S2
    A4S2 --> A4S3
    A5S1 -- はい --> A5S2
    A5S1 -- いいえ --> A6S1
    A5S2 -- はい --> A5S3
    A5S2 -- いいえ --> A7S1
    A5S3 -- はい --> A5S4
    A5S3 -- いいえ --> A8S1
    A5S4 --> A5S5
    A5S5 -- はい --> A5S6
    A5S5 -- いいえ --> A8S1
    A5S6 --> A5S7
    A5S7 --> A5S8
    A5S8 -- はい --> A5S9
    A5S8 -- いいえ --> A9S1
    A5S9 -. "戻る" .-> BS12
    A6S1 --> A6S2
    A6S2 -- はい --> A6S3
    A6S2 -- いいえ --> A6S5
    A6S3 --> A6S5
    A6S5 --> A6S6
    A7S1 --> A7S2
    A7S2 --> A7S3
    A7S3 --> A7S4
    A8S1 --> A8S2
    A8S2 --> A8S3
    A8S3 --> A8S4
    A9S1 --> A9S2
    A9S2 --> A9S3
    A9S3 --> A9S4
    A10S1 --> A10S2
    A10S2 --> A10S3
    A11S1 --> A11S2
    A11S2 --> A11S3
    A11S3 --> A11S4
    A12S1 --> A12S2
    A12S2 --> A12S3
    A12S3 --> A12S4
    A13S1 --> A13S2
    A13S2 --> A13S3
    A13S3 --> A13S4
    A14S1 --> A14S2
    A14S2 --> A14S3
    A14S3 -- はい --> A14S4
    A14S3 -- いいえ --> A15S1
    A14S4 --> A14S5
    A14S5 --> A14S6
    A15S1 --> A15S2
    A15S2 --> A15S3
    A15S3 --> A15S4
    BS30 --> END(["終了"])
```

## シーケンス図

```mermaid
sequenceDiagram
    actor T as 巡回タイマー
    participant S as システム
    participant GH as GitHub Projects v2
    participant M as ほかの continuo

    T->>S: 巡回の開始を要求する
    S->>GH: active_states の issue の一覧と担当continuo の欄の値を要求する
    GH-->>S: issue の一覧と担当continuo の欄の値を応答する
    Note over S: 欄が空の issue の枠の判定と、着手の直前の検査は、呼び出し元が済ませている
    alt issue の branch が自分の ULID の下以外の worktree に出ている
        S->>S: 着手も direct chat の用意も見送る
        opt 同じ issue でこの1時間に WARN を書いていない
            S->>S: その worktree のパスと片付け方を WARN で記録に残す
        end
        Note over S: ABORT コメントは読まない。失敗に数えない
    else branch が別の worktree に出ていない
        S->>S: gh のログイン名と、巡回のコメントの読み取りの上限を確かめる
        Note over S: 取れない・上限に達したときは ABORT
        S->>GH: issue のコメントの全件を要求する
        GH-->>S: コメントを応答する
        Note over S: 読めないときは ABORT。自分のログイン名以外の印は立場を確かめ、読めなければその回は入札も欄の消去もしない
        alt 欄の値が、いちばん新しい hold の持ち主と違う continuo か、hold が1件も無い
            S->>S: 人間が選び直した担当として着手の対象から外す
            opt 欄の値が自分の選択肢で、生きた hold がほかの continuo のもの
                S->>S: 前の担当の released を待つことを INFO で記録に残す
            end
            Note over S: ABORT 欄は変わらない
        else 欄が空か hold の持ち主の選択肢で、その hold が生きている
            S->>S: DEBUG を記録に残す
            Note over S: ABORT 入札もしない
        else 欄の値が自分の選択肢で、生きた hold が無いか自分のもの
            S->>S: 入札のコメントも hold のコメントも書かない
            S->>S: 使える値でマージンを切った期間と Claude Code が動けない期間を選び、行き先を決める
            opt 行き先が Blocked か、担当を外すで Claude Code が動けないか、新しい値で担当を外すと決まらない
                Note over S: 新しい値で決まらなければ、着手も手放しもせず ABORT
                S->>GH: 先頭の issue を ID で取り直す
                alt 行き先が担当を外す
                    S->>GH: 担当continuo の欄を空にし、weekly_wait_limit_not_started の released を投稿する
                else 行き先が Blocked
                    S->>GH: Status を failure_state へ動かし、書けたら理由のコメントを投稿する
                end
                Note over S: ABORT Claude Code は起動しない
            end
        else 欄が空で生きた hold も無いか、hold が期限切れ
            opt hold が期限切れ
                S->>GH: 消す直前に欄の値を読み直す
                Note over S: 値が変わっていたら ABORT
                S->>GH: 担当continuo の欄を空にすることを要求する
                GH-->>S: 空にした結果を応答する
                Note over S: 空にできないときは ABORT
                S->>GH: from に外された側の ULID を書いた released の印のコメントを投稿する
                Note over S: 書けないときは WARN を記録に残して先へ進む
                Note over S: 保管値が無いか古いとき、どちらかの余裕値が 0 以下のときは ABORT。欄を空にしたことは残る
            end
            opt 今の回にこの continuo の入札が1件も無い
                S->>GH: 入札の印を付けたコメントを投稿する
                Note over S: 書けないときは ABORT
            end
            M->>GH: ほかの continuo も入札の印を付けたコメントを投稿する
            alt 今の回でいちばん古い入札から bid_window_ms たっていない
                Note over S: ABORT 巡回は待たない。後の巡回が勝敗を決める
            else 締め切りを過ぎていて、この continuo の入札が負けている
                Note over S: ABORT 欄を書かない。入札のコメントは残る
            else 締め切りを過ぎていて、この continuo の入札が勝っている
                S->>GH: 担当continuo の欄をこの continuo の表示名にすることを要求する
                GH-->>S: 書いた結果を応答する
                Note over S: 書けないときは ABORT
                S->>GH: hold の印を付けたコメントを投稿する
                Note over S: 書けないときは欄を空に戻し、released を投稿して ABORT
                Note over S: 空に戻せないときは欄を残したまま ABORT
            end
        end
    end
    S->>S: 先頭の issue を着手と引き継ぎの相手として次の段へ渡す
    S->>S: エージェントへ渡すコメントから、入札の印と hold の印と released の印のコメントを外す
```
