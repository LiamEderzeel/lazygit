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
	// The selection that the lines of the commits at displayedCommits were made
	// for; the commits are compared by their first element, which is how we
	// notice that they were reloaded
	displayedCommits []*models.Commit
	displayedHash    string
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
	// Reloaded commits come with the lines of an unhighlighted graph
	displayedHash := ""
	if sameCommits(self.displayedCommits, request.commits) {
		displayedHash = self.displayedHash
	}

	self.c.OnWorkerBackground(func(gocui.Task) error {
		graph, err := loader.GetCustomGraph(request.commits, git_commands.CustomGraphRequest{
			SelectedHash:  request.hash,
			DisplayedHash: displayedHash,
			Update:        true,
		})

		self.c.OnUIThreadContentOnlyBackground(func() error {
			self.running = false
			// If the selection moved on, the result is out of date; the next run
			// replaces it
			if self.pending == nil {
				self.apply(request, graph, err)
			} else {
				self.runPending()
			}
			return nil
		})
		return nil
	})
}

func (self *CustomGraphHelper) apply(request *customGraphRequest, graph *git_commands.CustomGraph, err error) {
	if err != nil {
		self.refreshHelper.reportCustomGraphError(err, true)
		return
	}
	// The commits may have been reloaded in the meantime
	current := request.getCommits()
	if !sameCommits(current, request.commits) {
		return
	}

	git_commands.ApplyCustomGraph(request.commits, graph)
	self.displayedCommits, self.displayedHash = request.commits, request.hash
	request.context.HandleRender()
}

func sameCommits(a, b []*models.Commit) bool {
	return len(a) == len(b) && len(a) > 0 && &a[0] == &b[0]
}
