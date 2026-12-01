package commit

import (
	"github.com/jesseduffield/lazygit/pkg/config"
	. "github.com/jesseduffield/lazygit/pkg/integration/components"
)

var CustomGraphCmd = NewIntegrationTest(NewIntegrationTestArgs{
	Description:  "Render the graph column of the commits and sub-commits panels with git.log.graphCmd",
	ExtraCmdArgs: []string{},
	Skip:         false,
	SetupConfig: func(config *config.AppConfig) {
		config.GetUserConfig().Git.Log.ShowGraph = "always"
		config.GetUserConfig().Git.Log.GraphCmd = "sed 's/.*/XX/'"
	},
	SetupRepo: func(shell *Shell) {
		shell.CreateNCommits(2)
	},
	Run: func(t *TestDriver, keys config.KeybindingConfig) {
		t.Views().Commits().
			Focus().
			Lines(
				Contains("XX commit-02").IsSelected(),
				Contains("XX commit-01"),
			)

		t.Views().Branches().
			Focus().
			PressEnter()

		t.Views().SubCommits().
			IsFocused().
			Lines(
				Contains("XX commit-02"),
				Contains("XX commit-01"),
			)
	},
})
