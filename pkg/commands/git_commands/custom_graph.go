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
	err := self.loadCustomGraph(commits)
	if err == nil {
		return nil
	}

	msg := "git.log.graphCmd failed: " + err.Error()
	self.Log.Error(msg)
	self.os.LogCommand(msg, false)
	// The full message is in the logs; the caller shows this one in a toast
	firstLine, _, _ := strings.Cut(err.Error(), "\n")
	return errors.New(firstLine)
}

func (self *CommitLoader) loadCustomGraph(commits []*models.Commit) error {
	logConfig := self.UserConfig().Git.Log
	if logConfig.GraphCmd == "" || logConfig.ShowGraph == "never" {
		return nil
	}

	// Rebase todo commits don't have a place in the graph
	_, firstReal, found := lo.FindIndexOf(commits, func(c *models.Commit) bool { return !c.IsTODO() })
	if !found {
		return nil
	}
	realCommits := commits[firstReal:]

	cmdObj := self.cmd.NewShell(logConfig.GraphCmd, self.UserConfig().OS.ShellFunctionsFile).
		SetStdin(customGraphInput(realCommits)).
		DontLog()

	stdout, stderr, err := runWithTimeout(cmdObj.GetCmd(), customGraphTimeout)
	if err != nil {
		return fmt.Errorf("%s", lo.CoalesceOrEmpty(strings.TrimSpace(stderr), err.Error()))
	}

	lines := utils.SplitLines(stdout)
	if len(lines) != len(realCommits) {
		return fmt.Errorf("printed %d lines for %d commits", len(lines), len(realCommits))
	}
	for i, commit := range realCommits {
		commit.SetCustomGraph(&lines[i])
	}
	return nil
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
