# pik

pik 是基于 `yaocccc-pi/pi-goui` 改造的 Pi 终端前端。界面使用 Go 和 Bubble Tea，模型、工具、认证、扩展和会话仍由 Pi 通过 RPC 管理。无需替换原来的 Pi 或修改 Neovim 配置。

## 启动

需要支持 RPC 的 `pi` 和 Go 1.26+。如果已有 `bin/pik`，可直接运行，无需 Go。

```sh
./run.sh                         # 构建 bin/pik，用当前目录作为工作区
./bin/pik --check                # 检查 Pi RPC，不发送提示词
./bin/pik --cwd /path/to/project # 在指定项目中启动
./bin/pik -c                     # 恢复本项目最近的会话
./bin/pik --session /path/to/session.jsonl
./bin/pik --no-session           # 临时会话，不保存会话、不统计历史
```

`--pi /path/to/pi` 或 `PI_BIN` 可指定 Pi 可执行文件。用 `--` 分隔后端参数，例如 `./bin/pik -- --offline`。`--offline` 是 Pi 的启动参数，不等于本地推理。

默认复用 `~/.pi/agent`（可由 `PI_CODING_AGENT_DIR` 指定）中的 Pi 配置、快捷键和会话。`/setting` 与 `pi-goui` 共用 `goui.json`，会沿用已选的主题、侧栏位置和启动偏好。当前配置为 `gruvbox`、左侧栏、新建空白会话；修改这些偏好也会影响原前端。已启用自动恢复时，用 `./bin/pik --continue=false` 直接进入空白会话。

## 首页

空白会话展示参考 [Mogu](https://github.com/yaocccc/mogu) 的中文仪表盘。宽屏双栏，窄屏单栏。用滚轮、PageUp / PageDown，或在普通模式用 `J` / `K` 翻页。鼠标悬停在活动格上可查看日期和轮次。

- 活动图按本地日期展示最近最多 16 周。每条用户消息计一轮，模型占比按助手回复数计算。模型、Token、项目和每日轮次统计覆盖含今天在内的 7 天。
- 统计来自 Pi 会话目录下的 JSONL，跨项目汇总；Git 信息对应当前工作区。扫描在后台运行，空白页每分钟检查一次，复用未变更文件的统计。仪表盘不会作为消息写入对话或发送给模型。
- `/new` 新建会话，`/resume` 恢复历史，`/model` 选择模型，`/hotkeys` 查看按键。输入 `/` 或 `@` 可补全命令或文件。

## 主输入框的 Vi 模式

默认与本机 `pi-goui` 一致：启动时为 `-- INSERT --`，**Enter 换行，Esc → W 发送**（大写 W）。发送后保持 `-- NORMAL --`，按 `i` 继续输入。普通模式下 Enter 移到下一行行首。补全列表和弹窗仍用 Enter 确认；任务运行中 Esc 优先中止任务。显式设置的 `keybindings.json` 提交键也可用于发送。

若系统提供 `fcitx5-remote`，进入普通模式时关闭输入法，返回插入或替换模式时开启。要禁用联动，用 `PIK_IM_SWITCH=0 ./bin/pik`。

| 场景       | 默认按键                                                                                                                |
|------------|-------------------------------------------------------------------------------------------------------------------------|
| 切换       | `Esc` 普通模式或取消操作；`i a I A` 插入，`o` 向下开行，`O` 向上开行，`R` 连续替换                                      |
| 插入       | `Ctrl+h/j/k` 左下上，`Ctrl+a/e` 行首尾；`Ctrl+l` 选模型并保留草稿；输入框边界的 ↑ / ↓ 浏览历史                          |
| 移动       | `h j k l`（上下按软换行移动），`0 H L $`，`gg G`，`w b e ge`，`%` 匹配成对符号                                          |
| 查找       | `f F t T` 后接字符，`; ,` 同向或反向重复；`/` 查找对话，`n N` 跳转                                                      |
| 修改       | `d c y` 加动作或文本对象，如 `2dw`、`ciw`、`di(`、`yi"`；`dd cc yy` 整行；`x X r s C D` 等                              |
| 可视       | `v` 字符、`V` 整行、`Ctrl+v` 矩形；`o` 交换选区两端；矩形中 `I A c` 在首行输入，`Esc` 同步到其余行                      |
| 粘贴       | `p P` 后贴或前贴；`"ayy` 存入寄存器 a，`"ap` 取出；插入模式 `Ctrl+r` 后接寄存器名；`Ctrl+v` 在插入模式粘贴图片          |
| 历史       | `u` 撤销，普通模式 `Ctrl+r` 重做，`.` 重复上次普通修改；草稿与寄存器按会话隔离                                          |
| 包围与变换 | `ysiw)` 添加、`cs)]` 替换、`ds)` 删除包围；`~ gu gU` 大小写，`>> <<` 缩进，`gJ` 合并行；`Ctrl+a/x` 增减数字或切换布尔词 |

**沿用个人 Neovim 映射的取舍**：普通模式单独按 `W` 发送，`Q` / `B` 关闭会话（有草稿时确认），`J` / `K` 对话下翻 / 上翻半页。`H` / `L` 到行首 / 行尾，`gg` / `G` 到全文开头 / 末尾。`ca` 全文复制，`Y` 复制当前行，范围复制用 `"+y` 加动作；可视模式 `y` 同时复制到寄存器和系统剪贴板（需终端支持 OSC 52）。要修改包含外侧空白的词，用 `vawc`。空格右移，连续两次空格定位并替换下一个 `<++>`；空格后按 `cc` 切换 `#` 行注释。

## 开发与验证

```sh
go build -trimpath -o bin/pik ./cmd/pik
go test ./...
go vet ./...
# Linux，Python 3 标准库；使用隔离的假后端和真实 PTY
python3 script/test-ui.py --binary bin/pik
python3 script/test-resume.py --binary bin/pik
python3 script/test-session-ownership.py --binary bin/pik
# 可选：只读真实 Pi RPC 检查，不发模型请求
python3 script/test-ui.py --binary bin/pik --real-only --real-pi "$(command -v pi)"
```

入口在 `cmd/pik`，编辑逻辑在 `internal/core/input/vi*.go`，应用按键分发在 `internal/core/ui/vim.go`。仪表盘由 `internal/core/session/activity.go` 汇总数据、`internal/core/ui/dashboard.go` 管理刷新、`internal/core/render/dashboard.go` 布局。保留上游 Go 模块名 `pi-goui` 和 MIT 许可，见 [LICENSE](LICENSE)。
