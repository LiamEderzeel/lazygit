package presentation

import (
	"strings"
	"testing"
	"time"

	"github.com/jesseduffield/generics/set"
	"github.com/jesseduffield/lazygit/pkg/commands/git_commands"
	"github.com/jesseduffield/lazygit/pkg/commands/models"
	"github.com/jesseduffield/lazygit/pkg/common"
	"github.com/jesseduffield/lazygit/pkg/gui/presentation/graph"
	"github.com/jesseduffield/lazygit/pkg/utils"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
)

func displayGraphColumn(t *testing.T, commits []*models.Commit) string {
	t.Helper()

	result := GetCommitListDisplayStrings(
		common.NewDummyCommon(), commits, nil, "", false, false, set.New[string](), "", "", "", "",
		time.Now(), false, nil, 0, len(commits), true, graph.BoxDrawingSymbols,
		git_commands.NewNullBisectInfo(), NewCommitListCache(),
	)
	lines, _ := utils.RenderDisplayStrings(result, nil)
	return strings.Join(lines, "\n")
}

func TestCustomGraphReplacesBuiltInGraph(t *testing.T) {
	hashPool := &utils.StringPool{}
	commits := []*models.Commit{
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "a1", Parents: []string{"b2"}}),
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "b2"}),
	}
	builtIn := displayGraphColumn(t, commits)

	for _, commit := range commits {
		commit.SetCustomGraph(lo.ToPtr("G"))
	}
	custom := displayGraphColumn(t, commits)

	assert.Equal(t, 2, strings.Count(custom, "G"))
	assert.NotEqual(t, builtIn, custom)
}
