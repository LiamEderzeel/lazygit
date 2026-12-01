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
	// What the command handed out for a run with the whole list, by row (see
	// stateMarker)
	States map[int]string
	// The command didn't make sense of the states that it was sent, so slices of
	// this list can't be asked for
	ForgetStates bool
}

const (
	// A command that gets LAZYGIT_GRAPH_UPDATE may print this as its first line,
	// followed by "<row>\t<line>" for each row that changed. A command that
	// doesn't know about updates just prints all the lines.
	updateMarker = "#update"

	// A command that gets LAZYGIT_GRAPH_CHECKPOINTS may print "#state\t<row>\t<token>"
	// lines before the lines of the graph, a token of how it has laid out the
	// commits up to that row. They are what lets it be asked for a slice.
	stateMarker = "#state\t"
	// An update that has only the commits of a slice starts with
	// "#slice\t<row>\t<token>", of a checkpoint of the command's own.
	sliceMarker = "#slice\t"
	// What the command prints when it can't make sense of a token, to be sent the
	// whole list instead.
	fullListNeededMarker = "#full-list-needed"

	// How many commits there are between the checkpoints. A slice starts at one,
	// so this is how many commits come before the ones that matter.
	customGraphCheckpointEvery = 64
)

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
	for row, state := range graph.States {
		real[row].SetCustomGraphState(state)
	}
	if graph.ForgetStates {
		for _, commit := range real {
			if commit.CustomGraphState() != "" {
				commit.SetCustomGraphState("")
			}
		}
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

	listed := realCommits(commits)
	if len(listed) == 0 {
		return nil, nil
	}

	if request.Update {
		if slice, ok := customGraphSlice(listed, request); ok {
			stdout, err := self.runCustomGraphCommand(slice.input(listed), request, false)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(stdout) != fullListNeededMarker {
				return parseSliceOutput(stdout, len(listed))
			}
			// The command can't go on from the states that it handed out, so ask
			// for the whole list, and don't try again with this one
			graph, err := self.runCustomGraphWithTheWholeList(listed, request)
			if graph != nil {
				graph.ForgetStates = true
			}
			return graph, err
		}
	}
	return self.runCustomGraphWithTheWholeList(listed, request)
}

func (self *CommitLoader) runCustomGraphWithTheWholeList(listed []*models.Commit, request CustomGraphRequest) (*CustomGraph, error) {
	stdout, err := self.runCustomGraphCommand(customGraphInput(listed), request, true)
	if err != nil {
		return nil, err
	}

	states, lines, err := parseGraphStates(utils.SplitLines(stdout), len(listed))
	if err != nil {
		return nil, err
	}
	if len(lines) > 0 && lines[0] == updateMarker {
		if !request.Update {
			return nil, errors.New("printed an update, but the lines are not on display yet")
		}
		rows, err := parseGraphRows(lines[1:], len(listed))
		return &CustomGraph{Rows: rows, States: states}, err
	}
	if len(lines) != len(listed) {
		return nil, fmt.Errorf("printed %d lines for %d commits", len(lines), len(listed))
	}
	return &CustomGraph{Lines: lines, States: states}, nil
}

// Runs git.log.graphCmd with `stdin` as its input, and returns what it printed.
// Only a run with the whole list asks for checkpoints.
func (self *CommitLoader) runCustomGraphCommand(stdin string, request CustomGraphRequest, withCheckpoints bool) (string, error) {
	logConfig := self.UserConfig().Git.Log
	cmdObj := self.cmd.NewShell(logConfig.GraphCmd, self.UserConfig().OS.ShellFunctionsFile).
		SetStdin(stdin).
		AddEnvVars("LAZYGIT_SELECTED_COMMIT=" + request.SelectedHash).
		DontLog()
	if request.Update {
		cmdObj.AddEnvVars("LAZYGIT_GRAPH_UPDATE=1", "LAZYGIT_PREVIOUS_SELECTED_COMMIT="+request.DisplayedHash)
	}
	if withCheckpoints {
		cmdObj.AddEnvVars(fmt.Sprintf("LAZYGIT_GRAPH_CHECKPOINTS=%d", customGraphCheckpointEvery))
	}

	stdout, stderr, err := runWithTimeout(cmdObj.GetCmd(), customGraphTimeout)
	if err != nil {
		return "", fmt.Errorf("%s", lo.CoalesceOrEmpty(strings.TrimSpace(stderr), err.Error()))
	}
	return stdout, nil
}

// What an update has to be sent for the command to draw only the rows that can
// change, instead of going through the whole list.
type customGraphSliceRange struct {
	// The rows that the slice has, which are those from a checkpoint to the
	// last row that can change
	first, last int
	// What the command handed out at the checkpoint
	token string
}

// The slice that has what an update needs: the rows from the selected commit,
// and from the one that the lines on display were made for, down to where their
// lines to their parents end. Those are the rows that can change. It starts at
// the checkpoint before them, because the command needs the layout from there.
// There is none if there isn't a checkpoint, which is the case for a command
// that doesn't hand them out.
func customGraphSlice(listed []*models.Commit, request CustomGraphRequest) (customGraphSliceRange, bool) {
	changing, last := len(listed), 0
	for _, hash := range []string{request.SelectedHash, request.DisplayedHash} {
		if hash == "" {
			continue
		}
		_, row, found := lo.FindIndexOf(listed, func(c *models.Commit) bool { return c.Hash() == hash })
		if !found {
			// We can't tell where its lines run
			return customGraphSliceRange{}, false
		}
		changing = min(changing, row)
		last = max(last, row)
		for _, parent := range listed[row].Parents() {
			_, offset, found := lo.FindIndexOf(listed[row+1:], func(c *models.Commit) bool { return c.Hash() == parent })
			// A parent that isn't in the list is further down than the list goes
			last = max(last, lo.Ternary(found, row+1+offset, len(listed)-1))
		}
	}
	if changing == len(listed) {
		return customGraphSliceRange{}, false
	}

	for first := changing; first >= 0; first-- {
		if token := listed[first].CustomGraphState(); token != "" {
			return customGraphSliceRange{first: first, last: last, token: token}, true
		}
	}
	return customGraphSliceRange{}, false
}

func (self customGraphSliceRange) input(listed []*models.Commit) string {
	return fmt.Sprintf("%s%d\t%s\n", sliceMarker, self.first, self.token) +
		customGraphInput(listed[self.first:self.last+1])
}

// What the command prints for a slice: an update, which has the rows counted
// from the top of the whole list.
func parseSliceOutput(stdout string, commitCount int) (*CustomGraph, error) {
	lines := utils.SplitLines(stdout)
	if len(lines) == 0 || lines[0] != updateMarker {
		return nil, errors.New("expected an update for the slice")
	}
	rows, err := parseGraphRows(lines[1:], commitCount)
	return &CustomGraph{Rows: rows}, err
}

// Takes the "#state" lines off the start of the output of a run with the whole
// list, and returns what they say, by row, and the lines that are left.
func parseGraphStates(lines []string, commitCount int) (map[int]string, []string, error) {
	var states map[int]string
	for len(lines) > 0 && strings.HasPrefix(lines[0], stateMarker) {
		rowText, token, _ := strings.Cut(strings.TrimPrefix(lines[0], stateMarker), "\t")
		row, err := strconv.Atoi(rowText)
		if err != nil || row < 0 || row >= commitCount || token == "" {
			return nil, nil, fmt.Errorf("invalid state %q; expected a row from 0 to %d, a tab and a token", lines[0], commitCount-1)
		}
		if states == nil {
			states = map[int]string{}
		}
		states[row] = token
		lines = lines[1:]
	}
	return states, lines, nil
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
