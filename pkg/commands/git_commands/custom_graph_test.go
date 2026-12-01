package git_commands

import (
	"os/exec"
	"testing"
	"time"

	"github.com/jesseduffield/lazygit/pkg/commands/models"
	"github.com/jesseduffield/lazygit/pkg/config"
	"github.com/jesseduffield/lazygit/pkg/utils"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
)

func TestCustomGraphInput(t *testing.T) {
	hashPool := &utils.StringPool{}
	commits := lo.Map([]models.NewCommitOpts{
		{Hash: "a1", Parents: []string{"b2", "c3"}, AuthorName: "Ann"},
		{Hash: "b2", Parents: []string{"d4"}, AuthorName: "Bob Builder"},
		{Hash: "d4", AuthorName: "Cy"},
	}, func(o models.NewCommitOpts, _ int) *models.Commit { return models.NewCommit(hashPool, o) })

	assert.Equal(t, "a1 b2 c3\tAnn\nb2 d4\tBob Builder\nd4\tCy\n", customGraphInput(commits))
}

func TestRunWithTimeout(t *testing.T) {
	t.Run("returns the output", func(t *testing.T) {
		stdout, _, err := runWithTimeout(exec.Command("sh", "-c", "echo hi"), time.Minute)
		assert.NoError(t, err)
		assert.Equal(t, "hi\n", stdout)
	})

	t.Run("kills a command that takes too long", func(t *testing.T) {
		start := time.Now()
		_, _, err := runWithTimeout(exec.Command("sh", "-c", "sleep 30"), 50*time.Millisecond)
		assert.EqualError(t, err, "timed out after 50ms")
		assert.Less(t, time.Since(start), 5*time.Second)
	})
}

func TestLoadCustomGraph(t *testing.T) {
	newCommits := func() []*models.Commit {
		hashPool := &utils.StringPool{}
		return []*models.Commit{
			models.NewCommit(hashPool, models.NewCommitOpts{Hash: "a1", Parents: []string{"b2"}}),
			models.NewCommit(hashPool, models.NewCommitOpts{Hash: "b2"}),
		}
	}

	scenarios := []struct {
		name          string
		graphCmd      string
		expectedErr   string
		expectedGraph []string
	}{
		{name: "stores one line per commit", graphCmd: "printf '* \\n| \\n'", expectedGraph: []string{"* ", "| "}},
		{name: "wrong number of lines", graphCmd: "echo only-one", expectedErr: "printed 1 lines for 2 commits"},
		{name: "failing command shows the first line of stderr", graphCmd: "echo boom >&2; echo details >&2; exit 1", expectedErr: "boom"},
	}

	for _, s := range scenarios {
		t.Run(s.name, func(t *testing.T) {
			userConfig := config.GetDefaultConfig()
			userConfig.Git.Log.ShowGraph = "always"
			userConfig.Git.Log.GraphCmd = s.graphCmd
			gitCommon := buildGitCommon(commonDeps{userConfig: userConfig})
			loader := &CommitLoader{Common: gitCommon.Common, cmd: gitCommon.cmd, GitCommon: gitCommon}

			commits := newCommits()
			err := loader.LoadCustomGraph(commits)

			if s.expectedErr != "" {
				assert.EqualError(t, err, s.expectedErr)
			} else {
				assert.NoError(t, err)
			}
			graph := lo.Map(commits, func(c *models.Commit, _ int) string {
				return lo.FromPtr(c.CustomGraph())
			})
			assert.Equal(t, lo.Ternary(s.expectedGraph != nil, s.expectedGraph, []string{"", ""}), graph)
		})
	}
}

func TestGetCustomGraphUpdate(t *testing.T) {
	scenarios := []struct {
		name        string
		graphCmd    string
		update      bool
		expected    *CustomGraph
		expectedErr string
	}{
		{
			name:     "only the listed rows",
			graphCmd: `printf '#update\n1\tB\n0\tA\n'`,
			update:   true,
			expected: &CustomGraph{Rows: map[int]string{0: "A", 1: "B"}},
		},
		{
			name:     "no rows changed",
			graphCmd: `printf '#update\n'`,
			update:   true,
			expected: &CustomGraph{Rows: map[int]string{}},
		},
		{
			name:     "a command that doesn't know about updates prints every line",
			graphCmd: `printf 'A\nB\n'`,
			update:   true,
			expected: &CustomGraph{Lines: []string{"A", "B"}},
		},
		{
			name:        "row out of range",
			graphCmd:    `printf '#update\n2\tC\n'`,
			update:      true,
			expectedErr: `invalid row "2" in the update; expected a row from 0 to 1, a tab and the line`,
		},
		{
			name:        "a row that isn't a number",
			graphCmd:    `printf '#update\nx\tC\n'`,
			update:      true,
			expectedErr: `invalid row "x" in the update; expected a row from 0 to 1, a tab and the line`,
		},
		{
			name:        "updates are only for when lines are on display",
			graphCmd:    `printf '#update\n0\tA\n'`,
			update:      false,
			expectedErr: "printed an update, but the lines are not on display yet",
		},
		{
			name:     "the command gets the selection and what is on display",
			graphCmd: `printf '#update\n0\t%s %s %s\n' "$LAZYGIT_GRAPH_UPDATE" "$LAZYGIT_SELECTED_COMMIT" "$LAZYGIT_PREVIOUS_SELECTED_COMMIT"`,
			update:   true,
			expected: &CustomGraph{Rows: map[int]string{0: "1 b2 a1"}},
		},
	}

	for _, s := range scenarios {
		t.Run(s.name, func(t *testing.T) {
			hashPool := &utils.StringPool{}
			commits := []*models.Commit{
				models.NewCommit(hashPool, models.NewCommitOpts{Hash: "a1", Parents: []string{"b2"}}),
				models.NewCommit(hashPool, models.NewCommitOpts{Hash: "b2"}),
			}
			userConfig := config.GetDefaultConfig()
			userConfig.Git.Log.ShowGraph = "always"
			userConfig.Git.Log.GraphCmd = s.graphCmd
			gitCommon := buildGitCommon(commonDeps{userConfig: userConfig})
			loader := &CommitLoader{Common: gitCommon.Common, cmd: gitCommon.cmd, GitCommon: gitCommon}

			graph, err := loader.GetCustomGraph(commits, CustomGraphRequest{SelectedHash: "b2", DisplayedHash: "a1", Update: s.update})

			if s.expectedErr != "" {
				assert.EqualError(t, err, s.expectedErr)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, s.expected, graph)
		})
	}
}

func TestApplyCustomGraph(t *testing.T) {
	hashPool := &utils.StringPool{}
	commits := []*models.Commit{
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "a1"}),
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "b2"}),
	}

	ApplyCustomGraph(commits, &CustomGraph{Lines: []string{"A", "B"}})
	assert.Equal(t, []string{"A", "B"}, lo.Map(commits, func(c *models.Commit, _ int) string { return lo.FromPtr(c.CustomGraph()) }))

	ApplyCustomGraph(commits, &CustomGraph{Rows: map[int]string{1: "B2"}})
	assert.Equal(t, []string{"A", "B2"}, lo.Map(commits, func(c *models.Commit, _ int) string { return lo.FromPtr(c.CustomGraph()) }))
}
