package browser

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
)

// producesQuit runs cmd (and any batch it expands to) and reports whether it
// yields tea.QuitMsg. Commands that block longer than the wait are ignored.
func producesQuit(cmd tea.Cmd) bool {
	quit := false
	walkCmd(cmd, func(msg tea.Msg) {
		if _, ok := msg.(tea.QuitMsg); ok {
			quit = true
		}
	})
	return quit
}

// countTicks runs cmd and counts the tickMsg values it produces.
func countTicks(cmd tea.Cmd) int {
	n := 0
	walkCmd(cmd, func(msg tea.Msg) {
		if _, ok := msg.(tickMsg); ok {
			n++
		}
	})
	return n
}

func walkCmd(cmd tea.Cmd, visit func(tea.Msg)) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				walkCmd(c, visit)
			}
			return
		}
		visit(msg)
	case <-time.After(300 * time.Millisecond):
	}
}

func withFastTick(t *testing.T) {
	t.Helper()
	old := tickInterval
	tickInterval = time.Millisecond
	t.Cleanup(func() { tickInterval = old })
}

func typeRunes(m *Model, s string) tea.Cmd {
	var last tea.Cmd
	for _, r := range s {
		_, last = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		if producesQuit(last) {
			return last
		}
	}
	return last
}

func TestAddressBarAcceptsQAndFullURLs(t *testing.T) {
	m := New()
	m.Mode = ModeAddress
	m.Address.SetValue("")
	m.Address.Focus()

	typeRunes(&m, "https://quiet.example/q?Q=quit")
	assert.Equal(t, ModeAddress, m.Mode)
	assert.Equal(t, "https://quiet.example/q?Q=quit", m.Address.Value())
}

func TestAddressBarQAfterCtrlLFromViewAndError(t *testing.T) {
	for _, start := range []Mode{ModeView, ModeError, ModeLoading} {
		m := New()
		m.Mode = start
		m.Address.SetValue("")
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
		assert.Equal(t, ModeAddress, m.Mode, "ctrl+l from mode %v", start)
		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
		assert.False(t, producesQuit(cmd), "q after ctrl+l from mode %v", start)
		assert.Equal(t, "q", m.Address.Value())
	}
}

func TestCtrlCStillQuitsFromAddress(t *testing.T) {
	m := New()
	m.Mode = ModeAddress
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	assert.True(t, producesQuit(cmd))
}

func TestQStillQuitsOutsideAddress(t *testing.T) {
	for _, mode := range []Mode{ModeView, ModeError} {
		m := New()
		m.Mode = mode
		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
		assert.True(t, producesQuit(cmd), "q in mode %v", mode)
	}
}

func TestTabSwitchWhileEditingAddressKeepsQAsText(t *testing.T) {
	m := New()
	m.Tabs = append(m.Tabs, Tab{Mode: ModeAddress})
	m.ensureTabIDs()
	m.Mode = ModeAddress
	m.Address.SetValue("")
	m.Address.Focus()

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m.Mode = ModeAddress
	m.Address.Focus()
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	assert.False(t, producesQuit(cmd))
}

func TestTickChainDoesNotGrowWithNavigation(t *testing.T) {
	withFastTick(t)
	m := New()
	m.Mode = ModeView

	assert.Equal(t, 1, countTicks(m.Init()), "Init starts exactly one chain")

	_, cmd := m.Update(tickMsg{})
	assert.Equal(t, 1, countTicks(cmd), "a tick continues exactly one chain")

	for i := 0; i < 5; i++ {
		tab := m.GetActiveTab()
		m.Mode = ModeLoading
		tab.Mode = ModeLoading
		tab.RequestID++
		_, cmd = m.Update(PageLoadedMsg{TabID: tab.ID, RequestID: tab.RequestID, URL: "https://example.com", Lines: []string{"x"}})
		assert.Equal(t, 0, countTicks(cmd), "page load #%d must not start another chain", i)
	}

	m.Tabs = append(m.Tabs, Tab{Mode: ModeView})
	m.ensureTabIDs()
	for i := 0; i < 4; i++ {
		_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyTab})
		assert.Equal(t, 0, countTicks(cmd), "tab switch must not start a chain")
	}

	_, cmd = m.Update(tickMsg{})
	assert.Equal(t, 1, countTicks(cmd), "after navigation a tick still continues exactly one chain")
}

func TestTickChainContinuesWhileLoading(t *testing.T) {
	withFastTick(t)
	m := New()
	m.Mode = ModeLoading
	_, cmd := m.Update(tickMsg{})
	assert.Equal(t, 1, countTicks(cmd))
}
