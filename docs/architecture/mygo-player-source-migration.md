# DubMan 自有视频播放内核移植方案

> 状态：实施基线文档。目标分支：`refactor/timeline-playback`。
> 上游来源：`arixbit/mygo-player`。移植策略：源码纳入 DubMan，自主维护；不增加该项目的 Go module 依赖。

## 1. 目标与边界

将 mygo-player 中经过验证的 libmpv FFI、播放器生命周期、事件状态同步、MyGo scene-graph 渲染及平台渲染实现，择优移植到 DubMan 内部。移植后 DubMan 不再依赖上游 Go 包。

播放器内核负责：
- libmpv 动态库加载、FFI 调用与错误转换；
- 视频/音频媒体加载、解码、渲染和输出；
- 播放、暂停、停止、Seek、播放速度、音量和静音；
- 内嵌音轨与外部音轨的发现、选择、禁用和卸载；
- 播放状态、播放位置、媒体时长、缓冲、EOF、错误和 A/V sync 统计；
- 与 MyGo UI scene graph 集成，以及各平台渲染资源的安全释放。

DubMan 业务层负责：
- 台词、角色、SpeechClip、Timeline、Track 和 Asset；
- TTS 生成、原片语音区间分析、逐句时间适配与质量门限；
- 逐句离线 Time Stretch、时间轴编译、离线混音和导出；
- 音轨选择/删除等业务语义，以及编辑器和 gotimeline UI。

播放器不承担逐句语音时间拉伸和业务时间轴编译。当前逐句配音可继续离线编译为整轨 WAV，再作为外部音轨交给播放器。

## 2. 建议的内部目录

首轮移植完成后按职责整理，不机械保留上游目录布局：

```
internal/player/
  player.go                 # 对 DubMan 暴露的播放器门面
  options.go                # 播放器配置、状态与快照
  tracks.go                 # 音轨/字幕轨模型和管理
  commands.go               # 播放命令、属性访问和序列化
  events.go                 # libmpv 事件循环、状态观察
  library/                  # libmpv 动态库发现、绑定与平台符号
  mpv/                      # libmpv 类型、常量、Client 和 FFI
  render/                   # MyGo 渲染器抽象
  render_darwin.go          # macOS 原生纹理路径
  render_software.go        # Windows/Linux Bitmap 路径
  LICENSE                   # 上游 MIT 许可副本/归属
  THIRD_PARTY_LICENSES.md   # libmpv LGPL 与再链接说明
```

最终目录可根据实际文件依赖调整；不移植示例播放器 UI、演示应用和与 DubMan 无关的交互控件。

## 3. 外部音轨能力

DubMan 需要播放器提供明确的外部音轨接口，不能只依赖上游公开的内嵌轨道选择方法：

- `AddAudioFile(path)`：通过 libmpv `audio-add` 命令添加外部音轨，返回可追踪的轨道标识；
- `SelectAudioTrack(id)`：切换到指定内嵌或外部音轨；
- `DisableAudioTrack()`：禁用音频输出；
- `RemoveAudioFile(id)`：卸载对应外部音轨，避免重复切换累积旧轨；
- `AudioTracks()`：返回统一轨道列表，标识轨道来源、外部文件路径、轨道 ID、标题和语言；
- `SetAudioDelay()`：仅用于必要的整体偏移校准，不替代时间轴编辑。

必须验证 `audio-add` 后 track-list 事件/属性的更新时序、轨道 ID 稳定性、重复添加/删除行为，以及 Open 新视频时外部轨道的清理行为。不能假设上游的 track-list 模型天然包含 DubMan 需要的外部轨生命周期语义。

## 4. DubMan 播放适配层

保留 `internal/playback.Backend` / `Controller` 作为业务侧稳定门面，新增基于自有播放器的 Backend。新 Backend 应支持视频源与外部音频源，并通过同一个 libmpv 实例提供媒体时钟。

首轮验证期间保留当前 VideoPlayer/预览路径作为回退方案。只有新后端完成编译、自动化测试和实际媒体验收后，才逐步切换默认路径。禁止在验证前删除旧播放器或原有音轨选择/删除 UI。

## 5. 渲染与并发约束

移植必须保留并验证以下关键约束：

1. libmpv render context 必须先释放，再销毁 mpv handle。
2. 渲染上下文在创建它所要求的图形线程/上下文中释放。
3. Close、事件循环退出、渲染 worker 退出和回调注销必须有确定的先后关系。
4. 播放命令串行化；状态快照可并发读取；回调不得在内部锁持有期间重入调用方。
5. 外部音轨变更、媒体切换和 Close 之间要有生命周期保护，不能让旧事件污染新媒体会话。
6. Darwin 原生纹理和 Windows/Linux 软件渲染分别保留平台实现；不得为了先通过单平台构建而移除其他平台代码。
7. 不支持的平台应在编译/运行时明确返回 unsupported，而不是静默失败。

## 6. 依赖与许可证

- DubMan 当前基线使用 Go 1.27.4、MyGo v1.0.0-beta.12；移植代码必须以该版本编译，不得引入上游旧版 MyGo 依赖或降级项目版本。
- 上游 Go 源码、示例和构建脚本采用 MIT 许可证。移植时保留版权与许可声明，并在 DubMan 中记录上游仓库和具体来源版本/commit。
- libmpv 动态库采用 LGPL 2.1 或更高版本。分发时提供许可证文本、对应源码/获取方式和可替换动态库的再链接安排；Go 源码移植不改变 libmpv 的许可证义务。
- 不复制上游示例 UI；构建脚本只在确认 DubMan 的分发方式和目标平台后择需移植。

## 7. 分阶段实施与验收

### 阶段 A：源码盘点
- 固定上游 commit，记录文件清单、build tags、平台矩阵和依赖。
- 将核心分为 FFI/Client、Player/事件、View/渲染、平台适配、库发现/构建。
- 识别上游内部包对 MyGo API 的使用点，确认 beta.12 兼容性。
- 对上游核心代码进行 license/版权归属记录。

### 阶段 B：核心源码移植
- 先移植 FFI 与 mpv Client，再移植 Player 状态/事件管理。
- 再移植渲染抽象和 Darwin、Windows、Linux 平台实现。
- 移除上游 module import，整理为 DubMan 内部包。
- 为外部音轨命令增加经过测试的 DubMan API。

### 阶段 C：最小集成验证
- 播放原视频，确认画面、原声、暂停/恢复、Seek 和 EOF。
- 添加至少两条外部 WAV，反复切换、静音、移除、重新添加。
- 验证切轨时没有旧轨残留、声音重叠或状态快照错误。
- 验证长时间播放、反复 Seek、快速切换音轨和关闭窗口时无崩溃/泄漏。
- 记录 libmpv A/V sync、丢帧、音频输出状态等诊断数据。

### 阶段 D：DubMan 接入
- 新建 mpv Backend，保持 Controller 的调用入口稳定。
- 保留旧路径作为回退，先对内部测试项目启用新后端。
- 验收原声/多条配音轨切换、视频时间轴定位、台词高亮、播放头、暂停恢复和导出。
- 全部通过后再移除旧的双时钟同步代码；保留必要的兼容迁移逻辑。

## 8. 首轮不可妥协的回归项

- MyGo beta.12 编译。
- Windows/macOS/Linux 目标平台构建检查。
- 原声播放与静音。
- 配音轨选择、删除、多版本切换。
- 视频播放/暂停/Seek/停止/结束回调。
- 台词高亮、播放头、时间轴定位。
- 逐句生成后预览、重建预览和项目重新打开。
- 旧项目迁移与导出。
- 关闭窗口后播放器、render context、事件 goroutine 和动态库资源均正确释放。
