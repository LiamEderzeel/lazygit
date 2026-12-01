package commit

import (
	"github.com/jesseduffield/lazygit/pkg/config"
	. "github.com/jesseduffield/lazygit/pkg/integration/components"
)

var CustomGraphCmdFailure = NewIntegrationTest(NewIntegrationTestArgs{
	Description:  "Show an error and the built-in graph when git.log.graphCmd fails",
	ExtraCmdArgs: []string{},
	Skip:         false,
	SetupConfig: func(config *config.AppConfig) {
		config.GetUserConfig().Git.Log.ShowGraph = "always"
		config.GetUserConfig().Git.Log.GraphCmd = "echo boom >&2; exit 1"
	},
	SetupRepo: func(shell *Shell) {
		shell.CreateNCommits(2)
	},
	Run: func(t *TestDriver, keys config.KeybindingConfig) {
		t.Views().Commits().
			Focus().
			Lines(
				Contains("commit-02").IsSelected(),
				Contains("commit-01"),
			)

		// The commits panel uses the refresh key for something else
		t.Views().Files().
			Focus().
			Press(keys.Universal.Refresh)

		t.ExpectToast(Equals("git.log.graphCmd failed, showing the built-in graph instead: boom"))
	},
})
