package ui

import "strings"

// Key reuse is intentional across contexts. Keep selector/search bindings out
// of the main-input group and state precedence instead of claiming exclusivity.
func (m *Model) hotkeysText() string {
	groups := []struct {
		title string
		lines []string
	}{
		{title: "主输入框和会话"},
		{title: "对话导航"},
		{title: "对话搜索（搜索中）"},
		{title: "会话列表 (/resume)"},
		{title: "菜单和补全"},
		{title: "文本编辑（输入框和对话框）"},
	}
	notes := map[string]string{
		"app.clear":                  "清空草稿；空输入时按两次退出",
		"app.exit":                   "仅当输入为空时关闭会话；关闭最后一个会话即退出",
		"app.interrupt":              "优先停止当前任务，空闲时切换到普通模式",
		"app.sidebar.files":          "切换会话侧栏与文件树（/files）",
		"app.session.delete":         "确认后删除选中会话",
		"app.session.new":            "新建会话",
		"app.session.previous":       "上一个会话",
		"app.session.next":           "下一个会话",
		"tui.input.copy":             "复制选中的对话内容",
		"tui.input.submit":           "发送；有补全时优先接受补全",
		"tui.editor.cursorLineEnd":   "默认 Ctrl+e 在主输入框中切换文件树，End 到行尾",
		"tui.editor.deleteToLineEnd": "默认 Ctrl+k 在主输入框中用于上移",
		"tui.input.newLine":          "插入模式下默认 Ctrl+j 用于下移",
		"tui.input.tab":              "补全命令或文件",
		"tui.editor.cursorUp":        "输入框首行时查看上一条历史",
		"tui.editor.cursorDown":      "浏览历史时查看下一条",
		"tui.select.confirm":         "确认选项；补全使用提交键",
		"tui.select.pageUp":          "仅菜单",
		"tui.select.pageDown":        "仅菜单",
	}
	if !m.cfg.Keys.Overridden("tui.input.submit") {
		notes["tui.input.submit"] = "主输入框换行，有补全时优先接受补全；普通模式 W 发送"
	}
	for _, action := range m.cfg.Keys.Actions() {
		keys := m.cfg.Keys.Keys(action)
		if len(keys) == 0 {
			continue
		}
		group := 0
		switch {
		case strings.HasPrefix(action, "tui.editor.") || action == "tui.input.newLine":
			group = 5
		case strings.HasPrefix(action, "tui.select."):
			group = 4
		case action == "app.session.toggleNamedFilter" || action == "app.session.togglePath" || action == "app.session.toggleSort" || action == "app.session.rename" || action == "app.session.delete":
			group = 3
		case action == "tui.altScreen.searchNext" || action == "tui.altScreen.searchPrevious" || action == "tui.altScreen.searchClose":
			group = 2
		case strings.HasPrefix(action, "tui.altScreen."):
			group = 1
		}
		line := "  " + strings.Join(keys, ", ") + "  " + action
		if note := notes[action]; note != "" {
			line += " — " + note
		}
		groups[group].lines = append(groups[group].lines, line)
	}
	lines := []string{
		"Vi 编辑 · 默认插入模式",
		"  Esc 普通模式   i/a 前后插入   I/A 行首尾   o/O 下上开行",
		"  插入：Ctrl+r 后按寄存器名粘贴，如 Ctrl+r 0 粘贴最近复制的文本",
		"  默认：插入模式 Enter 换行，Ctrl+h/j/k 左下上，Ctrl+a / End 行首尾",
		"  插入模式 Ctrl+l 选择模型（保留草稿）   Ctrl+v 粘贴图片",
		"  普通模式 Ctrl+h/j/k/l 切到左/下/上/右窗口；i 回到输入框编辑",
		"  对话/详情 h/j/k/l 移动，v/V 选择，y 复制选区或当前行，Ctrl+j 回输入框，p 粘贴",
		"  普通：W 发送后保持普通模式   Enter 到下一行行首   Q/B 关闭会话",
		"  J/K 对话翻半页   / 搜索   n/N 跳转   i 继续输入",
		"  h/j/k/l 移动   空格右移   H/L 行首/尾   gg/G 全文首/尾   % 配对",
		"  w/b/e 词首尾   f/F/t/T 查字符   ;/, 重复或反向查找",
		"  d/c/y + 动作或文本对象   dd/cc/yy 整行   例：2dw、ciw、di(",
		"  v/V 可视或按行选择   o 交换两端   y 复制选区至寄存器和系统剪贴板",
		"  Y 复制当前行至系统剪贴板   复制指定范围用 \"+y 加动作",
		"  ca 复制全部   p/P 粘贴   r/R 替换   x/X 删字符   ~ 切换大小写",
		"  普通模式 Ctrl+v 可视块   I/A/c 在首行编辑，Esc 同步到选中各行",
		"  ysiw) 给词加括号   ds) 去括号   cs)] 替换括号   可视 S 加包围",
		"  gU/gu/g~ + 动作 转换大小写    Ctrl+a/x 增减数字或切换布尔值",
		"  空格 cc 切换行注释（#）   >>/<< 缩进   gJ 合并行",
		"  u 撤销   Ctrl+r 重做   . 重复修改   空格两次 填写下一个 <++>",
		"",
		"文件树 · /files",
		"  j/k 或 ↑↓ 移动   h/l 收起或展开   Enter 预览   a 引用到草稿",
		"  r 刷新   Esc / Ctrl+j 回输入框   i 回输入框编辑   q 返回会话侧栏",
		"",
		"同一个按键在不同区域的作用不同。",
		"弹窗和补全列表优先处理各自的按键。",
		"主输入框内，显式设置的快捷键优先于默认编辑键。",
		"选中对话文字时优先复制，不清空草稿。",
	}
	for _, group := range groups {
		if len(group.lines) == 0 {
			continue
		}
		lines = append(lines, "", group.title)
		lines = append(lines, group.lines...)
	}
	return strings.Join(lines, "\n")
}
