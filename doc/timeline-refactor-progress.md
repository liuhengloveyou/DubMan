# 时间轴与播放重构进度

> 本文记录 `refactor/timeline-playback` 分支的实际实现状态。它与《重构方案》中的目标设计分开维护：**计划中的能力不代表已经实现**。

## 本轮目标

把台词业务数据、媒体素材、时间轴片段、预览播放和最终导出逐步收敛到同一套时间轴模型。界面目标是：

- 右侧面板只负责台词内容、说话人和台词业务操作。
- 底部时间轴显示原始台词参考轨及多个独立配音版本轨道。
- 每个配音片段的真实起点、素材入点/出点和时长由 Clip 表达。
- 所有轨道共用时间标尺和播放头；通过 LineID 将台词与片段关联。
- 原始台词识别时间与配音片段的实际摆放时间相互独立。

## 当前代码事实

### 已存在的基础模块

| 模块 | 当前职责 | 当前限制 |
|---|---|---|
| `internal/model/timeline.go` | Timeline、Track、Clip，时间使用纳秒；Clip 已增加 LineID | 尚无播放速率和适配模式 |
| `internal/model/asset.go` | 媒体素材及音频格式信息 | Asset 引用生命周期仍需完善 |
| `internal/timeline/compiler.go` | 将启用的音频轨与 Clip 编译为 Mixer 配置 | 目前只支持基础音频裁剪、定位和音量/淡化参数 |
| `internal/mixer` | 通过 FFmpeg filter graph 混音 | 时间参数仍按毫秒格式化；尚未实现保音高变速 |
| `internal/playback` | 播放生命周期控制接口及音频后端 | 当前后端只有音频播放器，视频仍由 UI VideoPlayer 单独控制 |
| `internal/render` | 时间轴混音与视频封装 | 导出后时长校验尚未接入 ffprobe |
| `internal/store/migrate_timeline.go` | 旧项目迁移到 Assets 与 Timeline | 旧 AudioTracks 和旧播放工作流仍在使用 |

### 本分支已提交的修复

1. `mixer.Input` 增加 `SourceInNS`，明确区分素材内部入点与时间轴起点。
2. `internal/timeline/compiler.go` 将 Clip 的 `SourceInNS` 传给混音输入。
3. `internal/mixer/filter.go` 使用素材入点构造 `atrim`，不再固定从文件头取音频。
4. 编译器和混音滤镜测试增加了素材入点的断言。
5. Timeline Compiler 增加片段范围校验：拒绝负起点、空/反向素材范围、超出已知素材时长以及超出项目时间轴的片段，并补充对应测试。
6. `Clip.LineID` 已加入模型；逐句配音同步与旧项目迁移都会写入台词 ID，并增加迁移关联测试。
7. README 更新了开发说明、数据目录说明和重构文档入口。
8. 原 Rust 麦克风录音插件已替换为 miniaudio（malgo/cgo）：Go 负责录音生命周期、峰值电平和 WAV 写入；录音回调只复制 PCM 到有界队列，后台 goroutine 写文件；新增 WAV Header 与峰值计算单元测试。已删除 Rust crate、Cargo 配置及 MyGo 生成的 Rust 原生模块。

### 台词编辑器与时间轴 UI（本轮新增）

- 右侧台词行已移除原始开始/结束时间输入，只保留台词文字、说话人和业务操作；显示的时长改为生成配音的真实 `TakeDuration`。
- 底部增加独立的「原始台词」参考轨，仍按 `Line.Start/End` 定位。
- 底部配音轨道直接读取 `Timeline.Track.Clips`，按 `Clip.StartNS` 和 `Clip.DurationNS()` 绘制，不再把 `Line.Start/End` 当作配音片段位置。
- 每次批量生成完成后，为该配音版本复制逐句音频快照，创建独立的 Timeline Track 和逐句 Clip；历史版本不会随着后续重新生成而引用到新文件。删除版本时同步移除版本轨道，并只删除不再被其他 Clip 引用的快照素材。
- 配音片段已加入拖动定位、左右边缘裁剪和精确开始/结束时间输入；这些操作只修改 Clip，不修改 Line 的原始识别时间。
- 拖动/裁剪后，使用 Timeline Compiler 重建该版本的试听 WAV；精确时间输入提供显式「更新试听」操作。所选版本的试听文件与该版本导出使用同一份重建结果。
- `syncTakesToTimeline` 在重新生成时保留用户手动调整的 Clip 起点、素材入点、音量、淡入淡出和启用状态；新增对应单元测试。
- **尚未完成**：旧项目迁移来的历史 `AudioTracks` 目前仍以整轨素材表示；新生成版本才会建立逐句快照 Clip。时间轴缩放/水平滚动尚未实现；拖动/裁剪/精确输入尚未在真实窗口验证。视频画面仍由 MyGo VideoPlayer 控制，配音音频由 Playback Controller 跟随，统一媒体时钟、PTS 与长期漂移校正仍需完成。不要将本阶段视为完整重构结束。

### 麦克风录音依赖替换（本轮新增）

- `internal/voicerec` 不再是 MyGo Rust 原生模块，改为普通 Go 包，通过 `github.com/gen2brain/malgo v0.11.24` 使用 miniaudio。
- 录音格式请求为 48 kHz、单声道、16-bit PCM；实际设备采样率/声道数从已初始化设备读取，并写入 WAV Header。
- 音频回调不做磁盘 I/O；PCM 数据进入有界队列，由后台 goroutine 写 WAV。队列溢出会在 Stop 时返回错误，避免静默生成缺帧样本。
- 已增加 WAV Header、采样率/数据长度和峰值电平测试；尚未在真实麦克风设备上验证权限、采样格式、设备切换和停止收尾。
- miniaudio 的 malgo 绑定使用 cgo，因此构建需要 C 编译器；Windows 交叉构建还需要目标平台 C 工具链。Rust/Cargo 依赖已从录音模块移除。

## 已确认的问题与处理顺序

### P0：先修复数据与时间语义

- `LineID` 已在模型、逐句配音同步和旧项目迁移中接入；后续仍需覆盖删除、重新识别、拆分/合并台词时的关联维护。
- 明确 Clip 时间区间采用左闭右开语义。
- 明确素材入点/出点、时间轴起点/终点、播放速率之间的关系。
- 统一纳秒、音频采样点和视频 PTS 的转换规则，处理舍入和溢出边界。
- 处理音量默认值与显式静音的区别，不能让 Normalize 抹掉用户设置的静音状态。

### P1：让时间轴编译结果正确

- Mixer 必须尊重 SourceIn/SourceOut，并校验素材实际时长。
- 混音定位精度应按输出采样率确定，不能把毫秒四舍五入误差当作纳秒级时间轴精度。
- 基础范围校验已在 Timeline Compiler 中实现；仍需补充采样边界、溢出保护和渲染层一致性验证。
- 同轨和跨轨重叠均应执行真正混音，不得隐式丢弃片段。
- 短片段保留完整音频；长片段不得静默截断。

### P2：统一预览与播放

- 先验证 MyGo VideoPlayer 的静音、位置读取、Seek、暂停/恢复和播放结束行为。
- 若能力不足，替换底层视频后端；不要在 UI 层堆补偿逻辑。
- 统一 Playback Session 的生命周期、取消、Seek 和状态通知。
- 明确媒体时钟：音频设备时钟可作为运行时推进参考，视频按 PTS 跟随；不能把 UI 轮询位置当成时钟本身。
- 播放回调不执行磁盘 I/O、FFmpeg 子进程或阻塞解码。

### P3：时间轴编辑器

- 右侧台词只展示一次，不为每个配音版本复制台词编辑列表。
- 底部每个配音版本对应独立音轨，片段按 Clip 的实际时间绘制。
- 实现 Clip 选中、拖动、边缘裁剪和精确时间输入。
- 点击台词与点击 Clip 双向定位；编辑 Clip 不得改变原始识别时间。
- 所有轨道共享统一坐标变换、缩放、滚动和播放头。

### P4：导出与迁移收尾

- 预览与导出复用同一 Timeline Compiler/执行计划。
- 缓存键纳入 Clip 参数、素材版本、混音器版本及输出格式。
- 使用 ffprobe 校验最终文件的音视频流、起始时间戳和实际时长。
- 旧 AudioTracks 只作为迁移输入；完成新工作流切换后再删除兼容路径。

## 验证状态

截至本次文档更新：

- 已通过 GitHub 内容接口提交源码和文档修改。录音模块改用 miniaudio 的代码已提交，但尚未在本地编译验证。
- 当前执行环境没有在仓库工作树中运行 Go 编译与测试的结果；**不能据此宣称测试已通过**。
- 已新增 `.github/workflows/go-test.yml`，在 push、PR 或手动触发时以 `CGO_ENABLED=1` 执行 `go test ./...` 与 `go vet ./...`。截至本次检查，GitHub 尚未返回该分支的 workflow run，因此仍没有 CI 通过结果。
- 涉及真实音频设备、视频 PTS、Seek 漂移和听感的测试，仍需在 macOS arm64 与 Windows x64 环境完成。

## 相关文档

- [总体重构方案](重构方案.md)
- [实施计划](implementation-plan.md)
- [项目 README](../README.md)
