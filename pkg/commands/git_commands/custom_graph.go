package git_commands

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jesseduffield/lazygit/pkg/commands/models"
	"github.com/jesseduffield/lazygit/pkg/utils"
	"github.com/samber/lo"
)

const customGraphTimeout = 5 * time.Second

// CustomGraphRequest says what git.log.graphCmd is asked for.
type CustomGraphRequest struct {
	// The commit that is selected, for commands that highlight it
	SelectedHash string
	// For updates: the selection that the lines on display were made for, so
	// that the command can also return the rows that are not highlighted anymore
	DisplayedHash string
	// Whether lines are on display already. Then the command may return only
	// the rows that changed.
	Update bool
}

// CustomGraph is what git.log.graphCmd printed: a line for every commit, or
// only for the rows that changed (see updateMarker).
type CustomGraph struct {
	Lines []string
	Rows  map[int]string
}

// A command that gets LAZYGIT_GRAPH_UPDATE may print this as its first line,
// followed by "<row>\t<line>" for each row that changed. A command that doesn't
// know about updates just prints all the lines.
const updateMarker = "#update"

// LoadCustomGraph runs git.log.graphCmd and stores the line it prints for each
// commit in Commit.CustomGraph. If it fails, the commits are left untouched so
// that the built-in graph is shown.
func (self *CommitLoader) LoadCustomGraph(commits []*models.Commit) error {
	graph, err := self.GetCustomGraph(commits, CustomGraphRequest{})
	if err != nil {
		return err
	}
	ApplyCustomGraph(commits, graph)
	return nil
}

// GetCustomGraph runs git.log.graphCmd without touching the commits, so that it
// can run on a worker while they are being displayed. It returns nil when no
// command is configured.
func (self *CommitLoader) GetCustomGraph(commits []*models.Commit, request CustomGraphRequest) (*CustomGraph, error) {
	graph, err := self.runCustomGraphCmd(commits, request)
	if err == nil {
		return graph, nil
	}

	msg := "git.log.graphCmd failed: " + err.Error()
	self.Log.Error(msg)
	self.os.LogCommand(msg, false)
	// The full message is in the logs; the caller shows this one in a toast
	firstLine, _, _ := strings.Cut(err.Error(), "\n")
	return nil, errors.New(firstLine)
}

// ApplyCustomGraph stores what GetCustomGraph returned in the commits.
func ApplyCustomGraph(commits []*models.Commit, graph *CustomGraph) {
	if graph == nil {
		return
	}
	real := realCommits(commits)
	for i := range graph.Lines {
		real[i].SetCustomGraph(&graph.Lines[i])
	}
	for row, line := range graph.Rows {
		real[row].SetCustomGraph(lo.ToPtr(line))
	}
}

// Rebase todo commits don't have a place in the graph
func realCommits(commits []*models.Commit) []*models.Commit {
	_, firstReal, found := lo.FindIndexOf(commits, func(c *models.Commit) bool { return !c.IsTODO() })
	if !found {
		return nil
	}
	return commits[firstReal:]
}

func (self *CommitLoader) runCustomGraphCmd(commits []*models.Commit, request CustomGraphRequest) (*CustomGraph, error) {
	logConfig := self.UserConfig().Git.Log
	if logConfig.GraphCmd == "" || logConfig.ShowGraph == "never" {
		return nil, nil
	}

	realCommits := realCommits(commits)
	if len(realCommits) == 0 {
		return nil, nil
	}

	cmdObj := self.cmd.NewShell(logConfig.GraphCmd, self.UserConfig().OS.ShellFunctionsFile).
		SetStdin(customGraphInput(realCommits)).
		AddEnvVars("LAZYGIT_SELECTED_COMMIT=" + request.SelectedHash).
		DontLog()
	if request.Update {
		cmdObj.AddEnvVars("LAZYGIT_GRAPH_UPDATE=1", "LAZYGIT_PREVIOUS_SELECTED_COMMIT="+request.DisplayedHash)
	}

	stdout, stderr, err := runWithTimeout(cmdObj.GetCmd(), customGraphTimeout)
	if err != nil {
		return nil, fmt.Errorf("%s", lo.CoalesceOrEmpty(strings.TrimSpace(stderr), err.Error()))
	}

	lines := utils.SplitLines(stdout)
	if len(lines) > 0 && lines[0] == updateMarker {
		if !request.Update {
			return nil, errors.New("printed an update, but the lines are not on display yet")
		}
		rows, err := parseGraphRows(lines[1:], len(realCommits))
		return &CustomGraph{Rows: rows}, err
	}
	if len(lines) != len(realCommits) {
		return nil, fmt.Errorf("printed %d lines for %d commits", len(lines), len(realCommits))
	}
	return &CustomGraph{Lines: lines}, nil
}

func parseGraphRows(lines []string, commitCount int) (map[int]string, error) {
	rows := make(map[int]string, len(lines))
	for _, line := range lines {
		index, graphLine, _ := strings.Cut(line, "\t")
		row, err := strconv.Atoi(index)
		if err != nil || row < 0 || row >= commitCount {
			return nil, fmt.Errorf("invalid row %q in the update; expected a row from 0 to %d, a tab and the line", index, commitCount-1)
		}
		rows[row] = graphLine
	}
	return rows, nil
}

// One line per commit: the hash, then the hashes of its parents, then a tab
// and the author's name.
func customGraphInput(commits []*models.Commit) string {
	input := &strings.Builder{}
	for _, commit := range commits {
		input.WriteString(commit.Hash())
		for _, parent := range commit.Parents() {
			input.WriteString(" " + parent)
		}
		input.WriteString("\t" + commit.AuthorName + "\n")
	}
	return input.String()
}

// runWithTimeout is here rather than in the command runner because the runner
// can't stop a command that takes too long; without that, an abandoned command
// would keep running on every refresh.
func runWithTimeout(cmd *exec.Cmd, timeout time.Duration) (string, string, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Killing the shell doesn't close the pipes if one of its children is still
	// holding them; don't wait for those
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return "", "", err
	}

	var timedOut atomic.Bool
	timer := time.AfterFunc(timeout, utils.SafeFunc(func() {
		timedOut.Store(true)
		_ = cmd.Process.Kill()
	}))
	err := cmd.Wait()
	timer.Stop()

	if timedOut.Load() {
		return "", "", fmt.Errorf("timed out after %s", timeout)
	}
	return stdout.String(), stderr.String(), err
}
