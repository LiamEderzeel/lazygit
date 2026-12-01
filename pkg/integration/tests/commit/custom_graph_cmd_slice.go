package commit

import (
	"github.com/jesseduffield/lazygit/pkg/config"
	. "github.com/jesseduffield/lazygit/pkg/integration/components"
)

var CustomGraphCmdSlice = NewIntegrationTest(NewIntegrationTestArgs{
	Description:  "git.log.graphCmd is sent only a slice of the commits, from a checkpoint that it handed out, when the selection changes",
	ExtraCmdArgs: []string{},
	Skip:         false,
	SetupConfig: func(config *config.AppConfig) {
		config.GetUserConfig().Git.Log.ShowGraph = "always"
		// A run with the whole list hands out a checkpoint at the rows 0 and 64.
		// A slice is answered with the row of the selected commit, which says
		// where the slice started, if it got the token of that checkpoint.
		config.GetUserConfig().Git.Log.GraphCmd = `awk -F'[ \t]' -v sel="$LAZYGIT_SELECTED_COMMIT" -v prev="$LAZYGIT_PREVIOUS_SELECTED_COMMIT" '
			NR == 1 && $1 == "#slice" { inslice = 1; start = $2; token = $3; print "#update"; next }
			inslice {
				row = start + NR - 2
				if ($1 == sel) print row "\t" ((start == 0 && token == "tokA") || (start == 64 && token == "tokB") ? "S" start : "BAD")
				else if ($1 == prev) print row "\tXX"
				next
			}
			NR == 1 { print "#state\t0\ttokA"; print "#state\t64\ttokB" }
			{ print "XX" }'`
	},
	SetupRepo: func(shell *Shell) {
		shell.CreateNCommits(70)
	},
	Run: func(t *TestDriver, keys config.KeybindingConfig) {
		// The command runs in the background, so lazygit doesn't count as busy
		// while it runs. The newest commit is in row 0.
		t.Views().Commits().
			Focus()
		t.Wait(600)
		t.Views().Commits().
			SelectedLine(Contains("S0 commit-70"))

		// The oldest commit is in row 69. The commit that was displayed is in
		// row 0, so the slice starts at the first checkpoint.
		t.Views().Commits().
			Press(keys.Universal.GotoBottom)
		t.Wait(600)
		t.Views().Commits().
			SelectedLine(Contains("S0 commit-01"))

		// Now both are after the second checkpoint
		t.Views().Commits().
			SelectPreviousItem()
		t.Wait(600)
		t.Views().Commits().
			SelectedLine(Contains("S64 commit-02")).
			ContainsLines(
				Contains("S64 commit-02").IsSelected(),
				Contains("XX commit-01"),
			)
	},
})
