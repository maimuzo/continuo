package orchestrator_test

import "github.com/maimuzo/continuo/internal/tracker"

// このファイルは、担当continuo の欄（issue #369）で関門と入札を確かめる検査の補助を持つ。

// humanOption は、ULID を含まない担当continuo の選択肢である（人間が画面で足した選択肢にあたる）。
//
// **continuo の選択肢ではないので、どの continuo の担当でもない。**着手の関門は
// `foreign_option` で止め、案内を書く（設計 3-77b・8-3）。
const humanOption = "octocat"

// anotherHumanOption は、ULID を含まない2つ目の選択肢である。
const anotherHumanOption = "octocat-team"

// foreignValueLog は、continuo の選択肢でない値で止めたときに出る WARN の目印である。
const foreignValueLog = "担当continuo の値が continuo の選択肢ではないので触りません"

// valueIssue は issue をカンバンへ足し、担当continuo の値をその選択肢にする。
//
// fx: 対象の fixture。
// number: issue 番号。
// state: Status の値。
// option: 担当continuo の選択肢の名前。空なら値は空のまま。
// 戻り値: 足した issue。
func valueIssue(fx *fixture, number int, state, option string) tracker.Issue {
	issue := sampleIssue(number, state)
	fx.Tracker.AddIssue(issue)
	if option != "" {
		fx.Tracker.SetAssigneeValueByName(issue.ID, option)
	}
	return issue
}
