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

// a(b), b(c, e), c(d), d(f), e(f), f(g), g: a merge in row 1, and checkpoints
// at the rows 0 and 4
func commitsWithCheckpoints() []*models.Commit {
	hashPool := &utils.StringPool{}
	commits := []*models.Commit{
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "a", Parents: []string{"b"}}),
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "b", Parents: []string{"c", "e"}}),
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "c", Parents: []string{"d"}}),
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "d", Parents: []string{"f"}}),
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "e", Parents: []string{"f"}}),
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "f", Parents: []string{"g"}}),
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "g"}),
	}
	commits[0].SetCustomGraphState("T0")
	commits[4].SetCustomGraphState("T4")
	return commits
}

func TestCustomGraphSlice(t *testing.T) {
	scenarios := []struct {
		name     string
		request  CustomGraphRequest
		expected customGraphSliceRange
		found    bool
	}{
		{
			name:     "from the checkpoint before the commit to where its line to its parent ends",
			request:  CustomGraphRequest{SelectedHash: "c"},
			expected: customGraphSliceRange{first: 0, last: 3, token: "T0"},
			found:    true,
		},
		{
			name:     "a checkpoint at the commit itself",
			request:  CustomGraphRequest{SelectedHash: "e"},
			expected: customGraphSliceRange{first: 4, last: 5, token: "T4"},
			found:    true,
		},
		{
			name:     "a merge goes as far as its deepest parent",
			request:  CustomGraphRequest{SelectedHash: "b"},
			expected: customGraphSliceRange{first: 0, last: 4, token: "T0"},
			found:    true,
		},
		{
			name:     "the commit that the lines on display were made for has its rows in the slice too",
			request:  CustomGraphRequest{SelectedHash: "e", DisplayedHash: "c"},
			expected: customGraphSliceRange{first: 0, last: 5, token: "T0"},
			found:    true,
		},
		{
			name:     "the last commit has no parent to go down to",
			request:  CustomGraphRequest{SelectedHash: "g"},
			expected: customGraphSliceRange{first: 4, last: 6, token: "T4"},
			found:    true,
		},
		{name: "no commit is selected", request: CustomGraphRequest{}},
		{name: "the selected commit isn't in the list", request: CustomGraphRequest{SelectedHash: "x"}},
		{name: "the commit that was displayed isn't in the list", request: CustomGraphRequest{SelectedHash: "c", DisplayedHash: "x"}},
	}

	for _, s := range scenarios {
		t.Run(s.name, func(t *testing.T) {
			slice, found := customGraphSlice(commitsWithCheckpoints(), s.request)
			assert.Equal(t, s.found, found)
			assert.Equal(t, s.expected, slice)
		})
	}

	t.Run("a parent that isn't in the list is further down than the list goes", func(t *testing.T) {
		commits := commitsWithCheckpoints()
		commits[2] = models.NewCommit(&utils.StringPool{}, models.NewCommitOpts{Hash: "c", Parents: []string{"not in the list"}})
		slice, found := customGraphSlice(commits, CustomGraphRequest{SelectedHash: "c"})
		assert.True(t, found)
		assert.Equal(t, customGraphSliceRange{first: 0, last: 6, token: "T0"}, slice)
	})

	t.Run("there is no slice without a checkpoint", func(t *testing.T) {
		commits := commitsWithCheckpoints()
		commits[0].SetCustomGraphState("")
		commits[4].SetCustomGraphState("")
		_, found := customGraphSlice(commits, CustomGraphRequest{SelectedHash: "c"})
		assert.False(t, found)
	})
}

func TestCustomGraphSliceInput(t *testing.T) {
	commits := commitsWithCheckpoints()
	commits[2].AuthorName = "Ann Lee"
	slice, found := customGraphSlice(commits, CustomGraphRequest{SelectedHash: "c"})
	assert.True(t, found)
	// the marker, the row and the token, and then only the commits of the slice
	assert.Equal(t, "#slice\t0\tT0\na b\t\nb c e\t\nc d\tAnn Lee\nd f\t\n", slice.input(commits))

	slice, _ = customGraphSlice(commits, CustomGraphRequest{SelectedHash: "e"})
	assert.Equal(t, "#slice\t4\tT4\ne f\t\nf g\t\n", slice.input(commits))
}

func TestGetCustomGraphWithCheckpoints(t *testing.T) {
	scenarios := []struct {
		name        string
		graphCmd    string
		request     CustomGraphRequest
		states      bool // whether the commits have checkpoints
		expected    *CustomGraph
		expectedErr string
	}{
		{
			name:     "a run with the whole list can hand out states before the lines",
			graphCmd: `printf '#state\t0\ttok0\n#state\t1\ttok 1\nA\nB\n'`,
			expected: &CustomGraph{Lines: []string{"A", "B"}, States: map[int]string{0: "tok0", 1: "tok 1"}},
		},
		{
			name:     "and asks for them with the number of commits between them",
			graphCmd: `printf '%s\nB\n' "$LAZYGIT_GRAPH_CHECKPOINTS"`,
			expected: &CustomGraph{Lines: []string{"64", "B"}},
		},
		{
			name:        "a state of a row that isn't there",
			graphCmd:    `printf '#state\t2\ttok\nA\nB\n'`,
			expectedErr: `invalid state "#state\t2\ttok"; expected a row from 0 to 1, a tab and a token`,
		},
		{
			name:        "a state without a token",
			graphCmd:    `printf '#state\t0\t\nA\nB\n'`,
			expectedErr: `invalid state "#state\t0\t"; expected a row from 0 to 1, a tab and a token`,
		},
		{
			name:     "an update is sent a slice that starts at a checkpoint, and no more asking for states",
			graphCmd: `IFS= read -r first; printf '#update\n1\t[%s] [%s]\n' "$first" "$LAZYGIT_GRAPH_CHECKPOINTS"`,
			request:  CustomGraphRequest{SelectedHash: "b2", DisplayedHash: "a1", Update: true},
			states:   true,
			expected: &CustomGraph{Rows: map[int]string{1: "[#slice\t0\ttok0] []"}},
		},
		{
			name:     "an update is sent the whole list, and asks for states, if there are no checkpoints",
			graphCmd: `IFS= read -r first; printf '#update\n1\t[%s] [%s]\n' "$first" "$LAZYGIT_GRAPH_CHECKPOINTS"`,
			request:  CustomGraphRequest{SelectedHash: "b2", DisplayedHash: "a1", Update: true},
			expected: &CustomGraph{Rows: map[int]string{1: "[a1 b2\t] [64]"}},
		},
		{
			name: "a command that can't go on from its state is sent the whole list, and the states are forgotten",
			graphCmd: `IFS= read -r first
				case "$first" in
				"#slice"*) echo '#full-list-needed';;
				*) printf '#update\n0\twhole list: %s\n' "$first";;
				esac`,
			request:  CustomGraphRequest{SelectedHash: "b2", DisplayedHash: "a1", Update: true},
			states:   true,
			expected: &CustomGraph{Rows: map[int]string{0: "whole list: a1 b2\t"}, ForgetStates: true},
		},
		{
			name:        "the answer to a slice has to be an update",
			graphCmd:    `cat > /dev/null; printf 'A\nB\n'`,
			request:     CustomGraphRequest{SelectedHash: "b2", DisplayedHash: "a1", Update: true},
			states:      true,
			expectedErr: "expected an update for the slice",
		},
		{
			name:     "a slice can be answered with rows from anywhere in the list",
			graphCmd: `cat > /dev/null; printf '#update\n1\tB\n0\tA\n'`,
			request:  CustomGraphRequest{SelectedHash: "b2", Update: true},
			states:   true,
			expected: &CustomGraph{Rows: map[int]string{0: "A", 1: "B"}},
		},
		{
			name:        "but not from outside it",
			graphCmd:    `cat > /dev/null; printf '#update\n2\tC\n'`,
			request:     CustomGraphRequest{SelectedHash: "b2", Update: true},
			states:      true,
			expectedErr: `invalid row "2" in the update; expected a row from 0 to 1, a tab and the line`,
		},
	}

	for _, s := range scenarios {
		t.Run(s.name, func(t *testing.T) {
			hashPool := &utils.StringPool{}
			commits := []*models.Commit{
				models.NewCommit(hashPool, models.NewCommitOpts{Hash: "a1", Parents: []string{"b2"}}),
				models.NewCommit(hashPool, models.NewCommitOpts{Hash: "b2"}),
			}
			if s.states {
				commits[0].SetCustomGraphState("tok0")
			}
			userConfig := config.GetDefaultConfig()
			userConfig.Git.Log.ShowGraph = "always"
			userConfig.Git.Log.GraphCmd = s.graphCmd
			gitCommon := buildGitCommon(commonDeps{userConfig: userConfig})
			loader := &CommitLoader{Common: gitCommon.Common, cmd: gitCommon.cmd, GitCommon: gitCommon}

			graph, err := loader.GetCustomGraph(commits, s.request)

			if s.expectedErr != "" {
				assert.EqualError(t, err, s.expectedErr)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, s.expected, graph)
		})
	}
}

func TestApplyCustomGraphStates(t *testing.T) {
	newCommits := func() []*models.Commit {
		hashPool := &utils.StringPool{}
		return []*models.Commit{
			models.NewCommit(hashPool, models.NewCommitOpts{Hash: "a1"}),
			models.NewCommit(hashPool, models.NewCommitOpts{Hash: "b2"}),
			models.NewCommit(hashPool, models.NewCommitOpts{Hash: "c3"}),
		}
	}
	states := func(commits []*models.Commit) []string {
		return lo.Map(commits, func(c *models.Commit, _ int) string { return c.CustomGraphState() })
	}

	commits := newCommits()
	ApplyCustomGraph(commits, &CustomGraph{Lines: []string{"A", "B", "C"}, States: map[int]string{0: "tok0", 2: "tok2"}})
	assert.Equal(t, []string{"tok0", "", "tok2"}, states(commits))

	// an update changes lines, not the layout that the states are of
	ApplyCustomGraph(commits, &CustomGraph{Rows: map[int]string{1: "B2"}})
	assert.Equal(t, []string{"tok0", "", "tok2"}, states(commits))

	ApplyCustomGraph(commits, &CustomGraph{Rows: map[int]string{1: "B3"}, ForgetStates: true})
	assert.Equal(t, []string{"", "", ""}, states(commits))
}

func TestLoadCustomGraphKeepsTheStatesOfTheCommits(t *testing.T) {
	hashPool := &utils.StringPool{}
	commits := []*models.Commit{
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "a1", Parents: []string{"b2"}}),
		models.NewCommit(hashPool, models.NewCommitOpts{Hash: "b2"}),
	}
	userConfig := config.GetDefaultConfig()
	userConfig.Git.Log.ShowGraph = "always"
	userConfig.Git.Log.GraphCmd = `printf '#state\t1\ttok1\nA\nB\n'`
	gitCommon := buildGitCommon(commonDeps{userConfig: userConfig})
	loader := &CommitLoader{Common: gitCommon.Common, cmd: gitCommon.cmd, GitCommon: gitCommon}

	assert.NoError(t, loader.LoadCustomGraph(commits))
	assert.Equal(t, "tok1", commits[1].CustomGraphState())
	assert.Equal(t, "", commits[0].CustomGraphState())
	assert.Equal(t, "B", lo.FromPtr(commits[1].CustomGraph()))
}
