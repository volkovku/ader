package tui

func terminalForTest(p *AppPresenter) *terminalView {
	return &terminalView{AppPresenter: p}
}
