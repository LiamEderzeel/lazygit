package git_commands

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jesseduffield/lazygit/pkg/commands/models"
	"github.com/jesseduffield/lazygit/pkg/utils"
	"github.com/samber/lo"
)

const customGraphTimeout = 5 * time.Second

// LoadCustomGraph runs git.log.graphCmd and stores the line it prints for each
// commit in Commit.CustomGraph. If it fails, the commits are left untouched so
// that the built-in graph is shown.
func (self *CommitLoader) LoadCustomGraph(commits []*models.Commit) error {
	lines, err := self.GetCustomGraph(commits, "")
	if err != nil {
		return err
	}
	ApplyCustomGraph(commits, lines)
	return nil
}

// GetCustomGraph runs git.log.graphCmd and returns the line it prints for each
// commit that isn't a rebase todo, without touching the commits, so that it can
// run on a worker while the commits are being displayed. The selected commit's
// hash is passed in LAZYGIT_SELECTED_COMMIT, for commands that highlight it.
// It returns nil when no command is configured.
func (self *CommitLoader) GetCustomGraph(commits []*models.Commit, selectedHash string) ([]string, error) {
	lines, err := self.runCustomGraphCmd(commits, selectedHash)
	if err == nil {
		return lines, nil
	}

	msg := "git.log.graphCmd failed: " + err.Error()
	self.Log.Error(msg)
	self.os.LogCommand(msg, false)
	// The full message is in the logs; the caller shows this one in a toast
	firstLine, _, _ := strings.Cut(err.Error(), "\n")
	return nil, errors.New(firstLine)
}

// ApplyCustomGraph stores the lines that GetCustomGraph returned in the commits.
func ApplyCustomGraph(commits []*models.Commit, lines []string) {
	for i, commit := range realCommits(commits) {
		if i < len(lines) {
			commit.SetCustomGraph(&lines[i])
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

func (self *CommitLoader) runCustomGraphCmd(commits []*models.Commit, selectedHash string) ([]string, error) {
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
		AddEnvVars("LAZYGIT_SELECTED_COMMIT=" + selectedHash).
		DontLog()

	stdout, stderr, err := runWithTimeout(cmdObj.GetCmd(), customGraphTimeout)
	if err != nil {
		return nil, fmt.Errorf("%s", lo.CoalesceOrEmpty(strings.TrimSpace(stderr), err.Error()))
	}

	lines := utils.SplitLines(stdout)
	if len(lines) != len(realCommits) {
		return nil, fmt.Errorf("printed %d lines for %d commits", len(lines), len(realCommits))
	}
	return lines, nil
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
