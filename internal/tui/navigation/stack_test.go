package navigation_test

import (
	"reflect"
	"testing"

	"ader/internal/tui/navigation"
)

type screen struct {
	name   string
	events *[]string
}

func (s screen) record(event string) { *s.events = append(*s.events, s.name+" "+event) }
func (s screen) Enter()              { s.record("enter") }
func (s screen) Suspend()            { s.record("suspend") }
func (s screen) Resume()             { s.record("resume") }
func (s screen) Exit()               { s.record("exit") }
func (s screen) Activate()           { s.record("activate") }
func (s screen) Deactivate()         { s.record("deactivate") }

func TestStackRestoresParentAndShutsDownWithoutResumingIt(t *testing.T) {
	var events []string
	reader := screen{"reader", &events}
	child := screen{"child", &events}
	rootRoute := &navigation.Route{Presenter: reader, View: reader}
	childRoute := &navigation.Route{Presenter: child, View: child}
	var stack navigation.Stack
	if stack.Pop() || stack.Top() != nil {
		t.Fatal("empty stack reported a route")
	}
	stack.Push(rootRoute)
	stack.Push(childRoute)
	if stack.Top() != childRoute || !stack.Pop() || stack.Top() != rootRoute {
		t.Error("popping child did not restore reader")
	}
	stack.Push(childRoute)
	stack.Close()
	stack.Close()
	if stack.Top() != nil || stack.Pop() {
		t.Error("closing left an active route")
	}
	want := []string{
		"reader enter", "reader activate", "reader deactivate", "reader suspend", "child enter", "child activate",
		"child deactivate", "child exit", "reader resume", "reader activate",
		"reader deactivate", "reader suspend", "child enter", "child activate", "child deactivate", "child exit", "reader exit",
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("lifecycle = %v, want %v", events, want)
	}
}

func TestSwitchRetainsSiblingAndExitsBothTabs(t *testing.T) {
	var events []string
	route := func(name string) *navigation.Route {
		view := screen{name, &events}
		return &navigation.Route{Presenter: view, View: view}
	}
	parent, recents, files := route("reader"), route("recents"), route("files")
	var stack navigation.Stack
	stack.Push(parent)
	stack.Push(recents)
	stack.Switch(files)
	if stack.Top() != files {
		t.Fatal("File System did not become the active tab")
	}
	stack.Switch(recents)
	if stack.Top() != recents {
		t.Fatal("Recents was not restored")
	}
	if !stack.Pop() || stack.Top() != parent {
		t.Fatal("leaving the book dialog did not restore the reader")
	}
	want := []string{
		"reader enter", "reader activate", "reader deactivate", "reader suspend", "recents enter", "recents activate",
		"recents deactivate", "recents suspend", "files enter", "files activate",
		"files deactivate", "files suspend", "recents resume", "recents activate",
		"recents deactivate", "recents exit", "files exit", "reader resume", "reader activate",
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("lifecycle = %v, want %v", events, want)
	}
}

func TestSiblingRetainsEnteredTabsInTheStack(t *testing.T) {
	var stack navigation.Stack
	var events []string
	create := func(name string) *navigation.Route {
		presenter := screen{name, &events}
		return &navigation.Route{Name: name, Presenter: presenter, View: presenter}
	}
	stack.Push(create("reader"))
	recents := create("recents")
	stack.Push(recents)
	stack.Switch(create("files"))
	if active := stack.Top(); active.Name != "files" || stack.Sibling("recents") != recents || len(stack.Routes()) != 3 {
		t.Fatalf("switch left active %+v and entered routes %+v", active, stack.Routes())
	}
	stack.Switch(stack.Sibling("recents"))
	if stack.Top() != recents {
		t.Fatal("returned to a new Recents presenter")
	}
	stack.PopWhile(func(route *navigation.Route) bool { return route.Name != "reader" })
	if active := stack.Top(); active.Name != "reader" || len(stack.Routes()) != 1 {
		t.Fatalf("leaving the dialog retained routes %+v", stack.Routes())
	}
}
