# catdb UI 规范（已退役）

> **本文件已停用，不再维护。** catdb 的 native UI 不再有自己的设计 token，外观与交互一律取
> MyGo 的推荐值，`ui` 包与它的文档是唯一来源。
>
> - **主题**：不自定义 `ui.Theme`。外观用 `mygo.Theme.SetSource(light|dark|system)` 指定，
>   窗口本身不调 `SetTheme`/`SetThemes`，因此自动跟随桌面的强调色、对比度与文字大小
>   （`Theme.WithPreferences`）。
> - **颜色**：只用 `style.Palette` 的 token（`Background/Surface/SurfaceHover/SurfacePressed/
>   Border/Text/TextMuted/Accent/AccentHover/AccentPressed/AccentText/Danger/Warning/Success/
>   Selection/Focus/Scrollbar` 等）。`internal/nativeapp/theme.go` 里的 `color*` 只是这些
>   token 的语义别名，不再有自建色值。
> - **字号/间距**：视图用 `internal/nativeapp/theme.go` 的 `fs`（FontSize，按 `Theme.Rem`）、`gap`/`pad`（Gap/Padding，按 `Theme.Space`）、`tracking`（LetterSpacing）；不写裸字号/间距。
- **控件**：MyGo `ui` 包（按钮、输入、表格、标签页、分段控件、对话框、菜单），不手搓外观、
>   字阶与圆角；尺寸用主题的 `Radius/FontSize/Spacing` 与 `Theme.Space/Rem`。
> - **SQL 编辑器**：`editor.DefaultTheme(窗口主题)`，不自建语法配色。
> - **平台差异**：保持 MyGo 的表现，不为某个平台写另一套视觉。

旧版基于 macOS 设计规范的自建 token 见 git 历史（本文件 1.1 版）。
