# DubMan 自有播放器内核：源码移植与模块边界

> 状态：实施架构基线。目标分支：`refactor/timeline-playback`。
> 上游：`arixbit/mygo-player`，源码移植后由 DubMan 自主维护，不引入该 Go module。
> 上游审查基线：`f57350609f79acbb87c24c970e8c4cba3fcdb196`（移植前必须再次确认目标文件未发生上游更新）。

## 1. 架构决策

播放器内核独立放在仓库根目录的 `player/`，作为一个边界清晰、可单独测试、对外提供稳定 API 的 Go package。它不依赖 DubMan 的 app、台词、角色、项目模型或时间轴业务。

首期不在 `player/` 内嵌套第二个 `go.mod`：DubMan 仍由根模块统一管理 Go/MyGo 版本，避免本地开发、CI、打包和依赖解析出现双模块复杂度。通过 package 边界、独立测试和禁止反向依赖，保证未来可以低成本拆成独立仓库/模块。

职责分为三层：

1. **`player/`：通用媒体播放器内核。** libmpv 动态库加载与 FFI、播放器实例生命周期、媒体解码、视频渲染、音频输出、音轨/字幕轨管理、播放状态/时钟、诊断统计。
2. **`internal/playback/`：DubMan 播放子系统。** 根 package 负责 Controller、会话 generation、播放状态和统一媒体时钟；它可以依赖 `player/`，反向依赖禁止。
3. **`internal/playback/timeline/` 与 `internal/playback/mixer/`：** 时间轴编译、派生链解析、编译缓存和 FFmpeg 离线多轨混音。它们不管理播放生命周期，也不依赖具体播放器实现。

播放器只认识“媒体文件”和“媒体轨道”，不认识“配音版本”“角色”“台词句子”等业务概念。DubMan 当前可以把每条已编译配音轨作为外部音频文件交给 Player；未来若要直接播放时间轴片段，再设计通用 playlist/segment API，不能把 DubMan 的 SpeechClip 类型塞进内核。

## 2. 目标目录结构

采用“通用播放器内核独立 + DubMan 播放子系统聚合”的方式，不为目录整齐而拆散上游紧密耦合的渲染实现。时间轴编译与离线混音目前只服务于播放预览、配音版本重建和导出，因此归入 `internal/playback/`，不再作为 `internal/` 下的平级顶层模块：

```
player/
  doc.go
  library.go                 # libmpv 动态库加载与 manifest
  options.go                 # Options、OpenOptions、Snapshot、Track、State
  player.go                  # Player、生命周期、事件循环、播放控制
  power.go                   # 可选的系统防休眠策略
  stats.go                   # 编解码、A/V sync、丢帧、缓存诊断
  track.go                   # 音轨/字幕轨/章节查询与切换
  screenshot.go              # 截图
  view.go                    # MyGo scene-graph View/ImageSource
  external_audio.go          # DubMan 扩展：外部音频添加/移除
  renderer_*.go              # 平台渲染实现（与 Player 私有状态同包）
  pixel_*.go                 # SIMD/像素格式转换实现
  internal/
    mpv/                     # libmpv C API 类型、常量、Client、FFI
  scripts/                   # libmpv 跨平台构建与 manifest 工具
  examples/player/            # 上游示例 UI（旧 MyGo DSL，暂作迁移参考）
  *_test.go                  # 上游播放器、渲染、性能和回归测试
  LICENSE
  THIRD_PARTY_LICENSES.md
  README.md
  README_ZH.md

internal/
  playback/                  # DubMan 播放子系统边界
    controller.go            # 播放会话与 Player 编排
    player_backend.go        # 单实例 libmpv 后端
    mixer/                   # FFmpeg 离线多轨混音
    timeline/                # 时间轴编译、派生链解析与缓存
app/                         # 编辑器 UI 与业务交互
  player_session.go          # 原视频与外部音轨的统一会话
  audio_tracks.go             # 配音版本与音轨选择业务
```

**为什么 renderer 文件暂时留在 `player` 根 package：** 上游渲染器与 Player 的私有状态、回调、锁和生命周期紧密耦合。强行拆成 `internal/render` 会迫使大量内部接口导出或引入循环依赖，反而降低可控性。等移植完成、边界稳定后，再评估是否值得拆包。

示例播放器 UI 依赖上游 MyGo v0.11.1 的旧 DSL，与 DubMan 的 beta.12 不兼容；源码保留并加上 `mygo_player_legacy_demo` 构建标签，避免影响正式包和 CI。播放器内核本身按 beta.12 适配，示例 UI 后续单独迁移。

### 子包依赖约束

- `internal/playback/timeline` 可以依赖 `internal/playback/mixer`、`internal/model` 和 `internal/audioformat`。
- `internal/playback/mixer` 只依赖音频格式与平台基础设施，不依赖 `app` 或 Player。
- `internal/playback` 根 package 负责播放控制；不得反向依赖 `timeline`/`mixer` 的具体实现来驱动媒体时钟。
- `app` 是该子系统的调用方，不拥有播放器、编译器或混音器的生命周期实现。

## 3. Player 公共 API 设计原则

- `New(Options) (*Player, error)` 创建独立实例；每个实例拥有自己的 mpv handle、事件循环和 renderer。
- `Open(path, OpenOptions) error` 打开一个媒体源，并明确重置上一媒体的轨道、位置、时长、EOF 和错误状态。
- `Play/Pause/Stop/Seek/SetRate/SetVolume/SetMuted` 提供统一控制。
- `Snapshot() Snapshot` 返回可并发读取的不可变状态快照；回调不在内部锁持有期间执行。
- `View(*ui.Context, *Player)` 将视频画面合成到 MyGo scene graph；UI 控件仍由 DubMan 实现。
- `Tracks()/AudioTracks()` 返回播放器实际观察到的轨道快照。
- 播放命令允许从任意 goroutine 调用；Close 幂等，并保证 renderer、事件 worker、mpv handle 按依赖顺序释放。
- 公共 API 使用 Go 标准类型（如 `time.Duration`）和播放器自有类型，不暴露 libmpv 原始指针、C 常量或 FFI 对象。

## 4. DubMan 必需的外部音频轨能力

上游播放器已补齐 DubMan 所需的外部音频轨生命周期接口，并由播放后端封装业务 ID 到当前 libmpv TrackID 的映射：

- `AddAudioFile(path) error`：通过 libmpv `audio-add` 添加外部音频；TrackID 从实际 `track-list` 异步解析，不猜测或硬编码。
- `SelectAudioTrack(id) error`：选择指定音轨。
- `DisableAudioTrack() error`：禁用声音输出。
- `RemoveAudioTrack(id int64) error`：通过 libmpv `audio-remove` 移除当前会话的外部音轨。
- `AudioTracks() []Track`：统一返回内嵌和外部轨道，包含稳定的当前会话 ID、来源、文件路径、标题、语言和 Selected 状态。

不能假设 mpv 的 track ID 在重新 Open 后仍稳定。DubMan 侧保存稳定的轨道业务 ID；播放器当前会话 TrackID 通过 `track-list` 和外部文件路径解析。由于当前映射依据外部文件路径，单个视频会话内每条配音轨必须使用唯一的绝对文件路径；重复路径会被明确拒绝，避免业务 ID 错绑到同一个 libmpv TrackID。`PlayerBackend.UpdateAudioTracks` 支持新增、删除、同路径内容 Revision 替换，并在删除当前选中配音时回退原声。打开/关闭、音轨更新和切换由同一把操作锁串行化。

## 5. DubMan 播放编排接入

`internal/playback.Controller` 是项目视频的唯一播放入口，应用层为视频会话固定使用 `PlayerBackend`；样本试听使用独立的 `AudioBackend` Controller。旧的 `ModeTimeline`、`SyncTimeline` 和 `FollowClock` 双时钟纠偏路径已删除。`Source` 显式表达视频路径、外部音轨集合、选中的业务音轨 ID 和是否暂停打开；`PlayerBackend` 将这些信息映射到一个 `player.Player` 实例。独立 TTS/VC 样本试听使用单独的 AudioBackend Controller；视频会话保留在原 Player 中，试听期间暂停，试听结束后恢复原播放状态，不销毁或重建视频会话。

目标行为：

1. 每个 DubMan 视频预览会话使用一个 Player 实例。
2. 视频画面、内嵌原声和外部配音轨由同一个 libmpv 实例播放，使用同一媒体时钟。
3. 选择原声时选择内嵌音轨；选择配音版本时选择对应外部音频轨；静音/禁用声音不需要销毁视频会话。
4. 切换音轨不应重建视频解码器或重开视频；只有媒体源变化才 Open 新媒体。
5. UI 时间轴、播放头和台词高亮从 Player Snapshot 的媒体位置驱动。
6. DubMan 的时间轴编译器和离线混音器负责生成每个配音版本的独立 WAV；视频预览直接打开原视频，并把这些 WAV 作为外部音轨挂载，不再生成 muxed preview 中间视频。

## 6. 渲染、并发与生命周期硬约束

1. render context 必须先释放，再销毁 mpv handle。
2. 图形资源必须在 renderer 要求的线程/上下文中释放。
3. Close、事件循环退出、渲染 worker 退出、回调注销必须有确定顺序；Close 从回调内调用也不能死锁。
4. 播放命令串行化；Snapshot 可并发读取；回调不得在内部锁持有期间重入调用方。
5. 媒体切换、外部轨变更和 Close 之间必须有会话生命周期保护，旧事件不得污染新媒体状态。
6. 保留 macOS 原生纹理路径与 Windows/Linux 软件渲染路径，不以单平台成功为由删除其他平台实现。
7. 不支持的平台明确返回 `errors.ErrUnsupported`；构建约束不能误引入桌面 FFI/渲染依赖到 WASM/iOS/Android。
8. 对 native callback、unsafe 指针、purego Syscall、异步事件内存所有权逐项审查；不能只因上游已有测试就跳过 DubMan 环境验证。

## 7. 版本、依赖与许可证

- DubMan 基线为 Go 1.27.4、MyGo `v1.0.0-beta.12`。移植代码必须适配该版本，禁止引入上游旧版 MyGo module 或降级。
- 上游 `mygo-player` Go 源码和构建脚本采用 MIT。保留上游 LICENSE，并在文件头/NOTICE 记录原作者、仓库、固定 commit 与本地修改。
- libmpv 动态库为 LGPL 2.1 或更高版本。分发时提供许可证文本、对应源码/获取方式和可替换动态库的再链接安排；Go 源码移植不改变该义务。
- 不复制示例播放器 UI。libmpv 二进制、manifest、打包脚本在确认 DubMan 分发方式后单独审查和移植。

## 8. 分阶段实施

### A. 源码盘点与兼容性审查
- 固定上游 commit 和文件清单，记录 build tags、平台矩阵、第三方依赖。
- 逐文件识别 MyGo API 使用点、unsafe/purego 调用、native callback 和资源释放顺序。
- 审查 libmpv 动态库加载、manifest、平台符号、renderer、worker 和 Close。
- 确认 MyGo beta.12 对应 API 与上游 v0.11.1 实现的兼容差异。

### B. 建立独立 player package
- 已将上游 Player、FFI/mpv Client、平台 renderer、像素处理、截图、轨道和统计代码源码移植进独立 package。
- 已保留 macOS native texture 和 Windows/Linux Bitmap 渲染路径，并开始适配 MyGo beta.12 的 scene-graph/reactive image 接口。
- 去除上游 module import，整理为仓库内 `player/` package。
- 保留 MIT 来源声明与 LGPL 第三方说明。
- 已移植上游播放器、渲染器、像素正确性、性能基准和 FFI 安全测试；继续修复旧 MyGo UI 测试适配问题，真实播放测试按平台条件执行。

### C. 外部音轨与统一时钟
- 已实现外部音轨 add/select/disable/remove，并覆盖动态新增、删除、Revision 替换和删除当前选中轨后的原声回退。
- 已在一个 Player 实例内完成视频、原声、配音的切换；选择音轨不重新打开视频。
- 验证反复切换、Seek、暂停/恢复、EOF、重新 Open 和 Close。
- 检查 track-list 更新顺序、AVSync、丢帧与长时间播放表现。

### D. DubMan 集成
- 增加 PlayerBackend/播放编排接口，保持现有 UI 行为和 Controller 的必要稳定性。
- 已将 app 视频预览接入 PlayerBackend：原视频与全部配音版本作为外部音轨进入同一会话；初次打开暂停，恢复/Seek/音轨切换统一走 Controller。
- 验收原声/多条配音轨切换、播放头、台词高亮、时间轴定位、逐句生成后预览、项目重开和导出。
- 已删除旧 muxed preview manager、预览临时文件生命周期和双播放器跟随接口；`ModeTimeline`、`SyncTimeline`、`FollowClock` 及旧同步测试均已清理。

## 9. 首轮回归清单

- Go 1.27.4 + MyGo beta.12 构建。
- macOS、Windows、Linux 目标平台构建检查。
- 原声播放、静音、音量、暂停/恢复、Seek、停止、EOF。
- 多条外部 WAV 添加、切换、禁用、删除、重新添加。
- 音轨选择/删除 UI 和多配音版本业务行为。
- 台词高亮、播放头、时间轴定位。
- 逐句生成、外部音轨文件刷新、项目重新打开、旧项目迁移和导出。
- 反复切轨/Seek/Open/Close，无死锁、崩溃、声音重叠或旧会话状态污染。
- renderer、事件 goroutine、mpv handle 和动态库资源正确释放。
