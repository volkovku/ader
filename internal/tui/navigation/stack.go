// Package navigation manages screen lifetimes independently of their UI.
package navigation

import "slices"

// Presenter owns a route's interaction state and background work.
type Presenter interface {
	Enter()
	Suspend()
	Resume()
	Exit()
}

// View owns a route's focus and input bindings.
type View interface {
	Activate()
	Deactivate()
}

// Route associates a presenter with its optional view.
type Route struct {
	Name      string
	Presenter Presenter
	View      View
}

type level struct {
	active *Route
	tabs   []*Route
}

// Stack holds a sequence of screen levels, with only the top screen active.
type Stack struct {
	levels []level
	closed bool
}

func (s *Stack) Push(route *Route) {
	if s.closed || route == nil {
		return
	}
	if current := s.Top(); current != nil {
		current.deactivate()
		current.Presenter.Suspend()
	}
	s.levels = append(s.levels, level{active: route, tabs: []*Route{route}})
	route.Presenter.Enter()
	route.activate()
}

// Switch activates a sibling at the current level and retains the other tabs
// until that level is popped.
func (s *Stack) Switch(route *Route) {
	if s.closed || route == nil || route == s.Top() {
		return
	}
	if len(s.levels) == 0 {
		s.Push(route)
		return
	}
	current := &s.levels[len(s.levels)-1]
	current.active.deactivate()
	current.active.Presenter.Suspend()
	current.active = route
	if slices.Contains(current.tabs, route) {
		route.Presenter.Resume()
	} else {
		current.tabs = append(current.tabs, route)
		route.Presenter.Enter()
	}
	route.activate()
}

func (s *Stack) Pop() bool {
	current := s.Top()
	if current == nil {
		return false
	}
	current.deactivate()
	s.exitTop()
	if parent := s.Top(); parent != nil {
		parent.Presenter.Resume()
		parent.activate()
	}
	return true
}

func (s *Stack) Top() *Route {
	if len(s.levels) == 0 {
		return nil
	}
	return s.levels[len(s.levels)-1].active
}

func (s *Stack) Close() {
	s.closed = true
	if current := s.Top(); current != nil {
		current.deactivate()
	}
	for s.Top() != nil {
		s.exitTop()
	}
}

func (s *Stack) exitTop() {
	last := len(s.levels) - 1
	closing := s.levels[last]
	s.levels[last] = level{}
	s.levels = s.levels[:last]
	closing.active.Presenter.Exit()
	for i := len(closing.tabs) - 1; i >= 0; i-- {
		if tab := closing.tabs[i]; tab != closing.active {
			tab.Presenter.Exit()
		}
	}
}

func (r *Route) activate() {
	if r.View != nil {
		r.View.Activate()
	}
}

func (r *Route) deactivate() {
	if r.View != nil {
		r.View.Deactivate()
	}
}

// Sibling returns an entered route on the current level.
func (s *Stack) Sibling(name string) *Route {
	if len(s.levels) == 0 {
		return nil
	}
	tabs := s.levels[len(s.levels)-1].tabs
	if index := slices.IndexFunc(tabs, func(tab *Route) bool { return tab.Name == name }); index >= 0 {
		return tabs[index]
	}
	return nil
}

// Find searches the active route on each level, starting at the top.
func (s *Stack) Find(matches func(*Route) bool) *Route {
	for index := len(s.levels) - 1; index >= 0; index-- {
		if route := s.levels[index].active; matches(route) {
			return route
		}
	}
	return nil
}

// PopWhile exits consecutive matching levels and restores a surviving parent.
func (s *Stack) PopWhile(matches func(*Route) bool) {
	current := s.Top()
	if current == nil || !matches(current) {
		return
	}
	current.deactivate()
	for s.Top() != nil && matches(s.Top()) {
		s.exitTop()
	}
	if parent := s.Top(); parent != nil {
		parent.Presenter.Resume()
		parent.activate()
	}
}

// Routes returns the entered routes, including tabs suspended at each level.
func (s *Stack) Routes() []*Route {
	var routes []*Route
	for _, level := range s.levels {
		routes = append(routes, level.tabs...)
	}
	return routes
}
