package libraryui

import (
	"slices"

	"ader/internal/library"
)

const LibraryGroupRoute = "library-group"

var searchRoutes = [...]string{"library-all", "library-authors", "library-series", "library-titles"}

func SearchRoutes() []string        { return slices.Clone(searchRoutes[:]) }
func IsSearchTab(route string) bool { return slices.Contains(searchRoutes[:], route) }
func IsGroup(route string) bool     { return route == LibraryGroupRoute }
func (s *LibrarySearchPresenter) RouteName() string {
	if s.parent != nil || s.Group != nil {
		return LibraryGroupRoute
	}
	return searchRoutes[s.Mode]
}

// Navigation connects feature transitions to the application stack.
type Navigation struct {
	SwitchTab    func(*LibrarySearchPresenter)
	PushGroup    func(*LibrarySearchPresenter)
	PopGroup     func(*LibrarySearchPresenter)
	PushSort     func(*LibrarySortPresenter)
	PushBookMenu func(*LibraryBookMenuPresenter)
	Export       func(library.Entry, LibraryScreenSource)
	PopMenu      func(string)
}

type catalogSession struct {
	tabs       [LibrarySearchModeCount]*LibrarySearchPresenter
	index      *LibrarySearchPresenter
	navigation Navigation
	groups     map[*LibrarySearchPresenter]struct{}
}

func (c *catalogSession) visitScreens(visit func(*LibrarySearchPresenter)) {
	for _, tab := range c.tabs {
		if tab != nil {
			visit(tab)
		}
	}
	for group := range c.groups {
		visit(group)
	}
}

func (s *LibrarySearchPresenter) session() *catalogSession {
	if s.catalog == nil {
		s.catalog = &catalogSession{index: s, groups: make(map[*LibrarySearchPresenter]struct{})}
		s.catalog.tabs[s.Mode] = s
	}
	return s.catalog
}

func (s *LibrarySearchPresenter) ConnectNavigation(n Navigation) {
	s.session().navigation = n
}

// AdjacentTab returns the presenter for a neighboring search tab. A tab keeps
// its own search work and its last displayed results while it is suspended.
func (s *LibrarySearchPresenter) AdjacentTab(step int, enqueue func(func())) *LibrarySearchPresenter {
	catalog := s.session()
	count := int(LibrarySearchModeCount)
	mode := LibrarySearchMode(((int(s.Mode)+step)%count + count) % count)
	if tab := catalog.tabs[mode]; tab != nil {
		return tab
	}
	index := catalog.index
	tab := &LibrarySearchPresenter{
		catalog: catalog, Source: s.Source, Entry: s.Entry, Mode: mode, Query: s.Query, Order: s.Order,
		Loading: index.Loading, IndexStatus: index.IndexStatus, IndexErr: index.IndexErr,
	}
	catalog.tabs[mode] = tab
	tab.ScheduleSearch(enqueue)
	return tab
}

func (s *LibrarySearchPresenter) openChild(name string, scope library.BookScope, enqueue func(func())) bool {
	if s.catalog == nil || s.catalog.navigation.PushGroup == nil {
		return false
	}
	child := &LibrarySearchPresenter{
		catalog: s.catalog, parent: s, Source: s.Source, Entry: s.Entry,
		Mode: LibrarySearchAll, Order: s.Order, IndexStatus: s.IndexStatus,
		Group: &LibraryGroupPresenter{Name: name, Scope: scope},
	}
	s.StopResultScroll()
	s.catalog.groups[child] = struct{}{}
	child.RequestSearch(0, library.EntryID{}, enqueue)
	s.catalog.navigation.PushGroup(child)
	return true
}

func (s *LibrarySearchPresenter) Enter()  { s.Resume() }
func (s *LibrarySearchPresenter) Resume() { s.active = true }
func (s *LibrarySearchPresenter) Suspend() {
	s.active = false
	if scroll := s.ResultScroll; scroll != nil && scroll.Timer != nil {
		scroll.Timer.Stop()
		scroll.Timer = nil
	}
}
func (s *LibrarySearchPresenter) Exit() {
	if s.exportTimer != nil {
		s.exportTimer.Stop()
		s.exportTimer = nil
	}
	s.Suspend()
	s.CancelSearch()
	if s.parent != nil {
		delete(s.catalog.groups, s)
	}
}

func (s *LibrarySearchPresenter) CloseCatalog() {
	if s.catalog != nil {
		s.catalog.index.CancelIndex()
		s.catalog.visitScreens(func(screen *LibrarySearchPresenter) { screen.CancelSearch() })
	}
	s.CancelSearch()
	s.CancelIndex()
}

type screenLifecycle struct{ active bool }

func (s *screenLifecycle) Enter()   { s.active = true }
func (s *screenLifecycle) Suspend() { s.active = false }
func (s *screenLifecycle) Resume()  { s.active = true }
func (s *screenLifecycle) Exit()    { s.active = false }
