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
		"app.exit":                   "插入模式输入为空或会话只读时直接关闭；关闭最后一个会话即退出",
		"app.interrupt":              "输入框普通模式下连续按两次 Esc 中止任务；退出模式或取消操作不计入。自定义非 Esc 键只需按一次",
		"app.sidebar.files":          "普通模式切换会话侧栏与文件树（/files）",
		"app.session.delete":         "确认后删除选中会话",
		"app.session.new":            "新建会话",
		"app.session.previous":       "上一个会话",
		"app.session.next":           "下一个会话",
		"tui.input.copy":             "复制选中的对话内容",
		"tui.input.submit":           "发送；有补全时优先接受补全",
		"tui.editor.cursorLineEnd":   "插入模式 Ctrl+e 或 End 到行尾",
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
		"Vi 编辑 · 新会话插入模式，恢复历史普通模式",
		"  Esc 取消当前操作或回到普通模式   i/a 前后插入   I/A 行首尾   o/O 下上开行",
		"  插入：Enter 换行   Ctrl+h/j/k/l 左下上右   Ctrl+a/e 行首尾   Ctrl+v 粘贴图片",
		"  普通：W 发送后保持普通模式   Q/B 关闭会话（有草稿、附件或任务时确认）",
		"  空格为 Leader，组合键不超时；空格 W 循环窗口   Ctrl+h/j/k/l 切换窗口",
		"  方向键调整可用窗口尺寸   Ctrl+d/u 半屏   Ctrl+f/b 整屏   J/K 下/上半屏",
		"  h/j/k/l 移动   0 绝对行首   H/L 首个非空字符/行尾   gg/G 首尾   数字 G 跳行",
		"  w/b/e/ge/gE 词首尾   ( ) 句子   { } 段落   % 配对   f/F/t/T 查字符   ;/, 重复",
		"  / ? 搜当前窗口   Enter 确认   n/N 跳转   * # 搜光标下的词   G 恢复跟随",
		"  d/c/y/</>/gu/gU/g~ + 动作或对象   dd/cc/yy 整行   2d3w、ciw、caw、di(、yip",
		"  v/V/Ctrl+v 字符/整行/矩形选区   o 交换两端   gv 恢复   块选 I/A/c 后 Esc 同步",
		"  y 内部复制，Y 同时写剪贴板；yy/YY 整行   yiw/Yiw 复制词   ggVGY 复制全文",
		"  对话、详情和预览只读；选区 y/Y 复制，Ctrl+j 回输入框，p/P 粘贴",
		"  \"+p 系统粘贴   插入模式 Ctrl+r 后跟寄存器名   x/X 删除   r/R 替换",
		"  ysiw) 添加包围   rs) 或 ds) 删除   cs)] 替换   可视 S 添加包围",
		"  空格 cc 切换注释   空格两次 替换 <++>   gJ 合并行   Ctrl+a/x 增减数字或布尔值",
		"  u 撤销   Ctrl+r 重做   . 重复修改",
		"",
		"文件树 · /files",
		"  j/k 移动   gg/G 首尾   J/K 半页   h/l 收起或展开   Enter 预览   a 引用",
		"  / ? 搜索   n/N 跳转   y 复制相对路径   Y 绝对路径到剪贴板   r 刷新",
		"  Esc / Ctrl+j 回输入框   i 回输入框编辑   q 返回会话侧栏",
		"",
		"同一个按键在不同区域的作用不同。",
		"弹窗和补全列表优先处理各自的按键。",
		"主输入框内，显式设置的快捷键优先于默认编辑键。",
		"选中对话文字时优先复制，不清空草稿。",
	}
	if !m.cfg.Keys.Overridden("app.sidebar.files") {
		lines = append(lines, "  普通模式空格 e 切换文件树")
	}
	if m.cfg.Keys.Match("app.model.select", "space m") {
		lines = append(lines, "  普通模式空格 m 选择模型")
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
