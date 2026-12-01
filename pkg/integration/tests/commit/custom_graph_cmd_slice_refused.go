package commit

import (
	"github.com/jesseduffield/lazygit/pkg/config"
	. "github.com/jesseduffield/lazygit/pkg/integration/components"
)

var CustomGraphCmdSliceRefused = NewIntegrationTest(NewIntegrationTestArgs{
	Description:  "git.log.graphCmd is sent the whole list when it can't go on from its checkpoint, and no slices after that",
	ExtraCmdArgs: []string{},
	Skip:         false,
	SetupConfig: func(config *config.AppConfig) {
		config.GetUserConfig().Git.Log.ShowGraph = "always"
		// Hands out a checkpoint, but can't make sense of it when it comes back.
		// It says in which way it was sent the commits, to see what lazygit does.
		config.GetUserConfig().Git.Log.GraphCmd = `awk -F'[ \t]' -v sel="$LAZYGIT_SELECTED_COMMIT" '
			NR == 1 && $1 == "#slice" { print "#full-list-needed"; exit }
			NR == 1 && ENVIRON["LAZYGIT_GRAPH_UPDATE"] != "" { print "#update"; whole = 1 }
			NR == 1 && ENVIRON["LAZYGIT_GRAPH_UPDATE"] == "" { print "#state\t0\ttok" }
			whole { if ($1 == sel) print NR - 1 "\tWHOLE"; next }
			{ print "XX" }'`
	},
	SetupRepo: func(shell *Shell) {
		shell.CreateNCommits(3)
	},
	Run: func(t *TestDriver, keys config.KeybindingConfig) {
		// The first selection is answered with a slice, which is refused, and then
		// with the whole list
		t.Views().Commits().
			Focus()
		t.Wait(600)
		t.Views().Commits().
			Lines(
				Contains("WHOLE commit-03").IsSelected(),
				Contains("XX commit-02"),
				Contains("XX commit-01"),
			)

		// Without checkpoints, so that it is the whole list straight away
		t.Views().Commits().
			SelectNextItem()
		t.Wait(600)
		t.Views().Commits().
			Lines(
				Contains("WHOLE commit-03"),
				Contains("WHOLE commit-02").IsSelected(),
				Contains("XX commit-01"),
			)
	},
})
