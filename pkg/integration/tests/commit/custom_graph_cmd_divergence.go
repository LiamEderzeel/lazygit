package commit

import (
	"github.com/jesseduffield/lazygit/pkg/config"
	. "github.com/jesseduffield/lazygit/pkg/integration/components"
)

var CustomGraphCmdDivergence = NewIntegrationTest(NewIntegrationTestArgs{
	Description:  "Render the graph column of a divergence log with git.log.graphCmd",
	ExtraCmdArgs: []string{},
	Skip:         false,
	SetupConfig: func(config *config.AppConfig) {
		config.GetUserConfig().Git.Log.ShowGraph = "always"
		config.GetUserConfig().Git.Log.GraphCmd = "sed 's/.*/XX/'"
	},
	SetupRepo: func(shell *Shell) {
		shell.CreateNCommits(3)

		shell.CloneIntoRemote("origin")
		shell.SetBranchUpstream("master", "origin/master")

		shell.HardReset("HEAD^")
		shell.EmptyCommit("local")
	},
	Run: func(t *TestDriver, keys config.KeybindingConfig) {
		t.Views().Branches().
			Focus().
			Lines(Contains("master")).
			Press(keys.Branches.SetUpstream)

		t.ExpectPopup().Menu().Title(Contains("Upstream")).Select(Contains("View divergence from upstream")).Confirm()

		t.Views().SubCommits().
			IsFocused().
			Lines(
				Contains("─── Remote"),
				Contains("↓").Contains("XX commit-03"),
				Contains("─── Local"),
				Contains("↑").Contains("XX local"),
			)
	},
})
