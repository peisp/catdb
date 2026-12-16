package structureview

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestStructureTableColumnsCanResizeDownToHeaderWidth(t *testing.T) {
	var cols []ui.TableColumn
	var want float32
	tt := ui.NewTester(func() {
		ui.Button("size").OnClick(func() {
			ctx := ui.Current()
			theme := ctx.Theme()
			want = ctx.ShapeText("Length/Params",
				s.Of(s.FontSize(theme.FontSize), s.FontWeight(s.Semibold)), 0).Width + 22
			cols = structureTableColumns([]ui.TableColumn{{
				Title: "Length/Params", Width: 30, MinWidth: 10,
			}})
		})
	}, 300, 200)
	tt.Frame()
	if err := tt.Click("size"); err != nil {
		t.Fatal(err)
	}
	if len(cols) != 1 {
		t.Fatalf("columns = %+v", cols)
	}
	if cols[0].Fixed {
		t.Fatal("editor columns must keep their resize edges")
	}
	if cols[0].MinWidth < want-0.01 || cols[0].MinWidth > want+0.01 {
		t.Fatalf("min width = %v, want header width %v", cols[0].MinWidth, want)
	}
	if cols[0].Width < cols[0].MinWidth {
		t.Fatalf("width %v is below its header minimum %v", cols[0].Width, cols[0].MinWidth)
	}
}
