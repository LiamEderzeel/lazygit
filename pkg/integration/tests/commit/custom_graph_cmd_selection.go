package commit

import (
	"github.com/jesseduffield/lazygit/pkg/config"
	. "github.com/jesseduffield/lazygit/pkg/integration/components"
)

var CustomGraphCmdSelection = NewIntegrationTest(NewIntegrationTestArgs{
	Description:  "git.log.graphCmd runs again when the selection changes and gets the selected commit",
	ExtraCmdArgs: []string{},
	Skip:         false,
	SetupConfig: func(config *config.AppConfig) {
		config.GetUserConfig().Git.Log.ShowGraph = "always"
		config.GetUserConfig().Git.Log.GraphCmd = `awk -F'[ \t]' -v sel="$LAZYGIT_SELECTED_COMMIT" '{ print ($1 == sel ? "SEL" : "XX") }'`
	},
	SetupRepo: func(shell *Shell) {
		shell.CreateNCommits(3)
	},
	Run: func(t *TestDriver, keys config.KeybindingConfig) {
		// The command runs in the background after the selection changed, so
		// lazygit doesn't count as busy while it runs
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
				Contains("XX commit-03"),
				Contains("SEL commit-02").IsSelected(),
				Contains("XX commit-01"),
			)
	},
})
