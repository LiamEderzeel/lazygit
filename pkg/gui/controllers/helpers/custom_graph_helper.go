package helpers

import (
	"github.com/jesseduffield/lazygit/pkg/commands/git_commands"
	"github.com/jesseduffield/lazygit/pkg/commands/models"
	"github.com/jesseduffield/lazygit/pkg/gocui"
	"github.com/jesseduffield/lazygit/pkg/gui/types"
)

// CustomGraphHelper runs git.log.graphCmd again when the selected commit
// changes, so that the command can highlight it like the built-in graph does.
// It runs the command right away, and at most once at a time: selection changes
// that happen while it runs lead to one more run with the latest selection.
// All of its state is only touched on the UI thread.
type CustomGraphHelper struct {
	c             *HelperCommon
	refreshHelper *RefreshHelper

	running bool
	// The latest selection change that hasn't been handed to a run yet
	pending *customGraphRequest
}

type customGraphRequest struct {
	context    types.Context
	getCommits func() []*models.Commit
	commits    []*models.Commit
	hash       string
}

func NewCustomGraphHelper(c *HelperCommon, refreshHelper *RefreshHelper) *CustomGraphHelper {
	return &CustomGraphHelper{c: c, refreshHelper: refreshHelper}
}

// OnSelectionChanged must be called on the UI thread, with the commits that
// are displayed in the context and the one that is selected.
func (self *CustomGraphHelper) OnSelectionChanged(
	context types.Context,
	getCommits func() []*models.Commit,
	selected *models.Commit,
) {
	// Only when the custom graph is what is displayed, and only for the
	// selection of the focused list, like for the built-in graph
	if selected == nil || selected.CustomGraph() == nil || self.c.Context().Current() != context {
		return
	}

	self.pending = &customGraphRequest{
		context:    context,
		getCommits: getCommits,
		commits:    getCommits(),
		hash:       selected.Hash(),
	}
	if !self.running {
		self.runPending()
	}
}

func (self *CustomGraphHelper) runPending() {
	request := self.pending
	self.pending = nil
	self.running = true
	loader := self.c.Git().Loaders.CommitLoader

	self.c.OnWorkerBackground(func(gocui.Task) error {
		lines, err := loader.GetCustomGraph(request.commits, request.hash)

		self.c.OnUIThreadContentOnlyBackground(func() error {
			self.running = false
			// If the selection moved on, the result is out of date; the next run
			// replaces it
			if self.pending == nil {
				self.apply(request, lines, err)
			} else {
				self.runPending()
			}
			return nil
		})
		return nil
	})
}

func (self *CustomGraphHelper) apply(request *customGraphRequest, lines []string, err error) {
	if err != nil {
		self.refreshHelper.reportCustomGraphError(err, true)
		return
	}
	// The commits may have been reloaded in the meantime
	current := request.getCommits()
	if len(current) != len(request.commits) || len(current) == 0 || &current[0] != &request.commits[0] {
		return
	}

	git_commands.ApplyCustomGraph(request.commits, lines)
	request.context.HandleRender()
}
