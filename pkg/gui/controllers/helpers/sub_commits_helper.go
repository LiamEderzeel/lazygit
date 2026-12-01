package helpers

import (
	"github.com/jesseduffield/lazygit/pkg/commands/git_commands"
	"github.com/jesseduffield/lazygit/pkg/commands/models"
	"github.com/jesseduffield/lazygit/pkg/gocui"
	"github.com/jesseduffield/lazygit/pkg/gui/types"
	"github.com/jesseduffield/lazygit/pkg/utils"
)

type SubCommitsHelper struct {
	c *HelperCommon

	refreshHelper *RefreshHelper
}

func NewSubCommitsHelper(
	c *HelperCommon,
	refreshHelper *RefreshHelper,
) *SubCommitsHelper {
	return &SubCommitsHelper{
		c:             c,
		refreshHelper: refreshHelper,
	}
}

type ViewSubCommitsOpts struct {
	Ref                     models.Ref
	RefToShowDivergenceFrom string
	TitleRef                string
	Context                 types.Context
	ShowBranchHeads         bool
}

func (self *SubCommitsHelper) ViewSubCommits(opts ViewSubCommitsOpts) error {
	getCommitsOpts := git_commands.GetCommitsOptions{
		Limit:                   commitLimit,
		FilterPath:              self.c.Modes().Filtering.GetPath(),
		FilterAuthor:            self.c.Modes().Filtering.GetAuthor(),
		IncludeRebaseCommits:    false,
		RefName:                 opts.Ref.FullRefName(),
		RefForPushedStatus:      opts.Ref,
		RefToShowDivergenceFrom: opts.RefToShowDivergenceFrom,
		MainBranches:            self.c.Model().MainBranches,
		HashPool:                self.c.Model().HashPool,
	}

	if self.c.UserConfig().Git.Log.GraphCmd == "" {
		commits, err := self.c.Git().Loaders.CommitLoader.GetCommits(getCommitsOpts)
		if err != nil {
			return err
		}
		return self.showSubCommits(opts, commits)
	}

	// git.log.graphCmd is user-provided and can be slow, so don't load on the UI thread
	return self.c.WithWaitingStatus(self.c.Tr.LoadingCommits, func(gocui.Task) error {
		commits, err := self.c.Git().Loaders.CommitLoader.GetCommits(getCommitsOpts)
		if err != nil {
			return err
		}
		graphErr := self.c.Git().Loaders.CommitLoader.LoadCustomGraph(commits)

		self.c.OnUIThread(func() error {
			self.refreshHelper.reportCustomGraphError(graphErr, false)
			// The user may have moved on while we were loading
			if self.c.Context().Current() != opts.Context {
				return nil
			}
			return self.showSubCommits(opts, commits)
		})
		return nil
	})
}

func (self *SubCommitsHelper) showSubCommits(opts ViewSubCommitsOpts, commits []*models.Commit) error {
	// The refreshes that are still running load the commits of the ref that
	// the panel showed before
	self.refreshHelper.subCommitLoads.dropStartedLoads()

	self.c.Model().SubCommits = commits
	self.refreshHelper.RefreshAuthors(commits)

	subCommitsContext := self.c.Contexts().SubCommits
	subCommitsContext.SetSelection(0)
	subCommitsContext.SetParentContext(opts.Context)
	subCommitsContext.SetWindowName(opts.Context.GetWindowName())
	subCommitsContext.SetTitleRef(utils.TruncateWithEllipsis(opts.TitleRef, 50))
	subCommitsContext.SetRef(opts.Ref)
	subCommitsContext.SetRefToShowDivergenceFrom(opts.RefToShowDivergenceFrom)
	subCommitsContext.SetLimitCommits(true)
	subCommitsContext.SetLoadedCommitLimit(commitLimit)
	subCommitsContext.SetShowBranchHeads(opts.ShowBranchHeads)
	subCommitsContext.ClearSearchString()
	subCommitsContext.GetView().ClearSearch()
	subCommitsContext.GetView().TitlePrefix = opts.Context.GetView().TitlePrefix

	self.c.PostRefreshUpdate(self.c.Contexts().SubCommits)

	self.c.Context().Push(self.c.Contexts().SubCommits, types.OnFocusOpts{})
	return nil
}
