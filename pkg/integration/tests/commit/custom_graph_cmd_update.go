package commit

import (
	"github.com/jesseduffield/lazygit/pkg/config"
	. "github.com/jesseduffield/lazygit/pkg/integration/components"
)

var CustomGraphCmdUpdate = NewIntegrationTest(NewIntegrationTestArgs{
	Description:  "git.log.graphCmd can return only the rows that changed when the selection changes",
	ExtraCmdArgs: []string{},
	Skip:         false,
	SetupConfig: func(config *config.AppConfig) {
		config.GetUserConfig().Git.Log.ShowGraph = "always"
		// Prints every line at first. For an update it prints only the row of
		// the selected commit, and never takes the old highlight back.
		config.GetUserConfig().Git.Log.GraphCmd = `awk -F'[ \t]' -v sel="$LAZYGIT_SELECTED_COMMIT" -v upd="$LAZYGIT_GRAPH_UPDATE" '
			BEGIN { if (upd) print "#update" }
			upd { if ($1 == sel) print NR - 1 "\tSEL"; next }
			{ print "XX" }'`
	},
	SetupRepo: func(shell *Shell) {
		shell.CreateNCommits(3)
	},
	Run: func(t *TestDriver, keys config.KeybindingConfig) {
		// The command runs in the background, so lazygit doesn't count as busy
		// while it runs
		t.Views().Commits().
			Focus()
		t.Wait(600)
		t.Views().Commits().
			Lines(
				Contains("SEL commit-03").IsSelected(),
				Contains("XX commit-02"),
				Contains("XX commit-01"),
			).
			SelectNextItem()
		t.Wait(600)
		t.Views().Commits().
			Lines(
				Contains("SEL commit-03"),
				Contains("SEL commit-02").IsSelected(),
				Contains("XX commit-01"),
			)
	},
})
