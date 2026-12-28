package i18n

// このファイルは画面に出す文言のキーを1箇所に集めたものである。
//
// **キーはここでしか宣言しない。**呼ぶ側に文字列リテラルを書くと、打ち間違いが
// 実行するまで見つからない。**messages/ja.json と1対1で対応する**ことを
// test/internal/i18n が機械的に確かめている（宣言したのに文言が無い／
// 文言があるのに宣言が無い、のどちらも落とす）。
//
// キーの名前は "<画面>.<場所>" の形にする。"." より前が画面（doctor / cli / dashboard）、
// あとがその画面の中の場所である。

// doctor の見出し語（`continuo doctor` の記号の右に出る語）。
const (
	// KeyDoctorLabelConfig はWORKFLOW.md を読めたかの検査の見出し語に出る。
	KeyDoctorLabelConfig Key = "doctor.label.config"
	// KeyDoctorLabelHerdr はherdr の protocol を照合する検査の見出し語に出る。
	KeyDoctorLabelHerdr Key = "doctor.label.herdr"

	// KeyDoctorLabelClaude は doctor の「claude」の見出し語である。
	KeyDoctorLabelClaude Key = "doctor.label.claude"

	// KeyDoctorLabelRuntimeDir は doctor の「hook の置き場所」の見出し語である。
	KeyDoctorLabelRuntimeDir Key = "doctor.label.runtime_dir"
	// KeyDoctorRuntimeDirOK は hook の socket を用意できたときに出る。
	KeyDoctorRuntimeDirOK Key = "doctor.runtime_dir.ok"
	// KeyDoctorRuntimeDirFailed は hook の socket を用意できなかったときに出る。
	KeyDoctorRuntimeDirFailed Key = "doctor.runtime_dir.failed"
	// KeyDoctorRuntimeDirRemedy は hook の socket を用意できなかったときの直し方である。
	KeyDoctorRuntimeDirRemedy Key = "doctor.runtime_dir.remedy"
	// KeyDoctorRuntimeDirInUse は置き場所で既に continuo が待ち受けているときに出る。
	KeyDoctorRuntimeDirInUse Key = "doctor.runtime_dir.in_use"
	// KeyDoctorRuntimeDirStale は置き場所に残骸があって起動できないときに出る。
	KeyDoctorRuntimeDirStale Key = "doctor.runtime_dir.stale"
	// KeyDoctorRuntimeDirRemedyStale は残骸を確かめて消す手順である。
	KeyDoctorRuntimeDirRemedyStale Key = "doctor.runtime_dir.remedy_stale"

	// KeyDoctorClaudeNotFound は claude が PATH に無いときの文言である。
	KeyDoctorClaudeNotFound Key = "doctor.claude.not_found"

	// KeyDoctorClaudeFound は claude が見つかったときに、その場所を出す文言である。
	KeyDoctorClaudeFound Key = "doctor.claude.found"

	// KeyDoctorClaudeRemedyInstall は claude が無いときの直し方である。
	KeyDoctorClaudeRemedyInstall Key = "doctor.claude.remedy_install"
	// KeyDoctorLabelGHAuth はgh の scope を見る検査の見出し語に出る。
	KeyDoctorLabelGHAuth Key = "doctor.label.gh_auth"
	// KeyDoctorLabelBoard はカンバンを読む検査の見出し語に出る。
	KeyDoctorLabelBoard Key = "doctor.label.board"
	// KeyDoctorLabelStatusNames は紛らわしい Status の組を見る検査の見出し語に出る。
	KeyDoctorLabelStatusNames Key = "doctor.label.status_names"
	// KeyDoctorLabelClone はclone が手元にあるかの検査の見出し語に出る。
	KeyDoctorLabelClone Key = "doctor.label.clone"
	// KeyDoctorLabelTrust はリポジトリが承認済みかの検査の見出し語に出る。
	KeyDoctorLabelTrust Key = "doctor.label.trust"
	// KeyDoctorLabelCredentials は枠の判定に使う資格情報の検査の見出し語に出る。
	KeyDoctorLabelCredentials Key = "doctor.label.credentials"
	// KeyDoctorLabelClaudeHome は Claude Code の設定ディレクトリに書けるかの検査の見出し語である。
	KeyDoctorLabelClaudeHome Key = "doctor.label.claude_home"
	// KeyDoctorLabelWorkspaceRoot は worktree の置き場所に書けるかの検査の見出し語である。
	KeyDoctorLabelWorkspaceRoot Key = "doctor.label.workspace_root"
	// KeyDoctorLabelCleanupStates は片付ける Status と終わったとみなす Status の
	// 噛み合いを見る検査の見出し語である。
	KeyDoctorLabelCleanupStates Key = "doctor.label.cleanup_states"
	// KeyDoctorLabelRewriteKeys は `tracker.automated_state_rewrite` のキーがカンバンの
	// Status の選択肢にあるかを見る検査の見出し語である。
	KeyDoctorLabelRewriteKeys Key = "doctor.label.rewrite_keys"
	// KeyDoctorLabelMissingKeys は雛形にあって WORKFLOW.md に書かれていない設定項目を
	// 見る検査の見出し語である。
	KeyDoctorLabelMissingKeys Key = "doctor.label.missing_keys"
	// KeyDoctorLabelAutomations はカンバンの自動化と書き戻しの対応表の噛み合いを
	// 見る検査の見出し語である（設計 3-32。issue #209）。
	KeyDoctorLabelAutomations Key = "doctor.label.automations"
	// KeyDoctorLabelAgentTeams は Claude Code の agent teams が有効になっていないかを
	// 見る検査の見出し語である（設計 3-70。issue #137）。
	KeyDoctorLabelAgentTeams Key = "doctor.label.agent_teams"
)

// doctor の検査「自動化」（設計 3-32 / 3-54。issue #209）。
const (
	// KeyDoctorAutomationsConfigUnreadable は上流の設定ファイルが落ちたときの説明に出る。
	KeyDoctorAutomationsConfigUnreadable Key = "doctor.automations.config_unreadable"
	// KeyDoctorAutomationsBoardUnreadable は上流のカンバンが落ちたときの説明に出る。
	KeyDoctorAutomationsBoardUnreadable Key = "doctor.automations.board_unreadable"
	// KeyDoctorAutomationsUnreadable は応答に自動化の一覧が無かったときの説明に出る。
	KeyDoctorAutomationsUnreadable Key = "doctor.automations.unreadable"
	// KeyDoctorAutomationsNoneEnabled は有効な自動化が1つも無いときの説明に出る。
	KeyDoctorAutomationsNoneEnabled Key = "doctor.automations.none_enabled"
	// KeyDoctorAutomationsOK は有効な自動化があり、対応表も書かれているときの説明に出る。
	KeyDoctorAutomationsOK Key = "doctor.automations.ok"
	// KeyDoctorAutomationsEmptyTable は有効な自動化があるのに対応表が空のときの説明に出る。
	KeyDoctorAutomationsEmptyTable Key = "doctor.automations.empty_table"
	// KeyDoctorAutomationsNoteWorkflow は有効な自動化1件ずつの内訳に出る。
	KeyDoctorAutomationsNoteWorkflow Key = "doctor.automations.note_workflow"
	// KeyDoctorAutomationsNoteMore は内訳の上限を超えたぶんの件数に出る。
	KeyDoctorAutomationsNoteMore Key = "doctor.automations.note_more"
	// KeyDoctorAutomationsNoteScope はこの検査が見ていない範囲の説明に出る。
	KeyDoctorAutomationsNoteScope Key = "doctor.automations.note_scope"
	// KeyDoctorAutomationsRemedyRewrite は対応表を書く直し方に出る。
	KeyDoctorAutomationsRemedyRewrite Key = "doctor.automations.remedy_rewrite"
	// KeyDoctorAutomationsRemedyDisable は自動化を切る直し方に出る。
	KeyDoctorAutomationsRemedyDisable Key = "doctor.automations.remedy_disable"
	// KeyDoctorAutomationsRemedyIgnore は無視してよい場合の案内に出る。
	KeyDoctorAutomationsRemedyIgnore Key = "doctor.automations.remedy_ignore"
)

// doctor の検査「agent teams」（設計 3-70。issue #137）。
const (
	// KeyDoctorAgentTeamsConfigUnreadable は上流の設定ファイルが落ちたときの説明に出る。
	KeyDoctorAgentTeamsConfigUnreadable Key = "doctor.agent_teams.config_unreadable"
	// KeyDoctorAgentTeamsOff は claude.env で明示的に切ってあるときの説明に出る。
	KeyDoctorAgentTeamsOff Key = "doctor.agent_teams.off"
	// KeyDoctorAgentTeamsOnSettings は claude.env で有効にしているときの説明に出る。
	KeyDoctorAgentTeamsOnSettings Key = "doctor.agent_teams.on_settings"
	// KeyDoctorAgentTeamsOnShell は doctor を叩いたシェルで有効になっているときの説明に出る。
	KeyDoctorAgentTeamsOnShell Key = "doctor.agent_teams.on_shell"
	// KeyDoctorAgentTeamsUnknownValue は 0 でも 1 でもない値が書かれているときの説明に出る。
	KeyDoctorAgentTeamsUnknownValue Key = "doctor.agent_teams.unknown_value"
	// KeyDoctorAgentTeamsNotFound は読めた出どころに有効化が無かったときの説明に出る。
	KeyDoctorAgentTeamsNotFound Key = "doctor.agent_teams.not_found"
	// KeyDoctorAgentTeamsNoteUnread は読んでいない出どころの内訳に出る。
	KeyDoctorAgentTeamsNoteUnread Key = "doctor.agent_teams.note_unread"
	// KeyDoctorAgentTeamsRemedyOff は agent teams を切る直し方に出る。
	KeyDoctorAgentTeamsRemedyOff Key = "doctor.agent_teams.remedy_off"
	// KeyDoctorAgentTeamsRemedyWhy は切らないとどうなるかの説明に出る。
	KeyDoctorAgentTeamsRemedyWhy Key = "doctor.agent_teams.remedy_why"
)

// doctor の検査「未記入の項目」（設計 3-75。issue #85）。
const (
	// KeyDoctorMissingKeysConfigUnreadable は上流の設定ファイルが落ちたときの説明に出る。
	KeyDoctorMissingKeysConfigUnreadable Key = "doctor.missing_keys.config_unreadable"
	// KeyDoctorMissingKeysUnreadable はWORKFLOW.md を読み直せなかったときの説明に出る。
	KeyDoctorMissingKeysUnreadable Key = "doctor.missing_keys.unreadable"
	// KeyDoctorMissingKeysOK は雛形の項目が全部書かれているときの説明に出る。
	KeyDoctorMissingKeysOK Key = "doctor.missing_keys.ok"
	// KeyDoctorMissingKeysMissing は書かれていない項目があるときの説明に出る。
	KeyDoctorMissingKeysMissing Key = "doctor.missing_keys.missing"
	// KeyDoctorMissingKeysMore は内訳の上限を超えたぶんの件数に出る。
	KeyDoctorMissingKeysMore Key = "doctor.missing_keys.more"
	// KeyDoctorMissingKeysRemedyShow は足す差分を読むためのコマンドに出る。
	KeyDoctorMissingKeysRemedyShow Key = "doctor.missing_keys.remedy_show"
	// KeyDoctorMissingKeysRemedyApply は足す差分を当てるためのコマンドに出る。
	//
	// **WORKFLOW.md のパスを2回受け取る。**1つ目は差分を出す口へ、
	// 2つ目は `patch` へ当てる相手として渡す。**当てる相手を名指ししないと
	// GNU patch が差分を捨てる**（設計 3-75c）。
	KeyDoctorMissingKeysRemedyApply Key = "doctor.missing_keys.remedy_apply"
)

// doctor の検査「対応表のキー」（設計 3-57。issue #67）。
const (
	// KeyDoctorRewriteKeysConfigUnreadable は上流の設定ファイルが落ちたときの説明に出る。
	KeyDoctorRewriteKeysConfigUnreadable Key = "doctor.rewrite_keys.config_unreadable"
	// KeyDoctorRewriteKeysBoardUnreadable は上流のカンバンが落ちたときの説明に出る。
	KeyDoctorRewriteKeysBoardUnreadable Key = "doctor.rewrite_keys.board_unreadable"
	// KeyDoctorRewriteKeysEmpty は対応表そのものが空のときの説明に出る。
	KeyDoctorRewriteKeysEmpty Key = "doctor.rewrite_keys.empty"
	// KeyDoctorRewriteKeysOK はキーがすべてカンバンにあるときの説明に出る。
	KeyDoctorRewriteKeysOK Key = "doctor.rewrite_keys.ok"
	// KeyDoctorRewriteKeysMissing はカンバンに無いキーがあるときの説明に出る。
	KeyDoctorRewriteKeysMissing Key = "doctor.rewrite_keys.missing"
	// KeyDoctorRewriteKeysNote はカンバンに無いキー1つずつの内訳に出る。
	KeyDoctorRewriteKeysNote Key = "doctor.rewrite_keys.note"
	// KeyDoctorRewriteKeysRemedy はカンバンに無いキー1つずつの直し方に出る。
	KeyDoctorRewriteKeysRemedy Key = "doctor.rewrite_keys.remedy"
)

// doctor の検査「片付けの状態」（設計 3-9。issue #35）。
const (
	// KeyDoctorCleanupStatesConfigUnreadable は上流の設定ファイルが落ちたときの説明に出る。
	KeyDoctorCleanupStatesConfigUnreadable Key = "doctor.cleanup_states.config_unreadable"
	// KeyDoctorCleanupStatesDisabled は片付けそのものを行わない設定のときの説明に出る。
	KeyDoctorCleanupStatesDisabled Key = "doctor.cleanup_states.disabled"
	// KeyDoctorCleanupStatesOK は2つの集合が噛み合っているときの説明に出る。
	KeyDoctorCleanupStatesOK Key = "doctor.cleanup_states.ok"
	// KeyDoctorCleanupStatesMismatch は噛み合っていないときの説明に出る。
	KeyDoctorCleanupStatesMismatch Key = "doctor.cleanup_states.mismatch"
	// KeyDoctorCleanupStatesNote は食い違った値1つずつの内訳に出る。
	KeyDoctorCleanupStatesNote Key = "doctor.cleanup_states.note"
	// KeyDoctorCleanupStatesRemedy は食い違った値1つずつの直し方に出る。
	KeyDoctorCleanupStatesRemedy Key = "doctor.cleanup_states.remedy"
)

// doctor の集計の行（検査結果の末尾に出る1行）。
const (
	// KeyDoctorSummaryAllOK はすべて通ったときの集計に出る。
	KeyDoctorSummaryAllOK Key = "doctor.summary.all_ok"
	// KeyDoctorSummaryUnknownOnly は確かめられなかったものだけがあるときの集計に出る。
	KeyDoctorSummaryUnknownOnly Key = "doctor.summary.unknown_only"
	// KeyDoctorSummaryProblems は足りないものがあるときの集計に出る。
	KeyDoctorSummaryProblems Key = "doctor.summary.problems"
)

// doctor の検査「設定ファイル」。
const (
	// KeyDoctorConfigUnreadable はWORKFLOW.md を読めなかったときの説明に出る。
	KeyDoctorConfigUnreadable Key = "doctor.config.unreadable"
	// KeyDoctorConfigRemedyInit は設定ファイルが無かったときの直し方に出る。
	KeyDoctorConfigRemedyInit Key = "doctor.config.remedy_init"
	// KeyDoctorConfigRemedyPermission は権限が足りなくて読めなかったときの直し方に出る。
	KeyDoctorConfigRemedyPermission Key = "doctor.config.remedy_permission"
	// KeyDoctorConfigRemedyLocal は WORKFLOW.local.md が無い先を指す・ディレクトリなどで読めなかったときの直し方に出る（設計 5-1a）。
	KeyDoctorConfigRemedyLocal Key = "doctor.config.remedy_local"
	// KeyDoctorConfigRemedyFrontMatter は読めたが front matter が通らなかったときの直し方に出る。
	KeyDoctorConfigRemedyFrontMatter Key = "doctor.config.remedy_front_matter"
	// KeyDoctorConfigOK は読めたときの説明に出る。
	KeyDoctorConfigOK Key = "doctor.config.ok"
)

// doctor の「ファイルシステムが壊れている」ときの案内（issue #11）。
//
// **EIO と EROFS を掴んだときだけ出す。**設定を作り直させる案内をしてはならない。
// 直る見込みのない作業を利用者にさせることになる。
const (
	// KeyDoctorFilesystemFault はファイルシステムの異常を掴んだときの理由に出る。
	KeyDoctorFilesystemFault Key = "doctor.filesystem.fault"
	// KeyDoctorFilesystemRemedyMount はマウントの状態を確かめる直し方に出る。
	KeyDoctorFilesystemRemedyMount Key = "doctor.filesystem.remedy_mount"
	// KeyDoctorFilesystemRemedyDmesg はカーネルログを確かめる直し方に出る。
	KeyDoctorFilesystemRemedyDmesg Key = "doctor.filesystem.remedy_dmesg"
	// KeyDoctorFilesystemRemedyDisk は Windows 側の空き容量を確かめる直し方に出る。
	KeyDoctorFilesystemRemedyDisk Key = "doctor.filesystem.remedy_disk"
	// KeyDoctorFilesystemRemedyRestart は WSL を止めて再起動する直し方に出る。
	KeyDoctorFilesystemRemedyRestart Key = "doctor.filesystem.remedy_restart"
	// KeyDoctorWriteRemedyPermission は書けなかった場所の所有者と権限を確かめる直し方に出る。
	KeyDoctorWriteRemedyPermission Key = "doctor.write.remedy_permission"
	// KeyDoctorDefaultUsed は設定を読めないまま既定値で確かめたときの理由に出る。
	KeyDoctorDefaultUsed Key = "doctor.default_used"
)

// doctor の検査「Claude の設定」（Claude Code の設定ディレクトリに書けるか）。
const (
	// KeyDoctorClaudeHomeOK は書けたときの説明に出る。
	KeyDoctorClaudeHomeOK Key = "doctor.claude_home.ok"
	// KeyDoctorClaudeHomeFailed は書けなかったときの説明に出る。
	KeyDoctorClaudeHomeFailed Key = "doctor.claude_home.failed"
	// KeyDoctorClaudeHomeReason は、なぜここが書けないと困るのかの説明に出る。
	KeyDoctorClaudeHomeReason Key = "doctor.claude_home.reason"
)

// doctor の検査「worktree の場所」（workspace.root に書けるか）。
const (
	// KeyDoctorWorkspaceRootOK は書けたときの説明に出る。
	KeyDoctorWorkspaceRootOK Key = "doctor.workspace_root.ok"
	// KeyDoctorWorkspaceRootFailed は書けなかったときの説明に出る。
	KeyDoctorWorkspaceRootFailed Key = "doctor.workspace_root.failed"
	// KeyDoctorWorkspaceRootConfigUnreadable は設定を読めず置き場所が決まらないときの説明に出る。
	KeyDoctorWorkspaceRootConfigUnreadable Key = "doctor.workspace_root.config_unreadable"
	// KeyDoctorWorkspaceRootReason は、なぜここが書けないと困るのかの説明に出る。
	KeyDoctorWorkspaceRootReason Key = "doctor.workspace_root.reason"
	// KeyDoctorWorkspaceRootBrokenStop は、身元を確かめられない worktree があり、
	// その設定では起動が止まることの説明に出る（3-49）。
	KeyDoctorWorkspaceRootBrokenStop Key = "doctor.workspace_root.broken_stop"
	// KeyDoctorWorkspaceRootBrokenSkip は、身元を確かめられない worktree があるが、
	// その設定では飛ばして起動することの説明に出る（3-49）。
	KeyDoctorWorkspaceRootBrokenSkip Key = "doctor.workspace_root.broken_skip"
	// KeyDoctorWorkspaceRootBrokenScanFailed は置き場所を走査できなかったときの説明に出る。
	KeyDoctorWorkspaceRootBrokenScanFailed Key = "doctor.workspace_root.broken_scan_failed"
)

// internal/fsprobe（その場所に本当に書けるかを実際に書いて確かめる）。
const (
	// KeyFsprobeDirEmpty は確かめる場所が空文字だったときのエラーに出る。
	KeyFsprobeDirEmpty Key = "fsprobe.dir_empty"
	// KeyFsprobeDirNotAbsolute は確かめる場所が絶対パスでなかったときのエラーに出る。
	KeyFsprobeDirNotAbsolute Key = "fsprobe.dir_not_absolute"
	// KeyFsprobeMkdirFailed は場所そのものを用意できなかったときのエラーに出る。
	KeyFsprobeMkdirFailed Key = "fsprobe.mkdir_failed"
	// KeyFsprobeWriteFailed は使い捨てのディレクトリを作れなかったときのエラーに出る。
	KeyFsprobeWriteFailed Key = "fsprobe.write_failed"
	// KeyFsprobeCleanupFailed は使い捨てのディレクトリを消せなかったときのエラーに出る。
	KeyFsprobeCleanupFailed Key = "fsprobe.cleanup_failed"
	// KeyFsprobeHomeDirFailed はホームディレクトリを特定できなかったときのエラーに出る。
	KeyFsprobeHomeDirFailed Key = "fsprobe.home_dir_failed"
	// KeyFsprobeClaudeHomeFailed は Claude Code の設定ディレクトリに書けなかったときのエラーに出る。
	KeyFsprobeClaudeHomeFailed Key = "fsprobe.claude_home_failed"

	// 複数の機械で担当を持ち回るときに issue へ書く文言である（設計 3-77a / 3-77b / 3-77c）。

	// KeyHandoffBidCandidacy は入札のコメントの1行目に出る（入札した continuo の表示名を差し込む。issue #369）。
	KeyHandoffBidCandidacy Key = "handoff.bid.candidacy"
	// KeyHandoffBidDeadline は入札のコメントの2行目に出る（締め切りまでの分数を差し込む）。
	//
	// **2分以上のときだけ使う。**1分のときは KeyHandoffBidDeadlineOne を使う。
	KeyHandoffBidDeadline Key = "handoff.bid.deadline"
	// KeyHandoffBidDeadlineOne は、締め切りまでが1分のときに入札のコメントの2行目に出る。
	//
	// **英語の複数形のために分ける。**KeyHandoffBidDeadline に 1 を差し込むと
	// "in about 1 minutes" と出る。**英語は DefaultLang なので、既定でこれが出る。**
	KeyHandoffBidDeadlineOne Key = "handoff.bid.deadline_one"
	// KeyHandoffBidNoDeadline は、締め切りを待たない設定のときに入札のコメントの2行目に出る。
	KeyHandoffBidNoDeadline Key = "handoff.bid.no_deadline"
	// KeyHandoffHoldAssigned は hold のコメントの1行目に出る（担当になった continuo の表示名を差し込む。issue #369）。
	// **入札を経ない hold にも出るので、入札の説明は含めない**（入札に勝ったときは KeyHandoffHoldBidWon を続ける）。
	KeyHandoffHoldAssigned Key = "handoff.hold.assigned"
	// KeyHandoffHoldBidWon は、入札に勝ったときだけ hold の1行目に続けて出す、なぜその continuo なのかの文である
	// （issue #369 実装レビュー3周目）。
	KeyHandoffHoldBidWon Key = "handoff.hold.bid_won"
	// KeyHandoffHoldStarting は hold のコメントの2行目に出る（branch の名前を差し込む）。
	KeyHandoffHoldStarting Key = "handoff.hold.starting"
	// KeyHandoffHoldStartingNoBranch は、branch の名前を組み立てられなかったときに
	// hold のコメントの2行目に出る。
	KeyHandoffHoldStartingNoBranch Key = "handoff.hold.starting_no_branch"
	// KeyHandoffHoldDirectChatReturned は、direct chat から作業中の Status へ戻したときの hold の
	// 人間向けの1行目に出る（設計 3-83h。自分の表示名を差し込む。issue #369）。
	// **印と JSON は入札の hold と同じにする。**人間向けの文だけが違う。
	KeyHandoffHoldDirectChatReturned Key = "handoff.hold.direct_chat_returned"
	// KeyHandoffReleasedReassign は released のコメントの1行目に出る。
	KeyHandoffReleasedReassign Key = "handoff.released.reassign"
	// KeyHandoffReleasedDoNotPush は released のコメントの2行目に出る（担当を外された continuo の ULID（`from`）を差し込む。issue #369）。
	KeyHandoffReleasedDoNotPush Key = "handoff.released.do_not_push"
	// KeyHandoffReleasedWeeklyWaitLimit は、1週間の枠を待つ上限を超えて自分で手放したときの
	// released のコメントの2行目に出る（手放した continuo の表示名を差し込む。issue #197 / #369）。
	//
	// **こちらは `after_run` が成功したときに出す。**文面は「`after_run` が `git push` を含むなら」と
	// 条件を付ける（continuo は `after_run` の中身を知らない）。
	KeyHandoffReleasedWeeklyWaitLimit Key = "handoff.released.weekly_wait_limit"
	// KeyHandoffReleasedWeeklyWaitLimitNoPush は、同じ理由で手放したが
	// `workspace_hooks.after_run` が走らなかったときの2行目に出る（手放した continuo の表示名を差し込む）。
	//
	// **remote に続きが入っていない可能性がある。**次に拾う機械へそれを伝える。
	KeyHandoffReleasedWeeklyWaitLimitNoPush Key = "handoff.released.weekly_wait_limit_no_push"
	// KeyHandoffReleasedWeeklyWaitLimitNotStarted は、担当が自分の issue に着手する前に、1週間の枠を待つ
	// 上限を超えていて使用率100%なので、Claude Code も `after_run` も走らせずに手放したときの2行目に出る
	// （手放した continuo の表示名を差し込む。issue #262 / #369）。
	KeyHandoffReleasedWeeklyWaitLimitNotStarted Key = "handoff.released.weekly_wait_limit_not_started"
	// KeyHandoffReleasedHoldWithdrawn は着手する前に担当continuo が別の continuo へ移ったので hold を取り下げた released の本文である（issue #369）。
	KeyHandoffReleasedHoldWithdrawn Key = "handoff.released.hold_withdrawn"
	// KeyHandoffReleasedHandedOverHead は、担当continuo の欄が別の continuo に移ったので手を離したときの
	// released の1行目に出る（手を離した continuo の表示名を差し込む。issue #369）。
	KeyHandoffReleasedHandedOverHead Key = "handoff.released.handed_over_head"
	// KeyHandoffReleasedHandedOverEmptyHead は欄が空のまま別の continuo が担当を取ったので手を離した released の1行目である（issue #369）。
	KeyHandoffReleasedHandedOverEmptyHead Key = "handoff.released.handed_over_empty_head"
	// KeyHandoffReleasedHandedOverNotContinuoHead は、担当continuo の値が continuo の選択肢でなくなったので手を離した
	// released の1行目である（手を離した continuo の表示名を差し込む。issue #369 実装レビュー3周目）。
	KeyHandoffReleasedHandedOverNotContinuoHead Key = "handoff.released.handed_over_not_continuo_head"
	// KeyHandoffReleasedHandedOverDirectChat は、direct chat のあいだに担当が移ったときの2行目に出る（branch を差し込む）。
	// **push したかは確かめていない**（人間が操作中だった）。
	KeyHandoffReleasedHandedOverDirectChat Key = "handoff.released.handed_over_direct_chat"
	// KeyHandoffReleasedHandedOverRemoved は、push 済みで手元に変更が無く、worktree を片付けたときの2行目に出る
	// （branch と先端の短い hash を差し込む）。
	KeyHandoffReleasedHandedOverRemoved Key = "handoff.released.handed_over_removed"
	// KeyHandoffReleasedHandedOverKeptPushed は、push 済みだが worktree を残したときの2行目に出る
	// （branch・先端の短い hash・残した理由を差し込む）。
	KeyHandoffReleasedHandedOverKeptPushed Key = "handoff.released.handed_over_kept_pushed"
	// KeyHandoffReleasedHandedOverKept は、push していない変更が残っていて worktree を残したときの2行目に出る
	// （branch・先端の短い hash・残した理由・issue の URL を差し込む）。
	// **前の担当のディレクトリで `continuo abandon` を叩く案内を必ず出す。**
	KeyHandoffReleasedHandedOverKept Key = "handoff.released.handed_over_kept"
	// KeyHandoffReleasedHandedOverNoWorktree は、worktree のパスが分からない run から手を離したときの2行目に出る
	// （branch を差し込む。worktree には触らず、push したかも確かめていない。issue #369 実装レビュー4周目）。
	KeyHandoffReleasedHandedOverNoWorktree Key = "handoff.released.handed_over_no_worktree"
	// KeyHandoffLostReason は、走っている最中に担当が移っていた run を止めるときの理由に出る。
	KeyHandoffLostReason Key = "handoff.lost.reason"
	// KeyFsprobeWorkspaceRootFailed は worktree の置き場所に書けなかったときのエラーに出る。
	KeyFsprobeWorkspaceRootFailed Key = "fsprobe.workspace_root_failed"
)

// doctor の検査「herdr」。
const (
	// KeyDoctorHerdrConfigUnreadable は上流の設定ファイルが落ちたときの説明に出る。
	KeyDoctorHerdrConfigUnreadable Key = "doctor.herdr.config_unreadable"
	// KeyDoctorHerdrSocketUnresolved はsocket のパスを決められなかったときの説明に出る。
	KeyDoctorHerdrSocketUnresolved Key = "doctor.herdr.socket_unresolved"
	// KeyDoctorHerdrRemedySocketAbs は同じときの直し方に出る。
	KeyDoctorHerdrRemedySocketAbs Key = "doctor.herdr.remedy_socket_abs"
	// KeyDoctorHerdrTimeout は期限内に ping が返らなかったときの説明に出る。
	KeyDoctorHerdrTimeout Key = "doctor.herdr.timeout"
	// KeyDoctorHerdrRemedyTimeout は同じときの直し方に出る。
	KeyDoctorHerdrRemedyTimeout Key = "doctor.herdr.remedy_timeout"
	// KeyDoctorHerdrRemedyNotListening はsocket へ届かなかったときの直し方に出る。
	KeyDoctorHerdrRemedyNotListening Key = "doctor.herdr.remedy_not_listening"
	// KeyDoctorHerdrRemedyProtocol はprotocol が食い違ったときの直し方に出る。
	KeyDoctorHerdrRemedyProtocol Key = "doctor.herdr.remedy_protocol"
	// KeyDoctorHerdrOK は一致したときの説明に出る。
	KeyDoctorHerdrOK Key = "doctor.herdr.ok"
)

// doctor の検査「gh の認証」。
const (
	// KeyDoctorGHAuthConfigUnreadable は上流の設定ファイルが落ちたときの説明に出る。
	KeyDoctorGHAuthConfigUnreadable Key = "doctor.gh_auth.config_unreadable"
	// KeyDoctorGHAuthRemedyFixConfig は同じときの直し方に出る。
	KeyDoctorGHAuthRemedyFixConfig Key = "doctor.gh_auth.remedy_fix_config"
	// KeyDoctorGHAuthRemedyInstall はgh が無いときの直し方に出る。
	KeyDoctorGHAuthRemedyInstall Key = "doctor.gh_auth.remedy_install"
	// KeyDoctorGHAuthTimeout は期限内に gh が返らなかったときの説明に出る。
	KeyDoctorGHAuthTimeout Key = "doctor.gh_auth.timeout"
	// KeyDoctorGHAuthRemedyTimeout は同じときの直し方に出る。
	KeyDoctorGHAuthRemedyTimeout Key = "doctor.gh_auth.remedy_timeout"
	// KeyDoctorGHAuthRemedyLogin はscope が足りないときの直し方に出る。
	KeyDoctorGHAuthRemedyLogin Key = "doctor.gh_auth.remedy_login"
	// KeyDoctorGHAuthOK は通ったときの説明に出る。
	KeyDoctorGHAuthOK Key = "doctor.gh_auth.ok"
)

// doctor の検査「カンバン」。
const (
	// KeyDoctorBoardConfigUnreadable は上流の設定ファイルが落ちたときの説明に出る。
	KeyDoctorBoardConfigUnreadable Key = "doctor.board.config_unreadable"
	// KeyDoctorBoardGHMissing は上流の gh の認証が足りなかったときの説明に出る。
	KeyDoctorBoardGHMissing Key = "doctor.board.gh_missing"
	// KeyDoctorBoardGHUnknown は上流の gh の認証を確かめられなかったときの説明に出る。
	KeyDoctorBoardGHUnknown Key = "doctor.board.gh_unknown"
	// KeyDoctorBoardTokenUnresolved はトークンを取れなかったときの説明に出る。
	KeyDoctorBoardTokenUnresolved Key = "doctor.board.token_unresolved"
	// KeyDoctorBoardRemedyTokenSource は同じときの直し方に出る。
	KeyDoctorBoardRemedyTokenSource Key = "doctor.board.remedy_token_source"
	// KeyDoctorBoardAdapterFailed はアダプタを作れなかったときの説明に出る。
	KeyDoctorBoardAdapterFailed Key = "doctor.board.adapter_failed"
	// KeyDoctorBoardRemedyTracker は同じときの直し方に出る。
	KeyDoctorBoardRemedyTracker Key = "doctor.board.remedy_tracker"
	// KeyDoctorBoardWhatBootstrap は何をしようとして落ちたかの語（Bootstrap）に出る。
	KeyDoctorBoardWhatBootstrap Key = "doctor.board.what_bootstrap"
	// KeyDoctorBoardWhatFetchIssues は何をしようとして落ちたかの語（候補の取得）に出る。
	KeyDoctorBoardWhatFetchIssues Key = "doctor.board.what_fetch_issues"
	// KeyDoctorBoardWhatSchema は何をしようとして落ちたかの語（接続先のスキーマの照会。設計 3-86）に出る。
	KeyDoctorBoardWhatSchema Key = "doctor.board.what_schema"
	// KeyDoctorBoardSchemaUnsupported は接続先が continuo の問い合わせに要る要素を持っていないときに出る（設計 3-86）。
	KeyDoctorBoardSchemaUnsupported Key = "doctor.board.schema_unsupported"
	// KeyDoctorBoardRemedySchemaGHES は接続先（GitHub Enterprise Server）に要る要素が無いときの直し方である。
	KeyDoctorBoardRemedySchemaGHES Key = "doctor.board.remedy_schema_ghes"
	// KeyDoctorBoardRemedySchemaTenancy は接続先（<名前>.ghe.com）に要る要素が無いときの直し方である。版には触れない。
	KeyDoctorBoardRemedySchemaTenancy Key = "doctor.board.remedy_schema_tenancy"
	// KeyDoctorBoardOK は読めたときの説明に出る。
	KeyDoctorBoardOK Key = "doctor.board.ok"
	// KeyDoctorBoardEndpointNote は接続先を差し替えているときに添える1行に出る。
	KeyDoctorBoardEndpointNote Key = "doctor.board.endpoint_note"
	// KeyDoctorBoardTimeout は期限内に返らなかったときの説明に出る。
	KeyDoctorBoardTimeout Key = "doctor.board.timeout"
	// KeyDoctorBoardRemedyRetryConnection は同じときの直し方に出る。
	KeyDoctorBoardRemedyRetryConnection Key = "doctor.board.remedy_retry_connection"
	// KeyDoctorBoardRateLimited はレートリミットに当たったときの説明に出る。
	KeyDoctorBoardRateLimited Key = "doctor.board.rate_limited"
	// KeyDoctorBoardRemedyWait は同じときの直し方に出る。
	KeyDoctorBoardRemedyWait Key = "doctor.board.remedy_wait"
	// KeyDoctorBoardRemedyProvider は落ち方が分からないときの直し方に出る。
	KeyDoctorBoardRemedyProvider Key = "doctor.board.remedy_provider"
	// KeyDoctorBoardRemedyStatusOptions は選択肢名が食い違ったときの直し方に出る。
	KeyDoctorBoardRemedyStatusOptions Key = "doctor.board.remedy_status_options"
	// KeyDoctorBoardRemedyTokenInvalid はトークンが失効していたときの直し方に出る。
	KeyDoctorBoardRemedyTokenInvalid Key = "doctor.board.remedy_token_invalid"
	// KeyDoctorBoardFailed はそのほかの理由で落ちたときの説明に出る。
	KeyDoctorBoardFailed Key = "doctor.board.failed"
)

// doctor の検査「Status の名前」。
const (
	// KeyDoctorStatusNamesConfigUnreadable は上流の設定ファイルが落ちたときの説明に出る。
	KeyDoctorStatusNamesConfigUnreadable Key = "doctor.status_names.config_unreadable"
	// KeyDoctorStatusNamesBoardUnreadable は上流のカンバンが落ちたときの説明に出る。
	KeyDoctorStatusNamesBoardUnreadable Key = "doctor.status_names.board_unreadable"
	// KeyDoctorStatusNamesOK は紛らわしい組が無かったときの説明に出る。
	KeyDoctorStatusNamesOK Key = "doctor.status_names.ok"
	// KeyDoctorStatusNamesConfusing は紛らわしい組があったときの説明に出る。
	KeyDoctorStatusNamesConfusing Key = "doctor.status_names.confusing"
	// KeyDoctorStatusNamesNote は紛らわしい組1件ずつの内訳に出る。
	KeyDoctorStatusNamesNote Key = "doctor.status_names.note"
	// KeyDoctorStatusNamesReasonSame は区切りと大文字小文字を落とすと同じになる組の理由に出る。
	KeyDoctorStatusNamesReasonSame Key = "doctor.status_names.reason_same"
	// KeyDoctorStatusNamesReasonContains は一方が他方を語の並びとして含む組の理由に出る。
	KeyDoctorStatusNamesReasonContains Key = "doctor.status_names.reason_contains"
	// KeyDoctorStatusNamesRemedyPickOne はどちらを使うか決めさせる直し方に出る。
	KeyDoctorStatusNamesRemedyPickOne Key = "doctor.status_names.remedy_pick_one"
	// KeyDoctorStatusNamesRemedyActiveStates は active_states に足したときの副作用の案内に出る。
	KeyDoctorStatusNamesRemedyActiveStates Key = "doctor.status_names.remedy_active_states"
	// KeyDoctorStatusNamesRemedyOverlap は片付ける Status・終わった Status との取り違えの案内に出る。
	KeyDoctorStatusNamesRemedyOverlap Key = "doctor.status_names.remedy_overlap"
)

// doctor の検査「clone」。
const (
	// KeyDoctorCloneBinNotFound は ghq / git が PATH に無いときの説明に出る。
	KeyDoctorCloneBinNotFound Key = "doctor.clone.bin_not_found"
	// KeyDoctorCloneRemedyInstallBin は同じときの直し方に出る。
	KeyDoctorCloneRemedyInstallBin Key = "doctor.clone.remedy_install_bin"
	// KeyDoctorCloneBoardUnreadable は上流のカンバンが落ちたときの説明に出る。
	KeyDoctorCloneBoardUnreadable Key = "doctor.clone.board_unreadable"
	// KeyDoctorCloneNoTargets はカンバンが空のときの説明に出る。
	KeyDoctorCloneNoTargets Key = "doctor.clone.no_targets"
	// KeyDoctorCloneNoteGhqFailed はghq を起動できなかったリポジトリの内訳に出る。
	KeyDoctorCloneNoteGhqFailed Key = "doctor.clone.note_ghq_failed"
	// KeyDoctorCloneNoteMissing はclone が無いリポジトリの内訳に出る。
	KeyDoctorCloneNoteMissing Key = "doctor.clone.note_missing"
	// KeyDoctorCloneRemedyGhqGet は同じときの直し方に出る。
	KeyDoctorCloneRemedyGhqGet Key = "doctor.clone.remedy_ghq_get"
	// KeyDoctorCloneNoteFound はclone が見つかったリポジトリの内訳に出る。
	KeyDoctorCloneNoteFound Key = "doctor.clone.note_found"
	// KeyDoctorCloneDetailOK はすべて揃っているときの説明に出る。
	KeyDoctorCloneDetailOK Key = "doctor.clone.detail_ok"
	// KeyDoctorCloneDetailMissing は足りないものがあるときの説明に出る。
	KeyDoctorCloneDetailMissing Key = "doctor.clone.detail_missing"
	// KeyDoctorCloneDetailUnknown は確かめられなかったものがあるときの説明に出る。
	KeyDoctorCloneDetailUnknown Key = "doctor.clone.detail_unknown"
)

// doctor の内訳の件数に添える語。
const (
	// KeyDoctorCountUnknownSuffix は足りないものと確かめられなかったものが混ざったときに添える語に出る。
	KeyDoctorCountUnknownSuffix Key = "doctor.count.unknown_suffix"
)

// doctor の検査「信頼登録」。
const (
	// KeyDoctorTrustBoardUnreadable は上流のカンバンが落ちたときの説明に出る。
	KeyDoctorTrustBoardUnreadable Key = "doctor.trust.board_unreadable"
	// KeyDoctorTrustNoTargets はカンバンが空のときの説明に出る。
	KeyDoctorTrustNoTargets Key = "doctor.trust.no_targets"
	// KeyDoctorTrustHomeUnresolved はホームディレクトリを決められなかったときの説明に出る。
	KeyDoctorTrustHomeUnresolved Key = "doctor.trust.home_unresolved"
	// KeyDoctorTrustNoteNoClone はclone が無いリポジトリの内訳に出る。
	KeyDoctorTrustNoteNoClone Key = "doctor.trust.note_no_clone"
	// KeyDoctorTrustNoteUndecidable は判定できなかったリポジトリの内訳に出る。
	KeyDoctorTrustNoteUndecidable Key = "doctor.trust.note_undecidable"
	// KeyDoctorTrustNoteReason は判定できたリポジトリの内訳に出る。
	KeyDoctorTrustNoteReason Key = "doctor.trust.note_reason"
	// KeyDoctorTrustRemedyRunTrust は未承認のときの直し方に出る。
	KeyDoctorTrustRemedyRunTrust Key = "doctor.trust.remedy_run_trust"
	// KeyDoctorTrustDetailOK はすべて承認済みのときの説明に出る。
	KeyDoctorTrustDetailOK Key = "doctor.trust.detail_ok"
	// KeyDoctorTrustDetailMissing は未承認があるときの説明に出る。
	KeyDoctorTrustDetailMissing Key = "doctor.trust.detail_missing"
	// KeyDoctorTrustDetailUnknown は確かめられなかったものがあるときの説明に出る。
	KeyDoctorTrustDetailUnknown Key = "doctor.trust.detail_unknown"
)

// doctor の検査「資格情報」。
const (
	// KeyDoctorCredentialsConfigUnreadable は上流の設定ファイルが落ちたときの説明に出る。
	KeyDoctorCredentialsConfigUnreadable Key = "doctor.credentials.config_unreadable"
	// KeyDoctorCredentialsRemedyFixConfig は同じときの直し方に出る。
	KeyDoctorCredentialsRemedyFixConfig Key = "doctor.credentials.remedy_fix_config"
	// KeyDoctorCredentialsNone は枠の判定を行わない設定のときの説明に出る。
	KeyDoctorCredentialsNone Key = "doctor.credentials.none"
	// KeyDoctorCredentialsStatusline は rate_limit.source が statusline のときの説明に出る（usage API を読まない）。
	KeyDoctorCredentialsStatusline Key = "doctor.credentials.statusline"
	// KeyDoctorCredentialsTokenEnvEmpty は読む環境変数名が空のときの説明に出る。
	KeyDoctorCredentialsTokenEnvEmpty Key = "doctor.credentials.token_env_empty"
	// KeyDoctorCredentialsRemedyTokenEnv は同じときの直し方に出る。
	KeyDoctorCredentialsRemedyTokenEnv Key = "doctor.credentials.remedy_token_env"
	// KeyDoctorCredentialsEnvOK は環境変数から取れたときの説明に出る。
	KeyDoctorCredentialsEnvOK Key = "doctor.credentials.env_ok"
	// KeyDoctorCredentialsEnvMissing は環境変数が無いときの説明に出る。
	KeyDoctorCredentialsEnvMissing Key = "doctor.credentials.env_missing"
	// KeyDoctorCredentialsRemedySetEnv は同じときの直し方に出る。
	KeyDoctorCredentialsRemedySetEnv Key = "doctor.credentials.remedy_set_env"
	// KeyDoctorCredentialsHomeUnresolved はホームディレクトリを決められなかったときの説明に出る。
	KeyDoctorCredentialsHomeUnresolved Key = "doctor.credentials.home_unresolved"
	// KeyDoctorCredentialsFileFound は資格情報のファイルがあったときの説明に出る。
	KeyDoctorCredentialsFileFound Key = "doctor.credentials.file_found"
	// KeyDoctorCredentialsFileMissing は資格情報のファイルが無いときの説明に出る。
	KeyDoctorCredentialsFileMissing Key = "doctor.credentials.file_missing"
	// KeyDoctorCredentialsRemedySkipped は同じときの案内に出る。
	KeyDoctorCredentialsRemedySkipped Key = "doctor.credentials.remedy_skipped"
	// KeyDoctorCredentialsKeychainOK はKeychain から読めたときの説明に出る。
	KeyDoctorCredentialsKeychainOK Key = "doctor.credentials.keychain_ok"
	// KeyDoctorCredentialsKeychainFailed はKeychain を読めなかったときの説明に出る。
	KeyDoctorCredentialsKeychainFailed Key = "doctor.credentials.keychain_failed"
	// KeyDoctorCredentialsRemedyKeychain は同じときの直し方に出る。
	KeyDoctorCredentialsRemedyKeychain Key = "doctor.credentials.remedy_keychain"
	// KeyDoctorCredentialsKeychainTimeout はKeychain の読み取りが期限内に終わらなかったときの説明に出る。
	KeyDoctorCredentialsKeychainTimeout Key = "doctor.credentials.keychain_timeout"
	// KeyDoctorCredentialsKeychainNoAccessToken はKeychain は読めたが accessToken が無いときの説明に出る。
	KeyDoctorCredentialsKeychainNoAccessToken Key = "doctor.credentials.keychain_no_access_token"
	// KeyDoctorCredentialsRemedyKeychainTimeout は同じときの直し方に出る。
	KeyDoctorCredentialsRemedyKeychainTimeout Key = "doctor.credentials.remedy_keychain_timeout"
	// KeyDoctorCredentialsRemedyUseKeychain は資格情報のファイルが無い macOS で、
	// Keychain へ切り替える案内に出る。
	KeyDoctorCredentialsRemedyUseKeychain Key = "doctor.credentials.remedy_use_keychain"
)

// CLI の共通の文言（複数のサブコマンドが同じ文面を出す）。
const (
	// KeyCLIErrGetwd は作業ディレクトリを引けなかったときに出る。
	KeyCLIErrGetwd Key = "cli.err_getwd"
	// KeyCLIErrResolveConfigPath はWORKFLOW.md の場所を決められなかったときに出る。
	KeyCLIErrResolveConfigPath Key = "cli.err_resolve_config_path"
	// KeyCLIErrLoadConfig はWORKFLOW.md を読めなかったときに出る。
	KeyCLIErrLoadConfig Key = "cli.err_load_config"
	// KeyCLIErrGeneric は理由をそのまま出すときに出る。
	KeyCLIErrGeneric Key = "cli.err_generic"
)

// `continuo init` の文言。
const (
	// KeyCLIInitFlagForce は--force の説明に出る。
	KeyCLIInitFlagForce Key = "cli.init.flag_force"
	// KeyCLIInitFlagOwner は--owner の説明に出る。
	KeyCLIInitFlagOwner Key = "cli.init.flag_owner"
	// KeyCLIInitFlagProject は--project の説明に出る。
	KeyCLIInitFlagProject Key = "cli.init.flag_project"
	// KeyCLIInitFlagHost は continuo init の --host の説明である（設計 3-86）。
	KeyCLIInitFlagHost Key = "cli.init.flag_host"
	// KeyCLIInitFlagLanguage は continuo init の --language の説明である（issue #373）。
	KeyCLIInitFlagLanguage Key = "cli.init.flag_language"
	// KeyCLIInitErrOwnerInvalid は--owner の値が形として不正なときに出る。
	KeyCLIInitErrOwnerInvalid Key = "cli.init.err_owner_invalid"
	// KeyCLIInitErrHostInvalid は continuo init に渡された接続先ホスト（--host か GH_HOST）が受け付けられない形のときに出る。
	KeyCLIInitErrHostInvalid Key = "cli.init.err_host_invalid"
	// KeyCLIInitErrLanguageInvalid は continuo init の --language に資源の無い言語が渡されたときに出る（issue #373）。
	KeyCLIInitErrLanguageInvalid Key = "cli.init.err_language_invalid"
	// KeyCLIInitErrProjectPositive は--project の値が0以下のときに出る。
	KeyCLIInitErrProjectPositive Key = "cli.init.err_project_positive"
	// KeyCLIInitErrTooManyPositional は位置引数が2つ以上あるときに出る。
	KeyCLIInitErrTooManyPositional Key = "cli.init.err_too_many_positional"
	// KeyCLIInitOverwritten は--force で上書きしたときに出る。
	KeyCLIInitOverwritten Key = "cli.init.overwritten"
	// KeyCLIInitCreated は新しく書き出したときに出る。
	KeyCLIInitCreated Key = "cli.init.created"
	// KeyCLIInitErrAlreadyExists は、`continuo init` が置く3枚とも既にあるときに出る。
	//
	// **--force で何が置き換わるかを名乗る。**WORKFLOW.md だけを名乗ると、--force を付けた利用者は
	// 手を入れた continuo-ci.yaml まで置き換わることを知れない（issue #325 の実装レビュー1周目）。
	KeyCLIInitErrAlreadyExists Key = "cli.init.err_already_exists"
	// KeyCLIInitErrDirNotFound は置き場所のディレクトリが無いときに出る。
	KeyCLIInitErrDirNotFound Key = "cli.init.err_dir_not_found"
	// KeyCLIInitErrNotADirectory は置き場所がディレクトリでないときに出る。
	KeyCLIInitErrNotADirectory Key = "cli.init.err_not_a_directory"
	// KeyCLIInitErrSymlink は置き場所が symlink のときに出る。
	KeyCLIInitErrSymlink Key = "cli.init.err_symlink"
	// KeyCLIInitErrWriteFailed はそのほかの理由で書き出せないときに出る。
	//
	// **1つ目の引数は、書き出せなかったファイルの名前である**（WORKFLOW.md）。
	// **文言に名前を埋め込んではならない。**同じ文言を使う経路が増えたときに、
	// 埋め込むと落ちた当のファイルとは別のファイルを名乗る。
	KeyCLIInitErrWriteFailed Key = "cli.init.err_write_failed"
	// KeyCLIInitWorkflowKept は WORKFLOW.md が既にあって触らなかったときに出る。
	//
	// **--force を勧めてはならない。**あれは本文ごと上書きするので、
	// 利用者が手で書いた指示が1行も残らない（docs/upgrading.md）。
	// **版を上げた利用者は、足りない見本（continuo-ci.yaml・WORKFLOW.local.md.template）を置くためにこの経路を通る。**
	// **1つ目の引数はファイルの名前、2つ目は絶対パスである。**
	KeyCLIInitWorkflowKept Key = "cli.init.workflow_kept"
	// KeyCLIInitCICreated は continuo-ci.yaml を新しく書き出したときに出る。
	//
	// **WORKFLOW.local.md.template にも使う。**下の Overwritten / Kept / WriteFailed も同じである。
	// どれもファイルの名前を引数で受け、「continuo はこのファイルを読まない」は両方に当たる（cli の printInitLocal）。
	//
	// **1つ目の引数はファイルの名前、2つ目は絶対パスである。**
	// WORKFLOW.md の文言と書式を分けてあるのは、**どちらのファイルの話かを
	// 1行だけ読んで分かるようにするためである。**
	KeyCLIInitCICreated Key = "cli.init.ci_created"
	// KeyCLIInitCIOverwritten は --force で continuo-ci.yaml を上書きしたときに出る。
	KeyCLIInitCIOverwritten Key = "cli.init.ci_overwritten"
	// KeyCLIInitCIKept は continuo-ci.yaml が既にあって触らなかったときに出る。
	//
	// **これは失敗ではない。**足りないほうだけを置く経路があるので、標準出力へ出す。
	KeyCLIInitCIKept Key = "cli.init.ci_kept"
	// KeyCLIInitCIAdvice は continuo-ci.yaml を置いたあとの案内に出る。
	//
	// **人間がやることを書く。**continuo は .github/workflows/ へ置かない。
	KeyCLIInitCIAdvice Key = "cli.init.ci_advice"
	// KeyCLIInitCIWriteFailed は continuo-ci.yaml を書けなかったときに出る。
	//
	// **これは continuo init の失敗ではない。**このファイルは設定ではなく、
	// continuo は起動時に1バイトも読まない。**黙って落とさないために標準エラーへ出す。**
	KeyCLIInitCIWriteFailed Key = "cli.init.ci_write_failed"
	// KeyCLIInitLocalAdvice は WORKFLOW.local.md.template を置いたあとの案内に出る。
	//
	// **人間がやることを書く。**continuo はこの名前のままでは読まないので、使うには WORKFLOW.local.md へ写す。
	// **`mv` ではなく `cp -n` を勧める。**`mv` は既にある WORKFLOW.local.md を黙って上書きし、
	// チームで commit している雛形も作業ツリーから消す（issue #325 の実装レビュー1周目）。
	KeyCLIInitLocalAdvice Key = "cli.init.local_advice"
	// KeyCLIInitDetectFilled は雛形の値を埋められたときの1行に出る。
	KeyCLIInitDetectFilled Key = "cli.init.detect_filled"
	// KeyCLIInitDetectUnfilled は雛形の値を埋められなかったときの1行に出る。
	KeyCLIInitDetectUnfilled Key = "cli.init.detect_unfilled"
	// KeyCLIInitDetectCandidate は候補のカンバンを並べる1行に出る。
	KeyCLIInitDetectCandidate Key = "cli.init.detect_candidate"
	// KeyCLIInitDetectAdvice はそのあとに人間がやることの案内に出る。
	KeyCLIInitDetectAdvice Key = "cli.init.detect_advice"
	// KeyCLIInitDetectPlaceholderNote は埋まらなかった値があるときの締めの1行に出る。
	KeyCLIInitDetectPlaceholderNote Key = "cli.init.detect_placeholder_note"
)

// `continuo setup` が6つの役割を説明するときの文言（6つ目の direct chat は飛ばせる）。
//
// **役割の名前より説明が先に出る。**初見の利用者は「どの Status がどの役割か」を
// 知らないので、Status の名前で尋ねても選べない（RUCM「既存のボードのStatusを割り当てる」の「割り当てる6つの役割」の節）。
const (
	// KeySetupRoleDispatchDesc は着手待ちの役割の説明に出る。
	KeySetupRoleDispatchDesc Key = "setup.role.dispatch_desc"
	// KeySetupRoleRunningDesc は作業中の役割の説明に出る。
	KeySetupRoleRunningDesc Key = "setup.role.running_desc"
	// KeySetupRoleReviewDesc はレビュー待ちの役割の説明に出る。
	KeySetupRoleReviewDesc Key = "setup.role.review_desc"
	// KeySetupRoleBlockedDesc は保留の役割の説明に出る。
	KeySetupRoleBlockedDesc Key = "setup.role.blocked_desc"
	// KeySetupRoleDoneDesc は完了の役割の説明に出る。
	KeySetupRoleDoneDesc Key = "setup.role.done_desc"
	// KeySetupRoleDirectChatDesc は direct chat の役割の説明に出る（設計 3-83）。
	KeySetupRoleDirectChatDesc Key = "setup.role.direct_chat_desc"
	// KeySetupSkipOptional は、飛ばせる役割で番号 0 を入力できることを案内する（設計 3-83）。
	KeySetupSkipOptional Key = "setup.prompt.skip_optional"
	// KeySetupSkippedOptional は、飛ばせる役割を飛ばしたときに出る（設計 3-83）。
	KeySetupSkippedOptional Key = "setup.skipped_optional"
	// KeySetupSummarySkipped は、まとめで飛ばした役割の行に出る（設計 3-83）。
	KeySetupSummarySkipped Key = "setup.summary.skipped"
	// KeyDoctorStatusNamesDirectChatMissing は tracker.direct_chat_state の Status が
	// カンバンに無いときに出る（設計 3-83）。
	KeyDoctorStatusNamesDirectChatMissing Key = "doctor.status_names.direct_chat_missing"
	// KeyDoctorStatusNamesRemedyDirectChat はその直し方に出る（設計 3-83）。
	KeyDoctorStatusNamesRemedyDirectChat Key = "doctor.status_names.remedy_direct_chat"
	// KeyDoctorStatusNamesDirectChatConflict は tracker.direct_chat_state が他の役割と重なっているときに出る
	// （設計 3-83k）。**重なった相手のキー名を埋める。**
	KeyDoctorStatusNamesDirectChatConflict Key = "doctor.status_names.direct_chat_conflict"
	// KeyDoctorStatusNamesRemedyDirectChatConflict はその直し方に出る（設計 3-83k）。
	KeyDoctorStatusNamesRemedyDirectChatConflict Key = "doctor.status_names.remedy_direct_chat_conflict"
	// KeyCLISetupKeyNotWritten は、飛ばせるキーが WORKFLOW.md に無くて書けなかったときに出る（設計 3-83）。
	KeyCLISetupKeyNotWritten Key = "cli.setup.key_not_written"
)

// `continuo setup` の対話の文言。
const (
	// KeySetupPromptOptionsHeader は選択肢の一覧の見出しに出る。
	KeySetupPromptOptionsHeader Key = "setup.prompt.options_header"
	// KeySetupPromptOptionLine は選択肢1つを番号付きで並べる行に出る。
	KeySetupPromptOptionLine Key = "setup.prompt.option_line"
	// KeySetupPromptIntroCount はこれから何回尋ねるかの案内に出る。
	KeySetupPromptIntroCount Key = "setup.prompt.intro_count"
	// KeySetupPromptIntroZero は番号 0 の意味の案内に出る。
	KeySetupPromptIntroZero Key = "setup.prompt.intro_zero"
	// KeySetupPromptIntroInterrupt はCtrl+C で中断できることの案内に出る。
	KeySetupPromptIntroInterrupt Key = "setup.prompt.intro_interrupt"
	// KeySetupPromptAsk はいま割り当てる役割の説明に出る。
	KeySetupPromptAsk Key = "setup.prompt.ask"
	// KeySetupPromptInput は番号の入力を待つ行に出る。
	KeySetupPromptInput Key = "setup.prompt.input"
	// KeySetupPromptAssigned は割り当てが決まったときに出る。
	KeySetupPromptAssigned Key = "setup.prompt.assigned"
	// KeySetupErrNotANumber は入力が番号でなかったときに出る。
	KeySetupErrNotANumber Key = "setup.err.not_a_number"
	// KeySetupErrOutOfRange は番号が一覧の範囲外だったときに出る。
	KeySetupErrOutOfRange Key = "setup.err.out_of_range"
	// KeySetupErrLineTooLong は1行が長すぎて読み捨てたときに出る。
	KeySetupErrLineTooLong Key = "setup.err.line_too_long"
	// KeySetupAbortReadFailed は入力を読めずに打ち切るときに出る。
	KeySetupAbortReadFailed Key = "setup.abort.read_failed"
	// KeySetupErrDuplicate は選んだ選択肢が別の役割に割り当て済みのときに出る。
	KeySetupErrDuplicate Key = "setup.err.duplicate"
	// KeySetupSummaryHeader は5つの割り当ての一覧の見出しに出る。
	KeySetupSummaryHeader Key = "setup.summary.header"
	// KeySetupSummaryLine は割り当て1件を並べる行に出る。
	KeySetupSummaryLine Key = "setup.summary.line"
	// KeySetupAbortTooFew は選択肢が5個に満たないときに出る。
	KeySetupAbortTooFew Key = "setup.abort.too_few"
	// KeySetupAbortNoOption は番号 0 が入力されたときに出る。
	KeySetupAbortNoOption Key = "setup.abort.no_option"
	// KeySetupAbortRemedyUI は選択肢を GitHub の画面から足す手順に出る。
	KeySetupAbortRemedyUI Key = "setup.abort.remedy_ui"
	// KeySetupAbortRemedyNoAPI はAPI で選択肢を足してはならない理由に出る。
	KeySetupAbortRemedyNoAPI Key = "setup.abort.remedy_no_api"
	// KeySetupAbortInterrupted はCtrl+C で中断したときに出る。
	KeySetupAbortInterrupted Key = "setup.abort.interrupted"
	// KeySetupAbortInputClosed は入力が終わってしまったときに出る。
	KeySetupAbortInputClosed Key = "setup.abort.input_closed"
)

// `continuo setup` の CLI の文言（対話の中身は setup.* にある）。
const (
	// KeyCLISetupFlagOwner は--owner の説明に出る。
	KeyCLISetupFlagOwner Key = "cli.setup.flag_owner"
	// KeyCLISetupFlagProject は--project の説明に出る。
	KeyCLISetupFlagProject Key = "cli.setup.flag_project"
	// KeyCLISetupFlagStatusField は--status-field の説明に出る。
	KeyCLISetupFlagStatusField Key = "cli.setup.flag_status_field"
	// KeyCLISetupErrOwnerInvalid は--owner の値が形として不正なときに出る。
	KeyCLISetupErrOwnerInvalid Key = "cli.setup.err_owner_invalid"
	// KeyCLISetupErrProjectPositive は--project の値が0以下のときに出る。
	KeyCLISetupErrProjectPositive Key = "cli.setup.err_project_positive"
	// KeyCLISetupErrStatusFieldEmpty は--status-field が空のときに出る。
	KeyCLISetupErrStatusFieldEmpty Key = "cli.setup.err_status_field_empty"
	// KeyCLISetupErrTooManyPositional は位置引数が2つ以上あるときに出る。
	KeyCLISetupErrTooManyPositional Key = "cli.setup.err_too_many_positional"
	// KeyCLISetupErrNotFound は書き換える WORKFLOW.md が無いときに出る。
	KeyCLISetupErrNotFound Key = "cli.setup.err_not_found"
	// KeyCLISetupErrNotFoundRemedy は同じときの直し方に出る。
	KeyCLISetupErrNotFoundRemedy Key = "cli.setup.err_not_found_remedy"
	// KeyCLISetupErrKeysNotFound は書き換える対象のキーが WORKFLOW.md に無いときに出る。
	KeyCLISetupErrKeysNotFound Key = "cli.setup.err_keys_not_found"
	// KeyCLISetupErrHostInvalid は continuo setup が WORKFLOW.md の host を読めなかったときに出る（設計 3-86）。
	KeyCLISetupErrHostInvalid Key = "cli.setup.err_host_invalid"
	// KeyCLISetupErrKeysNotRewritable はキーの値が下の行にぶら下がっていて書き換えられないときに出る。
	KeyCLISetupErrKeysNotRewritable Key = "cli.setup.err_keys_not_rewritable"
	// KeyCLISetupErrKeysNotRewritableRemedy は同じときの直し方に出る。
	KeyCLISetupErrKeysNotRewritableRemedy Key = "cli.setup.err_keys_not_rewritable_remedy"
	// KeyCLISetupErrWouldBreakConfig は書き換えると WORKFLOW.md を読めなくなるときに出る。
	KeyCLISetupErrWouldBreakConfig Key = "cli.setup.err_would_break_config"
	// KeyCLISetupBoardUsing はどのカンバンの Status の選択肢を読むかを出す。
	KeyCLISetupBoardUsing Key = "cli.setup.board_using"
	// KeyCLISetupWarnConfigLoad は、言語を決めるために読んだ設定を読めなかったときに出る。
	// **対話は止めない。**続けることと、何語で出すことになったかを添える。
	KeyCLISetupWarnConfigLoad Key = "cli.setup.warn_config_load"
	// KeyCLISetupErrDirNotFound は置き場所のディレクトリが無いときに出る。
	KeyCLISetupErrDirNotFound Key = "cli.setup.err_dir_not_found"
	// KeyCLISetupErrNotADirectory は置き場所がディレクトリでないときに出る。
	KeyCLISetupErrNotADirectory Key = "cli.setup.err_not_a_directory"
	// KeyCLISetupErrSymlink は置き場所が symlink のときに出る。
	KeyCLISetupErrSymlink Key = "cli.setup.err_symlink"
	// KeyCLISetupErrWriteFailed はそのほかの理由で書き出せないときに出る。
	KeyCLISetupErrWriteFailed Key = "cli.setup.err_write_failed"
	// KeyCLISetupUpdated はStatus の割り当てを書き換えたときに出る。
	KeyCLISetupUpdated Key = "cli.setup.updated"
	// KeyCLISetupUpdatedKeysNote は書き換えたのがどのキーだけかの説明に出る。
	KeyCLISetupUpdatedKeysNote Key = "cli.setup.updated_keys_note"
	// KeyCLISetupUpdatedKey は書き換えたキーを1つずつ並べる行に出る。
	KeyCLISetupUpdatedKey Key = "cli.setup.updated_key"
	// KeyCLISetupBoardErrOwner はowner を引けなかったときに出る。
	KeyCLISetupBoardErrOwner Key = "cli.setup.board_err_owner"
	// KeyCLISetupBoardRemedyOwner は同じときの直し方に出る。
	KeyCLISetupBoardRemedyOwner Key = "cli.setup.board_remedy_owner"
	// KeyCLISetupBoardErrProject はカンバンの番号が決まらなかったときに出る。
	KeyCLISetupBoardErrProject Key = "cli.setup.board_err_project"
	// KeyCLISetupBoardRemedyProject は同じときの直し方に出る。
	KeyCLISetupBoardRemedyProject Key = "cli.setup.board_remedy_project"
	// KeyCLISetupBoardCandidate は候補のカンバンを並べる1行に出る。
	KeyCLISetupBoardCandidate Key = "cli.setup.board_candidate"
	// KeyCLISetupBoardErr はカンバンの Status フィールドを読めなかった理由に出る。
	KeyCLISetupBoardErr Key = "cli.setup.board_err"
	// KeyCLISetupBoardRemedyScope はgh の scope に project が無いときの直し方に出る。
	KeyCLISetupBoardRemedyScope Key = "cli.setup.board_remedy_scope"
	// KeyCLISetupBoardRemedyStatusField はStatus フィールドが見つからないときの直し方に出る。
	KeyCLISetupBoardRemedyStatusField Key = "cli.setup.board_remedy_status_field"
	// KeyCLISetupBoardRemedyRateLimited はレートリミットに当たったときの直し方に出る。
	KeyCLISetupBoardRemedyRateLimited Key = "cli.setup.board_remedy_rate_limited"
	// KeyCLISetupBoardRemedyGeneric は上のどれにも当てはまらないときの直し方に出る。
	KeyCLISetupBoardRemedyGeneric Key = "cli.setup.board_remedy_generic"
)

// `continuo trust` の文言。
const (
	// KeyCLITrustFlagDryRun は--dry-run の説明に出る。
	KeyCLITrustFlagDryRun Key = "cli.trust.flag_dry_run"
	// KeyCLITrustErrTooManyPositional は位置引数が2つ以上あるときに出る。
	KeyCLITrustErrTooManyPositional Key = "cli.trust.err_too_many_positional"
	// KeyCLITrustFetchingClone は clone を取りに行く直前に出る。
	KeyCLITrustFetchingClone Key = "cli.trust.fetching_clone"
	// KeyCLITrustFetchedClone は clone を取り終えた直後に出る。
	KeyCLITrustFetchedClone Key = "cli.trust.fetched_clone"
	// KeyCLITrustErrHomeDir はホームディレクトリを引けなかったときに出る。
	KeyCLITrustErrHomeDir Key = "cli.trust.err_home_dir"
	// KeyCLITrustErrPlan は登録の対象を調べられなかったときに出る。
	KeyCLITrustErrPlan Key = "cli.trust.err_plan"
	// KeyCLITrustErrWriteRequirements は要求内容を出せなかったときに出る。
	KeyCLITrustErrWriteRequirements Key = "cli.trust.err_write_requirements"
	// KeyCLITrustDryRunNote は--dry-run の締めの1行に出る。
	KeyCLITrustDryRunNote Key = "cli.trust.dry_run_note"
	// KeyCLITrustWarnConcurrent は書き込む前の警告の1行目に出る。
	KeyCLITrustWarnConcurrent Key = "cli.trust.warn_concurrent"
	// KeyCLITrustWarnCloseClaude は書き込む前の警告の2行目に出る。
	KeyCLITrustWarnCloseClaude Key = "cli.trust.warn_close_claude"
	// KeyCLITrustErrApply は登録に失敗したときに出る。
	KeyCLITrustErrApply Key = "cli.trust.err_apply"
	// KeyCLITrustErrWriteResult は結果を出せなかったときに出る。
	KeyCLITrustErrWriteResult Key = "cli.trust.err_write_result"
)

// `continuo doctor` の文言（検査の中身は doctor.* にある）。
const (
	// KeyCLIDoctorErrTooManyPositional は位置引数が2つ以上あるときに出る。
	KeyCLIDoctorErrTooManyPositional Key = "cli.doctor.err_too_many_positional"
	// KeyCLIDoctorWarnPathUnresolved はWORKFLOW.md の場所を決められなかったときに出る。
	KeyCLIDoctorWarnPathUnresolved Key = "cli.doctor.warn_path_unresolved"
	// KeyCLIDoctorErrWriteReport は検査結果を出せなかったときに出る。
	KeyCLIDoctorErrWriteReport Key = "cli.doctor.err_write_report"
	// KeyCLIDoctorFlagMissingKeysPatch は `--missing-keys-patch` の説明に出る。
	KeyCLIDoctorFlagMissingKeysPatch Key = "cli.doctor.flag_missing_keys_patch"
	// KeyCLIDoctorErrMissingKeysPatch は足す差分を組み立てられなかったときに出る。
	KeyCLIDoctorErrMissingKeysPatch Key = "cli.doctor.err_missing_keys_patch"
)

// `continuo allow-keychain-access` の文言（macOS の Keychain へのアクセスを1回許可させる）。
//
// **失敗の案内は「何が起きたか・確かめ方・よくある原因・対処」の4行で書く**（設計 3-34b）。
const (
	// KeyCLIAllowKeychainAccessErrTooManyPositional は位置引数が1つ以上あるときに出る。
	KeyCLIAllowKeychainAccessErrTooManyPositional Key = "cli.allow_keychain_access.err_too_many_positional"
	// KeyCLIAllowKeychainAccessNotDarwin はmacOS 以外で実行したときに出る。
	KeyCLIAllowKeychainAccessNotDarwin Key = "cli.allow_keychain_access.not_darwin"
	// KeyCLIAllowKeychainAccessBefore は読みに行く直前の案内に出る。
	KeyCLIAllowKeychainAccessBefore Key = "cli.allow_keychain_access.before"
	// KeyCLIAllowKeychainAccessBeforeDialog は同じ案内の2行目（ダイアログの答え方）に出る。
	KeyCLIAllowKeychainAccessBeforeDialog Key = "cli.allow_keychain_access.before_dialog"
	// KeyCLIAllowKeychainAccessOK は読めたときの1行目に出る。
	KeyCLIAllowKeychainAccessOK Key = "cli.allow_keychain_access.ok"
	// KeyCLIAllowKeychainAccessFields は読めた項目の名前を並べる行に出る。**値は出さない。**
	KeyCLIAllowKeychainAccessFields Key = "cli.allow_keychain_access.fields"
	// KeyCLIAllowKeychainAccessNoAccessToken は読めたが accessToken が無いときの1行目に出る。
	KeyCLIAllowKeychainAccessNoAccessToken Key = "cli.allow_keychain_access.no_access_token"
	// KeyCLIAllowKeychainAccessErrHeadline は読めなかったときの1行目に出る。
	KeyCLIAllowKeychainAccessErrHeadline Key = "cli.allow_keychain_access.err_headline"
	// KeyCLIAllowKeychainAccessErrHowTo は同じときの【確かめ方】に出る。
	KeyCLIAllowKeychainAccessErrHowTo Key = "cli.allow_keychain_access.err_how_to"
	// KeyCLIAllowKeychainAccessErrCauses は同じときの【よくある原因】に出る。
	KeyCLIAllowKeychainAccessErrCauses Key = "cli.allow_keychain_access.err_causes"
	// KeyCLIAllowKeychainAccessErrRemedy は同じときの【対処】に出る。
	KeyCLIAllowKeychainAccessErrRemedy Key = "cli.allow_keychain_access.err_remedy"
	// KeyCLIAllowKeychainAccessTimeoutHeadline は期限内に返らなかったときの1行目に出る。
	KeyCLIAllowKeychainAccessTimeoutHeadline Key = "cli.allow_keychain_access.timeout_headline"
	// KeyCLIAllowKeychainAccessTimeoutHowTo は同じときの【確かめ方】に出る。
	KeyCLIAllowKeychainAccessTimeoutHowTo Key = "cli.allow_keychain_access.timeout_how_to"
	// KeyCLIAllowKeychainAccessTimeoutCauses は同じときの【よくある原因】に出る。
	KeyCLIAllowKeychainAccessTimeoutCauses Key = "cli.allow_keychain_access.timeout_causes"
	// KeyCLIAllowKeychainAccessTimeoutRemedy は同じときの【対処】に出る。
	KeyCLIAllowKeychainAccessTimeoutRemedy Key = "cli.allow_keychain_access.timeout_remedy"
)

// `continuo abandon` の引数とフラグの文言（internal/cli が出す分）。
const (
	// KeyCLIAbandonFlagDryRun は--dry-run の説明に出る。
	KeyCLIAbandonFlagDryRun Key = "cli.abandon.flag_dry_run"
	// KeyCLIAbandonFlagForce は--force の説明に出る。
	KeyCLIAbandonFlagForce Key = "cli.abandon.flag_force"
	// KeyCLIAbandonFlagTo は--to の説明に出る。
	KeyCLIAbandonFlagTo Key = "cli.abandon.flag_to"
	// KeyCLIAbandonFlagPark は--park の説明に出る。
	KeyCLIAbandonFlagPark Key = "cli.abandon.flag_park"
	// KeyCLIAbandonUsage は `continuo abandon --help` の冒頭に出る。
	KeyCLIAbandonUsage Key = "cli.abandon.usage"
	// KeyCLIAbandonErrIssueURLRequired はissue の URL が渡されなかったときに出る。
	KeyCLIAbandonErrIssueURLRequired Key = "cli.abandon.err_issue_url_required"
	// KeyCLIAbandonErrTooManyPositional は位置引数が3つ以上あるときに出る。
	KeyCLIAbandonErrTooManyPositional Key = "cli.abandon.err_too_many_positional"
)

// `continuo abandon` の本体（internal/abandon）が出す文言。
const (
	// KeyAbandonIssueURLEmpty はissue の URL が空のときに出る。
	KeyAbandonIssueURLEmpty Key = "abandon.issue_url.empty"
	// KeyAbandonIssueURLUnparsable はURL として読めないときに出る。
	KeyAbandonIssueURLUnparsable Key = "abandon.issue_url.unparsable"
	// KeyAbandonIssueURLBadScheme はhttp / https でないときに出る。
	KeyAbandonIssueURLBadScheme Key = "abandon.issue_url.bad_scheme"
	// KeyAbandonIssueURLNoHost はホスト名が無いときに出る。
	KeyAbandonIssueURLNoHost Key = "abandon.issue_url.no_host"
	// KeyAbandonIssueURLBadShape はissue の URL の形になっていないときに出る。
	KeyAbandonIssueURLBadShape Key = "abandon.issue_url.bad_shape"
	// KeyAbandonIssueURLBadNumber はissue の番号が正の整数でないときに出る。
	KeyAbandonIssueURLBadNumber Key = "abandon.issue_url.bad_number"
	// KeyAbandonIssueURLHostMismatch は issue の URL のホストが接続先ホスト（tracker.provider.host）と違うときに出る（設計 3-86）。
	KeyAbandonIssueURLHostMismatch Key = "abandon.issue_url.host_mismatch"

	// KeyAbandonHerdrSocketUnresolved はherdr の socket の場所を決められないときに出る。
	KeyAbandonHerdrSocketUnresolved Key = "abandon.herdr_socket_unresolved"
	// KeyAbandonWorkspaceFailed は worktree の置き場所を用意できないときに出る。
	KeyAbandonWorkspaceFailed Key = "abandon.workspace_failed"

	// KeyAbandonErrConfigLoad はWORKFLOW.md を読めないときに出る。
	KeyAbandonErrConfigLoad Key = "abandon.err_config_load"
	// KeyAbandonErrBuild は部品を組み立てられないときに出る。
	KeyAbandonErrBuild Key = "abandon.err_build"
	// KeyAbandonErrLockFile はロックファイルそのものを開けないときに出る。
	KeyAbandonErrLockFile Key = "abandon.err_lock_file"
	// KeyAbandonRunning は、**continuo が動いていて、手を離させる段を通る**ときの1行に出る。
	KeyAbandonRunning Key = "abandon.running"
	// KeyAbandonRunningDryRun は、**continuo が動いているが `--dry-run` なので
	// 手を離させる段を通らない**ときの1行に出る。
	//
	// **`abandon.running` と鍵を分ける。**あちらは「先に手を離させます」と言うので、
	// `--dry-run` で出すと**しない約束をしたことになる。**
	KeyAbandonRunningDryRun Key = "abandon.running_dry_run"
	// KeyAbandonNotRunning はcontinuo が動いていないときの1行に出る。
	KeyAbandonNotRunning Key = "abandon.not_running"

	// KeyAbandonErrScan は置き場所を走査できないときに出る。
	KeyAbandonErrScan Key = "abandon.err_scan"
	// KeyAbandonNotFound はその issue の worktree が無いときに出る。
	KeyAbandonNotFound Key = "abandon.not_found"
	// KeyAbandonOwnerRepoMismatch は身元ファイルの issue_url が
	// worktree のパスから取り出した owner とリポジトリ名と食い違うときに出る。
	KeyAbandonOwnerRepoMismatch Key = "abandon.owner_repo_mismatch"
	// KeyAbandonOwnerRepoUnreadable はworktree のパスから owner とリポジトリ名を
	// 取り出せないときに出る。
	KeyAbandonOwnerRepoUnreadable Key = "abandon.owner_repo_unreadable"
	// KeyAbandonSlugMismatch は身元ファイルの issue_url が、置き場所の最下層の
	// ディレクトリ名（既定の branch_template では issue 番号を含む）と食い違うときに出る。
	KeyAbandonSlugMismatch Key = "abandon.slug_mismatch"
	// KeyAbandonSlugUnknown は、その issue に期待するディレクトリ名を組み立てられない
	// ときに出る（`herdr.worktree.branch_template` のテンプレートの変数展開に失敗した場合）。
	KeyAbandonSlugUnknown Key = "abandon.slug_unknown"
	// KeyAbandonErrUndecided は、候補にできなかった worktree があるために
	// 「この issue の worktree はありません」と断言できないときに出る。
	KeyAbandonErrUndecided Key = "abandon.err_undecided"
	// KeyAbandonToSkipped は片付ける worktree が無く、`--to` の指定を使わずに
	// 終わるときに出る。**指定を黙って捨てない。**
	KeyAbandonToSkipped Key = "abandon.to_skipped"
	// KeyAbandonIdentityUnreadable は身元ファイルを読めない worktree を候補から
	// 外したときに出る。**黙って飛ばすと「worktree はありません」としか見えない。**
	KeyAbandonIdentityUnreadable Key = "abandon.identity_unreadable"
	// KeyAbandonIdentityMissing は身元ファイルが1つも無いディレクトリを候補から
	// 外したときに出る（issue #27）。**着手が worktree を作った直後に落ちるとこれができる。**
	KeyAbandonIdentityMissing Key = "abandon.identity_missing"
	// KeyAbandonErrMultiple はその issue の worktree が2つ以上あるときに出る。
	KeyAbandonErrMultiple Key = "abandon.err_multiple"
	// KeyAbandonMultipleItem は同じときに候補を1つずつ並べる行に出る。
	KeyAbandonMultipleItem Key = "abandon.multiple_item"

	// KeyAbandonErrTracker はカンバンのアダプタを作れない・Bootstrap を通せないときに出る。
	KeyAbandonErrTracker Key = "abandon.err_tracker"
	// KeyAbandonBoardNotListed はその issue がカンバンに載っていないときに出る。
	KeyAbandonBoardNotListed Key = "abandon.board_not_listed"
	// KeyAbandonErrParkStateUnknown はcontinuo が動いているのに Status を確かめられないときに出る。
	KeyAbandonErrParkStateUnknown Key = "abandon.err_park_state_unknown"
	// KeyAbandonParkNotActive はStatus が作業中の状態ではないので動かさないときに出る。
	KeyAbandonParkNotActive Key = "abandon.park_not_active"
	// KeyAbandonParkMoved は手を離させるために Status を動かしたときに出る。
	KeyAbandonParkMoved Key = "abandon.park_moved"
	// KeyAbandonErrParkActive は `--park` に作業中の状態（tracker.active_states の値）が
	// 指定されたときに出る。**そこへ動かしても継続監視は手を離さない。**
	KeyAbandonErrParkActive Key = "abandon.err_park_active"
	// KeyAbandonErrParkDirectChat は `--park` にdirect chat の状態（tracker.direct_chat_state の値）が
	// 指定されたときに出る。**そこへ動かすと継続監視は pane を1回も閉じない。**
	KeyAbandonErrParkDirectChat Key = "abandon.err_park_direct_chat"
	// KeyAbandonErrParkRewriteKey は `--park` に書き戻しの対応表（tracker.automated_state_rewrite）の
	// キーが指定されたときに出る（設計 3-54）。**そこへ動かしても、継続監視が作業中の Status へ戻す。**
	KeyAbandonErrParkRewriteKey Key = "abandon.err_park_rewrite_key"
	// KeyAbandonErrToDirectChat は `--to` に direct chat の状態（tracker.direct_chat_state の値）が
	// 指定されたときに出る（設計 3-83k）。**次に continuo が起動したとき、消した worktree と pane を作り直す。**
	KeyAbandonErrToDirectChat Key = "abandon.err_to_direct_chat"
	// KeyAbandonErrCurrentDirectChat は、いまの Status が direct chat のときに出る（設計 3-83k）。
	// **`--force` でも通さない。**印が永久に外れず、枠を1つ持ち続ける。
	KeyAbandonErrCurrentDirectChat Key = "abandon.err_current_direct_chat"
	// KeyAbandonErrUnknownState は `--to` や `--park` の値がカンバンの Status の
	// 選択肢に無いときに出る。**worktree を消す前に出す。**
	KeyAbandonErrUnknownState Key = "abandon.err_unknown_state"
	// KeyAbandonErrParkFailed は手を離させる書き込みに失敗したときに出る。
	KeyAbandonErrParkFailed Key = "abandon.err_park_failed"
	// KeyAbandonParkNotWritten は手を離させる書き込みが行われなかったときに出る。
	KeyAbandonParkNotWritten Key = "abandon.park_not_written"
	// KeyAbandonParkLeftBehind は、手を離させる書き込みを済ませたあとに何も消さずに
	// 止まったときに出る。**Status は park の値のままであり、continuo は戻さない。**
	KeyAbandonParkLeftBehind Key = "abandon.park_left_behind"

	// KeyAbandonErrPaneListCheck は、**herdr へ pane の一覧を問い合わせられない**ときに出る。
	//
	// **pane が閉じるのを待つ段と、消す前の生死の検査の両方がこれを使う。**
	// どちらも `--force` で越えられるので、**越え方（`--force`）を書く。**
	// **鍵を2つに分けない。**分けると、同じ失敗に対して越え方を書いた文言と
	// 書いていない文言が並び、**どちらが本当かを読む側が決められない。**
	KeyAbandonErrPaneListCheck Key = "abandon.err_pane_list_check"
	// KeyAbandonWaitingPane はpane が閉じるのを待っているあいだに出る。
	KeyAbandonWaitingPane Key = "abandon.waiting_pane"
	// KeyAbandonWaitingPaneListFailed は、pane が閉じるのを待っている最中に
	// **herdr へ pane の一覧を問い合わせられなかったが、まだ期限が残っている**ときに出る。
	//
	// **黙って待ち直さない。**既定の上限は50秒あり、何も出さないと固まったように見える。
	// **`abandon.err_pane_list_check` とは言い分ける。**あちらは何も消さずに止まる文であり、
	// ここはまだ待っている。
	KeyAbandonWaitingPaneListFailed Key = "abandon.waiting_pane_list_failed"
	// KeyAbandonPaneGone はpane が閉じたときに出る。
	KeyAbandonPaneGone Key = "abandon.pane_gone"
	// KeyAbandonErrPaneRemains は上限までに pane が閉じなかったときに出る。
	KeyAbandonErrPaneRemains Key = "abandon.err_pane_remains"
	// KeyAbandonErrPaneAliveNotRunning は、**継続監視が動いていないと判定した実行で**
	// pane が生きているときに出る。
	//
	// **ロックファイルの場所を疑わせる。**ロックファイルの場所は環境変数
	// （`CONTINUO_RUNTIME_DIR` / `XDG_RUNTIME_DIR` / `TMPDIR`）で決まるので、launchd から
	// 起動した継続監視と端末から叩いた abandon で食い違いうる。
	KeyAbandonErrPaneAliveNotRunning Key = "abandon.err_pane_alive_not_running"
	// KeyAbandonErrPaneAliveRunning は、**継続監視は動いているが、カンバンの Status が
	// `tracker.active_states` の外だったので手を離させなかった実行で** pane が
	// 生きているときに出る。
	//
	// **ロックファイルの食い違いには触れない。**動いていると判定できているので、
	// そこを疑わせると読む人を無いものを探しに行かせる。
	// **鍵を2つに分けているのは、呼ぶ側がどちらの原因かを知っているからである。**
	// 1つの文言で受けると「『continuo は動いていません』と表示されていたなら」のような
	// 条件付きの案内になり、**別の文言の文面を直書きすることになる。**
	KeyAbandonErrPaneAliveRunning Key = "abandon.err_pane_alive_running"
	// KeyAbandonPaneCheckSkipped は、herdr へ問い合わせられないまま `--force` が
	// 指定されていて、pane の生死を確かめずに消すときに出る。
	KeyAbandonPaneCheckSkipped Key = "abandon.pane_check_skipped"
	// KeyAbandonPaneAliveForced は、pane が生きているのに `--force` が指定されていて、
	// pane ごと消すときに出る。**err_pane_alive_* と言い分ける**（あちらは止まる）。
	KeyAbandonPaneAliveForced Key = "abandon.pane_alive_forced"
	// KeyAbandonErrPaneWaitInterrupted は pane が閉じるのを待っている途中で
	// `SIGINT` / `SIGTERM` を受けたときに出る。**時間切れとは言い分ける。**
	KeyAbandonErrPaneWaitInterrupted Key = "abandon.err_pane_wait_interrupted"
	// KeyAbandonErrPaneWaitInterruptedUnknown は、**herdr が pane の一覧に答えないまま
	// 待ち直している途中で** `SIGINT` / `SIGTERM` を受けたときに出る。
	//
	// **残っている pane の ID を書けない。**一覧を引けていないので、
	// `abandon.err_pane_wait_interrupted` の「残っている pane: %s」に入れる値が無い。
	// **無いものを空欄で出すと、pane が0枚だったと読める。**
	KeyAbandonErrPaneWaitInterruptedUnknown Key = "abandon.err_pane_wait_interrupted_unknown"

	// KeyAbandonErrInspect は失われるものを調べられないときに出る。
	KeyAbandonErrInspect Key = "abandon.err_inspect"
	// KeyAbandonPlanHeader は消すものの一覧の見出しに出る。
	KeyAbandonPlanHeader Key = "abandon.plan_header"
	// KeyAbandonPlanIssue は対象の issue の行に出る。
	KeyAbandonPlanIssue Key = "abandon.plan_issue"
	// KeyAbandonPlanStatus は現在の Status の行に出る。
	KeyAbandonPlanStatus Key = "abandon.plan_status"
	// KeyAbandonPlanStatusUnknown はStatus を読めなかったときの行に出る。
	KeyAbandonPlanStatusUnknown Key = "abandon.plan_status_unknown"
	// KeyAbandonPlanWorktree はworktree のパスの行に出る。
	KeyAbandonPlanWorktree Key = "abandon.plan_worktree"
	// KeyAbandonPlanBranch はbranch と base の行に出る。
	KeyAbandonPlanBranch Key = "abandon.plan_branch"
	// KeyAbandonPlanHerdrWorkspace はherdr の workspace の行に出る。
	KeyAbandonPlanHerdrWorkspace Key = "abandon.plan_herdr_workspace"
	// KeyAbandonPlanPane はherdr の pane の行に出る。
	KeyAbandonPlanPane Key = "abandon.plan_pane"
	// KeyAbandonPlanPaneNone は該当する pane が無いときの行に出る。
	KeyAbandonPlanPaneNone Key = "abandon.plan_pane_none"
	// KeyAbandonPlanPaneUnknown はherdr に問い合わせられなかったときの行に出る。
	KeyAbandonPlanPaneUnknown Key = "abandon.plan_pane_unknown"
	// KeyAbandonPlanDirty はコミットされていない変更のファイル数の行に出る。
	KeyAbandonPlanDirty Key = "abandon.plan_dirty"
	// KeyAbandonPlanDirtyAtLeast は変更のファイル数を数え切れなかったときの行に出る
	// （`git status --porcelain` の読み取りが上限で打ち切られた場合）。
	KeyAbandonPlanDirtyAtLeast Key = "abandon.plan_dirty_at_least"
	// KeyAbandonPlanDirtyUnknown は、git が答えられずに変更のファイル数を
	// 1件も数えられなかったときの行に出る（worktree の `.git` が壊れている場合など）。
	KeyAbandonPlanDirtyUnknown Key = "abandon.plan_dirty_unknown"
	// KeyAbandonPlanUnpushed はpush されていない commit の件数の行に出る。
	KeyAbandonPlanUnpushed Key = "abandon.plan_unpushed"
	// KeyAbandonPlanUnpushedUnknown は、git が答えられずに push されていない成果が
	// あるかを判定できなかったときの行に出る。
	KeyAbandonPlanUnpushedUnknown Key = "abandon.plan_unpushed_unknown"
	// KeyAbandonPlanUndetermined は、調べられなかったことを1件ずつ並べる行に出る。
	KeyAbandonPlanUndetermined Key = "abandon.plan_undetermined"
	// KeyAbandonPlanBaseUnknown はupstream も base も無く判定できないときの行に出る。
	KeyAbandonPlanBaseUnknown Key = "abandon.plan_base_unknown"
	// KeyAbandonPlanDiffFromBase はupstream が無いまま base との差分が残っているときの行に出る。
	KeyAbandonPlanDiffFromBase Key = "abandon.plan_diff_from_base"
	// KeyAbandonPlanNoDiffFromBase はupstream が無く base との差分も無いときの行に出る。
	KeyAbandonPlanNoDiffFromBase Key = "abandon.plan_no_diff_from_base"
	// KeyAbandonPlanParkPending は`--dry-run` で継続監視が動いているとき、
	// 実行したら Status をどこへ動かすかを予告する行に出る。
	KeyAbandonPlanParkPending Key = "abandon.plan_park_pending"

	// KeyAbandonDryRunNote は--dry-run の締めの1行に出る。
	KeyAbandonDryRunNote Key = "abandon.dry_run_note"
	// KeyAbandonErrLossWithoutForce は失うものがあるのに --force が無いときに出る。
	KeyAbandonErrLossWithoutForce Key = "abandon.err_loss_without_force"
	// KeyAbandonErrUndeterminedWithoutForce は、失うものがあるかを調べ切れなかったのに
	// --force が無いときに出る。**「失うものがある」とは言い分ける。**
	KeyAbandonErrUndeterminedWithoutForce Key = "abandon.err_undetermined_without_force"
	// KeyAbandonErrCleanup は片付けに失敗したときに出る。
	KeyAbandonErrCleanup Key = "abandon.err_cleanup"
	// KeyAbandonErrDeferred は片付けが見送られたときに出る。
	KeyAbandonErrDeferred Key = "abandon.err_deferred"
	// KeyAbandonDeferredReason は同じときに理由を1つずつ並べる行に出る。
	KeyAbandonDeferredReason Key = "abandon.deferred_reason"
	// KeyAbandonRemoved は worktree と branch を消し終えたときに出る。
	KeyAbandonRemoved Key = "abandon.removed"
	// KeyAbandonRemovedBranchAbsent は worktree を消し終えたが、身元ファイルに書かれた
	// branch がリポジトリに実在しなかったときに出る。
	// **「消しました」と言わない。**消す対象が元から無かった（issue #27）。
	KeyAbandonRemovedBranchAbsent Key = "abandon.removed_branch_absent"
	// KeyAbandonRemovedWithLeftovers は worktree は消えたが、branch や herdr の workspace が
	// 片付け切れずに残ったときに出る。**残ったものは KeyAbandonLeftover で1件ずつ並べる。**
	KeyAbandonRemovedWithLeftovers Key = "abandon.removed_with_leftovers"
	// KeyAbandonLeftover は片付け切れずに残ったものを1件ずつ並べる行に出る。
	KeyAbandonLeftover Key = "abandon.leftover"
	// KeyAbandonNotice は continuo が片付けの途中で自分で行ったことを1件ずつ並べる行に出る
	// （壊れた ref のファイルを消した、など。issue #28）。
	KeyAbandonNotice Key = "abandon.notice"

	// KeyAbandonOrphanBranchUnknown は worktree が無いときに、残った branch があるかを
	// 調べられなかったときに出る（issue #27）。
	KeyAbandonOrphanBranchUnknown Key = "abandon.orphan_branch.unknown"
	// KeyAbandonOrphanBranchNone は worktree も branch も残っていなかったときに出る。
	KeyAbandonOrphanBranchNone Key = "abandon.orphan_branch.none"
	// KeyAbandonOrphanBranchFound は worktree は無いが branch が残っていたときに出る。
	KeyAbandonOrphanBranchFound Key = "abandon.orphan_branch.found"
	// KeyAbandonOrphanBranchUnpushed は、残った branch にどの remote にも載っていない
	// commit があるときに出る。**`--force` を求める前に出す**（3-37-9）。
	KeyAbandonOrphanBranchUnpushed Key = "abandon.orphan_branch.unpushed"
	// KeyAbandonOrphanBranchUnpushedUnknown は未 push の commit を数えられなかったときに出る。
	// **数えられなかったことを 0 件として見せない。**
	KeyAbandonOrphanBranchUnpushedUnknown Key = "abandon.orphan_branch.unpushed_unknown"
	// KeyAbandonOrphanBranchDisabled は cleanup.delete_branch が偽なので、
	// 残った branch を消さずに終えるときに出る。
	KeyAbandonOrphanBranchDisabled Key = "abandon.orphan_branch.disabled"
	// KeyAbandonErrOrphanBranchWithoutForce は残った branch があるのに --force が無いときに出る。
	KeyAbandonErrOrphanBranchWithoutForce Key = "abandon.orphan_branch.err_without_force"
	// KeyAbandonErrOrphanBranchDeleteFailed は残った branch を消せなかったときに出る。
	KeyAbandonErrOrphanBranchDeleteFailed Key = "abandon.orphan_branch.err_delete_failed"
	// KeyAbandonOrphanBranchRemoved は残った branch を消したときに出る。
	// **戻すためのコマンドを添える**（`git branch -D` はマージ状態を見ない）。
	KeyAbandonOrphanBranchRemoved Key = "abandon.orphan_branch.removed"

	// KeyAbandonStatusLeftAlone は--to が無いのでStatus を動かさないときに出る。
	KeyAbandonStatusLeftAlone Key = "abandon.status_left_alone"
	// KeyAbandonAssigneeForeign は担当continuo が別の continuo なので Status を動かさないときに出る（issue #369）。
	KeyAbandonAssigneeForeign Key = "abandon.assignee_foreign"
	// KeyAbandonErrAssigneeForeignPaneAlive は担当continuo が別の continuo で、動いている continuo の pane が
	// まだ生きているので止まるときに出る（issue #369。`--force` でも止まる）。
	KeyAbandonErrAssigneeForeignPaneAlive Key = "abandon.err_assignee_foreign_pane_alive"
	// KeyAbandonErrAssigneeUnreadable は担当continuo の欄を読めないので Status を書く前に止まるときに出る（issue #369）。
	KeyAbandonErrAssigneeUnreadable Key = "abandon.err_assignee_unreadable"
	// KeyAbandonErrStatusTargetUnknown は--to があるのに issue をカンバンから引けないときに出る。
	KeyAbandonErrStatusTargetUnknown Key = "abandon.err_status_target_unknown"
	// KeyAbandonStatusMoved はStatus を動かしたときに出る。
	KeyAbandonStatusMoved Key = "abandon.status_moved"
	// KeyAbandonErrStatusFailed はStatus の書き込みに失敗したときに出る。
	KeyAbandonErrStatusFailed Key = "abandon.err_status_failed"
	// KeyAbandonStatusNotWritten はStatus の書き込みが行われなかったときに出る。
	KeyAbandonStatusNotWritten Key = "abandon.status_not_written"
)

// `continuo`（常駐プロセス本体）の文言。
const (
	// KeyCLIMainUsage は `continuo --help` の冒頭に出る。
	//
	// **サブコマンドの一覧をここに書く。**flag は自分が知っているフラグしか出さないので、
	// これが無いと `init` も `doctor` も一覧に載らない。
	KeyCLIMainUsage Key = "cli.main.usage"

	// KeyCLIMainFlagLogLevel は--log-level の説明に出る。
	KeyCLIMainFlagLogLevel Key = "cli.main.flag_log_level"
	// KeyCLIMainFlagPort は--port の説明に出る。
	KeyCLIMainFlagPort Key = "cli.main.flag_port"

	// KeyCLIMainErrPortRange は --port の値が 0〜65535 の外だったことを表す。
	KeyCLIMainErrPortRange Key = "cli.main.err_port_range"
	// KeyCLIMainErrTooManyPositional は位置引数が2つ以上あるときに出る。
	KeyCLIMainErrTooManyPositional Key = "cli.main.err_too_many_positional"
	// KeyCLIMainStarting は起動したときの1行に出る。
	KeyCLIMainStarting Key = "cli.main.starting"
)

// `continuo hook` の文言。
const (
	// KeyCLIHookFlagSocket は--socket の説明に出る。
	KeyCLIHookFlagSocket Key = "cli.hook.flag_socket"
	// KeyCLIHookFlagPendingDir は--pending-dir の説明に出る。
	KeyCLIHookFlagPendingDir Key = "cli.hook.flag_pending_dir"
	// KeyCLIHookErrPositional は位置引数が渡されたときに出る。
	KeyCLIHookErrPositional Key = "cli.hook.err_positional"
	// KeyCLIHookErrSocketRequired は--socket が無いときに出る。
	KeyCLIHookErrSocketRequired Key = "cli.hook.err_socket_required"
	// KeyCLIHookErrPendingDirRequired は--pending-dir が無いときに出る。
	KeyCLIHookErrPendingDirRequired Key = "cli.hook.err_pending_dir_required"
	// KeyCLIHookErrSocketAbs は--socket が相対パスのときに出る。
	KeyCLIHookErrSocketAbs Key = "cli.hook.err_socket_abs"
	// KeyCLIHookErrPendingDirAbs は--pending-dir が相対パスのときに出る。
	KeyCLIHookErrPendingDirAbs Key = "cli.hook.err_pending_dir_abs"
	// KeyCLIHookTruncated は標準入力が上限を超えたときに出る。
	KeyCLIHookTruncated Key = "cli.hook.truncated"
	// KeyCLIHookSpilled はsocket へ届かず逃がし先へ書いたときに出る。
	KeyCLIHookSpilled Key = "cli.hook.spilled"
	// KeyCLIHookDropped はsocket にも逃がし先にも書けなかったときに出る。
	KeyCLIHookDropped Key = "cli.hook.dropped"
)

// ダッシュボード（HTML）の文言。
const (
	// KeyDashboardMeta は見出しの下の1行に出る。
	KeyDashboardMeta Key = "dashboard.meta"
	// KeyDashboardCaptionRuns は実行中の run の表の見出しに出る。
	KeyDashboardCaptionRuns Key = "dashboard.caption_runs"
	// KeyDashboardColIssue はissue の列に出る。
	KeyDashboardColIssue Key = "dashboard.col_issue"
	// KeyDashboardColStatus はStatus の列に出る。
	KeyDashboardColStatus Key = "dashboard.col_status"
	// KeyDashboardColTurn はturn の回数の列に出る。
	KeyDashboardColTurn Key = "dashboard.col_turn"
	// KeyDashboardColLastHook は最後に hook を受けた時刻の列に出る。
	KeyDashboardColLastHook Key = "dashboard.col_last_hook"
	// KeyDashboardColTokensTotal はトークン合計の列に出る。
	KeyDashboardColTokensTotal Key = "dashboard.col_tokens_total"
	// KeyDashboardBadgeWaitingQuota は枠待ちの印に出る。
	KeyDashboardBadgeWaitingQuota Key = "dashboard.badge_waiting_quota"
	// KeyDashboardBadgeRetry はリトライ回数の印に出る。
	KeyDashboardBadgeRetry Key = "dashboard.badge_retry"
	// KeyDashboardBadgeResume は再 dispatch の時刻の印に出る。
	KeyDashboardBadgeResume Key = "dashboard.badge_resume"
	// KeyDashboardNoHookYet はhook を1件も受けていないときの添え書きに出る。
	KeyDashboardNoHookYet Key = "dashboard.no_hook_yet"
	// KeyDashboardTokensAt はトークンを集計した時刻の添え書きに出る。
	KeyDashboardTokensAt Key = "dashboard.tokens_at"
	// KeyDashboardTokensNotCounted は一度も集計していないときの添え書きに出る。
	KeyDashboardTokensNotCounted Key = "dashboard.tokens_not_counted"
	// KeyDashboardNoRuns は実行中の run が1件も無いときに出る。
	KeyDashboardNoRuns Key = "dashboard.no_runs"
	// KeyDashboardNoteLastHook は実行中の run の表の下の注記に出る。
	KeyDashboardNoteLastHook Key = "dashboard.note_last_hook"
	// KeyDashboardCaptionTokens はトークンの表の見出しに出る。
	KeyDashboardCaptionTokens Key = "dashboard.caption_tokens"
	// KeyDashboardColAPICalls はAPI 応答の件数の列に出る。
	KeyDashboardColAPICalls Key = "dashboard.col_api_calls"
	// KeyDashboardColInput は入力のトークンの列に出る。
	KeyDashboardColInput Key = "dashboard.col_input"
	// KeyDashboardColCacheCreation はキャッシュ作成のトークンの列に出る。
	KeyDashboardColCacheCreation Key = "dashboard.col_cache_creation"
	// KeyDashboardColCacheRead はキャッシュ読み出しのトークンの列に出る。
	KeyDashboardColCacheRead Key = "dashboard.col_cache_read"
	// KeyDashboardColOutput は出力のトークンの列に出る。
	KeyDashboardColOutput Key = "dashboard.col_output"
	// KeyDashboardTotal はトークンの表の合計の行に出る。
	KeyDashboardTotal Key = "dashboard.total"
	// KeyDashboardNoteTokens はトークンの表の下の注記に出る。
	KeyDashboardNoteTokens Key = "dashboard.note_tokens"
	// KeyDashboardCaptionCumulative は run をまたぐ累計の表の見出しに出る（issue #238）。
	KeyDashboardCaptionCumulative Key = "dashboard.caption_cumulative"
	// KeyDashboardNoteCumulative は run をまたぐ累計の表の下の注記に出る（issue #238）。
	KeyDashboardNoteCumulative Key = "dashboard.note_cumulative"
	// KeyDashboardAgoSeconds は1分未満の経過に出る。
	KeyDashboardAgoSeconds Key = "dashboard.ago_seconds"
	// KeyDashboardAgoMinutes は1時間未満の経過に出る。
	KeyDashboardAgoMinutes Key = "dashboard.ago_minutes"
	// KeyDashboardAgoHours は1時間以上の経過に出る。
	KeyDashboardAgoHours Key = "dashboard.ago_hours"
	// KeyDashboardNone は値がまだ無いことを表す印に出る。
	KeyDashboardNone Key = "dashboard.none"
	// KeyDashboardCaptionGated は着手できずに止まっているものの表の見出しに出る。
	KeyDashboardCaptionGated Key = "dashboard.caption_gated"
	// KeyDashboardColGatedReason はなぜ止まっているかの列に出る。
	KeyDashboardColGatedReason Key = "dashboard.col_gated_reason"
	// KeyDashboardColGatedSince はいつから止まっているかの列に出る。
	KeyDashboardColGatedSince Key = "dashboard.col_gated_since"
	// KeyDashboardColGatedRemedy は直し方の列に出る。
	KeyDashboardColGatedRemedy Key = "dashboard.col_gated_remedy"
	// KeyDashboardNoGated は着手できずに止まっているものが1件も無いときに出る。
	KeyDashboardNoGated Key = "dashboard.no_gated"
	// KeyDashboardNoteGated は着手できずに止まっているものの表の下の注記に出る。
	KeyDashboardNoteGated Key = "dashboard.note_gated"
	// KeyDashboardGateReasonForeignOption は、担当continuo の値が continuo の選択肢ではない行の理由に出る（値）。
	KeyDashboardGateReasonForeignOption Key = "dashboard.gate_reason_foreign_option"
	// KeyDashboardGateRemedyForeignOption は、担当continuo の値が continuo の選択肢ではない行の直し方に出る。
	KeyDashboardGateRemedyForeignOption Key = "dashboard.gate_remedy_foreign_option"
	// KeyDashboardGateReasonDuplicateField は、担当continuo という名前の欄が2つあり、値が使わない欄にしか無い行の理由に出る
	// （値。issue #369 実装レビュー3周目）。
	KeyDashboardGateReasonDuplicateField Key = "dashboard.gate_reason_duplicate_field"
	// KeyDashboardGateRemedyDuplicateField は、同じ行の直し方に出る。
	KeyDashboardGateRemedyDuplicateField Key = "dashboard.gate_remedy_duplicate_field"
	// KeyDashboardBadgeNotNoticed は案内をまだ書いていない行の印に出る。
	KeyDashboardBadgeNotNoticed Key = "dashboard.badge_not_noticed"
	// KeyDashboardBadgeNoticeCapped はコメントが上限で切れていて確かめられなかった行の印に出る。
	KeyDashboardBadgeNoticeCapped Key = "dashboard.badge_notice_capped"
	// KeyDashboardBadgeNoticeNoBody は、その理由に issue へ書く本文が
	// 用意されていない行の印に出る。
	KeyDashboardBadgeNoticeNoBody Key = "dashboard.badge_notice_no_body"
	// KeyDashboardBadgeNoticeFailed は、案内の投稿に失敗した行の印に出る。
	KeyDashboardBadgeNoticeFailed Key = "dashboard.badge_notice_failed"
	// KeyDashboardCaptionQuota はレートリミットの区画の見出しに出る（issue #273）。
	KeyDashboardCaptionQuota Key = "dashboard.caption_quota"
	// KeyDashboardColQuotaKind はレートリミットの期間の列に出る（issue #273）。
	KeyDashboardColQuotaKind Key = "dashboard.col_quota_kind"
	// KeyDashboardColQuotaPercent は使用率の列に出る（issue #273）。
	KeyDashboardColQuotaPercent Key = "dashboard.col_quota_percent"
	// KeyDashboardColQuotaMargin はマージンの列に出る（issue #273）。
	KeyDashboardColQuotaMargin Key = "dashboard.col_quota_margin"
	// KeyDashboardColQuotaResets はリセットの時刻の列に出る（issue #273）。
	KeyDashboardColQuotaResets Key = "dashboard.col_quota_resets"
	// KeyDashboardBadgeQuotaShort はマージンを切った期間の印に出る（issue #273）。
	KeyDashboardBadgeQuotaShort Key = "dashboard.badge_quota_short"
	// KeyDashboardBadgeQuotaFull は使い切っている期間の印に出る（issue #273）。
	KeyDashboardBadgeQuotaFull Key = "dashboard.badge_quota_full"
	// KeyDashboardBadgeQuotaStale は入札に使うには古い値のときの印に出る（issue #273）。
	KeyDashboardBadgeQuotaStale Key = "dashboard.badge_quota_stale"
	// KeyDashboardBadgeNewWorkBlocked は入札の要る issue を取らずにいるときの印に出る（issue #273）。
	KeyDashboardBadgeNewWorkBlocked Key = "dashboard.badge_new_work_blocked"
	// KeyDashboardBadgeWaitingHandoff は切り上げを終えて行き先を待っている run の印に出る（issue #273）。
	KeyDashboardBadgeWaitingHandoff Key = "dashboard.badge_waiting_handoff"
	// KeyDashboardQuotaDisabled は rate_limit.source: none の機械のレートリミットの区画に出る（issue #273）。
	KeyDashboardQuotaDisabled Key = "dashboard.quota_disabled"
	// KeyDashboardQuotaNeverRead は起動してからまだ使用率を読めていないときのレートリミットの区画に出る（issue #273）。
	KeyDashboardQuotaNeverRead Key = "dashboard.quota_never_read"
	// KeyDashboardQuotaUnusable は最後に読めた値が古すぎて判定に使えないときのレートリミットの区画に出る
	// （最後に読めた時刻と経過を差し込む。issue #273）。
	KeyDashboardQuotaUnusable Key = "dashboard.quota_unusable"
	// KeyDashboardQuotaLastRead はレートリミットの区画の下に、最後に読めた時刻と経過を出す（issue #273）。
	KeyDashboardQuotaLastRead Key = "dashboard.quota_last_read"
	// KeyDashboardQuotaResetsUnknown はリセットの時刻を読めない期間のリセットの列に出る（issue #273）。
	KeyDashboardQuotaResetsUnknown Key = "dashboard.quota_resets_unknown"
	// KeyDashboardQuotaKindSession は5時間の期間の名前に出る（issue #273）。
	KeyDashboardQuotaKindSession Key = "dashboard.quota_kind_session"
	// KeyDashboardQuotaKindWeeklyAll は全体の1週間の期間の名前に出る（issue #273）。
	KeyDashboardQuotaKindWeeklyAll Key = "dashboard.quota_kind_weekly_all"
	// KeyDashboardQuotaKindWeeklyScoped はモデル別の1週間の期間の名前に出る（issue #273）。
	KeyDashboardQuotaKindWeeklyScoped Key = "dashboard.quota_kind_weekly_scoped"
	// KeyDashboardUntilSeconds は1分未満の残りに出る（issue #273）。
	KeyDashboardUntilSeconds Key = "dashboard.until_seconds"
	// KeyDashboardUntilMinutes は1時間未満の残りに出る（issue #273）。
	KeyDashboardUntilMinutes Key = "dashboard.until_minutes"
	// KeyDashboardUntilHours は1日未満の残りに出る（issue #273）。
	KeyDashboardUntilHours Key = "dashboard.until_hours"
	// KeyDashboardUntilDays は1日以上の残りに出る（issue #273）。
	KeyDashboardUntilDays Key = "dashboard.until_days"
	// KeyDashboardNoteQuota はレートリミットの区画の下の注記に出る（issue #273）。
	KeyDashboardNoteQuota Key = "dashboard.note_quota"
)

// 二重起動を防ぐロック（internal/lock）のエラーの文言。
const (
	// KeyLockErrAlreadyRunning は番兵エラー `lock.ErrAlreadyRunning` の文言である。
	//
	// **番兵は package の変数なので、文言を errors.New に埋め込むと言語を決める前に固まる。**
	// **引くのは Error() が呼ばれたときである**（i18n.Sentinel）。
	KeyLockErrAlreadyRunning Key = "lock.err.already_running"
	// KeyLockAcquireOpenFailed はロックファイルを開けなかったときに出る。
	KeyLockAcquireOpenFailed Key = "lock.acquire.open_failed"
	// KeyLockAcquireAlreadyRunning は別のプロセスが同じロックファイルを掴んでいるときに出る。
	// 先頭の %w には ErrAlreadyRunning を渡す（errors.Is の切り分けを保つため）。
	KeyLockAcquireAlreadyRunning Key = "lock.acquire.already_running"
	// KeyLockReleaseUnlockFailed はflock の解放に失敗したときに出る。
	KeyLockReleaseUnlockFailed Key = "lock.release.unlock_failed"
	// KeyLockReleaseCloseFailed はロックファイルのクローズに失敗したときに出る。
	KeyLockReleaseCloseFailed Key = "lock.release.close_failed"
)

// hook を受ける socket の置き場所（internal/socketpath）のエラーの文言。
const (
	// KeySocketpathCheckAbsNotAbsolute は置き場所として渡された値が絶対パスでないときに出る。
	// 最初の %s には socketpath.source.* の文言が入る。
	KeySocketpathCheckAbsNotAbsolute Key = "socketpath.check_abs.not_absolute"
	// KeySocketpathCheckPathLenTooLong はsocket のパスが MaxPathLen を超えたときに出る。
	KeySocketpathCheckPathLenTooLong Key = "socketpath.check_path_len.too_long"
	// KeySocketpathEnsureDirParentMkdirFailed は置き場所の親ディレクトリを作れなかったときに出る。
	KeySocketpathEnsureDirParentMkdirFailed Key = "socketpath.ensure_dir.parent_mkdir_failed"
	// KeySocketpathEnsureDirChmodFailed は自分で作ったディレクトリを 0700 にできなかったときに出る。
	KeySocketpathEnsureDirChmodFailed Key = "socketpath.ensure_dir.chmod_failed"
	// KeySocketpathEnsureDirMkdirFailed は置き場所のディレクトリを作れなかったときに出る。
	KeySocketpathEnsureDirMkdirFailed Key = "socketpath.ensure_dir.mkdir_failed"
	// KeySocketpathCheckExistingDirLstatFailed は既にあるディレクトリを Lstat できなかったときに出る。
	KeySocketpathCheckExistingDirLstatFailed Key = "socketpath.check_existing_dir.lstat_failed"
	// KeySocketpathCheckExistingDirSymlink は既にあるものが symlink だったときに出る。
	KeySocketpathCheckExistingDirSymlink Key = "socketpath.check_existing_dir.symlink"
	// KeySocketpathCheckExistingDirNotADirectory は既にあるものがディレクトリでなかったときに出る。
	KeySocketpathCheckExistingDirNotADirectory Key = "socketpath.check_existing_dir.not_a_directory"
	// KeySocketpathCheckExistingDirPermTooOpen は既にあるディレクトリの権限が group / other に
	// 開いていたときに出る。
	KeySocketpathCheckExistingDirPermTooOpen Key = "socketpath.check_existing_dir.perm_too_open"
)

// hook を受ける socket の置き場所を、どこから読んだかを表す語。
//
// **socketpath.check_abs.not_absolute の最初の %s に埋まる。**
// ここを文言にしておかないと、エラーの一文だけが日本語のまま残る。
const (
	// KeySocketpathSourceEnvRuntimeDir は環境変数 CONTINUO_RUNTIME_DIR から読んだことを表す。
	KeySocketpathSourceEnvRuntimeDir Key = "socketpath.source.env_continuo_runtime_dir"
	// KeySocketpathSourceEnvXDGRuntimeDir は環境変数 XDG_RUNTIME_DIR から読んだことを表す。
	KeySocketpathSourceEnvXDGRuntimeDir Key = "socketpath.source.env_xdg_runtime_dir"
	// KeySocketpathSourceEnvTMPDir は環境変数 TMPDIR から読んだことを表す。
	KeySocketpathSourceEnvTMPDir Key = "socketpath.source.env_tmpdir"
)

// WORKFLOW.md の読み込み（internal/config）のエラーの文言。
const (
	// KeyConfigResolvePathWorkDirNotAbsolute は WORKFLOW.md の場所を決める基準に渡された
	// 作業ディレクトリが絶対パスでないときに出る。
	KeyConfigResolvePathWorkDirNotAbsolute Key = "config.resolve_path.work_dir_not_absolute"
	// KeyConfigLoadPathNotAbsolute は読み込む WORKFLOW.md のパスが絶対パスでないときに出る。
	KeyConfigLoadPathNotAbsolute Key = "config.load.path_not_absolute"
	// KeyConfigLoadReadFailed は WORKFLOW.md をファイルとして読めなかったときに出る。
	KeyConfigLoadReadFailed Key = "config.load.read_failed"
	// KeyConfigLoadFrontMatterSplitFailed は front matter と本文に切り分けられなかったときに出る。
	KeyConfigLoadFrontMatterSplitFailed Key = "config.load.front_matter_split_failed"
	// KeyConfigLoadFrontMatterInvalid は front matter の中身が不正だったときに出る。
	KeyConfigLoadFrontMatterInvalid Key = "config.load.front_matter_invalid"
	// KeyConfigLoadExpandFailed は設定値の環境変数の展開・チルダの展開に失敗したときに出る。
	KeyConfigLoadExpandFailed Key = "config.load.expand_failed"
	// KeyConfigLoadLocalReadFailed は WORKFLOW.local.md が在るのに読めなかったときに出る（設計 5-1a）。
	KeyConfigLoadLocalReadFailed Key = "config.load.local_read_failed"
	// KeyConfigLoadMergedLabel は、WORKFLOW.md と WORKFLOW.local.md を重ねた設定を名指す句である（設計 5-1a）。
	// 重ねたあとの検査と展開の誤りの文言に、ファイルのパスの代わりに入る。
	KeyConfigLoadMergedLabel Key = "config.load.merged_label"
)

// front matter の切り出し（internal/config の splitFrontMatter）のエラーの文言。
const (
	// KeyConfigFrontMatterNoStartDelimiter は1行目が開始の区切り行でないときに出る。
	KeyConfigFrontMatterNoStartDelimiter Key = "config.front_matter.no_start_delimiter"
	// KeyConfigFrontMatterNoEndDelimiter は終端の区切り行が見つからないときに出る。
	KeyConfigFrontMatterNoEndDelimiter Key = "config.front_matter.no_end_delimiter"
)

// 雛形のプレースホルダが残っていることを知らせる文言。
const (
	// KeyConfigPlaceholderRemaining は `continuo init` の雛形の値が埋められないまま
	// 残っているときに出る。
	KeyConfigPlaceholderRemaining Key = "config.placeholder.remaining"
	// KeyConfigPlaceholderItem は埋めていないキーを1件ずつ並べるときの文言である。
	//
	// **KeyConfigPlaceholderRemaining の %s に、この文言を " / " でつないだものが入る。**
	KeyConfigPlaceholderItem Key = "config.placeholder.item"
)

// front matter の値の検査（internal/config の validate）のエラーの文言。
const (
	// KeyConfigValidateInvalidValue は値は入っているが不正であるときに出る。
	KeyConfigValidateInvalidValue Key = "config.validate.invalid_value"
	// KeyConfigValidateRequired は必須のキーが空・未設定であるときに出る。
	KeyConfigValidateRequired Key = "config.validate.required"
	// KeyConfigHostEmpty は接続先ホストが空のときに出る（設計 3-86）。
	KeyConfigHostEmpty Key = "config.host.empty"
	// KeyConfigHostInvalidChar は接続先ホストに、ホスト名に使えない文字が入っているときに出る。
	KeyConfigHostInvalidChar Key = "config.host.invalid_char"
	// KeyConfigHostInvalidEdge は接続先ホストの先頭か末尾が "-" か "." のときに出る。
	KeyConfigHostInvalidEdge Key = "config.host.invalid_edge"
	// KeyConfigHostEnvMismatch は claude.env の GH_HOST が tracker.provider.host と違うときに出る。
	KeyConfigHostEnvMismatch Key = "config.host.env_mismatch"
	// KeyConfigValidateBranchTemplateNeedsIssueNumber は
	// herdr.worktree.branch_template に issue の番号が入っていないときに出る。
	// **既に設定している利用者が居るので、なぜ要るのかを書く。**
	KeyConfigValidateBranchTemplateNeedsIssueNumber Key = "config.validate.branch_template_needs_issue_number"
	// KeyConfigValidateHandoffBidWindowRange は
	// tracker.provider.handoff.bid_window_ms が負のときに出る。
	KeyConfigValidateHandoffBidWindowRange Key = "config.validate.handoff_bid_window_range"
	// KeyConfigValidateHandoffIdleTimeoutRange は
	// tracker.provider.handoff.idle_timeout_ms が負のときに出る。
	KeyConfigValidateHandoffIdleTimeoutRange Key = "config.validate.handoff_idle_timeout_range"
	// KeyConfigValidateDirectChatStateConflict は `tracker.direct_chat_state` が他の役割の Status と
	// 重なっているときに出る（設計 3-83）。**重なった相手のキー名を埋める。**
	KeyConfigValidateDirectChatStateConflict Key = "config.validate.direct_chat_state_conflict"
	// KeyConfigValidateHandoffProgressIntervalRange は
	// tracker.provider.handoff.progress_interval_ms が 0 以下のときの理由である。
	KeyConfigValidateHandoffProgressIntervalRange Key = "config.validate.handoff_progress_interval_range"
	// KeyConfigValidateHandoffProgressIntervalTooLong は
	// tracker.provider.handoff.progress_interval_ms が idle_timeout_ms 以上のときの理由である。
	KeyConfigValidateHandoffProgressIntervalTooLong Key = "config.validate.handoff_progress_interval_too_long"
	// KeyConfigValidateHandoffMarginRange は
	// tracker.provider.handoff の2つのマージンが 0〜100 の外にあるときに出る。
	//
	// **5時間と1週間で同じ文言を使う。**求めるものが同じなので、
	// 2つに分けると同じ日本語を2箇所で直すことになる。
	KeyConfigValidateHandoffMarginRange Key = "config.validate.handoff_margin_range"
	// KeyConfigValidateTrustNewBranchFromEmpty は、trust.repositories の行の new_branch_from に値が無いときに出る（issue #376）。
	KeyConfigValidateTrustNewBranchFromEmpty Key = "config.validate.trust_new_branch_from_empty"
	// KeyConfigValidateTrustNewBranchFromNotString は、new_branch_from が文字列でないときに出る（issue #376）。
	KeyConfigValidateTrustNewBranchFromNotString Key = "config.validate.trust_new_branch_from_not_string"
	// KeyConfigValidateTrustNewBranchFromNameOnly は、new_branch_from に branch の名前以外のもの
	// （`origin/` や `refs/` で始まるもの・HEAD）が書かれたときに出る（issue #376）。
	KeyConfigValidateTrustNewBranchFromNameOnly Key = "config.validate.trust_new_branch_from_name_only"
	// KeyConfigValidateTrustNewBranchFromUnsupportedName は、new_branch_from が正規化で変わる名前のときに出る（issue #376）。
	KeyConfigValidateTrustNewBranchFromUnsupportedName Key = "config.validate.trust_new_branch_from_unsupported_name"
	// KeyConfigValidateTrustNewBranchFromConflict は、大文字と小文字だけが違う2行で分岐元が食い違うときに出る（issue #376）。
	KeyConfigValidateTrustNewBranchFromConflict Key = "config.validate.trust_new_branch_from_conflict"
	// KeyConfigValidateHandoffMarginDaysRange は
	// tracker.provider.handoff.weekly_margin_percent_by_days_until_reset のキー（残り日数）が
	// 1〜7 の外にあるときに出る（issue #324）。値の範囲の誤りは KeyConfigValidateHandoffMarginRange を使う。
	KeyConfigValidateHandoffMarginDaysRange Key = "config.validate.handoff_margin_days_range"
	// KeyConfigValidateHandoffMarginDaysNoValue は
	// tracker.provider.handoff.weekly_margin_percent_by_days_until_reset に値の無い日（`1:` だけ）があるときに出る（issue #324）。
	// **値が無いと YAML の読み込みで 0（使い切る）になる**ので、黙って通さない。
	KeyConfigValidateHandoffMarginDaysNoValue Key = "config.validate.handoff_margin_days_no_value"
	// KeyConfigValidateHandoffMarginDaysNotInteger は
	// tracker.provider.handoff.weekly_margin_percent_by_days_until_reset に整数でない値（小数・% 付きなど）があるときに出る（issue #324）。
	// **小数は YAML の読み込みで黙って切り捨てられる**ので、黙って通さない。
	KeyConfigValidateHandoffMarginDaysNotInteger Key = "config.validate.handoff_margin_days_not_integer"
	// KeyConfigValidateRateLimitWeeklyWaitRange は
	// rate_limit.weekly_wait_limit_minutes が負のとき、または上限を超えたときに出る（issue #197）。
	KeyConfigValidateRateLimitWeeklyWaitRange Key = "config.validate.rate_limit_weekly_wait_range"
)

// 設定値の環境変数の展開・チルダの展開（internal/config の expand）のエラーの文言。
const (
	// KeyConfigExpandTrailingDollar は値が "$" で終わっているときに出る。
	KeyConfigExpandTrailingDollar Key = "config.expand.trailing_dollar"
	// KeyConfigExpandUnclosedBrace は "${" が "}" で閉じられていないときに出る。
	KeyConfigExpandUnclosedBrace Key = "config.expand.unclosed_brace"
	// KeyConfigExpandEmptyEnvName は "${}" のように環境変数名が空のときに出る。
	KeyConfigExpandEmptyEnvName Key = "config.expand.empty_env_name"
	// KeyConfigExpandInvalidDollarForm は "$" が受け付ける3つの形式のいずれでもないときに出る。
	KeyConfigExpandInvalidDollarForm Key = "config.expand.invalid_dollar_form"
	// KeyConfigExpandEnvUndefined は参照した環境変数が定義されていないときに出る。
	KeyConfigExpandEnvUndefined Key = "config.expand.env_undefined"
	// KeyConfigExpandEnvEmpty は参照した環境変数が定義されているが空文字のときに出る。
	KeyConfigExpandEnvEmpty Key = "config.expand.env_empty"
	// KeyConfigExpandHomeDirFailed はチルダ展開のためのホームディレクトリを取得できないときに出る。
	KeyConfigExpandHomeDirFailed Key = "config.expand.home_dir_failed"
	// KeyConfigExpandTildeUserUnsupported は "~user" 形式のチルダ展開が書かれているときに出る。
	KeyConfigExpandTildeUserUnsupported Key = "config.expand.tilde_user_unsupported"
)

// herdr の ping・protocol 版の照合（internal/herdr の Ping / CheckProtocol）のエラーの文言。
const (
	// KeyHerdrPingCallFailed は ping そのものを呼べなかったときに出る。
	KeyHerdrPingCallFailed Key = "herdr.ping.call_failed"
	// KeyHerdrPingUnmarshalFailed は ping の応答を JSON として読めなかったときに出る。
	KeyHerdrPingUnmarshalFailed Key = "herdr.ping.unmarshal_failed"
	// KeyHerdrCheckProtocolPingFailed は照合の前段の ping が失敗したときに出る。
	KeyHerdrCheckProtocolPingFailed Key = "herdr.check_protocol.ping_failed"
	// KeyHerdrCheckProtocolVersionMismatch は herdr の protocol 版が設定と食い違うときに出る。
	KeyHerdrCheckProtocolVersionMismatch Key = "herdr.check_protocol.version_mismatch"
)

// herdr の socket API を1回呼ぶ処理（internal/herdr の call）のエラーの文言。
const (
	// KeyHerdrCallUnmarshalFailed は応答の result を JSON として読めなかったときに出る。
	// pane・agent・worktree・workspace のすべてのメソッドが共有する。
	KeyHerdrCallUnmarshalFailed Key = "herdr.call.unmarshal_failed"
	// KeyHerdrCallRequestIDFailed はリクエスト id 用の乱数を取れなかったときに出る。
	KeyHerdrCallRequestIDFailed Key = "herdr.call.request_id_failed"
	// KeyHerdrCallMarshalParamsFailed は params を JSON へ変換できなかったときに出る。
	KeyHerdrCallMarshalParamsFailed Key = "herdr.call.marshal_params_failed"
	// KeyHerdrCallMarshalRequestFailed はリクエスト全体を JSON へ変換できなかったときに出る。
	KeyHerdrCallMarshalRequestFailed Key = "herdr.call.marshal_request_failed"
	// KeyHerdrCallCanceled は呼び出し側が ctx を打ち切ったときに出る。
	KeyHerdrCallCanceled Key = "herdr.call.canceled"
	// KeyHerdrCallSocketConnectFailed は herdr の socket へ接続できなかったときに出る。
	//
	// **`continuo doctor` の `herdr` の行にそのまま出る。**herdr が起動していない環境で
	// 最初に出会う文言なので、資源へ移していないと英語の画面に日本語が1行だけ混ざる。
	KeyHerdrCallSocketConnectFailed Key = "herdr.call.socket_connect_failed"
	// KeyHerdrCallSetDeadlineFailed は socket に期限を設定できなかったときに出る。
	KeyHerdrCallSetDeadlineFailed Key = "herdr.call.set_deadline_failed"
	// KeyHerdrCallSendFailed はリクエストを送れなかったときに出る。
	KeyHerdrCallSendFailed Key = "herdr.call.send_failed"
	// KeyHerdrCallResponseTimeout は応答が期限までに返らなかったときに出る。
	KeyHerdrCallResponseTimeout Key = "herdr.call.response_timeout"
	// KeyHerdrCallResponseReadFailed は応答を1バイトも読めなかったときに出る。
	KeyHerdrCallResponseReadFailed Key = "herdr.call.response_read_failed"
	// KeyHerdrCallResponseTruncated は応答が改行の前で途切れていたときに出る。
	KeyHerdrCallResponseTruncated Key = "herdr.call.response_truncated"
	// KeyHerdrCallResponseNotJSON は応答を JSON として解析できなかったときに出る。
	KeyHerdrCallResponseNotJSON Key = "herdr.call.response_not_json"
)

// herdr のエラーを1行の文字列にする処理（internal/herdr の Error.Error）の文言。
//
// **包んだ原因の有無で書式を分ける。**原因が無いときに ": %v" を残すと
// 末尾に "<nil>" が出る。
const (
	// KeyHerdrErrorWithCause は包んだ原因があるときの書式である（コード・本文・原因）。
	KeyHerdrErrorWithCause Key = "herdr.error.with_cause"
	// KeyHerdrErrorWithoutCause は包んだ原因が無いときの書式である（コード・本文）。
	KeyHerdrErrorWithoutCause Key = "herdr.error.without_cause"
)

// herdr の socket のパスを決める処理（internal/herdr の ResolveSocketPath）の文言。
const (
	// KeyHerdrSocketPathNotAbsolute は決まったパスが絶対パスでないときに出る。
	KeyHerdrSocketPathNotAbsolute Key = "herdr.socket_path.not_absolute"
	// KeyHerdrSocketPathHomeDirFailed は既定値へ落ちる際にホームディレクトリを取れないときに出る。
	KeyHerdrSocketPathHomeDirFailed Key = "herdr.socket_path.home_dir_failed"
	// KeyHerdrSocketPathSourceConfig は上の not_absolute の %s に入る、値の出どころの説明である。
	KeyHerdrSocketPathSourceConfig Key = "herdr.socket_path.source_config"
)

// herdr の agent を扱う処理（internal/herdr の ValidateAgentName / AgentSendKeys）の文言。
const (
	// KeyHerdrAgentInvalidName は agent 名が herdr の許容パターンに収まらないときに出る。
	KeyHerdrAgentInvalidName Key = "herdr.agent.invalid_name"
	// KeyHerdrAgentSendKeysEmpty は agent.send_keys に送るキーが1つも無いときに出る。
	KeyHerdrAgentSendKeysEmpty Key = "herdr.agent.send_keys_empty"
)

// pane のシェルへ CLAUDE_CONFIG_DIR を渡して読み戻す部品（internal/herdr の SendClaudeConfigDir。issue #369）の文言。
const (
	// KeyHerdrPaneEnvShellNotForeground は、予算のあいだ pane の前面がシェルに戻らず、何も送れなかったときに出る。
	KeyHerdrPaneEnvShellNotForeground Key = "herdr.pane_env.shell_not_foreground"
	// KeyHerdrPaneEnvNotEchoed は、送ったが予算のあいだに読み戻しの印の行が出なかったときに出る。
	KeyHerdrPaneEnvNotEchoed Key = "herdr.pane_env.not_echoed"
	// KeyHerdrPaneEnvUnsafeValue は、渡す値が単一引用に置けない文字を含むので送らなかったときに出る。
	KeyHerdrPaneEnvUnsafeValue Key = "herdr.pane_env.unsafe_value"
	// KeyHerdrPaneEnvErrorWithCause は最後に受けた herdr の誤りがあるときの書式である（文面・pane・誤り）。
	KeyHerdrPaneEnvErrorWithCause Key = "herdr.pane_env.error_with_cause"
	// KeyHerdrPaneEnvErrorWithoutCause は最後に受けた herdr の誤りが無いときの書式である（文面・pane）。
	KeyHerdrPaneEnvErrorWithoutCause Key = "herdr.pane_env.error_without_cause"
)

// この continuo が使う Claude Code の設定ディレクトリ（internal/claudedir。`claude.config_dir`。issue #369）の文言。
const (
	// KeyClaudedirNotLoggedIn は、`claude.config_dir` の設定ディレクトリに `.claude.json` が無いときに出る（パス・手順）。
	KeyClaudedirNotLoggedIn Key = "claudedir.not_logged_in"
	// KeyClaudedirConfigFileUnreadable は、その `.claude.json` が在るかを確かめられなかったときに出る（パス・誤り）。
	KeyClaudedirConfigFileUnreadable Key = "claudedir.config_file_unreadable"
	// KeyClaudedirLoginSteps は、`claude.config_dir` を使う前の4つの手順である（設定ディレクトリ）。
	KeyClaudedirLoginSteps Key = "claudedir.login_steps"
	// KeyOrchestratorPassClaudeConfigDirFailed は、pane のシェルへ `CLAUDE_CONFIG_DIR` を渡せず、
	// Claude Code を起動しなかったときに出る（herdr の誤り）。
	KeyOrchestratorPassClaudeConfigDirFailed Key = "orchestrator.pass_claude_config_dir.failed"
	// KeyTrustApplyConfigDirNotLoggedIn は、`continuo trust` が書く `.claude.json` が `claude.config_dir` の中に
	// 無いときに出る（読めなかった誤り・手順）。
	KeyTrustApplyConfigDirNotLoggedIn Key = "trust.apply.config_dir_not_logged_in"
	// KeyDoctorClaudeHomeConfigDirNotLoggedIn は、doctor の「Claude の設定」で `claude.config_dir` の
	// `.claude.json` が無いときの説明に出る（設定ディレクトリ）。
	KeyDoctorClaudeHomeConfigDirNotLoggedIn Key = "doctor.claude_home.config_dir_not_logged_in"
)

// 担当continuo の欄の読み書きと、コメントの立場の読み取り（internal/tracker の assignee_field.go・
// assignee_options.go・comment_association.go。issue #369）の文言。
const (
	// KeyTrackerAssigneeFieldProjectNotFound は、カンバンが見つからないときに出る（owner・番号）。
	KeyTrackerAssigneeFieldProjectNotFound Key = "tracker.assignee_field.project_not_found"
	// KeyTrackerAssigneeFieldTooManyPages は、担当continuo の値を読むページ数が上限を超えたときに出る（上限）。
	KeyTrackerAssigneeFieldTooManyPages Key = "tracker.assignee_field.too_many_pages"
	// KeyTrackerAssigneeFieldUnexpectedNode は、item ではない node が返ったときに出る（型名）。
	KeyTrackerAssigneeFieldUnexpectedNode Key = "tracker.assignee_field.unexpected_node"
	// KeyTrackerAssigneeFieldMissingForSet は、値を書こうとしたのに欄が無いときに出る（欄の名前）。
	KeyTrackerAssigneeFieldMissingForSet Key = "tracker.assignee_field.missing_for_set"
	// KeyTrackerAssigneeFieldMissingForClear は、値を空にしようとしたのに欄が無いときに出る（欄の名前）。
	KeyTrackerAssigneeFieldMissingForClear Key = "tracker.assignee_field.missing_for_clear"
	// KeyTrackerAssigneeOptionsFieldNotFoundAfterCreate は、欄を作ったのに読み直すと無いときに出る（欄の名前）。
	KeyTrackerAssigneeOptionsFieldNotFoundAfterCreate Key = "tracker.assignee_options.field_not_found_after_create"
	// KeyTrackerAssigneeOptionsFieldVanished は、選択肢を書いている途中で欄が消えたときに出る（欄の名前）。
	KeyTrackerAssigneeOptionsFieldVanished Key = "tracker.assignee_options.field_vanished"
	// KeyTrackerAssigneeOptionsKeepNotOwn は、残す選択肢が自分の ULID のものでないときに出る（選択肢・ULID）。
	KeyTrackerAssigneeOptionsKeepNotOwn Key = "tracker.assignee_options.keep_not_own"
	// KeyTrackerAssigneeOptionsAddedNotFound は、足した選択肢が読み直すと無いときに出る（選択肢）。
	KeyTrackerAssigneeOptionsAddedNotFound Key = "tracker.assignee_options.added_not_found"
	// KeyTrackerCommentAssociationBadURL は、コメントの URL から ID を取り出せないときに出る（URL）。
	KeyTrackerCommentAssociationBadURL Key = "tracker.comment_association.bad_url"
	// KeyTrackerCommentAssociationRequestFailed は、REST API へ接続できなかったときに出る（接続先）。
	KeyTrackerCommentAssociationRequestFailed Key = "tracker.comment_association.request_failed"
	// KeyTrackerCommentAssociationUnparsable は、REST の応答を JSON として読めないときに出る（応答の本文）。
	KeyTrackerCommentAssociationUnparsable Key = "tracker.comment_association.unparsable"
	// KeyTrackerCommentAssociationMissing は、応答に author_association が無いときに出る（コメントの ID）。
	KeyTrackerCommentAssociationMissing Key = "tracker.comment_association.missing"
)

// カンバンを読み書きするためのトークンの取得（internal/tracker の GHAuthTokenForHost）の文言。
const (
	// KeyTrackerGHAuthTokenRunFailed は `gh auth token` の実行そのものが失敗したときに出る。
	KeyTrackerGHAuthTokenRunFailed Key = "tracker.gh_auth_token.run_failed"
	// KeyTrackerGHAuthTokenEmptyOutput は `gh auth token` が空文字を返したときに出る。
	KeyTrackerGHAuthTokenEmptyOutput Key = "tracker.gh_auth_token.empty_output"
)

// 「continuo が使う gh の持ち主」の取得（internal/tracker の GHAPIUserLoginForHost）の文言。
const (
	// KeyTrackerGHAPIUserRunFailed は `gh api user --jq .login` の実行が失敗したときに出る。
	KeyTrackerGHAPIUserRunFailed Key = "tracker.gh_api_user.run_failed"
	// KeyTrackerGHAPIUserEmptyOutput は `gh api user --jq .login` が空文字を返したときに出る。
	KeyTrackerGHAPIUserEmptyOutput Key = "tracker.gh_api_user.empty_output"
)

// gh の有無と scope の検査（internal/tracker の GHAuthStatusForHost / CheckGHAvailable /
// CheckGHProjectScope）の文言。
const (
	// KeyTrackerGHAuthStatusStartFailed は `gh auth status` を起動できなかったときに出る。
	// 終了コードが非 0 なだけの場合はここに来ない（未ログインの判定は出力の中身で行う）。
	KeyTrackerGHAuthStatusStartFailed Key = "tracker.gh_auth_status.start_failed"
	// KeyTrackerGHAvailableNotInPath は gh そのものが PATH に無いときに出る。
	KeyTrackerGHAvailableNotInPath Key = "tracker.gh_available.not_in_path"
	// KeyTrackerGHScopeNoActiveAccount は github.com の有効なアカウントが1つも無いときに出る。
	// **gh の出力をそのまま添える**（gh が書いた本当の理由を隠さないため）。
	KeyTrackerGHScopeNoActiveAccount Key = "tracker.gh_scope.no_active_account"
	// KeyTrackerGHScopeTokenUnverified は、gh は届いているのにトークンを検証できていない
	// ときに出る（`Failed to log in to …`）。**未ログインとは直し方が違う。**
	KeyTrackerGHScopeTokenUnverified Key = "tracker.gh_scope.token_unverified"
	// KeyTrackerGHScopeMissingScope は有効なアカウントの scope に project が無いときに出る。
	KeyTrackerGHScopeMissingScope Key = "tracker.gh_scope.missing_scope"
)

// hook を受ける socket の listen と後片付け（internal/hookserver の Start /
// removeStaleSocketFile / Close）の文言。
const (
	// KeyHookserverStartListenFailed はsocket を listen できなかったときに出る。
	KeyHookserverStartListenFailed Key = "hookserver.start.listen_failed"
	// KeyHookserverRemoveStaleSocketLstatFailed は残骸かどうかを見るための Lstat が
	// 失敗したときに出る。
	KeyHookserverRemoveStaleSocketLstatFailed Key = "hookserver.remove_stale_socket.lstat_failed"
	// KeyHookserverRemoveStaleSocketAlreadyListening は同じパスで別のプロセスが
	// 既に listen していたときに出る（continuo の二重起動）。
	KeyHookserverRemoveStaleSocketAlreadyListening Key = "hookserver.remove_stale_socket.already_listening"
	// KeyHookserverRemoveStaleSocketRemoveFailed は前回の実行が残した socket ファイルを
	// 消せなかったときに出る。
	KeyHookserverRemoveStaleSocketRemoveFailed Key = "hookserver.remove_stale_socket.remove_failed"
	// KeyStatuslineserverStartListenFailed は使用率を受ける socket（sl.sock）を listen できなかったときに出る（issue #284）。
	KeyStatuslineserverStartListenFailed Key = "statuslineserver.start.listen_failed"
	// KeyStatuslineserverRemoveStaleLstatFailed は使用率を受ける socket のパスを調べられなかったときに出る。
	KeyStatuslineserverRemoveStaleLstatFailed Key = "statuslineserver.remove_stale.lstat_failed"
	// KeyStatuslineserverRemoveStaleAlreadyListening は使用率を受ける socket に別のプロセスが listen していたときに出る。
	KeyStatuslineserverRemoveStaleAlreadyListening Key = "statuslineserver.remove_stale.already_listening"
	// KeyStatuslineserverRemoveStaleRemoveFailed は前回の実行が残した使用率の socket ファイルを消せなかったときに出る。
	KeyStatuslineserverRemoveStaleRemoveFailed Key = "statuslineserver.remove_stale.remove_failed"
	// KeyStatuslineserverAlreadyStarted は使用率を受ける socket を2回 listen しようとしたか、閉じたあとに listen しようとしたときに出る。
	KeyStatuslineserverAlreadyStarted Key = "statuslineserver.already_started"
	// KeyHookserverCloseListenerCloseFailed はsocket を閉じられなかったときに出る。
	KeyHookserverCloseListenerCloseFailed Key = "hookserver.close.listener_close_failed"
)

// 受け取った hook の JSON の解釈（internal/hookserver の decodeEvent）の文言。
const (
	// KeyHookserverDecodeEventNotObject はトップレベルが JSON のオブジェクトで
	// なかったときに出る。
	KeyHookserverDecodeEventNotObject Key = "hookserver.decode_event.not_object"
)

// 逃がし先の読み戻し（internal/hookserver の pendingDirs / scanPendingDir /
// readPendingFile）の文言。
//
// **not_regular_file と too_large は隔離の理由として broken へ記録される。**
const (
	// KeyHookserverPendingDirsIssuesDirUnreadable は逃がし先の親ディレクトリ（issues）を
	// 読めなかったときに出る。
	KeyHookserverPendingDirsIssuesDirUnreadable Key = "hookserver.pending_dirs.issues_dir_unreadable"
	// KeyHookserverPendingNotRegularFile は逃がし先に通常ファイルでないものがあったときに出る。
	KeyHookserverPendingNotRegularFile Key = "hookserver.pending.not_regular_file"
	// KeyHookserverReadPendingFileTooLarge は逃がし先のファイルが1件の上限より大きく、
	// 読まずに隔離したときに出る。
	KeyHookserverReadPendingFileTooLarge Key = "hookserver.read_pending_file.too_large"
)

// `continuo hook` が hook を転送しきれなかったときの文言（internal/hookclient の Forward）。
const (
	// KeyHookclientForwardNoPendingDir はsocket へ転送できず、逃がし先も
	// 指定されていなかったときに出る。
	KeyHookclientForwardNoPendingDir Key = "hookclient.forward.no_pending_dir"
	// KeyHookclientForwardSpillFailed はsocket へ転送できず、逃がし先へも書けなかったときに出る。
	KeyHookclientForwardSpillFailed Key = "hookclient.forward.spill_failed"
)

// `continuo hook` の標準入力の読み取りと1行への組み立て（internal/hookclient の
// readInput / truncatedLine / compactLine）の文言。
const (
	// KeyHookclientReadInputReadFailed は標準入力そのものを読めなかったときに出る。
	KeyHookclientReadInputReadFailed Key = "hookclient.read_input.read_failed"
	// KeyHookclientTruncatedLineHeadUnreadable は上限を超えた入力の先頭も
	// JSON として読めなかったときに出る。
	KeyHookclientTruncatedLineHeadUnreadable Key = "hookclient.truncated_line.head_unreadable"
	// KeyHookclientTruncatedLineNotObject は上限を超えた入力が JSON のオブジェクトで
	// 始まっていなかったときに出る。
	KeyHookclientTruncatedLineNotObject Key = "hookclient.truncated_line.not_object"
	// KeyHookclientTruncatedLineNoFields は上限を超えた入力の先頭から hook の項目を
	// 1つも拾えなかったときに出る。
	KeyHookclientTruncatedLineNoFields Key = "hookclient.truncated_line.no_fields"
	// KeyHookclientTruncatedLineMarshalFailed は拾い直した項目を1行の JSON へ
	// 組み立てられなかったときに出る。
	KeyHookclientTruncatedLineMarshalFailed Key = "hookclient.truncated_line.marshal_failed"
	// KeyHookclientCompactLineUnmarshalFailed は標準入力を hook の JSON として
	// 解釈できなかったときに出る。
	KeyHookclientCompactLineUnmarshalFailed Key = "hookclient.compact_line.unmarshal_failed"
	// KeyHookclientCompactLineNotObject は標準入力のトップレベルが JSON の
	// オブジェクトでなかったときに出る。
	KeyHookclientCompactLineNotObject Key = "hookclient.compact_line.not_object"
	// KeyHookclientCompactLineCompactFailed は標準入力の JSON を1行に詰められなかったときに出る。
	KeyHookclientCompactLineCompactFailed Key = "hookclient.compact_line.compact_failed"
)

// `continuo hook` から hook 受け口の socket への転送（internal/hookclient の sendToSocket）の文言。
const (
	// KeyHookclientSendToSocketPathEmpty は --socket が指定されていないときに出る。
	KeyHookclientSendToSocketPathEmpty Key = "hookclient.send_to_socket.path_empty"
	// KeyHookclientSendToSocketDialFailed はsocket へ接続できなかったときに出る。
	KeyHookclientSendToSocketDialFailed Key = "hookclient.send_to_socket.dial_failed"
	// KeyHookclientSendToSocketDeadlineFailed は書き込みの期限を設定できなかったときに出る。
	KeyHookclientSendToSocketDeadlineFailed Key = "hookclient.send_to_socket.deadline_failed"
	// KeyHookclientSendToSocketWriteFailed はsocket へ書き込めなかったときに出る。
	KeyHookclientSendToSocketWriteFailed Key = "hookclient.send_to_socket.write_failed"
)

// `continuo hook` の逃がし先への書き出し（internal/hookclient の spill /
// checkPendingCapacity）の文言。
const (
	// KeyHookclientSpillDirNotAbsolute は --pending-dir が絶対パスでないときに出る。
	KeyHookclientSpillDirNotAbsolute Key = "hookclient.spill.dir_not_absolute"
	// KeyHookclientSpillMkdirFailed は逃がし先のディレクトリを作れなかったときに出る。
	KeyHookclientSpillMkdirFailed Key = "hookclient.spill.mkdir_failed"
	// KeyHookclientSpillCreateFailed は書き込み中のファイル（.json.tmp）を
	// 作れなかったときに出る。
	KeyHookclientSpillCreateFailed Key = "hookclient.spill.create_failed"
	// KeyHookclientSpillWriteFailed は書き込み中のファイルへ書けなかったときに出る。
	KeyHookclientSpillWriteFailed Key = "hookclient.spill.write_failed"
	// KeyHookclientSpillRenameFailed は書き込み中のファイルを最終的な名前へ
	// 変えられなかったときに出る。
	KeyHookclientSpillRenameFailed Key = "hookclient.spill.rename_failed"
	// KeyHookclientSpillNameConflict はファイル名が続けてぶつかり、
	// 空きを見つけられなかったときに出る。
	KeyHookclientSpillNameConflict Key = "hookclient.spill.name_conflict"
	// KeyHookclientCheckPendingCapacityLimitReached は逃がし先が上限に達していて
	// これ以上書かないときに出る。
	KeyHookclientCheckPendingCapacityLimitReached Key = "hookclient.check_pending_capacity.limit_reached"
)

// 枠の判定に使う usage API の読み取り（internal/ratelimit）のエラーの文言。
const (
	// KeyRatelimitNewReaderHomeDirFailed は資格情報のファイルを探すための
	// ホームディレクトリを取得できなかったときに出る。
	KeyRatelimitNewReaderHomeDirFailed Key = "ratelimit.new_reader.home_dir_failed"

	// KeyRatelimitCredentialsFileNotExist は `token_source: claude_credentials` を
	// 選んだのに資格情報のファイルが無いときの警告である。
	// **起動は止めない**（設計 3-27）。代わりに、どう直せばよいかを必ず添える。
	KeyRatelimitCredentialsFileNotExist Key = "ratelimit.credentials_file.not_exist"

	// KeyRatelimitCredentialsRemedyKeychain は macOS での直し方である
	// （資格情報は Keychain にあるので `token_source: keychain` へ変える）。
	KeyRatelimitCredentialsRemedyKeychain Key = "ratelimit.credentials.remedy_keychain"

	// KeyRatelimitCredentialsRemedyEnv は macOS 以外での直し方である
	// （`token_source: env` にして環境変数から読む）。
	KeyRatelimitCredentialsRemedyEnv Key = "ratelimit.credentials.remedy_env"

	// KeyRatelimitFetchNoWindows は usage API が 200 を返したのに、session も weekly_all も
	// 無かったときに出る（誤りとして扱い、statusline取得へ切り替える。issue #284）。
	KeyRatelimitFetchNoWindows Key = "ratelimit.fetch.no_windows"
	// KeyRatelimitFetchRateLimited は usage API が 429 を返したときに出る（Retry-After を添える）。
	KeyRatelimitFetchRateLimited Key = "ratelimit.fetch.rate_limited"
	// KeyRatelimitFetchRequestBuildFailed はusage API のリクエストを組み立てられなかったときに出る。
	KeyRatelimitFetchRequestBuildFailed Key = "ratelimit.fetch.request_build_failed"
	// KeyRatelimitFetchRequestFailed はusage API へ接続できなかったときに出る。
	KeyRatelimitFetchRequestFailed Key = "ratelimit.fetch.request_failed"
	// KeyRatelimitFetchBodyReadFailed はusage API の応答の本文を読めなかったときに出る。
	KeyRatelimitFetchBodyReadFailed Key = "ratelimit.fetch.body_read_failed"
	// KeyRatelimitFetchUnexpectedStatus はusage API が 200 以外を返したときに出る。
	KeyRatelimitFetchUnexpectedStatus Key = "ratelimit.fetch.unexpected_status"
	// KeyRatelimitFetchParseFailed はusage API の応答を JSON として解析できなかったときに出る。
	KeyRatelimitFetchParseFailed Key = "ratelimit.fetch.parse_failed"
)

// 枠の判定に使う資格情報の取り出し（internal/ratelimit の token /
// tokenFromCredentialsFile）の文言。
//
// **どれも先頭の %w に ErrNoCredentials を渡す**（errors.Is の切り分けを保つため）。
const (
	// KeyRatelimitTokenEnvNameEmpty はrate_limit.token_env が空のときに出る。
	KeyRatelimitTokenEnvNameEmpty Key = "ratelimit.token.env_name_empty"
	// KeyRatelimitTokenEnvValueEmpty は資格情報を読む環境変数が空のときに出る。
	KeyRatelimitTokenEnvValueEmpty Key = "ratelimit.token.env_value_empty"
	// KeyRatelimitCredentialsFileHomeDirUnknown は資格情報のファイルの置き場所を
	// 決められないときに出る。
	KeyRatelimitCredentialsFileHomeDirUnknown Key = "ratelimit.credentials_file.home_dir_unknown"
	// KeyRatelimitCredentialsFileReadFailed は資格情報のファイルを読めなかったときに出る。
	KeyRatelimitCredentialsFileReadFailed Key = "ratelimit.credentials_file.read_failed"
	// KeyRatelimitCredentialsFileNotRegularFile は資格情報のファイルが通常のファイルで
	// なかったときに出る（symlink は辿らない）。
	KeyRatelimitCredentialsFileNotRegularFile Key = "ratelimit.credentials_file.not_regular_file"
	// KeyRatelimitCredentialsFileParseFailed は資格情報のファイルを JSON として
	// 解析できなかったときに出る。
	KeyRatelimitCredentialsFileParseFailed Key = "ratelimit.credentials_file.parse_failed"
	// KeyRatelimitCredentialsFileAccessTokenMissing は資格情報のファイルに
	// claudeAiOauth.accessToken が無いときに出る。
	KeyRatelimitCredentialsFileAccessTokenMissing Key = "ratelimit.credentials_file.access_token_missing"
)

// 枠の判定に使う資格情報を macOS の Keychain から読むとき（internal/ratelimit の
// tokenFromKeychain / ProbeKeychain）の文言。
//
// **どれも先頭の %w に ErrNoCredentials を渡す**（errors.Is の切り分けを保つため）。
// **どれにも読み取った値そのものを載せない。**
const (
	// KeyRatelimitKeychainBinaryNotFound はKeychain を読むコマンドが PATH に無いときに出る。
	KeyRatelimitKeychainBinaryNotFound Key = "ratelimit.keychain.binary_not_found"
	// KeyRatelimitKeychainTimeout は期限内にコマンドが返らなかったときに出る。
	KeyRatelimitKeychainTimeout Key = "ratelimit.keychain.timeout"
	// KeyRatelimitKeychainCanceled は呼び出し側がコマンドの実行を打ち切ったときに出る。
	KeyRatelimitKeychainCanceled Key = "ratelimit.keychain.canceled"
	// KeyRatelimitKeychainRunFailed はコマンドが異常終了したときに出る。
	KeyRatelimitKeychainRunFailed Key = "ratelimit.keychain.run_failed"
	// KeyRatelimitKeychainParseFailed はKeychain の中身を JSON として解析できなかったときに出る。
	KeyRatelimitKeychainParseFailed Key = "ratelimit.keychain.parse_failed"
	// KeyRatelimitKeychainOauthMissing はKeychain の中身に claudeAiOauth が無いときに出る。
	KeyRatelimitKeychainOauthMissing Key = "ratelimit.keychain.oauth_missing"
	// KeyRatelimitKeychainAccessTokenMissing はKeychain の中身に
	// claudeAiOauth.accessToken が無いときに出る。
	KeyRatelimitKeychainAccessTokenMissing Key = "ratelimit.keychain.access_token_missing"
)

// 枠の判定の番兵エラー（internal/ratelimit の ErrNoCredentials / ErrKeychainTimeout /
// ErrKeychainCanceled）の文言。
//
// **番兵は package の変数なので、文言を errors.New に埋め込むと言語を決める前に固まる。**
// **引くのは Error() が呼ばれたときである**（internal/ratelimit の lazyError）。
//
// **ErrNoCredentials は上の credentials_file.* / keychain.* の先頭の %w に入る。**
// **`continuo doctor` の `credentials` の行にそのまま出る。**
const (
	// KeyRatelimitErrNoCredentials は枠の判定に使う資格情報を取れなかったことを表す。
	KeyRatelimitErrNoCredentials Key = "ratelimit.err.no_credentials"
	// KeyRatelimitErrKeychainTimeout は Keychain の読み取りが期限内に終わらなかったことを表す。
	KeyRatelimitErrKeychainTimeout Key = "ratelimit.err.keychain_timeout"
	// KeyRatelimitErrKeychainCanceled は Keychain の読み取りを打ち切ったことを表す。
	KeyRatelimitErrKeychainCanceled Key = "ratelimit.err.keychain_canceled"
)

// HTTP ダッシュボード（internal/server）の起動と停止のエラーの文言。
//
// **画面に並べる語は dashboard.* にある。**ここにあるのは、待ち受けの開始と停止、
// および応答の書き出しが失敗したときのものである。
const (
	// KeyServerNewPortOutOfRange はserver.port が 0〜65535 の外だったときに出る。
	KeyServerNewPortOutOfRange Key = "server.new.port_out_of_range"
	// KeyServerStartListenFailed は待ち受けを開始できなかったときに出る（ポートの重複など）。
	KeyServerStartListenFailed Key = "server.start.listen_failed"
	// KeyServerCloseShutdownFailed は待ち受けを閉じられなかったときに出る。
	KeyServerCloseShutdownFailed Key = "server.close.shutdown_failed"
	// KeyServerWriteJSONEncodeFailed は写しを JSON で書き出せなかったときに出る。
	KeyServerWriteJSONEncodeFailed Key = "server.write_json.encode_failed"
)

// ファイルの読み書きそのもの（internal/scaffold / internal/atomicfile）の失敗の文言。
//
// **`continuo init` と `continuo setup` の両方が同じ文言を使う。**
// 読む・確かめる・書く・閉じる・作るの5つは、どちらの経路でも同じ失敗である。
//
// **文言にファイルの名前を埋め込んではならない。**同じ経路を WORKFLOW.md と
// `<起動したディレクトリ>/.continuo_state/issues/<スラグ>/settings.json` が通るので、埋め込むと落ちた当の
// ファイルとは別のファイルを名乗る。**呼ぶ側が filepath.Base(path) を1つ目の引数として渡す。**
const (
	// KeyScaffoldFileReadFailed はWORKFLOW.md を読み込めなかったときに出る。
	KeyScaffoldFileReadFailed Key = "scaffold.file.read_failed"
	// KeyScaffoldFileStatFailed は書き出す先の有無を確かめられなかったときに出る。
	KeyScaffoldFileStatFailed Key = "scaffold.file.stat_failed"
	// KeyScaffoldFileWriteFailed は書き出す先へ書き込めなかったときに出る。
	KeyScaffoldFileWriteFailed Key = "scaffold.file.write_failed"
	// KeyScaffoldFileCloseFailed は書き出す先を閉じられなかったときに出る。
	KeyScaffoldFileCloseFailed Key = "scaffold.file.close_failed"
	// KeyScaffoldFileCreateFailed は書き出す先を作成できなかったときに出る。
	KeyScaffoldFileCreateFailed Key = "scaffold.file.create_failed"
)

// 書き出す先のディレクトリを決める処理（internal/scaffold の resolveTarget / resolveDir）の文言。
const (
	// KeyScaffoldDirStatFailed は指定されたディレクトリの有無を確かめられなかったときに出る。
	KeyScaffoldDirStatFailed Key = "scaffold.dir.stat_failed"
	// KeyScaffoldDirEvalSymlinksFailed はディレクトリの symlink を辿れなかったときに出る。
	KeyScaffoldDirEvalSymlinksFailed Key = "scaffold.dir.eval_symlinks_failed"
	// KeyScaffoldDirGetwdFailed はいまいるディレクトリを取得できなかったときに出る。
	KeyScaffoldDirGetwdFailed Key = "scaffold.dir.getwd_failed"
	// KeyScaffoldDirAbsFailed は渡されたパスを絶対パスへ直せなかったときに出る。
	KeyScaffoldDirAbsFailed Key = "scaffold.dir.abs_failed"
)

// `continuo init` が雛形を書き出すとき（internal/scaffold の openError）の文言。
//
// **「ファイルの名前」「絶対パス」の順に2つの値を取る。**
// **番兵 ErrSymlink の文言は繋がない。**番兵は package の変数1つで、書き出す先の名前を
// 持てないので、そこにファイルの名前を書くと別のファイルが落ちたときにそちらを名乗る。
// **errors.Is の切り分けは、internal/scaffold の symlinkError が Unwrap で保つ。**
const (
	// KeyScaffoldWriteSymlinkNotFollowed は書き出す先が symlink で、辿らずに止めたときに出る。
	KeyScaffoldWriteSymlinkNotFollowed Key = "scaffold.write.symlink_not_followed"
)

// `continuo init` が書き出す WORKFLOW.md の本文へ入れる文言。
//
// **これだけは、画面に出す文言ではない。**エージェントへ送られる指示そのものである。
// **それでも資源に置く。**言語ごとに1本ずつ持たせたいものであり、
// **`language` の設定に連動させる**（issue #187 で人間が決めた）。
const (
	// KeyScaffoldWorkflowWriteLanguage は `### 書く言語` の節へ書く1行である。
	//
	// **その言語で読み書きする人へ向けた、その言語での指示にする。**
	// 訳ではなく、その言語の利用者にとって自然な指示を書くこと。
	KeyScaffoldWorkflowWriteLanguage Key = "scaffold.workflow.write_language"
)

// 既にあるファイルを差し替えで書き換えるとき（internal/scaffold の statTarget と
// internal/atomicfile の Write）の文言。
//
// **temp_create_failed から rename_failed までの5つは internal/atomicfile が使う。**
// `continuo setup` の書き換えだけでなく、`continuo init --force` と
// issue ごとの settings.json の書き出しからも出る。**文言は WORKFLOW.md を名指ししているが、
// キーを増やさないことを優先している**（設計 3-59）。
//
// **not_regular_file は先頭の %w に ErrNotFound を渡す**（errors.Is の切り分けを保つため）。
// **symlink_not_followed は「ファイルの名前」「絶対パス」の順に2つの値を取り、番兵の文言を
// 繋がない。**切り分けは internal/scaffold の symlinkError が Unwrap で保つ。
const (
	// KeyScaffoldUpdateSymlinkNotFollowed は書き換える先が symlink で、辿らずに止めたときに出る。
	KeyScaffoldUpdateSymlinkNotFollowed Key = "scaffold.update.symlink_not_followed"
	// KeyScaffoldUpdateNotRegularFile は書き換える先が通常のファイルではなかったときに出る。
	KeyScaffoldUpdateNotRegularFile Key = "scaffold.update.not_regular_file"
	// KeyScaffoldUpdateTempCreateFailed は不可分に書き換えるための一時ファイルを作れなかったときに出る。
	KeyScaffoldUpdateTempCreateFailed Key = "scaffold.update.temp_create_failed"
	// KeyScaffoldUpdateChmodFailed は一時ファイルに元の権限を設定できなかったときに出る。
	KeyScaffoldUpdateChmodFailed Key = "scaffold.update.chmod_failed"
	// KeyScaffoldUpdateSyncFailed は一時ファイルをディスクへ書き出せなかったときに出る。
	KeyScaffoldUpdateSyncFailed Key = "scaffold.update.sync_failed"
	// KeyScaffoldUpdateRenameFailed は一時ファイルで書き換える先を置き換えられなかったときに出る。
	KeyScaffoldUpdateRenameFailed Key = "scaffold.update.rename_failed"
)

// 雛形にあって WORKFLOW.md に書かれていないキーを探す処理（internal/scaffold の MissingKeys）の文言。
const (
	// KeyScaffoldMissingKeysNoFrontMatter はWORKFLOW.md から front matter を切り出せなかったときに出る。
	KeyScaffoldMissingKeysNoFrontMatter Key = "scaffold.missing_keys.no_front_matter"
	// KeyScaffoldMissingKeysTemplateBroken は雛形そのものから front matter を切り出せなかったときに出る。
	KeyScaffoldMissingKeysTemplateBroken Key = "scaffold.missing_keys.template_broken"
)

// gh コマンドの実行（internal/scaffold の RunGH）の文言。
const (
	// KeyScaffoldGHRunFailed はgh の実行に失敗し、標準エラー出力が空だったときに出る。
	KeyScaffoldGHRunFailed Key = "scaffold.gh.run_failed"
	// KeyScaffoldGHRunFailedWithStderr はgh の実行に失敗し、標準エラー出力があったときに出る。
	KeyScaffoldGHRunFailedWithStderr Key = "scaffold.gh.run_failed_with_stderr"
	// KeyScaffoldGHNotFound はgh そのものが PATH に無いことを表す番兵エラーの文言である。
	KeyScaffoldGHNotFound Key = "scaffold.gh.not_found"
)

// `continuo init` と `continuo setup` の番兵エラー（internal/scaffold）の文言。
//
// **番兵は package の変数なので、文言を errors.New に埋め込むと言語を決める前に固まる。**
// **引くのは Error() が呼ばれたときである**（i18n.Sentinel）。
//
// **`continuo init` の出力にそのまま出る。**存在しないディレクトリを渡したときの
// 1行がこれである。
const (
	// KeyScaffoldErrAlreadyExists は書き出す先に既に WORKFLOW.md があるときに出る。
	KeyScaffoldErrAlreadyExists Key = "scaffold.err.already_exists"
	// KeyScaffoldErrDirNotFound は指定されたディレクトリが無いときに出る。
	KeyScaffoldErrDirNotFound Key = "scaffold.err.dir_not_found"
	// KeyScaffoldErrNotADirectory は指定されたパスがディレクトリでないときに出る。
	KeyScaffoldErrNotADirectory Key = "scaffold.err.not_a_directory"
	// KeyScaffoldErrSymlink は書き出す先が symlink だったときの番兵の文言である。
	//
	// **画面には出ない。**出る文言は KeyScaffoldWriteSymlinkNotFollowed と
	// KeyScaffoldUpdateSymlinkNotFollowed が組み立てる。ここに特定のファイルの名前を
	// 書いてはならない（番兵は2枚のどちらからも返る）。
	KeyScaffoldErrSymlink Key = "scaffold.err.symlink"
	// KeyScaffoldErrNotFound は書き換える先に WORKFLOW.md が無いときに出る。
	KeyScaffoldErrNotFound Key = "scaffold.err.not_found"
	// KeyScaffoldErrKeysNotFound は書き換える対象のキーが無いときに出る。
	KeyScaffoldErrKeysNotFound Key = "scaffold.err.keys_not_found"
	// KeyScaffoldErrStatusesIncomplete は5つの役割のどれかが空のまま渡されたときに出る。
	KeyScaffoldErrStatusesIncomplete Key = "scaffold.err.statuses_incomplete"
	// KeyScaffoldErrKeysNotRewritable はキーの値が下の行にぶら下がっているときに出る。
	KeyScaffoldErrKeysNotRewritable Key = "scaffold.err.keys_not_rewritable"
	// KeyScaffoldErrHostInvalid は WORKFLOW.md の tracker.provider.host の行が、ホスト名として受け付けられない形のときに出る（設計 3-86）。
	KeyScaffoldErrHostInvalid Key = "scaffold.err.host_invalid"
	// KeyScaffoldErrWouldBreakConfig は書き換えると front matter を読めなくなるときに出る。
	KeyScaffoldErrWouldBreakConfig Key = "scaffold.err.would_break_config"
)

// `continuo init` が gh から値を引いて雛形を埋めるとき（internal/scaffold の Detect）の文言。
//
// **これは画面に出る文言である。**埋めた根拠（Reason）と、埋められなかったときに
// 人が何をすればよいか（Advice）の2種類しかない。**どちらも `continuo init` の出力に
// そのまま並ぶ。**
const (
	// KeyScaffoldDetectGHNotFound はgh コマンドそのものが見つからなかったときに出る。
	//
	// **owner・カンバンの番号・リポジトリの一覧の3か所から出る。**同じ状況なので文言も1つにする。
	KeyScaffoldDetectGHNotFound Key = "scaffold.detect.gh_not_found"
	// KeyScaffoldDetectAdviceProjectScope はカンバンを読む権限が足りないときの案内である。
	//
	// **カンバンの候補とリポジトリの一覧の2か所から出る。**
	KeyScaffoldDetectAdviceProjectScope Key = "scaffold.detect.advice_project_scope"

	// KeyScaffoldDetectOwnerFromFlag はowner を `--owner` で渡されたときに出る。
	KeyScaffoldDetectOwnerFromFlag Key = "scaffold.detect.owner.from_flag"
	// KeyScaffoldDetectOwnerAPIEmpty は`gh api user` が空を返したときに出る。
	KeyScaffoldDetectOwnerAPIEmpty Key = "scaffold.detect.owner.api_empty"
	// KeyScaffoldDetectOwnerAPIInvalid は`gh api user` が返した名前が owner として受け付けられないときに出る。
	KeyScaffoldDetectOwnerAPIInvalid Key = "scaffold.detect.owner.api_invalid"
	// KeyScaffoldDetectOwnerAPILogin はowner を `gh api user` のログイン名で埋めたときに出る。
	KeyScaffoldDetectOwnerAPILogin Key = "scaffold.detect.owner.api_login"
	// KeyScaffoldDetectOwnerGHFailed はgh を実行できたが値を取れなかったときに出る。
	KeyScaffoldDetectOwnerGHFailed Key = "scaffold.detect.owner.gh_failed"
	// KeyScaffoldDetectOwnerFollowedBoard は見つかったカンバンの持ち主に owner を合わせ直したときに出る。
	KeyScaffoldDetectOwnerFollowedBoard Key = "scaffold.detect.owner.followed_board"
	// KeyScaffoldDetectOwnerAdviceLogin はgh を入れてログインし直す案内である。
	KeyScaffoldDetectOwnerAdviceLogin Key = "scaffold.detect.owner.advice_login"
	// KeyScaffoldDetectOwnerAdviceFlag は`--owner` で直接指定する案内である。
	KeyScaffoldDetectOwnerAdviceFlag Key = "scaffold.detect.owner.advice_flag"
	// KeyScaffoldDetectAdviceHostFlag は、接続先が違うなら --host で指定できることを案内する（設計 3-86）。
	KeyScaffoldDetectAdviceHostFlag Key = "scaffold.detect.advice_host_flag"
	// KeyScaffoldDetectOwnerAdviceWhere はURL のどの位置が owner なのかを示す案内である。
	KeyScaffoldDetectOwnerAdviceWhere Key = "scaffold.detect.owner.advice_where"

	// KeyScaffoldDetectProjectFromFlag はカンバンの番号を `--project` で渡されたときに出る。
	KeyScaffoldDetectProjectFromFlag Key = "scaffold.detect.project.from_flag"
	// KeyScaffoldDetectProjectNoOwner はowner が決まらず、カンバンの候補を引けなかったときに出る。
	KeyScaffoldDetectProjectNoOwner Key = "scaffold.detect.project.no_owner"
	// KeyScaffoldDetectProjectListFailed は`gh project list` が失敗したときに出る。
	KeyScaffoldDetectProjectListFailed Key = "scaffold.detect.project.list_failed"
	// KeyScaffoldDetectProjectNone は探した owner のどこにもカンバンが無かったときに出る。
	KeyScaffoldDetectProjectNone Key = "scaffold.detect.project.none"
	// KeyScaffoldDetectProjectSingle は候補が1件だけで、そのまま埋めたときに出る。
	KeyScaffoldDetectProjectSingle Key = "scaffold.detect.project.single"
	// KeyScaffoldDetectProjectMultiple は候補が複数あり、選ばずに一覧を出したときに出る。
	KeyScaffoldDetectProjectMultiple Key = "scaffold.detect.project.multiple"
	// KeyScaffoldDetectProjectAdviceOwnerFirst は先に owner を決める案内である。
	KeyScaffoldDetectProjectAdviceOwnerFirst Key = "scaffold.detect.project.advice_owner_first"
	// KeyScaffoldDetectProjectAdviceFlag は`--project` で直接指定する案内である。
	KeyScaffoldDetectProjectAdviceFlag Key = "scaffold.detect.project.advice_flag"
	// KeyScaffoldDetectProjectAdviceCreate はカンバンの作り方の案内である。
	KeyScaffoldDetectProjectAdviceCreate Key = "scaffold.detect.project.advice_create"
	// KeyScaffoldDetectProjectAdviceOtherOwner はカンバンが別の user / organization にある場合の案内である。
	KeyScaffoldDetectProjectAdviceOtherOwner Key = "scaffold.detect.project.advice_other_owner"
	// KeyScaffoldDetectProjectAdviceRerun はカンバンを作ったあとに実行し直す案内である。
	KeyScaffoldDetectProjectAdviceRerun Key = "scaffold.detect.project.advice_rerun"
	// KeyScaffoldDetectProjectAdvicePick は候補から1つを選んで実行し直す案内である。
	KeyScaffoldDetectProjectAdvicePick Key = "scaffold.detect.project.advice_pick"
	// KeyScaffoldDetectProjectAdvicePickOwner は候補が別の owner のものだった場合の案内である。
	KeyScaffoldDetectProjectAdvicePickOwner Key = "scaffold.detect.project.advice_pick_owner"

	// KeyScaffoldDetectRepositoriesNoOwnerOrProject はowner かカンバンの番号が決まらず、一覧を引けなかったときに出る。
	KeyScaffoldDetectRepositoriesNoOwnerOrProject Key = "scaffold.detect.repositories.no_owner_or_project"
	// KeyScaffoldDetectRepositoriesItemListFailed は`gh project item-list` が失敗したときに出る。
	KeyScaffoldDetectRepositoriesItemListFailed Key = "scaffold.detect.repositories.item_list_failed"
	// KeyScaffoldDetectRepositoriesItemListUnparsable は`gh project item-list` の出力を解釈できなかったときに出る。
	KeyScaffoldDetectRepositoriesItemListUnparsable Key = "scaffold.detect.repositories.item_list_unparsable"
	// KeyScaffoldDetectRepositoriesNoIssue はカンバンにリポジトリの issue が1件も載っていなかったときに出る。
	KeyScaffoldDetectRepositoriesNoIssue Key = "scaffold.detect.repositories.no_issue"
	// KeyScaffoldDetectRepositoriesListed はカンバンから拾ったリポジトリを並べたときに出る。
	KeyScaffoldDetectRepositoriesListed Key = "scaffold.detect.repositories.listed"
	// KeyScaffoldDetectRepositoriesAdviceDecideFirst はowner とカンバンの番号を先に決める案内である。
	KeyScaffoldDetectRepositoriesAdviceDecideFirst Key = "scaffold.detect.repositories.advice_decide_first"
	// KeyScaffoldDetectRepositoriesAdviceWriteByHandOptional は手で書いてもよいことを伝える案内である。
	KeyScaffoldDetectRepositoriesAdviceWriteByHandOptional Key = "scaffold.detect.repositories.advice_write_by_hand_optional"
	// KeyScaffoldDetectRepositoriesAdviceWriteOwnerRepoOptional はowner/repo を手で書いてもよいことを伝える案内である。
	KeyScaffoldDetectRepositoriesAdviceWriteOwnerRepoOptional Key = "scaffold.detect.repositories.advice_write_owner_repo_optional"
	// KeyScaffoldDetectRepositoriesAdviceWriteOwnerRepo はowner/repo を手で書く案内である。
	KeyScaffoldDetectRepositoriesAdviceWriteOwnerRepo Key = "scaffold.detect.repositories.advice_write_owner_repo"
	// KeyScaffoldDetectRepositoriesAdviceWriteWanted は信頼させたいリポジトリを手で書く案内である。
	KeyScaffoldDetectRepositoriesAdviceWriteWanted Key = "scaffold.detect.repositories.advice_write_wanted"
	// KeyScaffoldDetectRepositoriesAdviceRemoveUnneeded は要らない行を消させる案内である。
	KeyScaffoldDetectRepositoriesAdviceRemoveUnneeded Key = "scaffold.detect.repositories.advice_remove_unneeded"
	// KeyScaffoldDetectRepositoriesAdviceDryRun は`continuo trust --dry-run` で確かめさせる案内である。
	KeyScaffoldDetectRepositoriesAdviceDryRun Key = "scaffold.detect.repositories.advice_dry_run"
	// KeyScaffoldDetectRepositoriesAdviceTruncated はカンバンの項目を打ち切って読んだことを伝える案内である。
	KeyScaffoldDetectRepositoriesAdviceTruncated Key = "scaffold.detect.repositories.advice_truncated"
)

// カンバンの Status フィールドを読む処理（internal/setup の FetchStatusField）の文言。
//
// **field_not_single_select と field_not_found は先頭の %w に ErrStatusFieldNotFound を渡す**
// （errors.Is の切り分けを保つため）。
const (
	// KeySetupBoardOwnerMissing はカンバンの owner が決まっていないときに出る。
	KeySetupBoardOwnerMissing Key = "setup.board.owner_missing"
	// KeySetupBoardProjectNumberMissing はカンバンの番号が決まっていないときに出る。
	KeySetupBoardProjectNumberMissing Key = "setup.board.project_number_missing"
	// KeySetupBoardFieldListUnparsable は`gh project field-list` の出力を解釈できなかったときに出る。
	KeySetupBoardFieldListUnparsable Key = "setup.board.field_list_unparsable"
	// KeySetupBoardFieldNotSingleSelect は名前は合っていても single-select でなかったときに出る。
	KeySetupBoardFieldNotSingleSelect Key = "setup.board.field_not_single_select"
	// KeySetupBoardFieldNotFound はその名前のフィールドがカンバンに無かったときに出る。
	KeySetupBoardFieldNotFound Key = "setup.board.field_not_found"
)

// `continuo trust` が `~/.claude.json` を読み書きするときの文言（internal/trust）。
const (
	// KeyTrustParseOrderedObjectInvalidJSON は `~/.claude.json` を JSON として読めなかったときに出る。
	KeyTrustParseOrderedObjectInvalidJSON Key = "trust.parse_ordered_object.invalid_json"
	// KeyTrustParseOrderedObjectNotObject はトップレベルが JSON のオブジェクトでなかったときに出る。
	KeyTrustParseOrderedObjectNotObject Key = "trust.parse_ordered_object.not_object"
	// KeyTrustParseOrderedObjectKeyUnreadable はオブジェクトのキーを読み取れなかったときに出る。
	KeyTrustParseOrderedObjectKeyUnreadable Key = "trust.parse_ordered_object.key_unreadable"
	// KeyTrustParseOrderedObjectKeyNotString はオブジェクトのキーが文字列でなかったときに出る。
	KeyTrustParseOrderedObjectKeyNotString Key = "trust.parse_ordered_object.key_not_string"
	// KeyTrustParseOrderedObjectValueUnreadable はキーに対応する値を読み取れなかったときに出る。
	KeyTrustParseOrderedObjectValueUnreadable Key = "trust.parse_ordered_object.value_unreadable"
	// KeyTrustParseOrderedObjectObjectNotClosed はオブジェクトの閉じ括弧まで読み切れなかったときに出る。
	KeyTrustParseOrderedObjectObjectNotClosed Key = "trust.parse_ordered_object.object_not_closed"
	// KeyTrustMarshalIndentKeyEncodeFailed は書き戻すときにキーを JSON の文字列へ直せなかったときに出る。
	KeyTrustMarshalIndentKeyEncodeFailed Key = "trust.marshal_indent.key_encode_failed"
	// KeyTrustMarshalIndentValueIndentFailed は書き戻すときに値を字下げつきで並べ直せなかったときに出る。
	KeyTrustMarshalIndentValueIndentFailed Key = "trust.marshal_indent.value_indent_failed"
	// KeyTrustRunGitToplevelRunFailed は git を実行できなかった・非 0 で終わったときに出る（標準エラー出力が空の場合）。
	KeyTrustRunGitToplevelRunFailed Key = "trust.run_git_toplevel.run_failed"
	// KeyTrustRunGitToplevelRunFailedWithStderr は同じときに、git の標準エラー出力を添えて出る。
	KeyTrustRunGitToplevelRunFailedWithStderr Key = "trust.run_git_toplevel.run_failed_with_stderr"
	// KeyTrustRunGitToplevelEmptyOutput は git が 0 で終わったのに何も返さなかったときに出る。
	KeyTrustRunGitToplevelEmptyOutput Key = "trust.run_git_toplevel.empty_output"
	// KeyTrustOptionsHomeDirNotAbsolute は Plan / Apply に渡されたホームディレクトリが絶対パスでないときに出る。
	KeyTrustOptionsHomeDirNotAbsolute Key = "trust.options.home_dir_not_absolute"
	// KeyTrustApplyProjectsMarshalFailed は projects を JSON へ組み立て直せなかったときに出る。
	KeyTrustApplyProjectsMarshalFailed Key = "trust.apply.projects_marshal_failed"
	// KeyTrustApplyRootMarshalFailed はトップレベル全体を JSON へ組み立て直せなかったときに出る。
	KeyTrustApplyRootMarshalFailed Key = "trust.apply.root_marshal_failed"
	// KeyTrustApplyReplaceFailed は書き換えた中身でファイルを置き換えられなかったときに出る（バックアップの場所を添える）。
	KeyTrustApplyReplaceFailed Key = "trust.apply.replace_failed"
	// KeyTrustProjectsObjectUnparsable は projects がオブジェクトとして読めなかったときに出る。
	KeyTrustProjectsObjectUnparsable Key = "trust.projects_object.unparsable"
	// KeyTrustMarkTrustedEntryMarshalFailed は新しく足す1件の記述を組み立てられなかったときに出る。
	KeyTrustMarkTrustedEntryMarshalFailed Key = "trust.mark_trusted.entry_marshal_failed"
	// KeyTrustMarkTrustedEntryUnparsable は既にある1件の記述がオブジェクトとして読めなかったときに出る。
	KeyTrustMarkTrustedEntryUnparsable Key = "trust.mark_trusted.entry_unparsable"
	// KeyTrustMarkTrustedFlagNotBool は信頼の承認を表すキーの値が真偽値でなかったときに出る。
	KeyTrustMarkTrustedFlagNotBool Key = "trust.mark_trusted.flag_not_bool"
	// KeyTrustMarkTrustedEntryRemarshalFailed は既にある1件の記述を組み立て直せなかったときに出る。
	KeyTrustMarkTrustedEntryRemarshalFailed Key = "trust.mark_trusted.entry_remarshal_failed"
	// KeyTrustReadClaudeConfigNotFound は `~/.claude.json` が無いときに出る（continuo はこのファイルを作らない）。
	KeyTrustReadClaudeConfigNotFound Key = "trust.read_claude_config.not_found"
	// KeyTrustReadClaudeConfigStatFailed は `~/.claude.json` の有無を確かめられなかったときに出る。
	KeyTrustReadClaudeConfigStatFailed Key = "trust.read_claude_config.stat_failed"
	// KeyTrustReadClaudeConfigSymlink は `~/.claude.json` が symlink だったときに出る（辿った先を置き換えないため書かない）。
	KeyTrustReadClaudeConfigSymlink Key = "trust.read_claude_config.symlink"
	// KeyTrustReadClaudeConfigNotRegularFile は `~/.claude.json` が通常のファイルでなかったときに出る。
	KeyTrustReadClaudeConfigNotRegularFile Key = "trust.read_claude_config.not_regular_file"
	// KeyTrustReadClaudeConfigReadFailed は `~/.claude.json` を読めなかったときに出る。
	KeyTrustReadClaudeConfigReadFailed Key = "trust.read_claude_config.read_failed"
	// KeyTrustWriteBackupCreateFailed はバックアップのファイルを作れなかったときに出る（このとき元のファイルは書き換えない）。
	KeyTrustWriteBackupCreateFailed Key = "trust.write_backup.create_failed"
	// KeyTrustWriteBackupWriteFailed はバックアップへ書き込めなかったときに出る。
	KeyTrustWriteBackupWriteFailed Key = "trust.write_backup.write_failed"
	// KeyTrustWriteBackupSyncFailed はバックアップをディスクへ書き出せなかったときに出る。
	KeyTrustWriteBackupSyncFailed Key = "trust.write_backup.sync_failed"
	// KeyTrustWriteBackupCloseFailed はバックアップを閉じられなかったときに出る。
	KeyTrustWriteBackupCloseFailed Key = "trust.write_backup.close_failed"
	// KeyTrustReplaceFileTempCreateFailed は置き換えに使う一時ファイルを作れなかったときに出る。
	KeyTrustReplaceFileTempCreateFailed Key = "trust.replace_file.temp_create_failed"
	// KeyTrustReplaceFileChmodFailed は一時ファイルの権限を元のファイルにそろえられなかったときに出る。
	KeyTrustReplaceFileChmodFailed Key = "trust.replace_file.chmod_failed"
	// KeyTrustReplaceFileWriteFailed は一時ファイルへ書き込めなかったときに出る。
	KeyTrustReplaceFileWriteFailed Key = "trust.replace_file.write_failed"
	// KeyTrustReplaceFileSyncFailed は一時ファイルをディスクへ書き出せなかったときに出る。
	KeyTrustReplaceFileSyncFailed Key = "trust.replace_file.sync_failed"
	// KeyTrustReplaceFileCloseFailed は一時ファイルを閉じられなかったときに出る。
	KeyTrustReplaceFileCloseFailed Key = "trust.replace_file.close_failed"
	// KeyTrustReplaceFileRenameFailed は一時ファイルで元のファイルを置き換えられなかったときに出る。
	KeyTrustReplaceFileRenameFailed Key = "trust.replace_file.rename_failed"
)

// internal/workspace のエラー文（worktree の用意・片付け・身元ファイル・git / ghq の実行）。
const (
	// KeyWorkspaceRunHookOutputFileCreateFailed は workspace_hooks の出力を受け取る一時ファイルを作れなかったときに出る。
	KeyWorkspaceRunHookOutputFileCreateFailed Key = "workspace.run_hook.output_file_create_failed"
	// KeyWorkspaceRunHookRunFailed は workspace_hooks のコマンドが非 0 で終わった・起動できなかった・時間切れになったときに出る。
	KeyWorkspaceRunHookRunFailed Key = "workspace.run_hook.run_failed"
	// KeyWorkspaceResolveWorkspaceIDPathMismatch は herdr が答えた worktree のパスが、消そうとしているパスと違ったときに出る。
	KeyWorkspaceResolveWorkspaceIDPathMismatch Key = "workspace.resolve_workspace_id.path_mismatch"
	// KeyWorkspaceRemoveWorktreeWorkspaceIDUnknown は消す herdr workspace の ID を確かめられなかったときに出る。
	KeyWorkspaceRemoveWorktreeWorkspaceIDUnknown Key = "workspace.remove_worktree.workspace_id_unknown"
	// KeyWorkspaceRemoveWorktreeWorktreeRemoveFailed は herdr の worktree.remove に失敗したときに出る。
	KeyWorkspaceRemoveWorktreeWorktreeRemoveFailed Key = "workspace.remove_worktree.worktree_remove_failed"
	// KeyWorkspaceRemoveWorktreeByHandFailed は、git も herdr も断ったあとに worktree の実体を
	// 自分で消そうとして、それも失敗したときに出る。
	KeyWorkspaceRemoveWorktreeByHandFailed Key = "workspace.remove_worktree.by_hand_failed"
	// KeyWorkspaceRemoveWorktreeStillThere は、削除の要求が断られていないのに worktree の
	// 実体が残っていたときに出る。
	KeyWorkspaceRemoveWorktreeStillThere Key = "workspace.remove_worktree.still_there"
	// KeyWorkspaceRemoveWorktreeRepoUnknown は、worktree が属するリポジトリを名指しできず、
	// `git worktree remove` を撃てなかったときに出る。
	KeyWorkspaceRemoveWorktreeRepoUnknown Key = "workspace.remove_worktree.repo_unknown"

	// ここから下は CleanupResult.Leftovers に積む文である。
	// **ログではなく、人間の画面に1行ずつ出る**（issue #23）。

	// KeyWorkspaceIssueBranchCloneNotFound は、残った branch を調べようとしたが
	// ghq に対象リポジトリの clone が無かったときに出る。
	KeyWorkspaceIssueBranchCloneNotFound Key = "workspace.issue_branch.clone_not_found"
	// KeyWorkspaceLeftoverPruneSkipped は、実体の無い worktree の登録がほかにもあるので
	// `git worktree prune` を撃たなかったときに出る（3-37-9b）。
	KeyWorkspaceLeftoverPruneSkipped Key = "workspace.leftover.prune_skipped"
	// KeyWorkspaceIssueBranchUsedByWorktree は、残った branch を消そうとしたが
	// git が「worktree が使っている」と断ったときに出る（3-37-9b）。
	// **continuo は `git worktree prune` を代行しない。**叩くコマンドを案内するだけである。
	KeyWorkspaceIssueBranchUsedByWorktree Key = "workspace.issue_branch.used_by_worktree"
	// KeyWorkspaceLeftoverBranchDisabled は cleanup.delete_branch が偽で branch を残したときに出る。
	KeyWorkspaceLeftoverBranchDisabled Key = "workspace.leftover.branch_disabled"
	// KeyWorkspaceLeftoverBranchUndeletable は、消してよい branch だと検算できずに残したときに出る。
	KeyWorkspaceLeftoverBranchUndeletable Key = "workspace.leftover.branch_undeletable"
	// KeyWorkspaceLeftoverBranchDeleteFailed は `git branch -D` が失敗して branch が残ったときに出る。
	KeyWorkspaceLeftoverBranchDeleteFailed Key = "workspace.leftover.branch_delete_failed"
	// KeyWorkspaceLeftoverPruneFailed は、実体は消したのに git の worktree の登録を掃除できなかったときに出る。
	KeyWorkspaceLeftoverPruneFailed Key = "workspace.leftover.prune_failed"
	// KeyWorkspaceLeftoverPruneRepoUnknown は、リポジトリを名指しできず git の worktree の登録が残ったときに出る。
	KeyWorkspaceLeftoverPruneRepoUnknown Key = "workspace.leftover.prune_repo_unknown"
	// KeyWorkspaceLeftoverWorkspaceListFailed は、herdr の workspace の一覧を引けず、
	// 閉じるべき workspace を名指しできなかったときに出る。
	KeyWorkspaceLeftoverWorkspaceListFailed Key = "workspace.leftover.workspace_list_failed"
	// KeyWorkspaceLeftoverWorkspaceCloseNotRun は herdr の workspace を閉じる仕事が、順番が来ないまま止まった（取り消された・loop が閉じた）ときに、片付けの結果の残ったものとして出る。
	KeyWorkspaceLeftoverWorkspaceCloseNotRun Key = "workspace.leftover.workspace_close_not_run"
	// KeyWorkspaceLeftoverWorkspaceCloseFailed は、herdr の workspace を閉じられなかったときに出る。
	KeyWorkspaceLeftoverWorkspaceCloseFailed Key = "workspace.leftover.workspace_close_failed"
	// KeyWorkspaceLeftoverBranchReasonNoIdentity は、身元ファイルに branch が書いていないことを表す。
	KeyWorkspaceLeftoverBranchReasonNoIdentity Key = "workspace.leftover.branch_reason.no_identity"
	// KeyWorkspaceLeftoverBranchReasonRepoUnknown は、リポジトリを名指しできないことを表す。
	KeyWorkspaceLeftoverBranchReasonRepoUnknown Key = "workspace.leftover.branch_reason.repo_unknown"
	// KeyWorkspaceLeftoverBranchReasonNormalized は、branch 名が正規化で変わることを表す。
	KeyWorkspaceLeftoverBranchReasonNormalized Key = "workspace.leftover.branch_reason.normalized"
	// KeyWorkspaceLeftoverBranchReasonNoPrefix は、branch_template に変数が無く接頭辞を決められないことを表す。
	KeyWorkspaceLeftoverBranchReasonNoPrefix Key = "workspace.leftover.branch_reason.no_prefix"
	// KeyWorkspaceLeftoverBranchReasonPrefixMismatch は、branch が continuo の接頭辞で始まらないことを表す。
	KeyWorkspaceLeftoverBranchReasonPrefixMismatch Key = "workspace.leftover.branch_reason.prefix_mismatch"
	// KeyWorkspaceLeftoverBranchReasonHeadUnreadable は、worktree がチェックアウトしている branch を引けないことを表す。
	KeyWorkspaceLeftoverBranchReasonHeadUnreadable Key = "workspace.leftover.branch_reason.head_unreadable"
	// KeyWorkspaceLeftoverBranchReasonHeadMismatch は、身元ファイルの branch が現物と一致しないことを表す。
	KeyWorkspaceLeftoverBranchReasonHeadMismatch Key = "workspace.leftover.branch_reason.head_mismatch"
	// KeyWorkspaceGitWorktreeBranchAtNotRegistered は、リポジトリ側の worktree の一覧に
	// その worktree が載っていなかったときに出る。
	KeyWorkspaceGitWorktreeBranchAtNotRegistered Key = "workspace.git_worktree_branch_at.not_registered"
	// KeyWorkspaceVerifiedRepoCommonDirUnreadable は、worktree からも clone からも
	// git の共通ディレクトリを引けなかったときに出る。
	KeyWorkspaceVerifiedRepoCommonDirUnreadable Key = "workspace.verified_repo.common_dir_unreadable"
	// KeyWorkspaceUndeterminedDirty は、コミットされていない変更を git に数えさせられなかったときに出る。
	KeyWorkspaceUndeterminedDirty Key = "workspace.undetermined.dirty"
	// KeyWorkspaceUndeterminedUnpushed は、push されていない成果があるかを git に判定させられなかったときに出る。
	KeyWorkspaceUndeterminedUnpushed Key = "workspace.undetermined.unpushed"
	// KeyWorkspaceRunGitOutputTooLarge は git の標準出力が上限を超えて読み切れなかったときに出る。
	KeyWorkspaceRunGitOutputTooLarge Key = "workspace.run_git.output_too_large"
	// KeyWorkspaceRunGitRunFailed は git が非 0 で終わった・起動できなかったときに出る。
	KeyWorkspaceRunGitRunFailed Key = "workspace.run_git.run_failed"
	// KeyWorkspaceGitExitCodeStartFailed は終了コードだけを見る検査で git を起動できなかったときに出る。
	KeyWorkspaceGitExitCodeStartFailed Key = "workspace.git_exit_code.start_failed"
	// KeyWorkspaceGitWorktreeListOutputUnreadable は `git worktree list --porcelain` の出力を読み切れなかったときに出る。
	KeyWorkspaceGitWorktreeListOutputUnreadable Key = "workspace.git_worktree_list.output_unreadable"
	// KeyWorkspaceGitWorktreeAddOrphanCheckFailed は worktree の作成に失敗したあと、孤児 branch が残っているかを確かめられなかったときに出る。
	KeyWorkspaceGitWorktreeAddOrphanCheckFailed Key = "workspace.git_worktree_add.orphan_check_failed"
	// KeyWorkspaceGitWorktreeAddOrphanDeleteFailed は孤児 branch を消せなかったときに出る。
	KeyWorkspaceGitWorktreeAddOrphanDeleteFailed Key = "workspace.git_worktree_add.orphan_delete_failed"
	// KeyWorkspaceGitWorktreeAddOrphanDeleted は孤児 branch を消せたときに、元の失敗へ添えて出る。
	KeyWorkspaceGitWorktreeAddOrphanDeleted Key = "workspace.git_worktree_add.orphan_deleted"
	// KeyWorkspaceBrokenIdentityMissing は、置き場所の命名に一致する worktree に
	// 身元ファイルが1つも無かったときに「何が起きているか」として出る（3-49）。
	KeyWorkspaceBrokenIdentityMissing Key = "workspace.broken.identity_missing"
	// KeyWorkspaceBrokenIdentityUnreadable は、身元ファイルはあるのに読めなかったときに
	// 「何が起きているか」として出る（3-49）。
	KeyWorkspaceBrokenIdentityUnreadable Key = "workspace.broken.identity_unreadable"
	// KeyWorkspaceBrokenStepAbandon は、壊れた worktree の消し方を案内する行である（3-49）。
	KeyWorkspaceBrokenStepAbandon Key = "workspace.broken.step_abandon"
	// KeyWorkspaceBrokenStepAbandonUnknown は、issue の URL を引けなかったときの消し方の案内である。
	KeyWorkspaceBrokenStepAbandonUnknown Key = "workspace.broken.step_abandon_unknown"
	// KeyWorkspaceBrokenStepBackup は、消す前に要るファイルを控える手順の行である（3-49）。
	KeyWorkspaceBrokenStepBackup Key = "workspace.broken.step_backup"
	// KeyWorkspaceBrokenStepInspect は、壊れた worktree の中を調べる手順の行である（3-49）。
	KeyWorkspaceBrokenStepInspect Key = "workspace.broken.step_inspect"
	// KeyWorkspaceBrokenRefStatFailed は壊れた ref のファイルの状態を見に行けなかったときに出る。
	KeyWorkspaceBrokenRefStatFailed Key = "workspace.broken_ref.stat_failed"
	// KeyWorkspaceBrokenRefRemoveFailed は壊れた ref のファイルを消せなかったときに出る。
	KeyWorkspaceBrokenRefRemoveFailed Key = "workspace.broken_ref.remove_failed"
	// KeyWorkspaceBrokenRefResolveFailed は ref のパスのシンボリックリンクを解決できなかったときに出る。
	KeyWorkspaceBrokenRefResolveFailed Key = "workspace.broken_ref.resolve_failed"
	// KeyWorkspaceBrokenRefRemoved は壊れた ref のファイルを消したことを人間の画面へ出す。
	KeyWorkspaceBrokenRefRemoved Key = "workspace.broken_ref.removed"
	// KeyWorkspaceBrokenRefRemovedWithTip は壊れた ref のファイルを消したことを、
	// 消す前に指していた commit と戻し方を添えて人間の画面へ出す。
	KeyWorkspaceBrokenRefRemovedWithTip Key = "workspace.broken_ref.removed_with_tip"
	// KeyWorkspaceBrokenRefBranchCheckFailed は壊れた ref を消したあとに branch の有無を確かめられなかったときに出る。
	KeyWorkspaceBrokenRefBranchCheckFailed Key = "workspace.broken_ref.branch_check_failed"
	// KeyWorkspaceBrokenRefBranchSurvived は壊れた ref を消しても branch が残っているときに出る
	// （packed-refs 側の同名の ref が生き返った場合）。
	KeyWorkspaceBrokenRefBranchSurvived Key = "workspace.broken_ref.branch_survived"
	// KeyWorkspaceWorktreeHeadRefsUnreadable は worktree の HEAD の一覧を読めなかったときに出る。
	KeyWorkspaceWorktreeHeadRefsUnreadable Key = "workspace.worktree_head_refs.unreadable"
	// KeyWorkspaceGitAheadOfUpstreamCountUnreadable は upstream より先にある commit の数を数値として読めなかったときに出る。
	KeyWorkspaceGitAheadOfUpstreamCountUnreadable Key = "workspace.git_ahead_of_upstream.count_unreadable"
	// KeyWorkspaceGitNoDiffFromBaseUnexpectedExitCode は `git diff --quiet` が 0 でも 1 でもない終了コードを返したときに出る。
	KeyWorkspaceGitNoDiffFromBaseUnexpectedExitCode Key = "workspace.git_no_diff_from_base.unexpected_exit_code"
	// KeyWorkspaceGitBranchExistsUnexpectedExitCode は `git show-ref --verify` が
	// 0 でも 1 でもない終了コードを返したときに出る。**「無い」に丸めないためのものである。**
	KeyWorkspaceGitBranchExistsUnexpectedExitCode Key = "workspace.git_branch_exists.unexpected_exit_code"
	// KeyWorkspaceGitUnpushedCountUnreadable は、どの remote にも載っていない commit の数を
	// 数値として読めなかったときに出る。
	KeyWorkspaceGitUnpushedCountUnreadable Key = "workspace.git_unpushed_commits.count_unreadable"
	// KeyWorkspaceGitFetchLinkedBranchFailed は、issue にリンクされた branch を
	// 手元へ取ってこられなかったときに出る（設計 3-22d）。
	KeyWorkspaceGitFetchLinkedBranchFailed Key = "workspace.git_fetch_linked_branch.failed"
	// KeyWorkspaceGitFetchStartBranchFailed は、新しい branch の分岐元の最新を
	// remote から取れなかったときに出る（issue #376）。
	KeyWorkspaceGitFetchStartBranchFailed Key = "workspace.git_fetch_start_branch.failed"
	// KeyWorkspaceGhqNameInvalid は ghq へ渡す owner 名またはリポジトリ名が
	// GitHub の名前として通らない形だったときに出る。**別名に直さずに断る**ためのものである。
	KeyWorkspaceGhqNameInvalid Key = "workspace.ghq_target.name_invalid"
	// KeyWorkspaceRunGhqListStartFailed は `ghq list` を起動できなかったときに出る。
	KeyWorkspaceRunGhqListStartFailed Key = "workspace.run_ghq_list.start_failed"
	// KeyWorkspaceRunGhqListExitFailed は `ghq list` が「該当が無い」以外の理由で非 0 で終わったときに出る。
	KeyWorkspaceRunGhqListExitFailed Key = "workspace.run_ghq_list.exit_failed"
	// KeyWorkspaceGitLocalBranchesOutputUnreadable は `git for-each-ref` の出力を読み切れなかったときに出る。
	KeyWorkspaceGitLocalBranchesOutputUnreadable Key = "workspace.git_local_branches.output_unreadable"
	// KeyWorkspaceRunGhqGetStartFailed は `ghq get` を起動できなかったときに出る。
	KeyWorkspaceRunGhqGetStartFailed Key = "workspace.run_ghq_get.start_failed"
	// KeyWorkspaceRunGhqGetExitFailed は `ghq get` が非 0 で終わったときに出る。
	KeyWorkspaceRunGhqGetExitFailed Key = "workspace.run_ghq_get.exit_failed"
	// KeyWorkspaceOwnerRepoFromWorktreePathRelFailed は worktree のパスを置き場所からの相対パスにできなかったときに出る。
	KeyWorkspaceOwnerRepoFromWorktreePathRelFailed Key = "workspace.owner_repo_from_worktree_path.rel_failed"
	// KeyWorkspaceOwnerRepoFromWorktreePathLayoutMismatch は worktree のパスが置き場所の4階層の規則に合わなかったときに出る。
	KeyWorkspaceOwnerRepoFromWorktreePathLayoutMismatch Key = "workspace.owner_repo_from_worktree_path.layout_mismatch"
	// KeyWorkspaceVerifiedRepoCloneNotFound は worktree が属するリポジトリの clone が手元に無く、検算できなかったときに出る。
	KeyWorkspaceVerifiedRepoCloneNotFound Key = "workspace.verified_repo.clone_not_found"
	// KeyWorkspaceVerifiedRepoRepoMismatch は git が答えたリポジトリと ghq が答えた clone が食い違ったときに出る。
	KeyWorkspaceVerifiedRepoRepoMismatch Key = "workspace.verified_repo.repo_mismatch"
	// KeyWorkspaceEnsureRootRootEmpty は workspace.root が空だったときに出る。
	KeyWorkspaceEnsureRootRootEmpty Key = "workspace.ensure_root.root_empty"
	// KeyWorkspaceEnsureRootRootNotAbsolute は workspace.root が絶対パスでなかったときに出る。
	KeyWorkspaceEnsureRootRootNotAbsolute Key = "workspace.ensure_root.root_not_absolute"
	// KeyWorkspaceEnsureRootMkdirFailed は workspace.root を作れなかったときに出る。
	KeyWorkspaceEnsureRootMkdirFailed Key = "workspace.ensure_root.mkdir_failed"
	// KeyWorkspaceEnsureRootSymlinkUnresolvable は workspace.root のシンボリックリンクを解決できなかったときに出る。
	KeyWorkspaceEnsureRootSymlinkUnresolvable Key = "workspace.ensure_root.symlink_unresolvable"
	// KeyWorkspaceLabelWorktreePath は封じ込め検査のエラー文で worktree のパスを指す呼び名である。
	KeyWorkspaceLabelWorktreePath Key = "workspace.label.worktree_path"
	// KeyWorkspaceLabelIssueSettingsFile は封じ込め検査のエラー文で issue ごとの設定ファイルを指す呼び名である。
	KeyWorkspaceLabelIssueSettingsFile Key = "workspace.label.issue_settings_file"
	// KeyWorkspaceCheckUnderNotAbsolute は封じ込め検査の対象が絶対パスでなかったときに出る。
	KeyWorkspaceCheckUnderNotAbsolute Key = "workspace.check_under.not_absolute"
	// KeyWorkspaceCheckUnderSameAsRoot は封じ込め検査の対象が置き場所そのものだったときに出る。
	KeyWorkspaceCheckUnderSameAsRoot Key = "workspace.check_under.same_as_root"
	// KeyWorkspaceCheckUnderOutsideRoot は封じ込め検査の対象が置き場所の外側にあったときに出る。
	KeyWorkspaceCheckUnderOutsideRoot Key = "workspace.check_under.outside_root"
	// KeyWorkspaceCheckContainmentResolvedSymlinkUnresolvable は作ったあとの worktree のシンボリックリンクを解決できなかったときに出る。
	KeyWorkspaceCheckContainmentResolvedSymlinkUnresolvable Key = "workspace.check_containment_resolved.symlink_unresolvable"
	// KeyWorkspaceCheckContainmentResolvedOutsideRoot は解決したあとの worktree の実体が置き場所の外側にあったときに出る。
	KeyWorkspaceCheckContainmentResolvedOutsideRoot Key = "workspace.check_containment_resolved.outside_root"
	// KeyWorkspaceRenderBranchTemplateUnparsable は branch 名のテンプレートを解析できなかったときに出る。
	KeyWorkspaceRenderBranchTemplateUnparsable Key = "workspace.render_branch.template_unparsable"
	// KeyWorkspaceRenderBranchTemplateRenderFailed は branch 名のテンプレートを変数展開できなかったときに出る（未知の変数を含む）。
	KeyWorkspaceRenderBranchTemplateRenderFailed Key = "workspace.render_branch.template_render_failed"
	// KeyWorkspaceRenderBranchRenderedEmpty は branch 名のテンプレートの変数展開の結果が空だったときに出る。
	KeyWorkspaceRenderBranchRenderedEmpty Key = "workspace.render_branch.rendered_empty"
	// KeyWorkspaceScanLevelRootUnreadable は置き場所の最上位を読めなかったときに出る。
	KeyWorkspaceScanLevelRootUnreadable Key = "workspace.scan_level.root_unreadable"
	// KeyWorkspaceCheckTrustForClonePathToplevelFailed は clone のパスから信頼を引く鍵を求められなかったときに出る。
	KeyWorkspaceCheckTrustForClonePathToplevelFailed Key = "workspace.check_trust_for_clone_path.toplevel_failed"
	// KeyWorkspaceCheckTrustForClonePathConfigUnreadable は `~/.claude.json` を読めなかったときに出る（存在しない場合は除く）。
	KeyWorkspaceCheckTrustForClonePathConfigUnreadable Key = "workspace.check_trust_for_clone_path.config_unreadable"
	// KeyWorkspaceCheckTrustForClonePathConfigUnparsable は `~/.claude.json` を JSON として解析できなかったときに出る。
	KeyWorkspaceCheckTrustForClonePathConfigUnparsable Key = "workspace.check_trust_for_clone_path.config_unparsable"
	// KeyWorkspaceCheckTrustCloneMissing はそのリポジトリの clone が手元に無かったときに出る。
	KeyWorkspaceCheckTrustCloneMissing Key = "workspace.check_trust.clone_missing"
	// KeyWorkspaceCheckTrustForClonePathConfigMissing は `~/.claude.json` そのものが無かったときに出る。
	KeyWorkspaceCheckTrustForClonePathConfigMissing Key = "workspace.check_trust_for_clone_path.config_missing"
	// KeyWorkspaceCheckTrustForClonePathKeyMissing は `~/.claude.json` の projects に鍵が無かったときに出る。
	KeyWorkspaceCheckTrustForClonePathKeyMissing Key = "workspace.check_trust_for_clone_path.key_missing"
	// KeyWorkspaceCheckTrustForClonePathNotAccepted は信頼ダイアログがまだ承認されていないときに出る。
	KeyWorkspaceCheckTrustForClonePathNotAccepted Key = "workspace.check_trust_for_clone_path.not_accepted"
	// KeyWorkspaceCheckTrustForClonePathTrusted はそのリポジトリが信頼済みだったときに出る。
	KeyWorkspaceCheckTrustForClonePathTrusted Key = "workspace.check_trust_for_clone_path.trusted"
	// KeyWorkspaceValidateIdentityFileNameEmpty は workspace.identity_file が空だったときに出る。
	KeyWorkspaceValidateIdentityFileNameEmpty Key = "workspace.validate_identity_file_name.empty"
	// KeyWorkspaceValidateIdentityFileNameHasSpaces は workspace.identity_file の前後に空白があったときに出る。
	KeyWorkspaceValidateIdentityFileNameHasSpaces Key = "workspace.validate_identity_file_name.has_spaces"
	// KeyWorkspaceValidateIdentityFileNameHasSeparator は workspace.identity_file にパスの区切りが入っていたときに出る。
	KeyWorkspaceValidateIdentityFileNameHasSeparator Key = "workspace.validate_identity_file_name.has_separator"
	// KeyWorkspaceValidateIdentityFileNameNotAFileName は workspace.identity_file が `.` や `..` などファイルの名前でなかったときに出る。
	KeyWorkspaceValidateIdentityFileNameNotAFileName Key = "workspace.validate_identity_file_name.not_a_file_name"
	// KeyWorkspaceReadIdentityReadFailed は身元ファイルを読めなかったときに出る（存在しない場合は除く）。
	KeyWorkspaceReadIdentityReadFailed Key = "workspace.read_identity.read_failed"
	// KeyWorkspaceReadIdentityNotRegular は身元ファイルが通常のファイルでなかったときに出る
	// （symlink やディレクトリ）。
	KeyWorkspaceReadIdentityNotRegular Key = "workspace.read_identity.not_regular"
	// KeyWorkspaceReadIdentityTooLarge は身元ファイルが上限を超えていたときに出る。
	KeyWorkspaceReadIdentityTooLarge Key = "workspace.read_identity.too_large"
	// KeyWorkspaceWriteIdentityMarshalFailed は身元ファイルの中身を JSON にできなかったときに出る。
	KeyWorkspaceWriteIdentityMarshalFailed Key = "workspace.write_identity.marshal_failed"
	// KeyWorkspaceWriteFileAtomicTempCreateFailed は置き換え用の一時ファイルを作れなかったときに出る。
	KeyWorkspaceWriteFileAtomicTempCreateFailed Key = "workspace.write_file_atomic.temp_create_failed"
	// KeyWorkspaceWriteFileAtomicWriteFailed は置き換え用の一時ファイルへ書き込めなかったときに出る。
	KeyWorkspaceWriteFileAtomicWriteFailed Key = "workspace.write_file_atomic.write_failed"
	// KeyWorkspaceWriteFileAtomicChmodFailed は置き換え用の一時ファイルの権限を設定できなかったときに出る。
	KeyWorkspaceWriteFileAtomicChmodFailed Key = "workspace.write_file_atomic.chmod_failed"
	// KeyWorkspaceWriteFileAtomicCloseFailed は置き換え用の一時ファイルを閉じられなかったときに出る。
	KeyWorkspaceWriteFileAtomicCloseFailed Key = "workspace.write_file_atomic.close_failed"
	// KeyWorkspaceWriteFileAtomicRenameFailed は一時ファイルで元のファイルを置き換えられなかったときに出る。
	KeyWorkspaceWriteFileAtomicRenameFailed Key = "workspace.write_file_atomic.rename_failed"
	// KeyWorkspaceRegisterExcludeInfoDirCreateFailed は共通ディレクトリの info ディレクトリを作れなかったときに出る。
	KeyWorkspaceRegisterExcludeInfoDirCreateFailed Key = "workspace.register_exclude.info_dir_create_failed"
	// KeyWorkspaceRegisterExcludeReadFailed は `info/exclude` を読めなかったときに出る（存在しない場合は除く）。
	KeyWorkspaceRegisterExcludeReadFailed Key = "workspace.register_exclude.read_failed"
	// KeyWorkspaceRegisterExcludeOpenFailed は `info/exclude` を追記のために開けなかったときに出る。
	KeyWorkspaceRegisterExcludeOpenFailed Key = "workspace.register_exclude.open_failed"
	// KeyWorkspaceRegisterExcludeWriteFailed は `info/exclude` へ書き込めなかったときに出る。
	KeyWorkspaceRegisterExcludeWriteFailed Key = "workspace.register_exclude.write_failed"
	// KeyWorkspaceRegisterExcludeCloseFailed は `info/exclude` を閉じられなかったときに出る。
	KeyWorkspaceRegisterExcludeCloseFailed Key = "workspace.register_exclude.close_failed"
	// KeyWorkspaceNewSettingsRootNotAbsolute は issue ごとの設定ファイルの置き場所が絶対パスでなかったときに出る。
	KeyWorkspaceNewSettingsRootNotAbsolute Key = "workspace.new.settings_root_not_absolute"
	// KeyWorkspaceNewHomeDirUnknown はホームディレクトリを特定できなかったときに出る。
	KeyWorkspaceNewHomeDirUnknown Key = "workspace.new.home_dir_unknown"
	// KeyWorkspaceNewLoopMissing は herdr のクライアントを渡したのに、herdr の開け閉めを1つずつ行う loop を渡さなかったときに出る（組み立ての誤り）。
	KeyWorkspaceNewLoopMissing Key = "workspace.new.loop_missing"
	// KeyWorkspacePrepareCloneNotFound は対象リポジトリの clone が手元に無いときに出る。
	KeyWorkspacePrepareCloneNotFound Key = "workspace.prepare.clone_not_found"
	// KeyWorkspacePrepareStatFailed は worktree のパスの存在を確かめられなかったときに出る。
	KeyWorkspacePrepareStatFailed Key = "workspace.prepare.stat_failed"
	// KeyWorkspacePrepareBranchInUseElsewhere は目的の branch を、目的のパス以外の worktree が既に使っていたときに出る。
	KeyWorkspacePrepareBranchInUseElsewhere Key = "workspace.prepare.branch_in_use_elsewhere"
	// KeyWorkspaceErrWorktreeBranchMismatch は worktree が期待と違う branch に載っているときの番兵の文言である（issue #142）。
	KeyWorkspaceErrWorktreeBranchMismatch Key = "workspace.err.worktree_branch_mismatch"
	// KeyWorkspaceErrCloneBusy は、statusline取得の workspace が開いている clone の片付けを、巡回の中では待たずに次の巡回へ回すときに返す番兵である。
	KeyWorkspaceErrCloneBusy Key = "workspace.err.clone_busy"
	// KeyWorkspaceStatuslineHerdrMissing は herdr のクライアントが無いのに statusline取得の workspace を開け閉めしようとしたときに出る。
	KeyWorkspaceStatuslineHerdrMissing Key = "workspace.statusline.herdr_missing"
	// KeyWorkspaceStatuslineCreateFailed は statusline取得の workspace を作れなかったときに出る。
	KeyWorkspaceStatuslineCreateFailed Key = "workspace.statusline.create_failed"
	// KeyWorkspaceStatuslineCreateNoID は workspace.create が workspace の ID を返さなかったときに出る。
	KeyWorkspaceStatuslineCreateNoID Key = "workspace.statusline.create_no_id"
	// KeyWorkspacePrepareBranchMismatch は再利用しようとした worktree が別の branch をチェックアウトしていたときに出る。
	KeyWorkspacePrepareBranchMismatch Key = "workspace.prepare.branch_mismatch"
	// KeyWorkspaceErrWorktreeDetached は worktree が detached HEAD のときの番兵の文言である（issue #132）。
	KeyWorkspaceErrWorktreeDetached Key = "workspace.err.worktree_detached"
	// KeyWorkspaceErrRetryable は「いまは失敗したが、待てば通るかもしれない」ことを表す番兵の文言である（3-22d）。
	KeyWorkspaceErrRetryable Key = "workspace.err.retryable"
	// KeyWorkspacePrepareDetachedHead は worktree が detached HEAD で再利用できないときに出る（issue #132）。
	KeyWorkspacePrepareDetachedHead Key = "workspace.prepare.detached_head"
	// KeyWorkspacePrepareUnregisteredWorktree は目的のパスに実体があるのに git の worktree として登録されていなかったときに出る。
	KeyWorkspacePrepareUnregisteredWorktree Key = "workspace.prepare.unregistered_worktree"
	// KeyWorkspacePrepareParentDirCreateFailed は worktree の親ディレクトリを作れなかったときに出る。
	KeyWorkspacePrepareParentDirCreateFailed Key = "workspace.prepare.parent_dir_create_failed"
	// KeyWorkspacePrepareWorktreeOpenFailed は herdr の worktree.open に失敗したときに出る。
	KeyWorkspacePrepareWorktreeOpenFailed Key = "workspace.prepare.worktree_open_failed"

	// KeyWorkspacePrepareWorktreePathMismatch は、herdr が別の場所を開いたことを表す。
	KeyWorkspacePrepareWorktreePathMismatch Key = "workspace.prepare.worktree_path_mismatch"
	// KeyWorkspaceResolveBaseDefaultBranchMissing は base を決める手掛かりが設定にもカンバンの応答にも無かったときに出る。
	KeyWorkspaceResolveBaseDefaultBranchMissing Key = "workspace.resolve_base.default_branch_missing"
	// KeyWorkspaceResolveBaseDefaultBranchNotString はカンバンが返した既定 branch が文字列でなかったときに出る。
	KeyWorkspaceResolveBaseDefaultBranchNotString Key = "workspace.resolve_base.default_branch_not_string"
	// KeyWorkspaceResolveBaseUnsupportedName は、分岐元の branch 名が正規化で変わるので使えないときに出る（issue #376）。
	KeyWorkspaceResolveBaseUnsupportedName Key = "workspace.resolve_base.unsupported_name"
)

// orchestrator のエラー（着手・pane の解決・起動の確認・transcript の読み取り）。
const (
	// KeyOrchestratorNewExecutablePathUnknown はcontinuo 自身の実行ファイルの場所を決められなかったときに出る（hook のコマンド行に書けない）。
	KeyOrchestratorNewExecutablePathUnknown Key = "orchestrator.new.executable_path_unknown"
	// KeyOrchestratorResolveAgentNameAgentListFailed はherdr の agent の一覧を読めず、agent 名の重複を検査できなかったときに出る。
	KeyOrchestratorResolveAgentNameAgentListFailed Key = "orchestrator.resolve_agent_name.agent_list_failed"
	// KeyOrchestratorResolveAgentNameInvalidName は組み立てた agent 名が herdr の許容パターンに収まらなかったときに出る。
	KeyOrchestratorResolveAgentNameInvalidName Key = "orchestrator.resolve_agent_name.invalid_name"
	// KeyOrchestratorResolveAgentNameNoFreeName は連番を試し尽くしても空いている agent 名が見つからなかったときに出る。
	KeyOrchestratorResolveAgentNameNoFreeName Key = "orchestrator.resolve_agent_name.no_free_name"
	// KeyOrchestratorNewSessionUUIDRandFailed はセッション UUID を作るための乱数を取得できなかったときに出る。
	KeyOrchestratorNewSessionUUIDRandFailed Key = "orchestrator.new_session_uuid.rand_failed"
	// KeyOrchestratorRenderFirstPromptTemplateUnparsable は1回目のプロンプトのテンプレートの構文が誤っていたときに出る。
	KeyOrchestratorRenderFirstPromptTemplateUnparsable Key = "orchestrator.render_first_prompt.template_unparsable"
	// KeyOrchestratorRenderFirstPromptRenderFailed は1回目のプロンプトの変数展開に失敗したときに出る（一覧に無い変数を参照している場合を含む）。
	KeyOrchestratorRenderFirstPromptRenderFailed Key = "orchestrator.render_first_prompt.render_failed"
	// KeyOrchestratorWriteSettingsFileDirCreateFailed はissue ごとの設定ファイルの置き場所を作れなかったときに出る。
	KeyOrchestratorWriteSettingsFileDirCreateFailed Key = "orchestrator.write_settings_file.dir_create_failed"
	// KeyOrchestratorWriteSettingsFilePendingDirCreateFailed はhook の逃がし先のディレクトリを作れなかったときに出る。
	KeyOrchestratorWriteSettingsFilePendingDirCreateFailed Key = "orchestrator.write_settings_file.pending_dir_create_failed"
	// KeyOrchestratorWriteSettingsFileMarshalFailed はClaude Code の設定ファイルを JSON へ変換できなかったときに出る。
	KeyOrchestratorWriteSettingsFileMarshalFailed Key = "orchestrator.write_settings_file.marshal_failed"
	// KeyOrchestratorWriteSettingsFileWriteFailed はClaude Code の設定ファイルを書き出せなかったときに出る。
	KeyOrchestratorWriteSettingsFileWriteFailed Key = "orchestrator.write_settings_file.write_failed"
	// KeyOrchestratorReadTranscriptReadFailed はtranscript の走査または turn の本文の取り出しに失敗したときに出る。
	KeyOrchestratorReadTranscriptReadFailed Key = "orchestrator.read_transcript.read_failed"
	// KeyOrchestratorOpenRegularFileOpenFailed はtranscript を開けなかったときに出る。
	KeyOrchestratorOpenRegularFileOpenFailed Key = "orchestrator.open_regular_file.open_failed"
	// KeyOrchestratorOpenRegularFileStatFailed は開いた transcript の種別を読めなかったときに出る。
	KeyOrchestratorOpenRegularFileStatFailed Key = "orchestrator.open_regular_file.stat_failed"
	// KeyOrchestratorOpenRegularFileNotRegularFile はtranscript が通常のファイルでなかったときに出る（FIFO などを弾く）。
	KeyOrchestratorOpenRegularFileNotRegularFile Key = "orchestrator.open_regular_file.not_regular_file"
	// KeyOrchestratorStartRunStatusUpdateFailed は着手のときにカンバンの Status を running_state へ書けなかったときに出る。
	KeyOrchestratorStartRunStatusUpdateFailed Key = "orchestrator.start_run.status_update_failed"
	// KeyOrchestratorStartRunWorktreePrepareFailed は作業用の worktree を用意できなかったときに出る。
	KeyOrchestratorStartRunWorktreePrepareFailed Key = "orchestrator.start_run.worktree_prepare_failed"
	// KeyOrchestratorStartRunAfterCreateHookFailed はworkspace_hooks.after_create が失敗したときに出る。
	KeyOrchestratorStartRunAfterCreateHookFailed Key = "orchestrator.start_run.after_create_hook_failed"
	// KeyOrchestratorStartRunIdentityWriteFailed はworktree の中の身元ファイルを書けなかったときに出る。
	KeyOrchestratorStartRunIdentityWriteFailed Key = "orchestrator.start_run.identity_write_failed"
	// KeyOrchestratorStartRunBeforeRunHookFailed はworkspace_hooks.before_run が失敗したときに出る。
	KeyOrchestratorStartRunBeforeRunHookFailed Key = "orchestrator.start_run.before_run_hook_failed"
	// KeyOrchestratorStartRunPaneRenameFailed はpane の label に owner/repo/issues/N を書けなかったときに出る。
	KeyOrchestratorStartRunPaneRenameFailed Key = "orchestrator.start_run.pane_rename_failed"
	// KeyOrchestratorStartRunAgentStartFailed はpane の中で Claude Code を起動できなかったときに出る。
	KeyOrchestratorStartRunAgentStartFailed Key = "orchestrator.start_run.agent_start_failed"
	// KeyOrchestratorResolvePaneWorkspaceIDEmpty はherdr の workspace の ID が空で pane を引けないときに出る。
	KeyOrchestratorResolvePaneWorkspaceIDEmpty Key = "orchestrator.resolve_pane.workspace_id_empty"
	// KeyOrchestratorResolvePanePaneListFailed はherdr の pane.list に失敗したときに出る。
	KeyOrchestratorResolvePanePaneListFailed Key = "orchestrator.resolve_pane.pane_list_failed"
	// KeyOrchestratorResolvePanePaneCountUnexpected はworkspace の中の pane が1つでなかったときに出る。
	KeyOrchestratorResolvePanePaneCountUnexpected Key = "orchestrator.resolve_pane.pane_count_unexpected"
	// KeyOrchestratorConfirmStartupAgentGetFailed は起動直後の agent の状態を herdr に問い合わせられなかったときに出る。
	KeyOrchestratorConfirmStartupAgentGetFailed Key = "orchestrator.confirm_startup.agent_get_failed"
	// KeyOrchestratorConfirmStartupBlocked は起動直後に確認の画面（blocked）で止まったときに出る。
	KeyOrchestratorConfirmStartupBlocked Key = "orchestrator.confirm_startup.blocked"
	// KeyOrchestratorConfirmStartupWorkingTimeout はstartup_timeout_ms を過ぎても working のままだったときに出る。
	KeyOrchestratorConfirmStartupWorkingTimeout Key = "orchestrator.confirm_startup.working_timeout"
	// KeyOrchestratorConfirmStartupUnknownStatus はherdr が idle / done / blocked / working 以外の状態を返したときに出る。
	KeyOrchestratorConfirmStartupUnknownStatus Key = "orchestrator.confirm_startup.unknown_status"

	// KeyOrchestratorConfirmStartupNotInteractive は、agent は居るが入力を受け付けられない
	// ことを表す（`interactive_ready` が偽）。
	KeyOrchestratorConfirmStartupNotInteractive Key = "orchestrator.confirm_startup.not_interactive"

	// 以下は、確認の画面で止まったときに読んだ画面を引き渡しに載せる部分である（設計 3-11。issue #347）。
	// **どれも日本語の資源から引く**（引き渡しの外枠が日本語で書いてあるため）。

	// KeyOrchestratorBlockedScreenExtracted は、確認の画面を切り出せたときの【止まった画面】の前置きである。
	KeyOrchestratorBlockedScreenExtracted Key = "orchestrator.blocked_screen.extracted"
	// KeyOrchestratorBlockedScreenFallback は、切り出せず画面の下の行を載せるときの【止まった画面】の前置きである。
	KeyOrchestratorBlockedScreenFallback Key = "orchestrator.blocked_screen.fallback"
	// KeyOrchestratorBlockedScreenReadFailed は、画面を読めなかったときの【止まった画面】である。理由を差し込む。
	KeyOrchestratorBlockedScreenReadFailed Key = "orchestrator.blocked_screen.read_failed"
	// KeyOrchestratorBlockedScreenNotBlocked は、読み直したときに確認の画面ではなくなっていたときの【止まった画面】である。
	KeyOrchestratorBlockedScreenNotBlocked Key = "orchestrator.blocked_screen.not_blocked"
	// KeyOrchestratorBlockedScreenErrNoAgent は、agent 名が分からず読めなかったときの理由である。
	KeyOrchestratorBlockedScreenErrNoAgent Key = "orchestrator.blocked_screen.err_no_agent"
	// KeyOrchestratorBlockedScreenErrEmpty は、herdr が空の画面を返したときの理由である。
	KeyOrchestratorBlockedScreenErrEmpty Key = "orchestrator.blocked_screen.err_empty"
	// KeyOrchestratorBlockedScreenOmitted は、抜粋の中ほどを略した行である。
	KeyOrchestratorBlockedScreenOmitted Key = "orchestrator.blocked_screen.omitted"
	// KeyOrchestratorBlockedScreenTruncated は、抜粋を文字数の上限で切った印である。
	KeyOrchestratorBlockedScreenTruncated Key = "orchestrator.blocked_screen.truncated"
	// KeyOrchestratorBlockedScreenKindToolHeading は、ツールの権限の確認の【種類】である。画面の見出しを差し込む。
	KeyOrchestratorBlockedScreenKindToolHeading Key = "orchestrator.blocked_screen.kind_tool_heading"
	// KeyOrchestratorBlockedScreenKindTool は、見出しを使えないときのツールの権限の確認の【種類】である。
	KeyOrchestratorBlockedScreenKindTool Key = "orchestrator.blocked_screen.kind_tool"
	// KeyOrchestratorBlockedScreenKindFolderTrust は、フォルダの信頼の確認の【種類】である。
	KeyOrchestratorBlockedScreenKindFolderTrust Key = "orchestrator.blocked_screen.kind_folder_trust"
	// KeyOrchestratorBlockedScreenKindAsk は、AskUserQuestion の【種類】である。
	KeyOrchestratorBlockedScreenKindAsk Key = "orchestrator.blocked_screen.kind_ask"
	// KeyOrchestratorBlockedScreenKindUnknown は、見分けられなかったときの【種類】である。
	KeyOrchestratorBlockedScreenKindUnknown Key = "orchestrator.blocked_screen.kind_unknown"
	// KeyOrchestratorBlockedScreenRecurTool は、ツールの権限の確認の【再発するか】である。
	KeyOrchestratorBlockedScreenRecurTool Key = "orchestrator.blocked_screen.recur_tool"
	// KeyOrchestratorBlockedScreenRecurFolderTrust は、フォルダの信頼の確認の【再発するか】である。
	KeyOrchestratorBlockedScreenRecurFolderTrust Key = "orchestrator.blocked_screen.recur_folder_trust"
	// KeyOrchestratorBlockedScreenRecurAsk は、AskUserQuestion の【再発するか】である。
	KeyOrchestratorBlockedScreenRecurAsk Key = "orchestrator.blocked_screen.recur_ask"
	// KeyOrchestratorBlockedScreenRecurUnknown は、見分けられなかったときの【再発するか】である。
	KeyOrchestratorBlockedScreenRecurUnknown Key = "orchestrator.blocked_screen.recur_unknown"
	// KeyOrchestratorBlockedScreenRemedyTool は、ツールの権限の確認の【止まった確認への直し方】である。
	KeyOrchestratorBlockedScreenRemedyTool Key = "orchestrator.blocked_screen.remedy_tool"
	// KeyOrchestratorBlockedScreenRemedyToolAllow は、`permissionRemedyText` を続けない道で、
	// ツールの権限の確認の直し方に足す「規則を足す先」の1文である。
	KeyOrchestratorBlockedScreenRemedyToolAllow Key = "orchestrator.blocked_screen.remedy_tool_allow"
	// KeyOrchestratorBlockedScreenRemedyGeneric は、`permissionRemedyText` を続けない道で、種類が分からない・
	// 読めなかったときの【止まった確認への直し方】である。
	KeyOrchestratorBlockedScreenRemedyGeneric Key = "orchestrator.blocked_screen.remedy_generic"
	// KeyOrchestratorBlockedScreenRemedyFolderTrust は、フォルダの信頼の確認の【止まった確認への直し方】である。
	KeyOrchestratorBlockedScreenRemedyFolderTrust Key = "orchestrator.blocked_screen.remedy_folder_trust"
	// KeyOrchestratorBlockedScreenRemedyAsk は、AskUserQuestion の【止まった確認への直し方】である。
	KeyOrchestratorBlockedScreenRemedyAsk Key = "orchestrator.blocked_screen.remedy_ask"
	// KeyOrchestratorBlockedScreenEscNote は、esc を送った道で最後に足す【補足】である。
	KeyOrchestratorBlockedScreenEscNote Key = "orchestrator.blocked_screen.esc_note"
	// KeyOrchestratorBlockedScreenCauseRecoveryStartup は、コメントを書かせるために復元した Claude Code が
	// 起動直後に確認の画面で止まったときの【よくある原因】である。
	KeyOrchestratorBlockedScreenCauseRecoveryStartup Key = "orchestrator.blocked_screen.cause_recovery_startup"
	// KeyOrchestratorBlockedScreenCauseCommentTurn は、コメントを書かせる途中で確認の画面で止まったときの【よくある原因】である。
	KeyOrchestratorBlockedScreenCauseCommentTurn Key = "orchestrator.blocked_screen.cause_comment_turn"
	// KeyOrchestratorCommentRequestEscNote は、コメントを書かせる本文に足す1行である
	// （直前の確認の画面を esc で閉じたのは continuo であり、人間の拒否ではないこと）。
	KeyOrchestratorCommentRequestEscNote Key = "orchestrator.comment_request.esc_note"

	// KeyOrchestratorErrStartupBusy は、herdr は agent を登録していないが、
	// Claude Code は生きていて turn を走らせていることを表す（設計 3-80）。
	//
	// **これは失敗ではない。**受けた側は pane を閉じず、1回目の turn も送らずに、
	// 走っている turn の終わりを待つ。
	KeyOrchestratorErrStartupBusy Key = "orchestrator.err_startup_busy"
	// KeyOrchestratorAssigneeFieldWriteRefused は、起動時に担当continuo の欄か自分の選択肢の書き込みを
	// GitHub が断ったので起動を止めるときに出る（issue #369。欄の名前・表示名・理由）。画面で足す手を添える。
	KeyOrchestratorAssigneeFieldWriteRefused Key = "orchestrator.assignee_field.write_refused"
	// KeyOrchestratorAssigneeFieldPrepareFailed は、起動時に担当continuo の欄と自分の選択肢を用意できなかったときに出る
	// （issue #369。欄の名前・理由）。
	KeyOrchestratorAssigneeFieldPrepareFailed Key = "orchestrator.assignee_field.prepare_failed"
	// KeyOrchestratorAssigneeOwnOptionMissing は、選択肢を作り直したのに自分の選択肢が見当たらないときのエラーである（issue #369）。
	KeyOrchestratorAssigneeOwnOptionMissing Key = "orchestrator.assignee_field.own_option_missing"
	// KeyOrchestratorAssociationUnreadable は、印を書いた人の立場を読めなかったときの番兵エラーである（issue #369）。
	// **これが返った issue は、その巡回では判定しない。**
	KeyOrchestratorAssociationUnreadable Key = "orchestrator.assignee_field.association_unreadable"
	// KeyOrchestratorDirectChatReady は、direct chat の pane を用意したときに issue へ書く案内である
	// （設計 3-83d の用意の段3）。表明の書き出し・failure_state・active_states の一覧を差し込む。
	KeyOrchestratorDirectChatReady Key = "orchestrator.direct_chat.ready"
	// KeyOrchestratorRelayClosedRecord は、continuo が Claude Code を起動した pane を閉じたときに
	// issue へ書く「閉じた記録」の2行目である（設計 3-85。issue #246）。1行目は `<!-- continuo:closed -->`
	// で、その印はコードが付ける（言語で変えない）。差し込む値は無い。
	KeyOrchestratorRelayClosedRecord Key = "orchestrator.relay.closed_record"
	// KeyOrchestratorDirectChatAssigneeEmpty は、direct chat のカードの担当continuo が巡回2回続けて空なので
	// failure_state へ動かしたときに issue へ書く（設計 3-83h）。direct_chat_state・failure_state を差し込む。
	KeyOrchestratorDirectChatAssigneeEmpty Key = "orchestrator.direct_chat.assignee_empty"
	// KeyOrchestratorDirectChatSetupLimit は、direct chat の用意が上限まで続けて落ちたので
	// failure_state へ動かしたときに issue へ書く（設計 3-83h）。回数・最後の理由・
	// direct_chat_state・failure_state を差し込む。**担当者を直せとは書かない。**
	KeyOrchestratorDirectChatSetupLimit Key = "orchestrator.direct_chat.setup_limit"
	// KeyOrchestratorRestoreBrokenWorktreeStop は、身元を確かめられない worktree を見つけて
	// 起動を止めるときに出る（3-49。`workspace.on_broken_worktree` が `stop` のとき）。
	KeyOrchestratorRestoreBrokenWorktreeStop Key = "orchestrator.restore.broken_worktree_stop"
	// KeyOrchestratorRestoreHookListenFailed は復元の途中で hook を受ける socket の listen を始められなかったときに出る。
	KeyOrchestratorRestoreHookListenFailed Key = "orchestrator.restore.hook_listen_failed"
)

// daemon のエラー（起動の段・起動時の検査・依存の組み立て）。
const (
	// KeyDaemonErrStartup は番兵エラー `daemon.ErrStartup` の文言である。
	//
	// **番兵は package の変数なので、文言を errors.New に埋め込むと言語を決める前に固まる。**
	// **引くのは Error() が呼ばれたときである**（i18n.Sentinel）。
	// **`daemon.run.*` の先頭の `%w` に入って画面へ出る。**
	KeyDaemonErrStartup Key = "daemon.err.startup"
	// KeyDaemonRunConfigLoadFailed は起動の段1で WORKFLOW.md を読めなかったときに出る。
	KeyDaemonRunConfigLoadFailed Key = "daemon.run.config_load_failed"
	// KeyDaemonRunSocketPathUnresolved はhook を受ける socket の場所を決められなかったときに出る。
	KeyDaemonRunSocketPathUnresolved Key = "daemon.run.socket_path_unresolved"
	// KeyDaemonRunSocketDirFailed はhook を受ける socket を置くディレクトリを準備できなかったときに出る。
	KeyDaemonRunSocketDirFailed Key = "daemon.run.socket_dir_failed"
	// KeyDaemonRunAlreadyRunning はflock が取れず二重起動と判定したときに出る。
	KeyDaemonRunAlreadyRunning Key = "daemon.run.already_running"
	// KeyDaemonRunLockFileFailed は二重起動ではなく、ロックファイルそのものを用意できなかったときに出る。
	KeyDaemonRunLockFileFailed Key = "daemon.run.lock_file_failed"
	// KeyDaemonRunInstanceFailed は `.continuo_state/`（ULID と照合）を用意できなかったときに出る（issue #369）。
	KeyDaemonRunInstanceFailed Key = "daemon.run.instance_failed"
	// KeyDaemonRunStartupChecksFailed は起動時の検査に落ちたときに出る（生きている pane は閉じない）。
	KeyDaemonRunStartupChecksFailed Key = "daemon.run.startup_checks_failed"
	// KeyDaemonRunRestoreFailed は起動の段4の復元に失敗したときに出る。
	KeyDaemonRunRestoreFailed Key = "daemon.run.restore_failed"
	// KeyDaemonRunStartupChecksHerdrUnreachable は起動時の検査で herdr の socket に到達できないか protocol が想定外だったときに出る。
	KeyDaemonRunStartupChecksHerdrUnreachable Key = "daemon.run_startup_checks.herdr_unreachable"
	// KeyDaemonRunStartupChecksStatusOptionMismatch は起動時の検査でカンバンの Status の選択肢名が設定と一致しなかったときに出る。
	KeyDaemonRunStartupChecksStatusOptionMismatch Key = "daemon.run_startup_checks.status_option_mismatch"
	// KeyDaemonRunStartupChecksBootstrapFailedOnHost は、接続先が github.com でないときに起動時の Bootstrap が落ちたら出る（設計 3-86）。
	KeyDaemonRunStartupChecksBootstrapFailedOnHost Key = "daemon.run_startup_checks.bootstrap_failed_on_host"
	// KeyDaemonRunStartupChecksBootstrapFailedOnTenancy は、接続先が <名前>.ghe.com のときに起動時の Bootstrap が落ちたら出る（設計 3-86c）。版には触れない。
	KeyDaemonRunStartupChecksBootstrapFailedOnTenancy Key = "daemon.run_startup_checks.bootstrap_failed_on_tenancy"
	// KeyDaemonRunStartupChecksNotWritable は起動時の検査で書けなければならない場所に書けなかったときに出る。
	KeyDaemonRunStartupChecksNotWritable Key = "daemon.run_startup_checks.not_writable"
	// KeyDaemonValidateGraphQLEndpointURLUnparsable はGraphQL の接続先を差し替える環境変数の値が URL として読めなかったときに出る。
	KeyDaemonValidateGraphQLEndpointURLUnparsable Key = "daemon.validate_graphql_endpoint.url_unparsable"
	// KeyDaemonValidateGraphQLEndpointHostMissing は同じ環境変数の値にホスト名が無かったときに出る。
	KeyDaemonValidateGraphQLEndpointHostMissing Key = "daemon.validate_graphql_endpoint.host_missing"
	// KeyDaemonValidateGraphQLEndpointPlainHTTP は同じ環境変数にループバック以外の http を書いたときに出る。
	KeyDaemonValidateGraphQLEndpointPlainHTTP Key = "daemon.validate_graphql_endpoint.plain_http"
	// KeyDaemonValidateGraphQLEndpointSchemeNotHTTPS は同じ環境変数の scheme が https でもループバック宛の http でもなかったときに出る。
	KeyDaemonValidateGraphQLEndpointSchemeNotHTTPS Key = "daemon.validate_graphql_endpoint.scheme_not_https"
	// KeyDaemonBuildHerdrSocketUnresolved は依存の組み立てで herdr の socket の場所を決められなかったときに出る。
	KeyDaemonBuildHerdrSocketUnresolved Key = "daemon.build.herdr_socket_unresolved"
	// KeyDaemonBuildWorkspaceFailed は依存の組み立てで worktree の管理を作れなかったときに出る。
	KeyDaemonBuildWorkspaceFailed Key = "daemon.build.workspace_failed"
	// KeyDaemonBuildTokenFailed は依存の組み立てでカンバンを読むためのトークンを取れなかったときに出る。
	KeyDaemonBuildTokenFailed Key = "daemon.build.token_failed"
	// KeyDaemonBuildTrackerFailed は依存の組み立てでトラッカーのアダプタを作れなかったときに出る。
	KeyDaemonBuildTrackerFailed Key = "daemon.build.tracker_failed"
	// KeyDaemonBuildRateLimitFailed は依存の組み立てで枠の読み取りを作れなかったときに出る。
	KeyDaemonBuildRateLimitFailed Key = "daemon.build.ratelimit_failed"
	// KeyDaemonBuildStatuslineSocketFailed は rate_limit.source が statusline のとき、使用率を受ける socket（sl.sock）のパスが長すぎて起動を止めるときに出る。
	KeyDaemonBuildStatuslineSocketFailed Key = "daemon.build.statusline_socket_failed"
	// KeyDaemonBuildOrchestratorFailed は依存の組み立てで orchestrator を作れなかったときに出る。
	KeyDaemonBuildOrchestratorFailed Key = "daemon.build.orchestrator_failed"
	// KeyDaemonBuildHookServerFailed は依存の組み立てで hook の受け口を作れなかったときに出る。
	KeyDaemonBuildHookServerFailed Key = "daemon.build.hookserver_failed"
	// KeyDaemonBuildDashboardFailed は依存の組み立てでダッシュボードを作れなかったときに出る。
	KeyDaemonBuildDashboardFailed Key = "daemon.build.dashboard_failed"
)

// 言語の決め方そのもののエラー（internal/i18n）の文言。
const (
	// KeyI18nResolveUnsupportedLanguage は WORKFLOW.md の `language` に資源の無い言語が
	// 書かれていたときに出る。
	//
	// **この文も資源から引く。**言語の設定が間違っているときの文だが、出す言語は
	// 「いま決まっている言語」でよい。直に書くと、英語を選んだ画面にここだけ日本語が出る。
	KeyI18nResolveUnsupportedLanguage Key = "i18n.resolve.unsupported_language"
)

// issue へ書く本文から home を縮める（internal/redact）の文言。
const (
	// KeyRedactErrUnusableHome は番兵エラー `redact.ErrUnusableHome` の文言である。
	//
	// **番兵は package の変数なので、文言を errors.New に埋め込むと言語を決める前に固まる。**
	// **引くのは Error() が呼ばれたときである**（i18n.Sentinel）。
	KeyRedactErrUnusableHome Key = "redact.err.unusable_home"
)

// 送る指示書を組み立てる（internal/prompt）の文言。
const (
	// KeyPromptParseFailed は断片をテンプレートとして解釈できなかったときに出る。
	KeyPromptParseFailed Key = "prompt.parse_failed"
	// KeyPromptRenderFailed は断片の変数展開に失敗したときに出る（一覧に無い変数など）。
	KeyPromptRenderFailed Key = "prompt.render_failed"
	// KeyPromptIndexSealed は封じた `index` を呼んだときに出る。
	KeyPromptIndexSealed Key = "prompt.index_sealed"
)

// 起動時のプロンプトの検査（internal/daemon）の文言。
const (
	// KeyDaemonRunPromptInvalid は組み込みか WORKFLOW.md の本文の変数が誤っているときに出る。
	KeyDaemonRunPromptInvalid Key = "daemon.run.prompt_invalid"
)

// `continuo doctor` のプロンプトの検査の文言。
const (
	// KeyDoctorLabelPromptVariables は「プロンプトの変数」の見出し語である。
	KeyDoctorLabelPromptVariables Key = "doctor.label.prompt_variables"
	// KeyDoctorPromptVariablesOK は WORKFLOW.md に本文が在って、検査を通ったときに出る。
	KeyDoctorPromptVariablesOK Key = "doctor.prompt_variables.ok"
	// KeyDoctorPromptVariablesOKNoBody は WORKFLOW.md の本文が空で、検査を通ったときに出る。
	KeyDoctorPromptVariablesOKNoBody Key = "doctor.prompt_variables.ok_no_body"
	// KeyDoctorPromptVariablesInvalid は変数の名前か構文が誤っているときに出る。
	KeyDoctorPromptVariablesInvalid Key = "doctor.prompt_variables.invalid"
	// KeyDoctorPromptVariablesUnknown は WORKFLOW.md を読めなかったときに出る。
	KeyDoctorPromptVariablesUnknown Key = "doctor.prompt_variables.unknown"
	// KeyDoctorPromptVariablesRemedy は変数を直す手順である。
	KeyDoctorPromptVariablesRemedy Key = "doctor.prompt_variables.remedy"
)

// `continuo prompt` の文言。
const (
	// KeyCLIPromptFlagShow は--show の説明に出る。
	KeyCLIPromptFlagShow Key = "cli.prompt.flag_show"
	// KeyCLIPromptFlagBuiltin は--builtin の説明に出る。
	KeyCLIPromptFlagBuiltin Key = "cli.prompt.flag_builtin"
	// KeyCLIPromptErrShowRequired は--show を付けずに呼んだときに出る。
	KeyCLIPromptErrShowRequired Key = "cli.prompt.err_show_required"
	// KeyCLIPromptErrTooManyPositional は位置引数が2つ以上あるときに出る。
	KeyCLIPromptErrTooManyPositional Key = "cli.prompt.err_too_many_positional"
	// KeyCLIPromptErrConfigLoad は WORKFLOW.md を読めないときに出る。
	KeyCLIPromptErrConfigLoad Key = "cli.prompt.err_config_load"
	// KeyCLIPromptBreakdownHeading は内訳の見出しである。
	KeyCLIPromptBreakdownHeading Key = "cli.prompt.breakdown_heading"
	// KeyCLIPromptBreakdownBodyMissing は WORKFLOW.md の本文が空のときの1行である。
	KeyCLIPromptBreakdownBodyMissing Key = "cli.prompt.breakdown_body_missing"
	// KeyCLIPromptBreakdownBuiltinOnly は--builtin のときの内訳の1行である。
	KeyCLIPromptBreakdownBuiltinOnly Key = "cli.prompt.breakdown_builtin_only"
	// KeyCLIPromptFlagURL は--url の説明に出る。
	KeyCLIPromptFlagURL Key = "cli.prompt.flag_url"
	// KeyCLIPromptFlagAttempt は--attempt の説明に出る。
	KeyCLIPromptFlagAttempt Key = "cli.prompt.flag_attempt"
	// KeyCLIPromptErrURLWithBuiltin は--url と--builtin を同時に指定したときに出る。
	KeyCLIPromptErrURLWithBuiltin Key = "cli.prompt.err_url_with_builtin"
	// KeyCLIPromptErrURLEmpty は--url に空文字を渡したときに出る。
	KeyCLIPromptErrURLEmpty Key = "cli.prompt.err_url_empty"
	// KeyCLIPromptBreakdownFirstAttempt は--url で1回目として展開したときに出る。
	KeyCLIPromptBreakdownFirstAttempt Key = "cli.prompt.breakdown_first_attempt"
	// KeyCLIPromptErrURLInvalid は--url の値を issue の URL として読めないときに出る。
	KeyCLIPromptErrURLInvalid Key = "cli.prompt.err_url_invalid"
	// KeyCLIPromptErrAttemptPositive は--attempt が1未満のときに出る。
	KeyCLIPromptErrAttemptPositive Key = "cli.prompt.err_attempt_positive"
	// KeyCLIPromptErrAttemptNeedsURL は--attempt を--url 無しで渡したときに出る。
	KeyCLIPromptErrAttemptNeedsURL Key = "cli.prompt.err_attempt_needs_url"
	// KeyCLIPromptErrFetchFailed はカンバンを読めないときに出る。
	KeyCLIPromptErrFetchFailed Key = "cli.prompt.err_fetch_failed"
	// KeyCLIPromptErrIssueNotOnBoard は識別子の issue がカンバンから組み立てられないときに出る。
	KeyCLIPromptErrIssueNotOnBoard Key = "cli.prompt.err_issue_not_on_board"
	// KeyCLIPromptWarnNoMarginStatusPath は、`continuo prompt --show --url` で hook を受ける socket のパスを
	// 求められず、システムプロンプトのマージンの確かめの1文を出さないときに標準エラーへ出る（issue #262 / #288）。
	KeyCLIPromptWarnNoMarginStatusPath Key = "cli.prompt.warn_no_margin_status_path"
	// KeyCLIPromptErrRenderFailed は変数展開に失敗したときに出る。
	KeyCLIPromptErrRenderFailed Key = "cli.prompt.err_render_failed"
	// KeyCLIPromptBreakdownExpanded は--url で変数を展開したときの内訳の1行である。
	KeyCLIPromptBreakdownExpanded Key = "cli.prompt.breakdown_expanded"
	// KeyCLIPromptBreakdownAttempt は--url のときに何回目として展開したかを出す1行である。
	KeyCLIPromptBreakdownAttempt Key = "cli.prompt.breakdown_attempt"
)

// issue #288（指示書をシステムプロンプトと plugin のスキルに分ける）で足したキーである。
const (
	// KeyAgentPluginNotAbs はplugin の書き出し先が絶対パスではないときの誤りである（issue #288）。
	KeyAgentPluginNotAbs Key = "agentplugin.not_abs"
	// KeyAgentPluginMkdirFailed はplugin のディレクトリを作れないときの誤りである。
	KeyAgentPluginMkdirFailed Key = "agentplugin.mkdir_failed"
	// KeyAgentPluginChmodFailed はplugin のディレクトリの権限を決められないときの誤りである。
	KeyAgentPluginChmodFailed Key = "agentplugin.chmod_failed"
	// KeyAgentPluginStatFailed はplugin のファイルを確かめられないときの誤りである。
	KeyAgentPluginStatFailed Key = "agentplugin.stat_failed"
	// KeyAgentPluginRemoveFailed はplugin の中の、期待値と違うものを消せないときの誤りである。
	KeyAgentPluginRemoveFailed Key = "agentplugin.remove_failed"
	// KeyAgentPluginWriteFailed はplugin のファイルを書けないときの誤りである。
	KeyAgentPluginWriteFailed Key = "agentplugin.write_failed"
	// KeyAgentPluginReadDirFailed はplugin のディレクトリを読めないときの誤りである。
	KeyAgentPluginReadDirFailed Key = "agentplugin.read_dir_failed"
	// KeyAgentPluginRenameFailed は初めての版を一時の場所から置けないときの誤りである。
	KeyAgentPluginRenameFailed Key = "agentplugin.rename_failed"
	// KeyAgentPluginOrphanFailed は古い plugin の版を片付けられないときの誤りである。
	KeyAgentPluginOrphanFailed Key = "agentplugin.orphan_failed"
	// KeyAgentPluginSystemPromptReadFailed は古い版が使われているかを、システムプロンプトから確かめられないときの誤りである。
	KeyAgentPluginSystemPromptReadFailed Key = "agentplugin.system_prompt_read_failed"
	// KeyOrchestratorPrepareLaunchRuntimeDirUnknown は `.continuo_state/` の場所が決まっていないので plugin とシステムプロンプトを書けないときの誤りである（issue #288）。
	KeyOrchestratorPrepareLaunchRuntimeDirUnknown Key = "orchestrator.prepare_launch.runtime_dir_unknown"
	// KeyOrchestratorPrepareLaunchPluginFailed はClaude Code に渡す plugin を書き出せないときの誤りである。
	KeyOrchestratorPrepareLaunchPluginFailed Key = "orchestrator.prepare_launch.plugin_failed"
	// KeyOrchestratorPrepareLaunchSystemPromptRenderFailed はシステムプロンプトを組み立てられないときの誤りである。
	KeyOrchestratorPrepareLaunchSystemPromptRenderFailed Key = "orchestrator.prepare_launch.system_prompt_render_failed"
	// KeyOrchestratorPrepareLaunchSystemPromptWriteFailed はシステムプロンプトを書けないときの誤りである。
	KeyOrchestratorPrepareLaunchSystemPromptWriteFailed Key = "orchestrator.prepare_launch.system_prompt_write_failed"
	// KeyDaemonRunClaudeTooOld はClaude Code の版が下限より古いので起動を止めるときの誤りである（issue #288）。
	KeyDaemonRunClaudeTooOld Key = "daemon.run.claude_too_old"
	// KeyDoctorClaudeTooOld はclaude の版が下限より古いときの説明である（issue #288）。
	KeyDoctorClaudeTooOld Key = "doctor.claude.too_old"
	// KeyDoctorClaudeRemedyUpdate はclaude の版が古いときの直し方である。
	KeyDoctorClaudeRemedyUpdate Key = "doctor.claude.remedy_update"
	// KeyDoctorClaudeVersionUnknown はclaude の版を読めなかったときの注意である。
	KeyDoctorClaudeVersionUnknown Key = "doctor.claude.version_unknown"
	// KeyCLIPromptBreakdownSystemBuiltin は内訳の、システムプロンプトの組み込みの1行である（issue #288）。
	KeyCLIPromptBreakdownSystemBuiltin Key = "cli.prompt.breakdown_system_builtin"
	// KeyCLIPromptBreakdownSystemBody は内訳の、システムプロンプトに入る WORKFLOW.md の本文の1行である。
	KeyCLIPromptBreakdownSystemBody Key = "cli.prompt.breakdown_system_body"
	// KeyCLIPromptBreakdownFirstBuiltin は内訳の、最初のプロンプトの組み込みの1行である。
	KeyCLIPromptBreakdownFirstBuiltin Key = "cli.prompt.breakdown_first_builtin"
	// KeyCLIPromptBreakdownFirstBody は内訳の、最初のプロンプトに入る WORKFLOW.md の本文の1行である。
	KeyCLIPromptBreakdownFirstBody Key = "cli.prompt.breakdown_first_body"
	// KeyCLIPromptBreakdownPluginPlaceholder は内訳の、plugin の置き換える語をそのまま出したことの1行である。
	KeyCLIPromptBreakdownPluginPlaceholder Key = "cli.prompt.breakdown_plugin_placeholder"
	// KeyCLIPromptWarnNoPluginDir は`continuo prompt --show --url` で `.continuo_state/` の場所を求められず、plugin の置き換える語をそのまま出すときに標準エラーへ出る（issue #288）。
	KeyCLIPromptWarnNoPluginDir Key = "cli.prompt.warn_no_plugin_dir"
	// KeyClaudeVersionNoVersion は`--version` の出力から版を読めなかったときの誤りである（issue #288）。
	KeyClaudeVersionNoVersion Key = "claudeversion.no_version"
	// KeyWorkspaceBrokenStepInspectNoGit は壊れた worktree の中を調べる手順の行（`.git` が無いとき）である。
	KeyWorkspaceBrokenStepInspectNoGit Key = "workspace.broken.step_inspect_no_git"
	// KeyWorkspaceGuidanceInspect は中を見る段の文である。
	KeyWorkspaceGuidanceInspect Key = "workspace.guidance.inspect"
	// KeyWorkspaceGuidanceByHand はコマンドへ入れられないパスのときの文である。
	KeyWorkspaceGuidanceByHand Key = "workspace.guidance.by_hand"
	// KeyWorkspaceGuidanceChown は持ち主を戻す段の文である。
	KeyWorkspaceGuidanceChown Key = "workspace.guidance.chown"
	// KeyWorkspaceGuidanceDocker はDocker で持ち主を戻す段の文である。
	KeyWorkspaceGuidanceDocker Key = "workspace.guidance.docker"
	// KeyWorkspaceGuidanceChmod は権限を足す段の文である。
	KeyWorkspaceGuidanceChmod Key = "workspace.guidance.chmod"
	// KeyWorkspaceGuidanceAskAgent はAI に任せる道である。
	KeyWorkspaceGuidanceAskAgent Key = "workspace.guidance.ask_agent"
	// KeyWorkspaceGuidanceBySelf は自分で片付ける道である。
	KeyWorkspaceGuidanceBySelf Key = "workspace.guidance.by_self"
	// KeyWorkspaceGuidanceReturn は原因を直して戻す道である。
	KeyWorkspaceGuidanceReturn Key = "workspace.guidance.return"
	// KeyWorkspaceGuidanceDiscard は丸ごと捨てる道である。
	KeyWorkspaceGuidanceDiscard Key = "workspace.guidance.discard"
	// KeyWorkspaceGuidanceFixFirst は原因を先に直させる文である。
	KeyWorkspaceGuidanceFixFirst Key = "workspace.guidance.fix_first"
	// KeyWorkspaceGuidanceMismatch はリポジトリの取り違えの道である。
	KeyWorkspaceGuidanceMismatch Key = "workspace.guidance.mismatch"
	// KeyWorkspaceGuidanceKeep は残す道である。
	KeyWorkspaceGuidanceKeep Key = "workspace.guidance.keep"
	// KeyWorkspaceErrRemoveFailed は、消し始めてから worktree を消し切れなかったことの文である。
	KeyWorkspaceErrRemoveFailed Key = "workspace.err.remove_failed"
	// KeyWorkspaceUndeletableReason は消し切れないディレクトリの理由である。
	KeyWorkspaceUndeletableReason Key = "workspace.undeletable.reason"
	// KeyWorkspaceUndeletableUnknown は調べられなかったディレクトリの理由である。
	KeyWorkspaceUndeletableUnknown Key = "workspace.undeletable.unknown"
	// KeyWorkspaceUndeletableUnreadable は中を読めないディレクトリの理由である。
	KeyWorkspaceUndeletableUnreadable Key = "workspace.undeletable.unreadable"
	// KeyWorkspaceOwnerSelf は持ち主が自分であることを表す語である。
	KeyWorkspaceOwnerSelf Key = "workspace.owner.self"
	// KeyWorkspaceOwnerOther は持ち主がほかの利用者であることを表す語である。
	KeyWorkspaceOwnerOther Key = "workspace.owner.other"
	// KeyWorkspaceOverviewCounts は件数だけの概要である。
	KeyWorkspaceOverviewCounts Key = "workspace.overview.counts"
	// KeyWorkspaceOverviewMore は概要の続きがあることの行である。
	KeyWorkspaceOverviewMore Key = "workspace.overview.more"
	// KeyWorkspaceOverviewUnknown は調べられなかった項目の行である。
	KeyWorkspaceOverviewUnknown Key = "workspace.overview.unknown"
	// KeyWorkspaceOverviewFile は項目がファイルであることを表す語である。
	KeyWorkspaceOverviewFile Key = "workspace.overview.file"
	// KeyWorkspaceOverviewDir は項目がディレクトリであることを表す語である。
	KeyWorkspaceOverviewDir Key = "workspace.overview.dir"
	// KeyWorkspaceOverviewSizeUnknown は大きさを測れなかったことを表す語である。
	KeyWorkspaceOverviewSizeUnknown Key = "workspace.overview.size_unknown"
	// KeyWorkspaceOverviewEntry は概要の1項目である。
	KeyWorkspaceOverviewEntry Key = "workspace.overview.entry"
	// KeyOrchestratorUncleanableTitle は片付けられない worktree の知らせの1行目である。
	KeyOrchestratorUncleanableTitle Key = "orchestrator.uncleanable.title"
	// KeyOrchestratorUncleanableMoving はStatus を動かす側の文である。
	KeyOrchestratorUncleanableMoving Key = "orchestrator.uncleanable.moving"
	// KeyOrchestratorUncleanableNotMoving はStatus を動かさない側の文である。
	KeyOrchestratorUncleanableNotMoving Key = "orchestrator.uncleanable.not_moving"
	// KeyOrchestratorUncleanableNotMovingOther は担当が他人であることの理由である。
	KeyOrchestratorUncleanableNotMovingOther Key = "orchestrator.uncleanable.not_moving_other"
	// KeyOrchestratorUncleanableNotMovingSlug は番号が合わないことの理由である。
	KeyOrchestratorUncleanableNotMovingSlug Key = "orchestrator.uncleanable.not_moving_slug"
	// KeyOrchestratorUncleanableNotMovingFailure はfailure_state が on_states にあることの理由である。
	KeyOrchestratorUncleanableNotMovingFailure Key = "orchestrator.uncleanable.not_moving_failure"
	// KeyOrchestratorUncleanableReasons は理由の見出しである。
	KeyOrchestratorUncleanableReasons Key = "orchestrator.uncleanable.reasons"
	// KeyOrchestratorUncleanableError は控えたエラーの見出しである。
	KeyOrchestratorUncleanableError Key = "orchestrator.uncleanable.error"
	// KeyOrchestratorUncleanableHalf は途中で落ちたことの文である。
	KeyOrchestratorUncleanableHalf Key = "orchestrator.uncleanable.half"
	// KeyOrchestratorUncleanableScan は調べ切れなかった理由である。
	KeyOrchestratorUncleanableScan Key = "orchestrator.uncleanable.scan"
	// KeyOrchestratorUncleanableOverview は概要の見出しである。
	KeyOrchestratorUncleanableOverview Key = "orchestrator.uncleanable.overview"
	// KeyOrchestratorUncleanableQuestion は消してよいかの問いである。
	KeyOrchestratorUncleanableQuestion Key = "orchestrator.uncleanable.question"
	// KeyOrchestratorUncleanableBackup は選ぶ前の文である。
	KeyOrchestratorUncleanableBackup Key = "orchestrator.uncleanable.backup"
	// KeyOrchestratorUncleanableChoose は道を選ばせる文である。
	KeyOrchestratorUncleanableChoose Key = "orchestrator.uncleanable.choose"
	// KeyOrchestratorUncleanableMoveReason はStatus を動かした記録のなぜである。
	KeyOrchestratorUncleanableMoveReason Key = "orchestrator.uncleanable.move_reason"
	// KeyAbandonUndeletable はabandon の画面に出す消し切れないものである。
	KeyAbandonUndeletable Key = "abandon.undeletable"
	// KeyAbandonRetryHint はabandon が止まったときの次の手である。
	KeyAbandonRetryHint Key = "abandon.retry_hint"
	// KeyInstanceNotStarted はそのディレクトリで continuo がまだ一度も起動していない（state.json が無い）ことを表す（issue #369）。
	KeyInstanceNotStarted Key = "instance.not_started"
	// KeyInstanceCopied は.continuo_state/ が別の場所から写したものであるときに出る（issue #369）。
	KeyInstanceCopied Key = "instance.copied"
	// KeyInstanceMovedWithWorktrees は.continuo_state/ を移したのに、その ULID の worktree が残っているときに出る（issue #369）。
	KeyInstanceMovedWithWorktrees Key = "instance.moved_with_worktrees"
	// KeyInstancePathsNotAbsolute は起動したディレクトリのパスが絶対パスでないときに出る（issue #369）。
	KeyInstancePathsNotAbsolute Key = "instance.paths_not_absolute"
	// KeyInstancePathsUnresolved はPathsFor を通していない Paths が渡されたときに出る（issue #369）。
	KeyInstancePathsUnresolved Key = "instance.paths_unresolved"
	// KeyInstanceStateDirFailed は.continuo_state/ とその中の .gitignore を用意できないときに出る（issue #369）。
	KeyInstanceStateDirFailed Key = "instance.state_dir_failed"
	// KeyInstanceStateDirNotADirectory は.continuo_state/ がディレクトリでない（symlink かファイル）ときに出る（issue #369）。
	KeyInstanceStateDirNotADirectory Key = "instance.state_dir_not_a_directory"
	// KeyInstanceStateReadFailed はstate.json を読めないときに出る（issue #369）。
	KeyInstanceStateReadFailed Key = "instance.state_read_failed"
	// KeyInstanceStateBroken はstate.json の形が continuo の書いたものと違うときに出る（issue #369）。
	KeyInstanceStateBroken Key = "instance.state_broken"
	// KeyInstanceStateBrokenFields はstate.json の欄の値を見せる（issue #369）。
	KeyInstanceStateBrokenFields Key = "instance.state_broken_fields"
	// KeyInstanceStateWriteFailed はstate.json を書けないときに出る（issue #369）。
	KeyInstanceStateWriteFailed Key = "instance.state_write_failed"
	// KeyInstanceWorktreeRootReadFailed は<workspace.root>/<ULID> を読めないときに出る（issue #369）。
	KeyInstanceWorktreeRootReadFailed Key = "instance.worktree_root_read_failed"
	// KeyInstanceOriginStateUnreadable は記録した元の場所の state.json が在るのに読めない・壊れているときに出る（issue #369）。
	KeyInstanceOriginStateUnreadable Key = "instance.origin_state_unreadable"
	// KeyInstanceULIDRandFailed はULID の乱数を引けないときに出る（issue #369）。
	KeyInstanceULIDRandFailed Key = "instance.ulid_rand_failed"
	// KeySocketpathPrepareInvalidULID はsocket の置き場所に使う ULID が空・不正なときに出る（issue #369）。
	KeySocketpathPrepareInvalidULID Key = "socketpath.prepare.invalid_ulid"
	// KeySocketpathTmpBaseNotOwned は/tmp/continuo-<uid> の持ち主が自分でないときに出る（issue #369）。
	KeySocketpathTmpBaseNotOwned Key = "socketpath.tmp_base.not_owned"
	// KeySocketpathTmpBasePermNot0700 は/tmp/continuo-<uid> の権限が 0700 でないときに出る（issue #369）。
	KeySocketpathTmpBasePermNot0700 Key = "socketpath.tmp_base.perm_not_0700"
	// KeyConfigRemovedKey は消したキーが front matter に残っているときに出る（issue #369）。
	KeyConfigRemovedKey Key = "config.removed_key"
	// KeyConfigValidateLocalName はcontinuo_local_name の形が合わないときの求め（issue #369）。
	KeyConfigValidateLocalName Key = "config.validate.local_name"
	// KeyConfigClaudeEnvConfigDir はclaude.env に CLAUDE_CONFIG_DIR を書いたときに出る（issue #369）。
	KeyConfigClaudeEnvConfigDir Key = "config.claude_env_config_dir"
	// KeyConfigClaudeConfigDirOAuth はclaude.config_dir と rate_limit.source: oauth_usage_api を組み合わせたときに出る（issue #369）。
	KeyConfigClaudeConfigDirOAuth Key = "config.claude_config_dir_oauth"
	// KeyConfigValidateConfigDirChars はclaude.config_dir に使えない文字があるときの求め（issue #369）。
	KeyConfigValidateConfigDirChars Key = "config.validate.config_dir_chars"
	// KeyConfigValidateConfigDirNotAbs はclaude.config_dir が絶対パスでないときの求め（issue #369）。
	KeyConfigValidateConfigDirNotAbs Key = "config.validate.config_dir_not_abs"
	// KeyConfigValidateConfigDirMissing はclaude.config_dir が在るディレクトリでないときの求め（issue #369）。
	KeyConfigValidateConfigDirMissing Key = "config.validate.config_dir_missing"
	// KeyAbandonErrNotStarted はそのディレクトリの continuo がまだ起動していないときに出る（issue #369）。
	KeyAbandonErrNotStarted Key = "abandon.err_not_started"
	// KeyDoctorInstanceNotStarted はdoctor でまだ起動していないディレクトリを見たときに添える（issue #369）。
	KeyDoctorInstanceNotStarted Key = "doctor.instance.not_started"
	// KeyDoctorInstanceBlocked はdoctor が、常駐が起動を止める .continuo_state/ を見つけたときに出る（issue #369 実装レビュー2周目）。
	KeyDoctorInstanceBlocked Key = "doctor.instance.blocked"
	// KeySocketpathPrepareTooLong は socket のパスが長すぎるときに CONTINUO_RUNTIME_DIR を案内する（issue #369）。
	KeySocketpathPrepareTooLong Key = "socketpath.prepare.too_long"
	// KeyOrchestratorStateDirNotAbs は orchestrator に渡した .continuo_state/ のパスが絶対パスでないときに出る（issue #369）。
	KeyOrchestratorStateDirNotAbs Key = "orchestrator.new.state_dir_not_abs"
	// KeyWorkspaceNewInstanceULIDInvalid はworkspace.Options の InstanceULID が ULID の形でないときに出る（組み立ての誤り。issue #369）。
	KeyWorkspaceNewInstanceULIDInvalid Key = "workspace.new.instance_ulid_invalid"
	// KeyWorkspaceNewBranchesPathNotAbsolute はbranch の控え（branches.json）のパスが絶対パスでないときに出る（組み立ての誤り。issue #369）。
	KeyWorkspaceNewBranchesPathNotAbsolute Key = "workspace.new.branches_path_not_absolute"
	// KeyWorkspaceBranchesReadFailed はこの continuo が作った branch の控え（.continuo_state/branches.json）を読めないときに出る（issue #369）。
	KeyWorkspaceBranchesReadFailed Key = "workspace.branches.read_failed"
	// KeyWorkspaceBranchesWriteFailed はこの continuo が作った branch の控え（.continuo_state/branches.json）を書けないときに出る（issue #369）。
	KeyWorkspaceBranchesWriteFailed Key = "workspace.branches.write_failed"
	// KeyWorkspaceIssueBranchForeign は残った branch がこの continuo の控えに無いので消さないときに出る（issue #369）。
	KeyWorkspaceIssueBranchForeign Key = "workspace.issue_branch.foreign"
	// KeyAbandonOrphanBranchForeign はcontinuo abandon が、この continuo の控えに無い branch を消さないときに出る（issue #369）。
	KeyAbandonOrphanBranchForeign Key = "abandon.orphan_branch.foreign"
	// KeyWorkspaceErrStatuslineCloneBusy はstatusline取得の clone で、別の continuo か同じ continuo の着手・片付けが herdr の workspace を開け閉めしているので、その回の statusline取得を見送るときの番兵である（issue #369）。
	KeyWorkspaceErrStatuslineCloneBusy Key = "workspace.err.statusline_clone_busy"
	// KeyWorkspaceStatuslineCloneBusy はstatusline取得の clone のロックが持たれていたので workspace を作らずに見送るときに出る（issue #369）。
	KeyWorkspaceStatuslineCloneBusy Key = "workspace.statusline.clone_busy"
	// KeyWorkspaceElsewhereOtherInstance はその issue の branch が、同じ workspace.root の別の continuo（前の担当）の worktree に出たままのときに出る（issue #369）。
	KeyWorkspaceElsewhereOtherInstance Key = "workspace.elsewhere.other_instance"
	// KeyWorkspaceElsewhereNoInstance はその issue の branch が、どの ULID の段の下でもない worktree に出たままのときに出る（前の版の worktree か、別の workspace.root を使う continuo のもの。issue #369）。
	KeyWorkspaceElsewhereNoInstance Key = "workspace.elsewhere.no_instance"
	// KeyWorkspaceElsewhereClone はその issue の branch を、clone の作業ディレクトリそのものが出しているときに出る（issue #369）。
	KeyWorkspaceElsewhereClone Key = "workspace.elsewhere.clone"
)

// allKeys は宣言済みのキーを全部並べたものである。
//
// **新しいキーを足したらここにも足すこと。**test/internal/i18n がこの一覧と
// messages/ja.json を突き合わせるので、足し忘れるとテストが落ちる。
var allKeys = []Key{
	KeyDoctorLabelConfig,
	KeyDoctorLabelHerdr,
	KeyDoctorLabelClaude,
	KeyDoctorLabelRuntimeDir,
	KeyDoctorRuntimeDirOK,
	KeyDoctorRuntimeDirFailed,
	KeyDoctorRuntimeDirRemedy,
	KeyDoctorRuntimeDirInUse,
	KeyDoctorRuntimeDirStale,
	KeyDoctorRuntimeDirRemedyStale,
	KeyDoctorClaudeNotFound,
	KeyDoctorClaudeFound,
	KeyDoctorClaudeRemedyInstall,
	KeyDoctorLabelGHAuth,
	KeyDoctorLabelBoard,
	KeyDoctorLabelStatusNames,
	KeyDoctorLabelClone,
	KeyDoctorLabelTrust,
	KeyDoctorLabelCredentials,
	KeyDoctorSummaryAllOK,
	KeyDoctorSummaryUnknownOnly,
	KeyDoctorSummaryProblems,
	KeyDoctorConfigUnreadable,
	KeyDoctorConfigRemedyInit,
	KeyDoctorConfigRemedyPermission,
	KeyDoctorConfigRemedyLocal,
	KeyDoctorConfigRemedyFrontMatter,
	KeyDoctorConfigOK,
	KeyDoctorLabelClaudeHome,
	KeyDoctorLabelWorkspaceRoot,
	KeyDoctorLabelCleanupStates,
	KeyDoctorLabelRewriteKeys,
	KeyDoctorLabelMissingKeys,
	KeyDoctorMissingKeysConfigUnreadable,
	KeyDoctorMissingKeysUnreadable,
	KeyDoctorMissingKeysOK,
	KeyDoctorMissingKeysMissing,
	KeyDoctorMissingKeysMore,
	KeyDoctorMissingKeysRemedyShow,
	KeyDoctorMissingKeysRemedyApply,
	KeyDoctorRewriteKeysConfigUnreadable,
	KeyDoctorRewriteKeysBoardUnreadable,
	KeyDoctorRewriteKeysEmpty,
	KeyDoctorRewriteKeysOK,
	KeyDoctorRewriteKeysMissing,
	KeyDoctorRewriteKeysNote,
	KeyDoctorRewriteKeysRemedy,
	KeyDoctorLabelAutomations,
	KeyDoctorAutomationsConfigUnreadable,
	KeyDoctorAutomationsBoardUnreadable,
	KeyDoctorAutomationsUnreadable,
	KeyDoctorAutomationsNoneEnabled,
	KeyDoctorAutomationsOK,
	KeyDoctorAutomationsEmptyTable,
	KeyDoctorAutomationsNoteWorkflow,
	KeyDoctorAutomationsNoteMore,
	KeyDoctorAutomationsNoteScope,
	KeyDoctorAutomationsRemedyRewrite,
	KeyDoctorAutomationsRemedyDisable,
	KeyDoctorAutomationsRemedyIgnore,
	KeyDoctorLabelAgentTeams,
	KeyDoctorAgentTeamsConfigUnreadable,
	KeyDoctorAgentTeamsOff,
	KeyDoctorAgentTeamsOnSettings,
	KeyDoctorAgentTeamsOnShell,
	KeyDoctorAgentTeamsUnknownValue,
	KeyDoctorAgentTeamsNotFound,
	KeyDoctorAgentTeamsNoteUnread,
	KeyDoctorAgentTeamsRemedyOff,
	KeyDoctorAgentTeamsRemedyWhy,
	KeyDoctorCleanupStatesConfigUnreadable,
	KeyDoctorCleanupStatesDisabled,
	KeyDoctorCleanupStatesOK,
	KeyDoctorCleanupStatesMismatch,
	KeyDoctorCleanupStatesNote,
	KeyDoctorCleanupStatesRemedy,
	KeyDoctorFilesystemFault,
	KeyDoctorFilesystemRemedyMount,
	KeyDoctorFilesystemRemedyDmesg,
	KeyDoctorFilesystemRemedyDisk,
	KeyDoctorFilesystemRemedyRestart,
	KeyDoctorWriteRemedyPermission,
	KeyDoctorDefaultUsed,
	KeyDoctorClaudeHomeOK,
	KeyDoctorClaudeHomeFailed,
	KeyDoctorClaudeHomeReason,
	KeyDoctorWorkspaceRootOK,
	KeyDoctorWorkspaceRootFailed,
	KeyDoctorWorkspaceRootConfigUnreadable,
	KeyDoctorWorkspaceRootReason,
	KeyDoctorWorkspaceRootBrokenStop,
	KeyDoctorWorkspaceRootBrokenSkip,
	KeyDoctorWorkspaceRootBrokenScanFailed,
	KeyFsprobeDirEmpty,
	KeyFsprobeDirNotAbsolute,
	KeyFsprobeMkdirFailed,
	KeyFsprobeWriteFailed,
	KeyFsprobeCleanupFailed,
	KeyFsprobeHomeDirFailed,
	KeyFsprobeClaudeHomeFailed,
	KeyFsprobeWorkspaceRootFailed,
	KeyHandoffBidCandidacy,
	KeyHandoffBidDeadline,
	KeyHandoffBidDeadlineOne,
	KeyHandoffBidNoDeadline,
	KeyHandoffHoldAssigned,
	KeyHandoffHoldStarting,
	KeyHandoffHoldBidWon,
	KeyHandoffHoldStartingNoBranch,
	KeyHandoffHoldDirectChatReturned,
	KeyHandoffReleasedReassign,
	KeyHandoffReleasedDoNotPush,
	KeyHandoffReleasedWeeklyWaitLimit,
	KeyHandoffReleasedWeeklyWaitLimitNoPush,
	KeyHandoffReleasedWeeklyWaitLimitNotStarted,
	KeyHandoffReleasedHoldWithdrawn,
	KeyHandoffReleasedHandedOverHead,
	KeyHandoffReleasedHandedOverEmptyHead,
	KeyHandoffReleasedHandedOverNotContinuoHead,
	KeyHandoffReleasedHandedOverDirectChat,
	KeyHandoffReleasedHandedOverRemoved,
	KeyHandoffReleasedHandedOverKeptPushed,
	KeyHandoffReleasedHandedOverKept,
	KeyHandoffReleasedHandedOverNoWorktree,
	KeyHandoffLostReason,
	KeyDoctorHerdrConfigUnreadable,
	KeyDoctorHerdrSocketUnresolved,
	KeyDoctorHerdrRemedySocketAbs,
	KeyDoctorHerdrTimeout,
	KeyDoctorHerdrRemedyTimeout,
	KeyDoctorHerdrRemedyNotListening,
	KeyDoctorHerdrRemedyProtocol,
	KeyDoctorHerdrOK,
	KeyDoctorGHAuthConfigUnreadable,
	KeyDoctorGHAuthRemedyFixConfig,
	KeyDoctorGHAuthRemedyInstall,
	KeyDoctorGHAuthTimeout,
	KeyDoctorGHAuthRemedyTimeout,
	KeyDoctorGHAuthRemedyLogin,
	KeyDoctorGHAuthOK,
	KeyDoctorBoardConfigUnreadable,
	KeyDoctorBoardGHMissing,
	KeyDoctorBoardGHUnknown,
	KeyDoctorBoardTokenUnresolved,
	KeyDoctorBoardRemedyTokenSource,
	KeyDoctorBoardAdapterFailed,
	KeyDoctorBoardRemedyTracker,
	KeyDoctorBoardWhatBootstrap,
	KeyDoctorBoardWhatFetchIssues,
	KeyDoctorBoardWhatSchema,
	KeyDoctorBoardSchemaUnsupported,
	KeyDoctorBoardRemedySchemaGHES,
	KeyDoctorBoardRemedySchemaTenancy,
	KeyDoctorBoardOK,
	KeyDoctorBoardEndpointNote,
	KeyDoctorBoardTimeout,
	KeyDoctorBoardRemedyRetryConnection,
	KeyDoctorBoardRateLimited,
	KeyDoctorBoardRemedyWait,
	KeyDoctorBoardRemedyProvider,
	KeyDoctorBoardRemedyStatusOptions,
	KeyDoctorBoardRemedyTokenInvalid,
	KeyDoctorBoardFailed,
	KeyDoctorStatusNamesConfigUnreadable,
	KeyDoctorStatusNamesBoardUnreadable,
	KeyDoctorStatusNamesOK,
	KeyDoctorStatusNamesConfusing,
	KeyDoctorStatusNamesNote,
	KeyDoctorStatusNamesReasonSame,
	KeyDoctorStatusNamesReasonContains,
	KeyDoctorStatusNamesRemedyPickOne,
	KeyDoctorStatusNamesRemedyActiveStates,
	KeyDoctorStatusNamesRemedyOverlap,
	KeyDoctorCloneBinNotFound,
	KeyDoctorCloneRemedyInstallBin,
	KeyDoctorCloneBoardUnreadable,
	KeyDoctorCloneNoTargets,
	KeyDoctorCloneNoteGhqFailed,
	KeyDoctorCloneNoteMissing,
	KeyDoctorCloneRemedyGhqGet,
	KeyDoctorCloneNoteFound,
	KeyDoctorCloneDetailOK,
	KeyDoctorCloneDetailMissing,
	KeyDoctorCloneDetailUnknown,
	KeyDoctorCountUnknownSuffix,
	KeyDoctorTrustBoardUnreadable,
	KeyDoctorTrustNoTargets,
	KeyDoctorTrustHomeUnresolved,
	KeyDoctorTrustNoteNoClone,
	KeyDoctorTrustNoteUndecidable,
	KeyDoctorTrustNoteReason,
	KeyDoctorTrustRemedyRunTrust,
	KeyDoctorTrustDetailOK,
	KeyDoctorTrustDetailMissing,
	KeyDoctorTrustDetailUnknown,
	KeyDoctorCredentialsConfigUnreadable,
	KeyDoctorCredentialsRemedyFixConfig,
	KeyDoctorCredentialsNone,
	KeyDoctorCredentialsStatusline,
	KeyDoctorCredentialsTokenEnvEmpty,
	KeyDoctorCredentialsRemedyTokenEnv,
	KeyDoctorCredentialsEnvOK,
	KeyDoctorCredentialsEnvMissing,
	KeyDoctorCredentialsRemedySetEnv,
	KeyDoctorCredentialsHomeUnresolved,
	KeyDoctorCredentialsFileFound,
	KeyDoctorCredentialsFileMissing,
	KeyDoctorCredentialsRemedySkipped,
	KeyDoctorCredentialsKeychainOK,
	KeyDoctorCredentialsKeychainFailed,
	KeyDoctorCredentialsRemedyKeychain,
	KeyDoctorCredentialsKeychainTimeout,
	KeyDoctorCredentialsKeychainNoAccessToken,
	KeyDoctorCredentialsRemedyKeychainTimeout,
	KeyDoctorCredentialsRemedyUseKeychain,
	KeyCLIErrGetwd,
	KeyCLIErrResolveConfigPath,
	KeyCLIErrLoadConfig,
	KeyCLIErrGeneric,
	KeyCLIInitFlagForce,
	KeyCLIInitFlagOwner,
	KeyCLIInitFlagProject,
	KeyCLIInitFlagHost,
	KeyCLIInitFlagLanguage,
	KeyCLIInitErrOwnerInvalid,
	KeyCLIInitErrHostInvalid,
	KeyCLIInitErrLanguageInvalid,
	KeyCLIInitErrProjectPositive,
	KeyCLIInitErrTooManyPositional,
	KeyCLIInitOverwritten,
	KeyCLIInitCreated,
	KeyCLIInitErrAlreadyExists,
	KeyCLIInitErrDirNotFound,
	KeyCLIInitErrNotADirectory,
	KeyCLIInitErrSymlink,
	KeyCLIInitErrWriteFailed,
	KeyCLIInitWorkflowKept,
	KeyCLIInitCICreated,
	KeyCLIInitCIOverwritten,
	KeyCLIInitCIKept,
	KeyCLIInitCIAdvice,
	KeyCLIInitCIWriteFailed,
	KeyCLIInitLocalAdvice,
	KeyCLIInitDetectFilled,
	KeyCLIInitDetectUnfilled,
	KeyCLIInitDetectCandidate,
	KeyCLIInitDetectAdvice,
	KeyCLIInitDetectPlaceholderNote,
	KeySetupRoleDispatchDesc,
	KeySetupRoleRunningDesc,
	KeySetupRoleReviewDesc,
	KeySetupRoleBlockedDesc,
	KeySetupRoleDoneDesc,
	KeySetupRoleDirectChatDesc,
	KeySetupSkipOptional,
	KeySetupSkippedOptional,
	KeySetupSummarySkipped,
	KeyDoctorStatusNamesDirectChatMissing,
	KeyDoctorStatusNamesRemedyDirectChat,
	KeyDoctorStatusNamesDirectChatConflict,
	KeyDoctorStatusNamesRemedyDirectChatConflict,
	KeyCLISetupKeyNotWritten,
	KeySetupPromptOptionsHeader,
	KeySetupPromptOptionLine,
	KeySetupPromptIntroCount,
	KeySetupPromptIntroZero,
	KeySetupPromptIntroInterrupt,
	KeySetupPromptAsk,
	KeySetupPromptInput,
	KeySetupPromptAssigned,
	KeySetupErrNotANumber,
	KeySetupErrOutOfRange,
	KeySetupErrLineTooLong,
	KeySetupAbortReadFailed,
	KeySetupErrDuplicate,
	KeySetupSummaryHeader,
	KeySetupSummaryLine,
	KeySetupAbortTooFew,
	KeySetupAbortNoOption,
	KeySetupAbortRemedyUI,
	KeySetupAbortRemedyNoAPI,
	KeySetupAbortInterrupted,
	KeySetupAbortInputClosed,
	KeyCLISetupFlagOwner,
	KeyCLISetupFlagProject,
	KeyCLISetupFlagStatusField,
	KeyCLISetupErrOwnerInvalid,
	KeyCLISetupErrProjectPositive,
	KeyCLISetupErrStatusFieldEmpty,
	KeyCLISetupErrTooManyPositional,
	KeyCLISetupErrNotFound,
	KeyCLISetupErrNotFoundRemedy,
	KeyCLISetupErrKeysNotFound,
	KeyCLISetupErrHostInvalid,
	KeyCLISetupErrKeysNotRewritable,
	KeyCLISetupErrKeysNotRewritableRemedy,
	KeyCLISetupErrWouldBreakConfig,
	KeyCLISetupBoardUsing,
	KeyCLISetupWarnConfigLoad,
	KeyCLISetupErrDirNotFound,
	KeyCLISetupErrNotADirectory,
	KeyCLISetupErrSymlink,
	KeyCLISetupErrWriteFailed,
	KeyCLISetupUpdated,
	KeyCLISetupUpdatedKeysNote,
	KeyCLISetupUpdatedKey,
	KeyCLISetupBoardErrOwner,
	KeyCLISetupBoardRemedyOwner,
	KeyCLISetupBoardErrProject,
	KeyCLISetupBoardRemedyProject,
	KeyCLISetupBoardCandidate,
	KeyCLISetupBoardErr,
	KeyCLISetupBoardRemedyScope,
	KeyCLISetupBoardRemedyStatusField,
	KeyCLISetupBoardRemedyRateLimited,
	KeyCLISetupBoardRemedyGeneric,
	KeyCLITrustFlagDryRun,
	KeyCLITrustErrTooManyPositional,
	KeyCLITrustFetchingClone,
	KeyCLITrustFetchedClone,
	KeyCLITrustErrHomeDir,
	KeyCLITrustErrPlan,
	KeyCLITrustErrWriteRequirements,
	KeyCLITrustDryRunNote,
	KeyCLITrustWarnConcurrent,
	KeyCLITrustWarnCloseClaude,
	KeyCLITrustErrApply,
	KeyCLITrustErrWriteResult,
	KeyCLIDoctorErrTooManyPositional,
	KeyCLIDoctorWarnPathUnresolved,
	KeyCLIDoctorErrWriteReport,
	KeyCLIDoctorFlagMissingKeysPatch,
	KeyCLIDoctorErrMissingKeysPatch,
	KeyCLIAllowKeychainAccessErrTooManyPositional,
	KeyCLIAllowKeychainAccessNotDarwin,
	KeyCLIAllowKeychainAccessBefore,
	KeyCLIAllowKeychainAccessBeforeDialog,
	KeyCLIAllowKeychainAccessOK,
	KeyCLIAllowKeychainAccessFields,
	KeyCLIAllowKeychainAccessNoAccessToken,
	KeyCLIAllowKeychainAccessErrHeadline,
	KeyCLIAllowKeychainAccessErrHowTo,
	KeyCLIAllowKeychainAccessErrCauses,
	KeyCLIAllowKeychainAccessErrRemedy,
	KeyCLIAllowKeychainAccessTimeoutHeadline,
	KeyCLIAllowKeychainAccessTimeoutHowTo,
	KeyCLIAllowKeychainAccessTimeoutCauses,
	KeyCLIAllowKeychainAccessTimeoutRemedy,
	KeyCLIAbandonFlagDryRun,
	KeyCLIAbandonFlagForce,
	KeyCLIAbandonFlagTo,
	KeyCLIAbandonFlagPark,
	KeyCLIAbandonUsage,
	KeyCLIAbandonErrIssueURLRequired,
	KeyCLIAbandonErrTooManyPositional,
	KeyAbandonIssueURLEmpty,
	KeyAbandonIssueURLUnparsable,
	KeyAbandonIssueURLBadScheme,
	KeyAbandonIssueURLNoHost,
	KeyAbandonIssueURLBadShape,
	KeyAbandonIssueURLBadNumber,
	KeyAbandonIssueURLHostMismatch,
	KeyAbandonHerdrSocketUnresolved,
	KeyAbandonWorkspaceFailed,
	KeyAbandonErrConfigLoad,
	KeyAbandonErrBuild,
	KeyAbandonErrLockFile,
	KeyAbandonRunning,
	KeyAbandonRunningDryRun,
	KeyAbandonNotRunning,
	KeyAbandonErrScan,
	KeyAbandonNotFound,
	KeyAbandonOwnerRepoMismatch,
	KeyAbandonOwnerRepoUnreadable,
	KeyAbandonSlugMismatch,
	KeyAbandonSlugUnknown,
	KeyAbandonErrUndecided,
	KeyAbandonIdentityUnreadable,
	KeyAbandonIdentityMissing,
	KeyAbandonErrMultiple,
	KeyAbandonErrUnknownState,
	KeyAbandonToSkipped,
	KeyAbandonMultipleItem,
	KeyAbandonErrTracker,
	KeyAbandonBoardNotListed,
	KeyAbandonErrParkStateUnknown,
	KeyAbandonParkNotActive,
	KeyAbandonParkMoved,
	KeyAbandonErrParkActive,
	KeyAbandonErrParkDirectChat,
	KeyAbandonErrParkRewriteKey,
	KeyAbandonErrToDirectChat,
	KeyAbandonErrCurrentDirectChat,
	KeyAbandonErrParkFailed,
	KeyAbandonParkNotWritten,
	KeyAbandonParkLeftBehind,
	KeyAbandonErrPaneListCheck,
	KeyAbandonWaitingPane,
	KeyAbandonWaitingPaneListFailed,
	KeyAbandonPaneGone,
	KeyAbandonErrPaneRemains,
	KeyAbandonErrPaneAliveNotRunning,
	KeyAbandonErrPaneAliveRunning,
	KeyAbandonPaneCheckSkipped,
	KeyAbandonPaneAliveForced,
	KeyAbandonErrPaneWaitInterrupted,
	KeyAbandonErrPaneWaitInterruptedUnknown,
	KeyAbandonErrInspect,
	KeyAbandonPlanHeader,
	KeyAbandonPlanIssue,
	KeyAbandonPlanStatus,
	KeyAbandonPlanStatusUnknown,
	KeyAbandonPlanWorktree,
	KeyAbandonPlanBranch,
	KeyAbandonPlanHerdrWorkspace,
	KeyAbandonPlanPane,
	KeyAbandonPlanPaneNone,
	KeyAbandonPlanPaneUnknown,
	KeyAbandonPlanDirty,
	KeyAbandonPlanDirtyAtLeast,
	KeyAbandonPlanDirtyUnknown,
	KeyAbandonPlanUnpushed,
	KeyAbandonPlanUnpushedUnknown,
	KeyAbandonPlanUndetermined,
	KeyAbandonPlanBaseUnknown,
	KeyAbandonPlanDiffFromBase,
	KeyAbandonPlanNoDiffFromBase,
	KeyAbandonPlanParkPending,
	KeyAbandonDryRunNote,
	KeyAbandonErrLossWithoutForce,
	KeyAbandonErrUndeterminedWithoutForce,
	KeyAbandonErrCleanup,
	KeyAbandonErrDeferred,
	KeyAbandonDeferredReason,
	KeyAbandonRemoved,
	KeyAbandonRemovedBranchAbsent,
	KeyAbandonRemovedWithLeftovers,
	KeyAbandonLeftover,
	KeyAbandonNotice,
	KeyAbandonOrphanBranchUnknown,
	KeyAbandonOrphanBranchNone,
	KeyAbandonOrphanBranchFound,
	KeyAbandonOrphanBranchUnpushed,
	KeyAbandonOrphanBranchUnpushedUnknown,
	KeyAbandonOrphanBranchDisabled,
	KeyAbandonErrOrphanBranchWithoutForce,
	KeyAbandonErrOrphanBranchDeleteFailed,
	KeyAbandonOrphanBranchRemoved,
	KeyAbandonStatusLeftAlone,
	KeyAbandonAssigneeForeign,
	KeyAbandonErrAssigneeForeignPaneAlive,
	KeyAbandonErrAssigneeUnreadable,
	KeyAbandonErrStatusTargetUnknown,
	KeyAbandonStatusMoved,
	KeyAbandonErrStatusFailed,
	KeyAbandonStatusNotWritten,
	KeyCLIMainUsage,
	KeyCLIMainFlagLogLevel,
	KeyCLIMainFlagPort,
	KeyCLIMainErrPortRange,
	KeyCLIMainErrTooManyPositional,
	KeyCLIMainStarting,
	KeyCLIHookFlagSocket,
	KeyCLIHookFlagPendingDir,
	KeyCLIHookErrPositional,
	KeyCLIHookErrSocketRequired,
	KeyCLIHookErrPendingDirRequired,
	KeyCLIHookErrSocketAbs,
	KeyCLIHookErrPendingDirAbs,
	KeyCLIHookTruncated,
	KeyCLIHookSpilled,
	KeyCLIHookDropped,
	KeyDashboardMeta,
	KeyDashboardCaptionRuns,
	KeyDashboardColIssue,
	KeyDashboardColStatus,
	KeyDashboardColTurn,
	KeyDashboardColLastHook,
	KeyDashboardColTokensTotal,
	KeyDashboardBadgeWaitingQuota,
	KeyDashboardBadgeRetry,
	KeyDashboardBadgeResume,
	KeyDashboardNoHookYet,
	KeyDashboardTokensAt,
	KeyDashboardTokensNotCounted,
	KeyDashboardNoRuns,
	KeyDashboardNoteLastHook,
	KeyDashboardCaptionTokens,
	KeyDashboardColAPICalls,
	KeyDashboardColInput,
	KeyDashboardColCacheCreation,
	KeyDashboardColCacheRead,
	KeyDashboardColOutput,
	KeyDashboardTotal,
	KeyDashboardNoteTokens,
	KeyDashboardCaptionCumulative,
	KeyDashboardNoteCumulative,
	KeyDashboardAgoSeconds,
	KeyDashboardAgoMinutes,
	KeyDashboardAgoHours,
	KeyDashboardNone,
	KeyDashboardCaptionGated,
	KeyDashboardColGatedReason,
	KeyDashboardColGatedSince,
	KeyDashboardColGatedRemedy,
	KeyDashboardNoGated,
	KeyDashboardNoteGated,
	KeyDashboardGateReasonForeignOption,
	KeyDashboardGateRemedyForeignOption,
	KeyDashboardGateReasonDuplicateField,
	KeyDashboardGateRemedyDuplicateField,
	KeyDashboardBadgeNotNoticed,
	KeyDashboardBadgeNoticeCapped,
	KeyDashboardBadgeNoticeNoBody,
	KeyDashboardBadgeNoticeFailed,
	KeyDashboardCaptionQuota,
	KeyDashboardColQuotaKind,
	KeyDashboardColQuotaPercent,
	KeyDashboardColQuotaMargin,
	KeyDashboardColQuotaResets,
	KeyDashboardBadgeQuotaShort,
	KeyDashboardBadgeQuotaFull,
	KeyDashboardBadgeQuotaStale,
	KeyDashboardBadgeNewWorkBlocked,
	KeyDashboardBadgeWaitingHandoff,
	KeyDashboardQuotaDisabled,
	KeyDashboardQuotaNeverRead,
	KeyDashboardQuotaUnusable,
	KeyDashboardQuotaLastRead,
	KeyDashboardQuotaResetsUnknown,
	KeyDashboardQuotaKindSession,
	KeyDashboardQuotaKindWeeklyAll,
	KeyDashboardQuotaKindWeeklyScoped,
	KeyDashboardUntilSeconds,
	KeyDashboardUntilMinutes,
	KeyDashboardUntilHours,
	KeyDashboardUntilDays,
	KeyDashboardNoteQuota,
	KeyLockErrAlreadyRunning,
	KeyLockAcquireOpenFailed,
	KeyLockAcquireAlreadyRunning,
	KeyLockReleaseUnlockFailed,
	KeyLockReleaseCloseFailed,
	KeySocketpathCheckAbsNotAbsolute,
	KeySocketpathCheckPathLenTooLong,
	KeySocketpathEnsureDirParentMkdirFailed,
	KeySocketpathEnsureDirChmodFailed,
	KeySocketpathEnsureDirMkdirFailed,
	KeySocketpathCheckExistingDirLstatFailed,
	KeySocketpathCheckExistingDirSymlink,
	KeySocketpathCheckExistingDirNotADirectory,
	KeySocketpathCheckExistingDirPermTooOpen,
	KeySocketpathSourceEnvRuntimeDir,
	KeySocketpathSourceEnvXDGRuntimeDir,
	KeySocketpathSourceEnvTMPDir,
	KeyConfigResolvePathWorkDirNotAbsolute,
	KeyConfigLoadPathNotAbsolute,
	KeyConfigLoadReadFailed,
	KeyConfigLoadFrontMatterSplitFailed,
	KeyConfigLoadFrontMatterInvalid,
	KeyConfigLoadExpandFailed,
	KeyConfigLoadLocalReadFailed,
	KeyConfigLoadMergedLabel,
	KeyConfigFrontMatterNoStartDelimiter,
	KeyConfigFrontMatterNoEndDelimiter,
	KeyConfigPlaceholderRemaining,
	KeyConfigPlaceholderItem,
	KeyConfigValidateInvalidValue,
	KeyConfigValidateRequired,
	KeyConfigHostEmpty,
	KeyConfigHostInvalidChar,
	KeyConfigHostInvalidEdge,
	KeyConfigHostEnvMismatch,
	KeyConfigValidateBranchTemplateNeedsIssueNumber,
	KeyConfigValidateHandoffBidWindowRange,
	KeyConfigValidateHandoffIdleTimeoutRange,
	KeyConfigValidateDirectChatStateConflict,
	KeyConfigValidateHandoffProgressIntervalRange,
	KeyConfigValidateHandoffProgressIntervalTooLong,
	KeyConfigValidateHandoffMarginRange,
	KeyConfigValidateTrustNewBranchFromEmpty,
	KeyConfigValidateTrustNewBranchFromNotString,
	KeyConfigValidateTrustNewBranchFromNameOnly,
	KeyConfigValidateTrustNewBranchFromUnsupportedName,
	KeyConfigValidateTrustNewBranchFromConflict,
	KeyConfigValidateHandoffMarginDaysRange,
	KeyConfigValidateHandoffMarginDaysNoValue,
	KeyConfigValidateHandoffMarginDaysNotInteger,
	KeyConfigValidateRateLimitWeeklyWaitRange,
	KeyConfigExpandTrailingDollar,
	KeyConfigExpandUnclosedBrace,
	KeyConfigExpandEmptyEnvName,
	KeyConfigExpandInvalidDollarForm,
	KeyConfigExpandEnvUndefined,
	KeyConfigExpandEnvEmpty,
	KeyConfigExpandHomeDirFailed,
	KeyConfigExpandTildeUserUnsupported,
	KeyHerdrPingCallFailed,
	KeyHerdrPingUnmarshalFailed,
	KeyHerdrCheckProtocolPingFailed,
	KeyHerdrCheckProtocolVersionMismatch,
	KeyHerdrCallUnmarshalFailed,
	KeyHerdrCallRequestIDFailed,
	KeyHerdrCallMarshalParamsFailed,
	KeyHerdrCallMarshalRequestFailed,
	KeyHerdrCallCanceled,
	KeyHerdrCallSocketConnectFailed,
	KeyHerdrCallSetDeadlineFailed,
	KeyHerdrCallSendFailed,
	KeyHerdrCallResponseTimeout,
	KeyHerdrCallResponseReadFailed,
	KeyHerdrCallResponseTruncated,
	KeyHerdrCallResponseNotJSON,
	KeyHerdrErrorWithCause,
	KeyHerdrErrorWithoutCause,
	KeyHerdrSocketPathNotAbsolute,
	KeyHerdrSocketPathHomeDirFailed,
	KeyHerdrSocketPathSourceConfig,
	KeyHerdrAgentInvalidName,
	KeyHerdrAgentSendKeysEmpty,
	KeyHerdrPaneEnvShellNotForeground,
	KeyHerdrPaneEnvNotEchoed,
	KeyHerdrPaneEnvUnsafeValue,
	KeyHerdrPaneEnvErrorWithCause,
	KeyHerdrPaneEnvErrorWithoutCause,
	KeyClaudedirNotLoggedIn,
	KeyClaudedirConfigFileUnreadable,
	KeyClaudedirLoginSteps,
	KeyOrchestratorPassClaudeConfigDirFailed,
	KeyTrustApplyConfigDirNotLoggedIn,
	KeyDoctorClaudeHomeConfigDirNotLoggedIn,
	KeyTrackerAssigneeFieldProjectNotFound,
	KeyTrackerAssigneeFieldTooManyPages,
	KeyTrackerAssigneeFieldUnexpectedNode,
	KeyTrackerAssigneeFieldMissingForSet,
	KeyTrackerAssigneeFieldMissingForClear,
	KeyTrackerAssigneeOptionsFieldNotFoundAfterCreate,
	KeyTrackerAssigneeOptionsFieldVanished,
	KeyTrackerAssigneeOptionsKeepNotOwn,
	KeyTrackerAssigneeOptionsAddedNotFound,
	KeyTrackerCommentAssociationBadURL,
	KeyTrackerCommentAssociationRequestFailed,
	KeyTrackerCommentAssociationUnparsable,
	KeyTrackerCommentAssociationMissing,
	KeyTrackerGHAuthTokenRunFailed,
	KeyTrackerGHAuthTokenEmptyOutput,
	KeyTrackerGHAPIUserRunFailed,
	KeyTrackerGHAPIUserEmptyOutput,
	KeyTrackerGHAuthStatusStartFailed,
	KeyTrackerGHAvailableNotInPath,
	KeyTrackerGHScopeNoActiveAccount,
	KeyTrackerGHScopeTokenUnverified,
	KeyTrackerGHScopeMissingScope,
	KeyHookserverStartListenFailed,
	KeyHookserverRemoveStaleSocketLstatFailed,
	KeyHookserverRemoveStaleSocketAlreadyListening,
	KeyHookserverRemoveStaleSocketRemoveFailed,
	KeyStatuslineserverStartListenFailed,
	KeyStatuslineserverRemoveStaleLstatFailed,
	KeyStatuslineserverRemoveStaleAlreadyListening,
	KeyStatuslineserverRemoveStaleRemoveFailed,
	KeyStatuslineserverAlreadyStarted,
	KeyHookserverCloseListenerCloseFailed,
	KeyHookserverDecodeEventNotObject,
	KeyHookserverPendingDirsIssuesDirUnreadable,
	KeyHookserverPendingNotRegularFile,
	KeyHookserverReadPendingFileTooLarge,
	KeyHookclientForwardNoPendingDir,
	KeyHookclientForwardSpillFailed,
	KeyHookclientReadInputReadFailed,
	KeyHookclientTruncatedLineHeadUnreadable,
	KeyHookclientTruncatedLineNotObject,
	KeyHookclientTruncatedLineNoFields,
	KeyHookclientTruncatedLineMarshalFailed,
	KeyHookclientCompactLineUnmarshalFailed,
	KeyHookclientCompactLineNotObject,
	KeyHookclientCompactLineCompactFailed,
	KeyHookclientSendToSocketPathEmpty,
	KeyHookclientSendToSocketDialFailed,
	KeyHookclientSendToSocketDeadlineFailed,
	KeyHookclientSendToSocketWriteFailed,
	KeyHookclientSpillDirNotAbsolute,
	KeyHookclientSpillMkdirFailed,
	KeyHookclientSpillCreateFailed,
	KeyHookclientSpillWriteFailed,
	KeyHookclientSpillRenameFailed,
	KeyHookclientSpillNameConflict,
	KeyHookclientCheckPendingCapacityLimitReached,
	KeyRatelimitNewReaderHomeDirFailed,
	KeyRatelimitCredentialsFileNotExist,
	KeyRatelimitCredentialsRemedyKeychain,
	KeyRatelimitCredentialsRemedyEnv,
	KeyRatelimitFetchNoWindows,
	KeyRatelimitFetchRateLimited,
	KeyRatelimitFetchRequestBuildFailed,
	KeyRatelimitFetchRequestFailed,
	KeyRatelimitFetchBodyReadFailed,
	KeyRatelimitFetchUnexpectedStatus,
	KeyRatelimitFetchParseFailed,
	KeyRatelimitTokenEnvNameEmpty,
	KeyRatelimitTokenEnvValueEmpty,
	KeyRatelimitCredentialsFileHomeDirUnknown,
	KeyRatelimitCredentialsFileReadFailed,
	KeyRatelimitCredentialsFileNotRegularFile,
	KeyRatelimitCredentialsFileParseFailed,
	KeyRatelimitCredentialsFileAccessTokenMissing,
	KeyRatelimitKeychainBinaryNotFound,
	KeyRatelimitKeychainTimeout,
	KeyRatelimitKeychainCanceled,
	KeyRatelimitKeychainRunFailed,
	KeyRatelimitKeychainParseFailed,
	KeyRatelimitKeychainOauthMissing,
	KeyRatelimitKeychainAccessTokenMissing,
	KeyRatelimitErrNoCredentials,
	KeyRatelimitErrKeychainTimeout,
	KeyRatelimitErrKeychainCanceled,
	KeyServerNewPortOutOfRange,
	KeyServerStartListenFailed,
	KeyServerCloseShutdownFailed,
	KeyServerWriteJSONEncodeFailed,
	KeyScaffoldFileReadFailed,
	KeyScaffoldFileStatFailed,
	KeyScaffoldFileWriteFailed,
	KeyScaffoldFileCloseFailed,
	KeyScaffoldFileCreateFailed,
	KeyScaffoldDirStatFailed,
	KeyScaffoldDirEvalSymlinksFailed,
	KeyScaffoldDirGetwdFailed,
	KeyScaffoldDirAbsFailed,
	KeyScaffoldWriteSymlinkNotFollowed,
	KeyScaffoldWorkflowWriteLanguage,
	KeyScaffoldUpdateSymlinkNotFollowed,
	KeyScaffoldUpdateNotRegularFile,
	KeyScaffoldUpdateTempCreateFailed,
	KeyScaffoldUpdateChmodFailed,
	KeyScaffoldUpdateSyncFailed,
	KeyScaffoldUpdateRenameFailed,
	KeyScaffoldMissingKeysNoFrontMatter,
	KeyScaffoldMissingKeysTemplateBroken,
	KeyScaffoldGHRunFailed,
	KeyScaffoldGHRunFailedWithStderr,
	KeyScaffoldGHNotFound,
	KeyScaffoldErrAlreadyExists,
	KeyScaffoldErrDirNotFound,
	KeyScaffoldErrNotADirectory,
	KeyScaffoldErrSymlink,
	KeyScaffoldErrNotFound,
	KeyScaffoldErrKeysNotFound,
	KeyScaffoldErrStatusesIncomplete,
	KeyScaffoldErrKeysNotRewritable,
	KeyScaffoldErrHostInvalid,
	KeyScaffoldErrWouldBreakConfig,
	KeyScaffoldDetectGHNotFound,
	KeyScaffoldDetectAdviceProjectScope,
	KeyScaffoldDetectOwnerFromFlag,
	KeyScaffoldDetectOwnerAPIEmpty,
	KeyScaffoldDetectOwnerAPIInvalid,
	KeyScaffoldDetectOwnerAPILogin,
	KeyScaffoldDetectOwnerGHFailed,
	KeyScaffoldDetectOwnerFollowedBoard,
	KeyScaffoldDetectOwnerAdviceLogin,
	KeyScaffoldDetectOwnerAdviceFlag,
	KeyScaffoldDetectAdviceHostFlag,
	KeyScaffoldDetectOwnerAdviceWhere,
	KeyScaffoldDetectProjectFromFlag,
	KeyScaffoldDetectProjectNoOwner,
	KeyScaffoldDetectProjectListFailed,
	KeyScaffoldDetectProjectNone,
	KeyScaffoldDetectProjectSingle,
	KeyScaffoldDetectProjectMultiple,
	KeyScaffoldDetectProjectAdviceOwnerFirst,
	KeyScaffoldDetectProjectAdviceFlag,
	KeyScaffoldDetectProjectAdviceCreate,
	KeyScaffoldDetectProjectAdviceOtherOwner,
	KeyScaffoldDetectProjectAdviceRerun,
	KeyScaffoldDetectProjectAdvicePick,
	KeyScaffoldDetectProjectAdvicePickOwner,
	KeyScaffoldDetectRepositoriesNoOwnerOrProject,
	KeyScaffoldDetectRepositoriesItemListFailed,
	KeyScaffoldDetectRepositoriesItemListUnparsable,
	KeyScaffoldDetectRepositoriesNoIssue,
	KeyScaffoldDetectRepositoriesListed,
	KeyScaffoldDetectRepositoriesAdviceDecideFirst,
	KeyScaffoldDetectRepositoriesAdviceWriteByHandOptional,
	KeyScaffoldDetectRepositoriesAdviceWriteOwnerRepoOptional,
	KeyScaffoldDetectRepositoriesAdviceWriteOwnerRepo,
	KeyScaffoldDetectRepositoriesAdviceWriteWanted,
	KeyScaffoldDetectRepositoriesAdviceRemoveUnneeded,
	KeyScaffoldDetectRepositoriesAdviceDryRun,
	KeyScaffoldDetectRepositoriesAdviceTruncated,
	KeySetupBoardOwnerMissing,
	KeySetupBoardProjectNumberMissing,
	KeySetupBoardFieldListUnparsable,
	KeySetupBoardFieldNotSingleSelect,
	KeySetupBoardFieldNotFound,
	KeyTrustParseOrderedObjectInvalidJSON,
	KeyTrustParseOrderedObjectNotObject,
	KeyTrustParseOrderedObjectKeyUnreadable,
	KeyTrustParseOrderedObjectKeyNotString,
	KeyTrustParseOrderedObjectValueUnreadable,
	KeyTrustParseOrderedObjectObjectNotClosed,
	KeyTrustMarshalIndentKeyEncodeFailed,
	KeyTrustMarshalIndentValueIndentFailed,
	KeyTrustRunGitToplevelRunFailed,
	KeyTrustRunGitToplevelRunFailedWithStderr,
	KeyTrustRunGitToplevelEmptyOutput,
	KeyTrustOptionsHomeDirNotAbsolute,
	KeyTrustApplyProjectsMarshalFailed,
	KeyTrustApplyRootMarshalFailed,
	KeyTrustApplyReplaceFailed,
	KeyTrustProjectsObjectUnparsable,
	KeyTrustMarkTrustedEntryMarshalFailed,
	KeyTrustMarkTrustedEntryUnparsable,
	KeyTrustMarkTrustedFlagNotBool,
	KeyTrustMarkTrustedEntryRemarshalFailed,
	KeyTrustReadClaudeConfigNotFound,
	KeyTrustReadClaudeConfigStatFailed,
	KeyTrustReadClaudeConfigSymlink,
	KeyTrustReadClaudeConfigNotRegularFile,
	KeyTrustReadClaudeConfigReadFailed,
	KeyTrustWriteBackupCreateFailed,
	KeyTrustWriteBackupWriteFailed,
	KeyTrustWriteBackupSyncFailed,
	KeyTrustWriteBackupCloseFailed,
	KeyTrustReplaceFileTempCreateFailed,
	KeyTrustReplaceFileChmodFailed,
	KeyTrustReplaceFileWriteFailed,
	KeyTrustReplaceFileSyncFailed,
	KeyTrustReplaceFileCloseFailed,
	KeyTrustReplaceFileRenameFailed,
	KeyWorkspaceRunHookOutputFileCreateFailed,
	KeyWorkspaceRunHookRunFailed,
	KeyWorkspaceResolveWorkspaceIDPathMismatch,
	KeyWorkspaceRemoveWorktreeWorkspaceIDUnknown,
	KeyWorkspaceRemoveWorktreeWorktreeRemoveFailed,
	KeyWorkspaceRemoveWorktreeByHandFailed,
	KeyWorkspaceRemoveWorktreeStillThere,
	KeyWorkspaceRemoveWorktreeRepoUnknown,
	KeyWorkspaceIssueBranchCloneNotFound,
	KeyWorkspaceIssueBranchUsedByWorktree,
	KeyWorkspaceLeftoverPruneSkipped,
	KeyWorkspaceLeftoverBranchDisabled,
	KeyWorkspaceLeftoverBranchUndeletable,
	KeyWorkspaceLeftoverBranchDeleteFailed,
	KeyWorkspaceLeftoverPruneFailed,
	KeyWorkspaceLeftoverPruneRepoUnknown,
	KeyWorkspaceLeftoverWorkspaceListFailed,
	KeyWorkspaceLeftoverWorkspaceCloseNotRun,
	KeyWorkspaceLeftoverWorkspaceCloseFailed,
	KeyWorkspaceLeftoverBranchReasonNoIdentity,
	KeyWorkspaceLeftoverBranchReasonRepoUnknown,
	KeyWorkspaceLeftoverBranchReasonNormalized,
	KeyWorkspaceLeftoverBranchReasonNoPrefix,
	KeyWorkspaceLeftoverBranchReasonPrefixMismatch,
	KeyWorkspaceLeftoverBranchReasonHeadUnreadable,
	KeyWorkspaceLeftoverBranchReasonHeadMismatch,
	KeyWorkspaceGitWorktreeBranchAtNotRegistered,
	KeyWorkspaceVerifiedRepoCommonDirUnreadable,
	KeyWorkspaceUndeterminedDirty,
	KeyWorkspaceUndeterminedUnpushed,
	KeyWorkspaceRunGitOutputTooLarge,
	KeyWorkspaceRunGitRunFailed,
	KeyWorkspaceGitExitCodeStartFailed,
	KeyWorkspaceGitWorktreeListOutputUnreadable,
	KeyWorkspaceGitWorktreeAddOrphanCheckFailed,
	KeyWorkspaceGitWorktreeAddOrphanDeleteFailed,
	KeyWorkspaceGitWorktreeAddOrphanDeleted,
	KeyWorkspaceBrokenIdentityMissing,
	KeyWorkspaceBrokenIdentityUnreadable,
	KeyWorkspaceBrokenStepAbandon,
	KeyWorkspaceBrokenStepAbandonUnknown,
	KeyWorkspaceBrokenStepBackup,
	KeyWorkspaceBrokenStepInspect,
	KeyWorkspaceBrokenRefStatFailed,
	KeyWorkspaceBrokenRefRemoveFailed,
	KeyWorkspaceBrokenRefResolveFailed,
	KeyWorkspaceBrokenRefRemoved,
	KeyWorkspaceBrokenRefRemovedWithTip,
	KeyWorkspaceBrokenRefBranchCheckFailed,
	KeyWorkspaceBrokenRefBranchSurvived,
	KeyWorkspaceWorktreeHeadRefsUnreadable,
	KeyWorkspaceGitAheadOfUpstreamCountUnreadable,
	KeyWorkspaceGitNoDiffFromBaseUnexpectedExitCode,
	KeyWorkspaceGitBranchExistsUnexpectedExitCode,
	KeyWorkspaceGitUnpushedCountUnreadable,
	KeyWorkspaceGitFetchLinkedBranchFailed,
	KeyWorkspaceGitFetchStartBranchFailed,
	KeyWorkspaceGhqNameInvalid,
	KeyWorkspaceRunGhqListStartFailed,
	KeyWorkspaceRunGhqListExitFailed,
	KeyWorkspaceGitLocalBranchesOutputUnreadable,
	KeyWorkspaceRunGhqGetStartFailed,
	KeyWorkspaceRunGhqGetExitFailed,
	KeyWorkspaceOwnerRepoFromWorktreePathRelFailed,
	KeyWorkspaceOwnerRepoFromWorktreePathLayoutMismatch,
	KeyWorkspaceVerifiedRepoCloneNotFound,
	KeyWorkspaceVerifiedRepoRepoMismatch,
	KeyWorkspaceEnsureRootRootEmpty,
	KeyWorkspaceEnsureRootRootNotAbsolute,
	KeyWorkspaceEnsureRootMkdirFailed,
	KeyWorkspaceEnsureRootSymlinkUnresolvable,
	KeyWorkspaceLabelWorktreePath,
	KeyWorkspaceLabelIssueSettingsFile,
	KeyWorkspaceCheckUnderNotAbsolute,
	KeyWorkspaceCheckUnderSameAsRoot,
	KeyWorkspaceCheckUnderOutsideRoot,
	KeyWorkspaceCheckContainmentResolvedSymlinkUnresolvable,
	KeyWorkspaceCheckContainmentResolvedOutsideRoot,
	KeyWorkspaceRenderBranchTemplateUnparsable,
	KeyWorkspaceRenderBranchTemplateRenderFailed,
	KeyWorkspaceRenderBranchRenderedEmpty,
	KeyWorkspaceScanLevelRootUnreadable,
	KeyWorkspaceCheckTrustForClonePathToplevelFailed,
	KeyWorkspaceCheckTrustForClonePathConfigUnreadable,
	KeyWorkspaceCheckTrustForClonePathConfigUnparsable,
	KeyWorkspaceCheckTrustCloneMissing,
	KeyWorkspaceCheckTrustForClonePathConfigMissing,
	KeyWorkspaceCheckTrustForClonePathKeyMissing,
	KeyWorkspaceCheckTrustForClonePathNotAccepted,
	KeyWorkspaceCheckTrustForClonePathTrusted,
	KeyWorkspaceValidateIdentityFileNameEmpty,
	KeyWorkspaceValidateIdentityFileNameHasSpaces,
	KeyWorkspaceValidateIdentityFileNameHasSeparator,
	KeyWorkspaceValidateIdentityFileNameNotAFileName,
	KeyWorkspaceReadIdentityReadFailed,
	KeyWorkspaceReadIdentityNotRegular,
	KeyWorkspaceReadIdentityTooLarge,
	KeyWorkspaceWriteIdentityMarshalFailed,
	KeyWorkspaceWriteFileAtomicTempCreateFailed,
	KeyWorkspaceWriteFileAtomicWriteFailed,
	KeyWorkspaceWriteFileAtomicChmodFailed,
	KeyWorkspaceWriteFileAtomicCloseFailed,
	KeyWorkspaceWriteFileAtomicRenameFailed,
	KeyWorkspaceRegisterExcludeInfoDirCreateFailed,
	KeyWorkspaceRegisterExcludeReadFailed,
	KeyWorkspaceRegisterExcludeOpenFailed,
	KeyWorkspaceRegisterExcludeWriteFailed,
	KeyWorkspaceRegisterExcludeCloseFailed,
	KeyWorkspaceNewSettingsRootNotAbsolute,
	KeyWorkspaceNewHomeDirUnknown,
	KeyWorkspaceNewLoopMissing,
	KeyWorkspacePrepareCloneNotFound,
	KeyWorkspacePrepareStatFailed,
	KeyWorkspacePrepareBranchInUseElsewhere,
	KeyWorkspaceErrWorktreeBranchMismatch,
	KeyWorkspaceErrCloneBusy,
	KeyWorkspaceStatuslineHerdrMissing,
	KeyWorkspaceStatuslineCreateFailed,
	KeyWorkspaceStatuslineCreateNoID,
	KeyWorkspacePrepareBranchMismatch,
	KeyWorkspaceErrWorktreeDetached,
	KeyWorkspaceErrRetryable,
	KeyWorkspacePrepareDetachedHead,
	KeyWorkspacePrepareUnregisteredWorktree,
	KeyWorkspacePrepareParentDirCreateFailed,
	KeyWorkspacePrepareWorktreeOpenFailed,
	KeyWorkspacePrepareWorktreePathMismatch,
	KeyWorkspaceResolveBaseDefaultBranchMissing,
	KeyWorkspaceResolveBaseDefaultBranchNotString,
	KeyWorkspaceResolveBaseUnsupportedName,
	KeyOrchestratorNewExecutablePathUnknown,
	KeyOrchestratorResolveAgentNameAgentListFailed,
	KeyOrchestratorResolveAgentNameInvalidName,
	KeyOrchestratorResolveAgentNameNoFreeName,
	KeyOrchestratorNewSessionUUIDRandFailed,
	KeyOrchestratorRenderFirstPromptTemplateUnparsable,
	KeyOrchestratorRenderFirstPromptRenderFailed,
	KeyOrchestratorWriteSettingsFileDirCreateFailed,
	KeyOrchestratorWriteSettingsFilePendingDirCreateFailed,
	KeyOrchestratorWriteSettingsFileMarshalFailed,
	KeyOrchestratorWriteSettingsFileWriteFailed,
	KeyOrchestratorReadTranscriptReadFailed,
	KeyOrchestratorOpenRegularFileOpenFailed,
	KeyOrchestratorOpenRegularFileStatFailed,
	KeyOrchestratorOpenRegularFileNotRegularFile,
	KeyOrchestratorStartRunStatusUpdateFailed,
	KeyOrchestratorStartRunWorktreePrepareFailed,
	KeyOrchestratorStartRunAfterCreateHookFailed,
	KeyOrchestratorStartRunIdentityWriteFailed,
	KeyOrchestratorStartRunBeforeRunHookFailed,
	KeyOrchestratorStartRunPaneRenameFailed,
	KeyOrchestratorStartRunAgentStartFailed,
	KeyOrchestratorResolvePaneWorkspaceIDEmpty,
	KeyOrchestratorResolvePanePaneListFailed,
	KeyOrchestratorResolvePanePaneCountUnexpected,
	KeyOrchestratorConfirmStartupAgentGetFailed,
	KeyOrchestratorConfirmStartupBlocked,
	KeyOrchestratorConfirmStartupWorkingTimeout,
	KeyOrchestratorConfirmStartupUnknownStatus,
	KeyOrchestratorConfirmStartupNotInteractive,
	KeyOrchestratorBlockedScreenExtracted,
	KeyOrchestratorBlockedScreenFallback,
	KeyOrchestratorBlockedScreenReadFailed,
	KeyOrchestratorBlockedScreenNotBlocked,
	KeyOrchestratorBlockedScreenErrNoAgent,
	KeyOrchestratorBlockedScreenErrEmpty,
	KeyOrchestratorBlockedScreenOmitted,
	KeyOrchestratorBlockedScreenTruncated,
	KeyOrchestratorBlockedScreenKindToolHeading,
	KeyOrchestratorBlockedScreenKindTool,
	KeyOrchestratorBlockedScreenKindFolderTrust,
	KeyOrchestratorBlockedScreenKindAsk,
	KeyOrchestratorBlockedScreenKindUnknown,
	KeyOrchestratorBlockedScreenRecurTool,
	KeyOrchestratorBlockedScreenRecurFolderTrust,
	KeyOrchestratorBlockedScreenRecurAsk,
	KeyOrchestratorBlockedScreenRecurUnknown,
	KeyOrchestratorBlockedScreenRemedyTool,
	KeyOrchestratorBlockedScreenRemedyToolAllow,
	KeyOrchestratorBlockedScreenRemedyGeneric,
	KeyOrchestratorBlockedScreenRemedyFolderTrust,
	KeyOrchestratorBlockedScreenRemedyAsk,
	KeyOrchestratorBlockedScreenEscNote,
	KeyOrchestratorBlockedScreenCauseRecoveryStartup,
	KeyOrchestratorBlockedScreenCauseCommentTurn,
	KeyOrchestratorCommentRequestEscNote,
	KeyOrchestratorErrStartupBusy,
	KeyOrchestratorAssigneeFieldWriteRefused,
	KeyOrchestratorAssigneeFieldPrepareFailed,
	KeyOrchestratorAssigneeOwnOptionMissing,
	KeyOrchestratorAssociationUnreadable,
	KeyOrchestratorDirectChatReady,
	KeyOrchestratorRelayClosedRecord,
	KeyOrchestratorDirectChatAssigneeEmpty,
	KeyOrchestratorDirectChatSetupLimit,
	KeyOrchestratorRestoreBrokenWorktreeStop,
	KeyOrchestratorRestoreHookListenFailed,
	KeyDaemonErrStartup,
	KeyDaemonRunConfigLoadFailed,
	KeyDaemonRunSocketPathUnresolved,
	KeyDaemonRunSocketDirFailed,
	KeyDaemonRunAlreadyRunning,
	KeyDaemonRunLockFileFailed,
	KeyDaemonRunInstanceFailed,
	KeyDaemonRunStartupChecksFailed,
	KeyDaemonRunRestoreFailed,
	KeyDaemonRunStartupChecksHerdrUnreachable,
	KeyDaemonRunStartupChecksStatusOptionMismatch,
	KeyDaemonRunStartupChecksBootstrapFailedOnHost,
	KeyDaemonRunStartupChecksBootstrapFailedOnTenancy,
	KeyDaemonRunStartupChecksNotWritable,
	KeyDaemonValidateGraphQLEndpointURLUnparsable,
	KeyDaemonValidateGraphQLEndpointHostMissing,
	KeyDaemonValidateGraphQLEndpointPlainHTTP,
	KeyDaemonValidateGraphQLEndpointSchemeNotHTTPS,
	KeyDaemonBuildHerdrSocketUnresolved,
	KeyDaemonBuildWorkspaceFailed,
	KeyDaemonBuildTokenFailed,
	KeyDaemonBuildTrackerFailed,
	KeyDaemonBuildRateLimitFailed,
	KeyDaemonBuildStatuslineSocketFailed,
	KeyDaemonBuildOrchestratorFailed,
	KeyDaemonBuildHookServerFailed,
	KeyDaemonBuildDashboardFailed,
	KeyI18nResolveUnsupportedLanguage,
	KeyRedactErrUnusableHome,
	KeyPromptParseFailed,
	KeyPromptRenderFailed,
	KeyPromptIndexSealed,
	KeyDaemonRunPromptInvalid,
	KeyDoctorLabelPromptVariables,
	KeyDoctorPromptVariablesOK,
	KeyDoctorPromptVariablesOKNoBody,
	KeyDoctorPromptVariablesInvalid,
	KeyDoctorPromptVariablesUnknown,
	KeyDoctorPromptVariablesRemedy,
	KeyCLIPromptFlagShow,
	KeyCLIPromptFlagBuiltin,
	KeyCLIPromptErrShowRequired,
	KeyCLIPromptErrTooManyPositional,
	KeyCLIPromptErrConfigLoad,
	KeyCLIPromptBreakdownHeading,
	KeyCLIPromptBreakdownBodyMissing,
	KeyCLIPromptBreakdownBuiltinOnly,
	KeyCLIPromptFlagURL,
	KeyCLIPromptFlagAttempt,
	KeyCLIPromptErrURLWithBuiltin,
	KeyCLIPromptErrURLEmpty,
	KeyCLIPromptBreakdownFirstAttempt,
	KeyCLIPromptErrURLInvalid,
	KeyCLIPromptErrAttemptPositive,
	KeyCLIPromptErrAttemptNeedsURL,
	KeyCLIPromptErrFetchFailed,
	KeyCLIPromptErrIssueNotOnBoard,
	KeyCLIPromptWarnNoMarginStatusPath,
	KeyCLIPromptErrRenderFailed,
	KeyCLIPromptBreakdownExpanded,
	KeyCLIPromptBreakdownAttempt,
	KeyAgentPluginNotAbs,
	KeyAgentPluginMkdirFailed,
	KeyAgentPluginChmodFailed,
	KeyAgentPluginStatFailed,
	KeyAgentPluginRemoveFailed,
	KeyAgentPluginWriteFailed,
	KeyAgentPluginReadDirFailed,
	KeyAgentPluginRenameFailed,
	KeyAgentPluginOrphanFailed,
	KeyAgentPluginSystemPromptReadFailed,
	KeyOrchestratorPrepareLaunchRuntimeDirUnknown,
	KeyOrchestratorPrepareLaunchPluginFailed,
	KeyOrchestratorPrepareLaunchSystemPromptRenderFailed,
	KeyOrchestratorPrepareLaunchSystemPromptWriteFailed,
	KeyDaemonRunClaudeTooOld,
	KeyDoctorClaudeTooOld,
	KeyDoctorClaudeRemedyUpdate,
	KeyDoctorClaudeVersionUnknown,
	KeyCLIPromptBreakdownSystemBuiltin,
	KeyCLIPromptBreakdownSystemBody,
	KeyCLIPromptBreakdownFirstBuiltin,
	KeyCLIPromptBreakdownFirstBody,
	KeyCLIPromptBreakdownPluginPlaceholder,
	KeyCLIPromptWarnNoPluginDir,
	KeyClaudeVersionNoVersion,
	KeyWorkspaceBrokenStepInspectNoGit,
	KeyWorkspaceGuidanceInspect,
	KeyWorkspaceGuidanceByHand,
	KeyWorkspaceGuidanceChown,
	KeyWorkspaceGuidanceDocker,
	KeyWorkspaceGuidanceChmod,
	KeyWorkspaceGuidanceAskAgent,
	KeyWorkspaceGuidanceBySelf,
	KeyWorkspaceGuidanceReturn,
	KeyWorkspaceGuidanceDiscard,
	KeyWorkspaceGuidanceFixFirst,
	KeyWorkspaceGuidanceMismatch,
	KeyWorkspaceGuidanceKeep,
	KeyWorkspaceErrRemoveFailed,
	KeyWorkspaceUndeletableReason,
	KeyWorkspaceUndeletableUnknown,
	KeyWorkspaceUndeletableUnreadable,
	KeyWorkspaceOwnerSelf,
	KeyWorkspaceOwnerOther,
	KeyWorkspaceOverviewCounts,
	KeyWorkspaceOverviewMore,
	KeyWorkspaceOverviewUnknown,
	KeyWorkspaceOverviewFile,
	KeyWorkspaceOverviewDir,
	KeyWorkspaceOverviewSizeUnknown,
	KeyWorkspaceOverviewEntry,
	KeyOrchestratorUncleanableTitle,
	KeyOrchestratorUncleanableMoving,
	KeyOrchestratorUncleanableNotMoving,
	KeyOrchestratorUncleanableNotMovingOther,
	KeyOrchestratorUncleanableNotMovingSlug,
	KeyOrchestratorUncleanableNotMovingFailure,
	KeyOrchestratorUncleanableReasons,
	KeyOrchestratorUncleanableError,
	KeyOrchestratorUncleanableHalf,
	KeyOrchestratorUncleanableScan,
	KeyOrchestratorUncleanableOverview,
	KeyOrchestratorUncleanableQuestion,
	KeyOrchestratorUncleanableBackup,
	KeyOrchestratorUncleanableChoose,
	KeyOrchestratorUncleanableMoveReason,
	KeyAbandonUndeletable,
	KeyAbandonRetryHint,
	KeyInstanceNotStarted,
	KeyInstanceCopied,
	KeyInstanceMovedWithWorktrees,
	KeyInstancePathsNotAbsolute,
	KeyInstancePathsUnresolved,
	KeyInstanceStateDirFailed,
	KeyInstanceStateDirNotADirectory,
	KeyInstanceStateReadFailed,
	KeyInstanceStateBroken,
	KeyInstanceStateBrokenFields,
	KeyInstanceStateWriteFailed,
	KeyInstanceWorktreeRootReadFailed,
	KeyInstanceOriginStateUnreadable,
	KeyInstanceULIDRandFailed,
	KeySocketpathPrepareInvalidULID,
	KeySocketpathTmpBaseNotOwned,
	KeySocketpathTmpBasePermNot0700,
	KeyConfigRemovedKey,
	KeyConfigValidateLocalName,
	KeyConfigClaudeEnvConfigDir,
	KeyConfigClaudeConfigDirOAuth,
	KeyConfigValidateConfigDirChars,
	KeyConfigValidateConfigDirNotAbs,
	KeyConfigValidateConfigDirMissing,
	KeyAbandonErrNotStarted,
	KeyDoctorInstanceNotStarted,
	KeyDoctorInstanceBlocked,
	KeySocketpathPrepareTooLong,
	KeyOrchestratorStateDirNotAbs,
	KeyWorkspaceNewInstanceULIDInvalid,
	KeyWorkspaceNewBranchesPathNotAbsolute,
	KeyWorkspaceBranchesReadFailed,
	KeyWorkspaceBranchesWriteFailed,
	KeyWorkspaceIssueBranchForeign,
	KeyAbandonOrphanBranchForeign,
	KeyWorkspaceErrStatuslineCloneBusy,
	KeyWorkspaceStatuslineCloneBusy,
	KeyWorkspaceElsewhereOtherInstance,
	KeyWorkspaceElsewhereNoInstance,
	KeyWorkspaceElsewhereClone,
}

// AllKeys は宣言済みのキーを全部返す。
//
// **テストが messages/ja.json との対応を確かめるために使う。**
//
// 戻り値: 宣言した順に並んだキーの一覧（呼び出し側が書き換えても内部には影響しない）。
func AllKeys() []Key {
	out := make([]Key, len(allKeys))
	copy(out, allKeys)
	return out
}
