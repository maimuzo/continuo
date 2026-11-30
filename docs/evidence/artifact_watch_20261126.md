# Artifact の監視の `background_tasks` と herdr の状態

**この記録は hook の入力の生ログではありません。**hook の入力から `background_tasks` の値と、
herdr の `agent_status` だけを抜き出したものです。Artifact の ID は `<ID>` に置き換えました。
hook の入力には作業ディレクトリのパスや Artifact の ID などが散らばっており、生ログは載せていません。

設計 [../plans/continuo_design.md](../plans/continuo_design.md) の 3-2 の「待つ処理」と、
[../../internal/orchestrator/runstate.go](../../internal/orchestrator/runstate.go) の `waitsForTurnEnd` の根拠です。

## 測り方

Claude Code 2.1.331。使い捨てのディレクトリで、Stop・UserPromptSubmit・Notification・PostToolUse の hook の入力を
書き出す設定を `--settings` で渡し、herdr の pane で対話モードで起動した。
2026-11-24 と 2026-11-26（JST）に測った。

## 結果

| 測った日 | 何をした | `Stop` の `background_tasks` | herdr の `agent_status` |
| --- | --- | --- | --- |
| 2026-11-24 | Monitor ツールで `sleep 240; echo done` を監視させて turn を終えた | `[{"id":"bn06jr7p0","type":"monitor","status":"running","description":"240秒待機後に done を出力","command":"sleep 240; echo done"}]` | `done` |
| 2026-11-24 | その監視が終わった | `<task-notification>` の UserPromptSubmit のあと `[]` | — |
| 2026-11-24 | Artifact を publish した | `[{"id":"ssrj9og7a","type":"monitor","status":"running","description":"live updates for artifact https://claude.ai/artifact/<ID> (auto-armed on publish)"}]` | `done` |
| 2026-11-26 | Artifact を publish し、同じファイルで publish し直した | 同じ `id` の監視が1件のまま（末尾は `(auto-armed on publish)`） | `done` |
| 2026-11-26 | `ArtifactComments` で watch を止めてから張り直した | `[{"id":"sdghaop80","type":"monitor","status":"running","description":"live updates for artifact https://claude.ai/artifact/<ID> (watch requested)"}]` | `done` |
| 2026-11-26 | Artifact の監視を張ったまま3分置いた | 届いた hook は `Notification`（`idle_prompt`）の1件だけ | 10秒ごとに18回読んで18回とも `done` |

Monitor ツールの定義（同じ版）の引数は `command`・`description`・`timeout_ms`・`ws` の4つだけで、
どの監視も `timeout_ms`（最大30分）で終わる。`ws`（WebSocket）の監視は `command` を持たない。
`ws` の監視が `background_tasks` にどう載るかは測っていない。

## 測っていないこと

- Artifact の監視が `<task-notification>` でエージェントを起こすか
- 説明の文が、利用者の言語や環境で変わらないか
- 1時間の `claude.turn_timeout_ms` で拾われなかった理由
