package ui

import (
	tea "charm.land/bubbletea/v2"
	"pi-goui/internal/core/render"
	"testing"
)

func TestSidebarCloseIdleAndRunning(t *testing.T) {
	for _, running := range []bool{false, true} {
		for _, background := range []bool{false, true} {
			m := testModel(t, "")
			m.width, m.height = 120, 36
			first := m.current()
			second := m.addTab("")
			m.activate(0)
			target := first
			index := 0
			if background {
				target, index = second, 1
			}
			target.state.Busy = running
			target.setValue("unsent draft")
			x := m.width - 3
			y := m.sidebarLayout().SessionsStart + index*render.SidebarSessionRows
			m.sidebarHistory.pointerKnown = true
			m.sidebarHistory.pointerX, m.sidebarHistory.pointerY = x, y
			if m.sidebarSessionHoverIndex(m.sidebarLayout()) != index {
				t.Fatal("card not hovered")
			}
			m.mouse(tea.Mouse{Button: tea.MouseLeft, X: x, Y: y})
			if len(m.tabs) != 1 || m.byID(target.id) != nil || len(target.dialogs) != 0 {
				t.Fatalf("sidebar close should be immediate: running=%t background=%t", running, background)
			}
		}
	}
}

func TestSidebarCloseBackgroundPendingDialog(t *testing.T) {
	m := testModel(t, "")
	m.width, m.height = 120, 36
	active := m.current()
	active.setValue("keep draft")
	target := m.addTab("")
	target.state.Busy = true
	pending := m.newDialog("input", "Task question", "")
	target.dialogs = append(target.dialogs, pending)
	m.activate(0)
	m.mouse(tea.Mouse{Button: tea.MouseLeft, X: m.width - 3, Y: m.sidebarLayout().SessionsStart + render.SidebarSessionRows})
	if m.current() != active || len(m.tabs) != 1 || len(active.dialogs) != 0 {
		t.Fatal("closing a background task exposed its dialog or changed the active tab")
	}
	assertValue(t, active, "keep draft")
}

func TestSidebarCloseGeometryAndSelection(t *testing.T) {
	m := testModel(t, "")
	m.width, m.height = 120, 36
	for i := 0; i < 5; i++ {
		m.addTab("")
	}
	m.sidebarOffset = 2
	x, y := m.width-3, m.sidebarLayout().SessionsStart
	m.sidebarHistory.pointerKnown = true
	m.sidebarHistory.pointerX, m.sidebarHistory.pointerY = x, y+1
	if m.sidebarSessionHoverIndex(m.sidebarLayout()) != 2 {
		t.Fatal("hover ignored offset")
	}
	// Lower row at the same x selects, never closes.
	target := m.tabs[2]
	m.mouse(tea.Mouse{Button: tea.MouseLeft, X: x, Y: y + 1})
	if len(m.tabs) != 6 || m.current() != target {
		t.Fatal("name row closed instead of selecting")
	}
	m.sidebarHistory.pointerX = m.width - 2
	if m.sidebarSessionHoverIndex(m.sidebarLayout()) != -1 {
		t.Fatal("outer padding hovered")
	}
	target.dialogs = append(target.dialogs, m.newDialog("confirm", "modal", ""))
	m.sidebarHistory.pointerX = x
	if m.sidebarSessionHoverIndex(m.sidebarLayout()) != -1 {
		t.Fatal("modal exposed close affordance")
	}
	m.mouse(tea.Mouse{Button: tea.MouseLeft, X: x, Y: y})
	if len(m.tabs) != 6 {
		t.Fatal("modal allowed sidebar close")
	}
}
