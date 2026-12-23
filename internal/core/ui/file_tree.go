package ui

import (
	"context"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"pi-goui/internal/core/input"
	"pi-goui/internal/core/render"
)

// Each tab owns its expansion and scroll state. A scan gets an immutable copy
// of the requested folders; navigation while it runs stays on the UI thread.
type fileTree struct {
	visible, dirty   bool
	cwd, notice      string
	expanded         map[string]bool
	rows             []render.FileTreeRow
	selected, offset int
	pending          *treeScan
	query            string
	backward         bool
}

type treeScan struct {
	id     int
	cwd    string
	rows   []render.FileTreeRow
	notice string
	err    error
}

func (m *Model) toggleFileTree(t *tab) tea.Cmd {
	m.finishPanelResize()
	tree := &t.tree
	width := m.mainWidth()
	tree.visible = !tree.visible
	if tree.visible && m.sidebarWidth() == 0 {
		tree.visible = false
		t.notify("文件树需要至少 64×12 的窗口，请放大窗口或关闭工具详情")
		return nil
	}
	if tree.visible {
		m.setPane(t, sidePane)
	} else if t.pane == sidePane {
		m.setPane(t, t.mainPane)
	}
	tree.dirty = tree.visible
	m.sidebarHistory.tooltip = nil
	m.extensionControls.Hover = false
	t.footerHover.active = ""
	t.selection = transcriptSelection{}
	if m.mainWidth() != width {
		t.invalidateDocument()
	}
	m.resizeEditor(t)
	return m.syncFileTree()
}

func (m *Model) syncFileTree() tea.Cmd {
	t := m.current()
	if t == nil || !t.tree.visible {
		return nil
	}
	tree := &t.tree
	if m.sidebarWidth() == 0 {
		return nil
	}
	if cwd := m.tabDirectory(t); tree.expanded == nil || tree.cwd != cwd {
		*tree = fileTree{visible: true, cwd: cwd, dirty: true, expanded: make(map[string]bool)}
	}
	tree.reveal(m.height)
	if !tree.dirty || tree.pending != nil {
		return nil
	}
	job := &treeScan{id: t.id, cwd: tree.cwd}
	tree.pending, tree.dirty = job, false
	expanded, reader := maps.Clone(tree.expanded), &m.fileReader
	return func() tea.Msg {
		reader.mu.Lock()
		defer reader.mu.Unlock()
		if !reader.closed.Load() {
			ctx, cancel := context.WithTimeout(context.Background(), gitQueryTimeout)
			defer cancel()
			job.rows, job.notice, job.err = scanTree(ctx, job.cwd, expanded)
		}
		return job
	}
}

func (m *Model) receiveTree(job *treeScan) {
	t := m.byID(job.id)
	if t == nil || t.tree.pending != job {
		return
	}
	tree := &t.tree
	tree.pending = nil
	if tree.dirty || job.cwd != m.tabDirectory(t) {
		return
	}
	if job.err != nil {
		tree.notice = "无法读取目录"
		return
	}
	if tree.selected < len(tree.rows) {
		// Keep the selected path, not its former index after a refresh.
		name := tree.rows[tree.selected].Path
		if i := slices.IndexFunc(job.rows, func(r render.FileTreeRow) bool { return r.Path == name }); i >= 0 {
			tree.selected = i
		}
	}
	tree.rows, tree.notice = job.rows, job.notice
	tree.reveal(m.height)
}

func (tree *fileTree) reveal(height int) {
	n := render.FileTreeCapacity(height)
	tree.selected = min(max(0, tree.selected), max(0, len(tree.rows)-1))
	tree.offset = min(tree.offset, tree.selected, max(0, len(tree.rows)-n))
	tree.offset = max(tree.offset, tree.selected-n+1, 0)
}

func (tree *fileTree) scroll(height, delta int) {
	n := render.FileTreeCapacity(height)
	tree.offset = min(max(0, tree.offset+delta), max(0, len(tree.rows)-n))
	tree.selected = min(max(tree.selected, tree.offset), tree.offset+n-1)
}

func (tree *fileTree) rowAt(y, height int) int {
	i := y - render.FileTreeStart
	if i < 0 || i >= render.FileTreeCapacity(height) || tree.offset+i >= len(tree.rows) {
		return -1
	}
	return tree.offset + i
}

func (m *Model) fileTreeView(t *tab, width int) string {
	tree := &t.tree
	v := render.FileTreeView{
		Directory: tree.cwd, Rows: tree.rows, Notice: tree.notice,
		Offset: tree.offset, Selected: tree.selected, Hovered: -1, Focused: t.pane == sidePane,
	}
	if tree.pending != nil && len(tree.rows) == 0 {
		v.Notice = "正在读取目录…"
	}
	if h := m.sidebarHistory; h.pointerKnown && m.sideContainsX(h.pointerX, 2) && len(t.dialogs) == 0 {
		v.Hovered = tree.rowAt(h.pointerY, m.height)
	}
	return render.FileSidebar(v, m.cfg.Theme, width, m.height)
}

func (m *Model) sidebarSwitchAt(t *tab, x, y int) bool {
	if y != 1 || !m.sideContainsX(x, 2) || len(t.dialogs) != 0 || m.searching != "" {
		return false
	}
	_, start := render.SidebarSwitch(t.tree.visible, m.sidebarWidth()-4)
	return x >= m.sideX()+2+start
}

func (m *Model) treeKey(t *tab, key string) tea.Cmd {
	tree := &t.tree
	match := func(action string) bool { return m.cfg.Keys.Match(action, key) }
	switch {
	case key == "q":
		cmd := m.toggleFileTree(t)
		if m.sidebarWidth() > 0 {
			m.setPane(t, sidePane)
		}
		return cmd
	case key == "r":
		tree.dirty = true
	case key == "j" || match("tui.select.down"):
		tree.selected++
	case key == "k" || match("tui.select.up"):
		tree.selected--
	case match("tui.select.pageUp"):
		tree.selected -= render.FileTreeCapacity(m.height)
	case match("tui.select.pageDown"):
		tree.selected += render.FileTreeCapacity(m.height)
	case key == "shift+j" || key == "ctrl+d":
		tree.selected += max(1, render.FileTreeCapacity(m.height)/2)
	case key == "shift+k" || key == "ctrl+u":
		tree.selected -= max(1, render.FileTreeCapacity(m.height)/2)
	case key == "/" || key == "?" || key == "shift+/":
		m.searching, m.search = "/", ""
		if key != "/" {
			m.searching = "?"
		}
	case key == "n" || key == "shift+n":
		tree.find(key == "shift+n")
	case key == "home":
		tree.selected = 0
	case key == "shift+g" || key == "end":
		tree.selected = len(tree.rows) - 1
	case tree.selected < len(tree.rows):
		row := tree.rows[tree.selected]
		switch {
		case key == "y":
			return t.editor.YankPane(row.Path, false)
		case key == "shift+y":
			return t.editor.YankPane(filepath.Join(tree.cwd, filepath.FromSlash(row.Path)), true)
		case key == "a":
			return m.referenceTreeFile(t, row.Path, row.Dir)
		case match("tui.select.confirm"):
			return m.openTreeRow(t, row)
		case key == "l" || key == "right":
			if !row.Expanded {
				return m.openTreeRow(t, row)
			}
			if tree.selected+1 < len(tree.rows) && path.Dir(tree.rows[tree.selected+1].Path) == row.Path {
				tree.selected++
			}
		case key == "h" || key == "left":
			if row.Expanded {
				return m.openTreeRow(t, row)
			}
			parent := path.Dir(row.Path)
			for i := tree.selected - 1; i >= 0; i-- {
				if tree.rows[i].Path == parent {
					tree.selected = i
					break
				}
			}
		}
	}
	tree.reveal(m.height)
	return nil
}

func (tree *fileTree) find(reverse bool) {
	if tree.query == "" {
		return
	}
	step := 1
	if tree.backward != reverse {
		step = -1
	}
	n := len(tree.rows)
	query := strings.ToLower(tree.query)
	for k := 1; k <= n; k++ {
		i := (tree.selected + k*step + n) % n
		if strings.Contains(strings.ToLower(tree.rows[i].Path), query) {
			tree.selected = i
			return
		}
	}
}

func (m *Model) openTreeRow(t *tab, row render.FileTreeRow) tea.Cmd {
	tree := &t.tree
	if row.Dir {
		if tree.expanded[row.Path] {
			delete(tree.expanded, row.Path)
		} else {
			tree.expanded[row.Path] = true
		}
		tree.dirty = true
		return m.syncFileTree()
	}
	d := m.newDialog("help", "预览 · "+row.Path, "")
	d.preview = &treePreview{cwd: tree.cwd, path: row.Path, text: "正在读取…"}
	t.dialogs = append(t.dialogs, d)
	id, cwd := t.id, tree.cwd
	return func() tea.Msg {
		return treePreviewMsg{id: id, dialog: d, text: readTreePreview(cwd, row.Path)}
	}
}

// Insert through the same quoting and undo path as @ completion. Never
// dispatch a prompt or replace the existing draft/visual selection.
func (m *Model) referenceTreeFile(t *tab, name string, dir bool) tea.Cmd {
	if t.readOnly() || t.mutation != nil {
		t.notify("当前会话不可编辑，无法插入引用")
		return nil
	}
	if blocked, cmd := m.gateSession(t); blocked {
		return cmd
	}
	if t.editor.Vi.Mode != input.Insert {
		t.editor.Vi.CancelPending()
		t.editor.ViKey("esc")
		t.editor.ViKey("a")
	}
	m.setPane(t, draftPane)
	pos := t.editor.CursorOffset()
	c := command{Name: name, Description: "file"}
	if dir {
		c.Name += "/"
		c.Description = "directory"
	}
	mention := fileMention{start: pos, end: pos}
	if current, ok := mentionAt(t.editor.Value(), pos); ok && (current.query == "" || current.query == "./") && current.end == pos {
		mention = current
	}
	t.editor.TrackViInsert()
	m.insertFile(t, mention, c)
	return m.focus(t)
}

// Reuse the scrollable, read-only help popup. A closed or superseded preview
// cannot be reopened by a late filesystem reply.
type treePreview struct {
	cwd, path, text string
	width           int
	lines           []string
	rows            render.DocumentRows
	cursor          readingCursor
	selection       transcriptSelection
}
type treePreviewMsg struct {
	id     int
	dialog *dialog
	text   string
}
