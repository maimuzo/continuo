// **カンバンの欄の選択肢を書く mutation が、決めた1か所の外で呼ばれないことを守る。**
//
// `updateProjectV2Field` は、渡した一覧で選択肢を置き換える。既存の選択肢の `id` を
// 添えなければ、その選択肢と設定済みの値が消える（2026-12-02 にテスト用のカンバンで測った。
// issue #369 の本文）。**Status の欄へ向けて呼べば、設定済みの Status が消える。取り返せない。**
//
// continuo 本体は、担当continuo の欄の選択肢だけを、この mutation で書く（人間の決定。issue #369）。
// だから次を、ソースを解析して確かめる。
//   - mutation の文字列は `internal/tracker/assignee_options.go` の1つの定数にだけ在る
//   - その定数を使うのは `ApplyAssigneeOptions` の中だけである
//   - `ApplyAssigneeOptions` は欄の ID を引数に取らず、欄を名前の定数（`AssigneeFieldName`）でしか引かない
//   - 渡す一覧は、読んだ選択肢を全部 `id` 付きにする `optionInputs` からしか作らない
//
// **走査するのは `internal/` と `cmd/` の全 `.go` である。**この mutation を足しそうなのは、
// Status の割り当てを扱う `internal/setup` のほうでもある。
package tracker_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// forbiddenFieldMutation は選択肢を書く mutation の名前である。
const forbiddenFieldMutation = "updateProjectV2Field"

// allowedItemMutation は、それを接頭辞に含む別の mutation（項目1件の値を書く。選択肢は消えない）である。
const allowedItemMutation = "updateProjectV2ItemFieldValue"

// optionWriterFile は、選択肢を書く mutation を置いてよい唯一のファイルである（リポジトリの根からの相対パス）。
var optionWriterFile = filepath.Join("internal", "tracker", "assignee_options.go")

// repoRoot はリポジトリの根への相対パスである。
var repoRoot = filepath.Join("..", "..", "..")

// TestSource_updateProjectV2Fieldは選択肢を書く1関数のファイルにだけ在る は、本番のカンバンを守る。
//
// **コメントと文字列を区別する。**`internal/setup` などは、この mutation を
// 「呼んではならない」と**コメントで説明している。**見るのは識別子と文字列リテラルだけである。
//
// 目的: `updateProjectV2Field` が、決めた1ファイルの外の、実行されうる場所に1つも無いこと。
// 与える情報: `internal/` と `cmd/` の全 `.go`（テストを除く）。
// 成功条件: 決めたファイルの外で1件も見つからず、決めたファイルの中では文字列リテラルにちょうど1回だけ在ること。
// 走査したファイルが0件でないこと。
func TestSource_updateProjectV2Fieldは選択肢を書く1関数のファイルにだけ在る(t *testing.T) {
	roots := []string{filepath.Join(repoRoot, "internal"), filepath.Join(repoRoot, "cmd")}
	allowedPath := filepath.Join(repoRoot, optionWriterFile)

	checked := 0
	inAllowed := 0
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			checked++
			fset := token.NewFileSet()
			// **コメントを読み込まない。**説明文を誤検知しないため。
			file, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				t.Fatalf("%s を解析できません: %v", path, perr)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				var text string
				switch v := n.(type) {
				case *ast.BasicLit:
					if v.Kind != token.STRING {
						return true
					}
					text = v.Value
				case *ast.Ident:
					text = v.Name
				default:
					return true
				}
				hits := countForbidden(text)
				if hits == 0 {
					return true
				}
				if path == allowedPath {
					if _, isLit := n.(*ast.BasicLit); isLit {
						inAllowed += hits
						return true
					}
				}
				t.Errorf("%s:%d に %q があります。**Status の欄へ向けて呼べば、設定済みの Status が消えます。**"+
					"選択肢を書くのは %s の ApplyAssigneeOptions だけです: %s",
					path, fset.Position(n.Pos()).Line, forbiddenFieldMutation, optionWriterFile, strings.TrimSpace(text))
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("%s を走査できません: %v", root, err)
		}
	}
	// **0件だったら、走査そのものが壊れている。**
	if checked == 0 {
		t.Fatalf("走査したファイルが0件です（対象: %v）。パスを確かめてください", roots)
	}
	if inAllowed != 1 {
		t.Errorf("%s の中の %q が %d 回です（定数1つの中にちょうど1回であること）", optionWriterFile, forbiddenFieldMutation, inAllowed)
	}
	t.Logf("走査したファイル: %d 件（対象: %v）", checked, roots)
}

// countForbidden は、text に禁じた名前が何回出てくるかを数える（許した別の名前は数えない）。
func countForbidden(text string) int {
	count := 0
	idx := 0
	for {
		pos := strings.Index(text[idx:], forbiddenFieldMutation)
		if pos < 0 {
			return count
		}
		at := idx + pos
		if strings.HasPrefix(text[at:], allowedItemMutation) {
			idx = at + len(allowedItemMutation)
			continue
		}
		count++
		idx = at + len(forbiddenFieldMutation)
	}
}

// TestSource_選択肢を書く関数は欄を名前でしか引かずidを全部渡す は、書く1関数の形を守る。
//
// 目的: 選択肢を書く mutation を、欄の名前の定数で引いた欄へ、読んだ選択肢を全部 `id` 付きで渡す形でしか
// 呼べないこと。
// 与える情報: `internal/tracker` の全 `.go`（テストを除く）。
// 成功条件:
//   - mutation の定数を使う関数が ApplyAssigneeOptions だけであること
//   - ApplyAssigneeOptions の引数が (context.Context, AssigneeOptionChange) だけで、AssigneeOptionChange に
//     欄（field）を表す項目が無いこと
//   - ApplyAssigneeOptions が欄を FetchAssigneeValues / LookupAssigneeField で引き、それらが AssigneeFieldName で引くこと
//   - mutation へ渡す一覧が optionInputs からしか作られず、optionInputs が選択肢ごとに "id" を入れること
func TestSource_選択肢を書く関数は欄を名前でしか引かずidを全部渡す(t *testing.T) {
	dir := filepath.Join(repoRoot, "internal", "tracker")
	fset := token.NewFileSet()
	funcs := map[string]*ast.FuncDecl{}
	types := map[string]*ast.TypeSpec{}
	consts := map[string]*ast.BasicLit{}
	var mutationConst string
	users := map[string]bool{}

	entries, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("%s の .go を列挙できません: %v", dir, err)
	}
	var files []*ast.File
	for _, path := range entries {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			t.Fatalf("%s を解析できません: %v", path, perr)
		}
		files = append(files, file)
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				funcs[d.Name.Name] = d
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						types[s.Name.Name] = s
					case *ast.ValueSpec:
						for i, name := range s.Names {
							if i >= len(s.Values) {
								continue
							}
							if lit, ok := s.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
								consts[name.Name] = lit
								if countForbidden(lit.Value) > 0 {
									mutationConst = name.Name
								}
							}
						}
					}
				}
			}
		}
	}
	if mutationConst == "" {
		t.Fatalf("選択肢を書く mutation の定数が見つかりません")
	}

	// 定数を使う関数を集める。
	for _, file := range files {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && id.Name == mutationConst {
					users[fd.Name.Name] = true
				}
				return true
			})
		}
	}
	if len(users) != 1 || !users["ApplyAssigneeOptions"] {
		t.Fatalf("選択肢を書く mutation の定数 %s を使う関数が ApplyAssigneeOptions だけではありません: %v", mutationConst, users)
	}

	apply := funcs["ApplyAssigneeOptions"]
	params := apply.Type.Params.List
	var paramTypes []string
	for _, p := range params {
		n := len(p.Names)
		if n == 0 {
			n = 1
		}
		for i := 0; i < n; i++ {
			paramTypes = append(paramTypes, exprString(p.Type))
		}
	}
	if strings.Join(paramTypes, ",") != "context.Context,AssigneeOptionChange" {
		t.Errorf("ApplyAssigneeOptions の引数が (context.Context, AssigneeOptionChange) ではありません: %v", paramTypes)
	}
	if spec, ok := types["AssigneeOptionChange"]; !ok {
		t.Errorf("AssigneeOptionChange の型が見つかりません")
	} else if st, ok := spec.Type.(*ast.StructType); ok {
		for _, f := range st.Fields.List {
			for _, name := range f.Names {
				if strings.Contains(strings.ToLower(name.Name), "field") {
					t.Errorf("AssigneeOptionChange に欄を表す項目 %s があります（欄は名前の定数でしか引かない）", name.Name)
				}
			}
		}
	}

	// 欄の引き方: ApplyAssigneeOptions → FetchAssigneeValues / LookupAssigneeField → AssigneeFieldName。
	if !callsMethod(apply, "FetchAssigneeValues") && !callsMethod(apply, "LookupAssigneeField") {
		t.Errorf("ApplyAssigneeOptions が欄を FetchAssigneeValues / LookupAssigneeField で引いていません")
	}
	if !callsMethod(funcs["FetchAssigneeValues"], "LookupAssigneeField") {
		t.Errorf("FetchAssigneeValues が LookupAssigneeField で欄を引いていません")
	}
	if !usesIdent(funcs["LookupAssigneeField"], "AssigneeFieldName") {
		t.Errorf("LookupAssigneeField が欄を AssigneeFieldName で引いていません")
	}
	if lit, ok := consts["AssigneeFieldName"]; !ok {
		t.Errorf("AssigneeFieldName の定数が見つかりません")
	} else if v, _ := strconv.Unquote(lit.Value); v != "担当continuo" {
		t.Errorf("AssigneeFieldName が %q です（担当continuo であること）", v)
	}

	// 渡す一覧: write(…, inputs) の inputs は optionInputs からしか作らない。
	writeCalls := 0
	ast.Inspect(apply.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "write" {
			writeCalls++
			if len(call.Args) != 2 {
				t.Errorf("write の引数が2つではありません")
				return true
			}
			arg, ok := call.Args[1].(*ast.Ident)
			if !ok {
				t.Errorf("write へ渡す一覧が変数ではありません: %s", exprString(call.Args[1]))
				return true
			}
			checkAssignedOnlyFrom(t, apply, arg.Name, "optionInputs")
		}
		return true
	})
	if writeCalls == 0 {
		t.Errorf("ApplyAssigneeOptions の中に write の呼び出しが見つかりません（検査が空振りしています）")
	}
	optionInputsFn, ok := funcs["optionInputs"]
	if !ok {
		t.Fatalf("optionInputs が見つかりません")
	}
	hasID := false
	ast.Inspect(optionInputsFn.Body, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		if lit, ok := kv.Key.(*ast.BasicLit); ok && lit.Value == `"id"` {
			if sel, ok := kv.Value.(*ast.SelectorExpr); ok && sel.Sel.Name == "ID" {
				hasID = true
			}
		}
		return true
	})
	if !hasID {
		t.Errorf("optionInputs が、読んだ選択肢に \"id\": <選択肢>.ID を入れていません")
	}
}

// checkAssignedOnlyFrom は、関数の中で name へ代入する式が、全部 fn の呼び出しであることを確かめる。
//
// **`var name = 式` の形（宣言で値を入れる）も代入として数える**（issue #369 実装レビュー4周目）。
// 数えないと、`var inputs = 別の作り方()` で作った一覧を渡しても、この検査を素通りする。
func checkAssignedOnlyFrom(t *testing.T, fd *ast.FuncDecl, name, fn string) {
	t.Helper()
	assigned := 0
	check := func(rhs ast.Expr) {
		assigned++
		call, ok := rhs.(*ast.CallExpr)
		if !ok || exprString(call.Fun) != fn {
			t.Errorf("%s を %s 以外から作っています: %s", name, fn, exprString(rhs))
		}
	}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if vs, ok := n.(*ast.ValueSpec); ok {
			for i, id := range vs.Names {
				if id.Name != name || len(vs.Values) == 0 {
					continue
				}
				rhs := vs.Values[0]
				if len(vs.Values) == len(vs.Names) {
					rhs = vs.Values[i]
				}
				check(rhs)
			}
			return true
		}
		as, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, lhs := range as.Lhs {
			id, ok := lhs.(*ast.Ident)
			if !ok || id.Name != name {
				continue
			}
			rhs := as.Rhs[0]
			if len(as.Rhs) == len(as.Lhs) {
				rhs = as.Rhs[i]
			}
			check(rhs)
		}
		return true
	})
	if assigned == 0 {
		t.Errorf("%s へ代入している場所が見つかりません", name)
	}
}

// callsMethod は、関数の本体が `<何か>.method(...)` を呼んでいるかを返す。
func callsMethod(fd *ast.FuncDecl, method string) bool {
	if fd == nil || fd.Body == nil {
		return false
	}
	found := false
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == method {
				found = true
			}
		}
		return true
	})
	return found
}

// usesIdent は、関数の本体に識別子 name が出てくるかを返す。
func usesIdent(fd *ast.FuncDecl, name string) bool {
	if fd == nil || fd.Body == nil {
		return false
	}
	found := false
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == name {
			found = true
		}
		return true
	})
	return found
}

// exprString は型や式を、比べるための短い文字列にする（識別子と選択子だけを扱う）。
func exprString(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return exprString(v.X) + "." + v.Sel.Name
	case *ast.StarExpr:
		return "*" + exprString(v.X)
	default:
		return "?"
	}
}
