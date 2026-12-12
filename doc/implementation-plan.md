# DubMan（配音侠）真实语音克隆 · 实施方案 v2

> 目标：实现使用 audio.cpp 的**同语言换声**配音工具，不预置项目或声音，不生成占位音频。
> 本轮边界：**不下载模型、不跑真实合成**。架构、引擎获取、GPU 选择、持久化、真实音频处理、代码结构全部落地；模型由用户在设置页点下载后生效。
>
> 技术栈：MyGo `v1.0.0-beta.10`、纯 Go SQLite（`modernc.org/sqlite`）、MyGo `audio` 包。

---


> **维护说明（2026-12-12）**：本文主要记录产品与既有功能的实施方案。当前时间轴/播放架构重构另有独立进度文档：[时间轴与播放重构进度](timeline-refactor-progress.md)。不要将本文中的历史计划或“已实施”记录理解为新时间轴编辑器和统一音视频播放后端已经完成。

## 0. 架构总览

```
main.go → app（MyGo 视图与信号）
            ├── store     SQLite：项目 / 说话人 / 台词 / take / 声音 / 设置
            ├── engine    设备探测 + audiocpp_server 子进程 + HTTP 合成
            ├── download  引擎与模型下载（多源、续传、校验、解压）
            └── media     解码 / 单声道 WAV / 波形 / 质检 / 播放
engine ──HTTP──→ 127.0.0.1:<临时端口>  (audiocpp_server)
                    └── 模型 userData/models/<family>/xxx.gguf
```

引擎懒启动：第一次要合成时才拉起，退出/切项目时杀掉。

---

## 1. 引擎：随包内置，硬件只决定后端

支持平台只有两个：**macOS arm64（Apple Silicon）** 与 **Windows x64**。
Linux、macOS x64（Intel Mac）、Windows arm64 明确不支持：启动即提示「当前系统暂不支持本地语音引擎」，不下载、不假装。

### 1.1 内置实体（v0.9.8，已核对文件构成）

| 平台 | 内置包 | 可用后端 | 安装后体积 | 安装包增量 |
|---|---|---|---|---|
| macOS arm64 | `bin-macos-arm64-metal` | metal / cpu | 58 MB（server） | 43 MB |
| Windows x64 | `bin-windows-x64-vulkan-portable` | vulkan / cpu | 145 MB（server + DLL） | 55 MB |

- 选 Vulkan 而非 CUDA：一份包覆盖 NVIDIA/AMD/Intel，用户免装运行库；CUDA 与驱动版本强绑定，且自带 cudart 会再加 270–550 MB。
- 引擎放在 `resources/<goos>-<goarch>/audiocpp/`，由 CI 在构建前下载官方资产、校验 SHA-256 后解压；二进制**不入库**。
- **必须整目录打包**：Windows 的 `ggml-cpu-*.dll` 按 CPU 指令集运行时分派，不能裁剪；排除 `audiocpp_cli.exe`、`audiocpp_gguf.exe`、`tools/`、`model_specs/`。

### 1.2 运行时选择后端

应用启动时执行一次：

```bash
<resources>/audiocpp/audiocpp_server --list-devices --json
```

按设备表选择：

1. 用户显式指定后端 / 设备优先（设置页可改）。
2. 否则按 `metal > vulkan > cpu` 取实际存在、显存满足模型 `MinVRAM` 的后端。
3. 多 GPU 取显存最大的独显；可用 `--device-name` 精确指定。
4. 无 GPU 或探测失败 → 用 `cpu`，状态栏与设置页明确显示「当前使用 CPU」。

不做运行时下载、不自动重装、不自动换模型；失败只显示真实错误与重试。

### 1.3 启动与合成

```
audiocpp_server --no-ui --model <gguf> --family <family> --model-id DubMan \
                --task clon --backend <实际后端> [--device-name <设备>] \
                --host 127.0.0.1 --port <临时端口> --voice-dir <userData>/voices
```

- 端口：`net.Listen("tcp","127.0.0.1:0")` 取空闲端口后关闭再交给 server，失败重试 5 次。**不用 unix socket**（Windows 没有）。
- 启动后轮询 `/health`，超时 60 s（Metal 首次初始化实测 6.3 s）。
- 单句：`POST /v1/audio/speech`，`input` / `voice_ref` / 可选 `reference_text` / `language: zh` / `response_format: wav` / 按模型的 `options`。
- 取消：取消 context + 杀进程；已完成 take 保留，未完成回 `pending`。
- 引擎查找顺序：`DubMan_AUDIOCPP_DIR` → `PathResources/audiocpp/`（打包后合并）→ `PathResources/<goos>-<goarch>/audiocpp/`（`go run` / `go test`）→ 仓库解压目录。
- Windows 用 `SysProcAttr{HideWindow:true}`，退出时 Terminate + Kill。
- `mygo build` 会为资源内的 Mach-O / Windows exe+DLL 一起签名，避免 Gatekeeper / SmartScreen 拦截。

---

## 2. 下载层（只下载模型）

`internal/download`：源选择、Range 续传、进度、校验。**不做引擎下载。**

**源顺序**：魔搭 ModelScope → hf-mirror → HuggingFace；失败时程序自动重试，界面只显示进度和最终错误。

- 模型：`https://www.modelscope.cn/models/audio-cpp/audio.cpp-gguf/resolve/master/<path>`（已实测 302 → 国内 CDN，`206`，GGUF magic 正确）
- 续传：先写 `.partial`，Range 打在 resolve 地址上让 client 跟随 302；进程重启后重新解析（CDN 签名会过期）；完成后校验 `Content-Range` 总长 + 注册表字节数 + GGUF magic。
- 进度：已下载/总量、速度、可取消；失败保留 `.partial`。

**内置模型清单**（显式选择，**绝不自动换**）

| ID | 体积 | 显存需求 | 克隆方式 |
|---|---|---|---|
| `cosyvoice3_q8_0`（默认） | 2.26 GB | ~4 GB | `--task clon --voice-ref`，`reference_text` 可选 |
| `qwen3_tts_1_7b_base_q8_0` | 2.70 GB | ~5 GB | `x_vector_only_mode=true`（无需样本文本） |
| `ming_3_0_tts_0_5b_q8_0` | 1.74 GB | ~3 GB | `--voice-ref` |

---

## 3. SQLite 持久化（全部持久化）

`modernc.org/sqlite`（纯 Go，`CGO_ENABLED=0` 下 macOS arm64 与 Windows x64 已实测编译+读写）。库：`userData/DubMan.db`，wav 落磁盘。

```sql
schema_version(version INTEGER)

settings(key TEXT PRIMARY KEY, value TEXT)
  -- engine_backend, engine_device, model_id, model_dir,
  -- export_dir

voices(id TEXT PRIMARY KEY, name TEXT NOT NULL, descr TEXT, lang TEXT, color TEXT,
       sample_path TEXT, sample_text TEXT, sample_dur REAL, engine TEXT, created_at INTEGER)

projects(id TEXT PRIMARY KEY, name TEXT NOT NULL, video TEXT, video_path TEXT,
         duration REAL, updated_at INTEGER, exported TEXT, position INTEGER)

speakers(project_id TEXT NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL,
         color TEXT, voice_id TEXT, PRIMARY KEY(project_id, id))

lines(project_id TEXT NOT NULL, id TEXT NOT NULL, speaker_id TEXT, text TEXT,
      start REAL, end REAL, status TEXT,
      take_voice TEXT, take_path TEXT, take_dur REAL, take_err TEXT,
      PRIMARY KEY(project_id, id))
```

- 说话人/台词 ID 是项目内编号（两个项目都有 `s1`）→ 联合主键。
- 启动：打开 → 迁移 → 灌入 `projects`/`voices` 信号；空库保持为空，不预置演示项目或声音。
- 每次变更一个事务；失败 toast 不崩；库损坏/只读 → 内存模式 + 设置页提示。
- PRAGMA：`journal_mode=WAL`、`foreign_keys=ON`、`busy_timeout=5000`、`SetMaxOpenConns(1)`。
- 补入口：项目卡片「…」重命名/删除。

---

## 4. 音频层 `internal/media`

- 解码：MyGo `audio` + `audio/mp3`、`audio/aac`、`audio/mp4`；`Decoder` 取采样率/声道，`ReadSound` 读样本。
- 转单声道 16-bit WAV（Go 内 downmix + 重采样），存 `voices/<id>/ref.wav`。
- 波形：`audio.ReadPeaks` → 替换现在的 `drawWave` 假波形。
- 质检：时长、峰值、RMS、削波比例、静音比例 → 替换写死的「噪音低/音量合适/质量良好」。
- 试听：`audio.NewPlayer`，样本与 take 同一套。

---

## 5. 代码结构与质量（这次的重点之一）

现状：12 个文件全在根目录、共 3686 行，其中 `page_workspace.go` 1144 行、`main.go` 593 行；`app` 一个结构体同时装数据、导航、工作台、声音库、克隆向导、设置。再塞引擎/下载/DB 会变成不可维护的单体。

### 5.1 目标目录

```
DubMan/
├─ main.go                     # 仅装配 + mygo.App.Run()（< 150 行）
├─ mygo.json
├─ internal/
│  ├─ model/                   # 纯数据类型：Project/Speaker/Line/Voice/Status（零依赖）
│  ├─ store/                   # SQLite：schema、迁移、CRUD、种子数据
│  ├─ media/                   # 解码、单声道 WAV、波形、质检、播放
│  ├─ engine/                  # 接口、设备探测、进程生命周期、HTTP 合成、fake
│  ├─ download/                # 源选择、续传、校验、解压
│  └─ platform/                # 二进制名、后端默认值、隐藏窗口、平台可用性
├─ app/                        # UI 包（避免与 mygo/ui 撞名）
│  ├─ app.go                   # app 结构、信号、依赖注入、路由、view 组合
│  ├─ navigation.go / layout.go
│  ├─ page_projects.go / page_tts.go / page_dub.go / page_voices.go / page_settings.go
│  ├─ workspace.go             # 工作区外壳、顶栏、播放高亮、快捷键
│  ├─ workspace_transport.go   # 舞台、走带、预览容器
│  ├─ workspace_player.go      # 视频、时间轴、台词块
│  ├─ workspace_script.go      # 角色标签 + 台词表
│  ├─ workspace_actions.go     # 选声音、声音列表
│  ├─ workspace_speakers.go    # 角色/台词查询与添加
│  ├─ script_actions.go        # 插入/拆分/合并/删除/改角色
│  ├─ tts_actions.go / dub_actions.go / clone_actions.go / settings_actions.go
│  ├─ clone_dialog.go / clone_preview.go / clone_record.go / model_dialog.go
│  ├─ widgets.go / theme.go / icons.go / file_actions.go
│  └─ *_test.go
└─ resources/
   ├─ icon.png
   └─ <goos>-<goarch>/audiocpp/   # 可选：随包内置引擎（MyGo 会按平台合并进 PathResources）
```

MyGo 支持 `mygo.json` 的 `"main": "./cmd/…"`，但没必要搬迁入口；根 `main.go` 保持 MyGo 约定，逻辑全部下沉到包。

### 5.2 重构方式（已确认：完整拆分）

顺序执行，每一步都保持 `go build ./...` + `go test ./...` 全绿，不夹带功能改动：

1. `internal/model`：把 `data.go` 的类型与状态常量搬过去，根目录 `data.go` 只留 alias（或删除并改引用）
2. `app` 包：`main.go` 里的 `app` 结构体、`newApp`、`update*` 辅助、`view/rail/navItem/pages` 迁入；`main.go` 只剩 `mygo.App` 装配与 `Run`
3. `app` 状态分组：`state_workspace.go` / `state_library.go` / `state_clone.go` / `state_settings.go`，`app` 只持有子结构与路由信号
4. `page_workspace.go` 拆成 `workspace_layout.go` / `workspace_speakers.go` / `workspace_player.go` / `workspace_inspector.go` / `workspace_actions.go`
5. `internal/store` / `internal/media` / `internal/engine` / `internal/download` / `internal/platform` 建立空骨架与接口，再逐个用真实实现填充
6. 测试文件按包拆分，使用独立测试 fixture，不在应用启动时注入演示数据

重构期间不改任何 UI 文案、尺寸和数据形状，保证预览图可逐像素对比。

### 5.3 硬规则

- **依赖单向**：`main → app → {store, engine, download, media, model}`；`internal/*` 一律不导入 `app` 或 mygo `ui`（编译器强制）。
- `app` 不直接碰 `database/sql`、`net/http`、`os/exec`；只调服务接口。
- 单个文件 > 400 行必须拆；单函数 > 80 行审视。
- 无全局可变状态；只有不可变注册表（引擎/模型清单）。
- 所有 I/O 带 `context.Context`；错误 `fmt.Errorf("...: %w", err)`，UI 按 sentinel 分支：`ErrEngineMissing`、`ErrModelMissing`、`ErrCanceled`、`ErrEngineFailed`。
- 结构化日志 `log/slog`，写 `userData/logs`；**日志里不打印本地路径以外的用户内容**。
- 测试：`internal/*` 单元测试用 `t.TempDir()`；下载用 `httptest` 模拟 302/206/断流/回退；引擎用 fake；`go test -race`。
- 不留 TODO、死代码、注释掉的旧实现；`gofmt` + `go vet` + Windows 交叉编译作为门禁。

---

## 6. UI 改动

**设置页**
- 「语音引擎」：检测结果（GPU 型号/显存）、已装变体列表、下载变体（默认按检测推荐）、真实设备表、切换后端/设备、引擎目录
- 「语音模型」：三选一（当前打勾）、大小、显存需求、安装状态、下载进度、模型目录
- 下载源由程序自动重试；设置页只显示当前下载状态
- 「数据」：查看本地数据目录

**克隆向导**：可解码的文件 → 真波形 → 基础质检（削波/静音提示，不设样本时长门槛）→ 可选样本文字 → 真试听 → 保存 `ref.wav` + 入库。

**工作台**：真生成/取消/失败重试/真试听；状态 待生成/生成中/已完成/失败；引擎或模型未就绪 → 引导到设置页，**绝不生成假音频**。

**项目页**：卡片「…」重命名/删除。

---

## 7. 落地顺序

0. **行为不变的结构重构**（见 5.2 六步）：拆包、拆文件、app 状态分组；每步测试保持全绿，预览图作为回归基准
1. `platform` + `engine`（接口、探测、生命周期、fake）+ 引擎注册表
2. `store`（schema/迁移/CRUD/种子）+ 启动装配
3. `media`（解码/WAV/波形/质检）
4. `download`（仅模型）+ 设置页引擎状态卡片 / 模型卡片
5. 克隆向导接真实样本
6. 工作台生成/取消/失败重试/试听
7. 单元测试与 UI 点击流测试通过所有门禁

---

## 8. 验收

```bash
gofmt -l .
go vet ./...
go test -race ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o /tmp/DubMan.exe .
CGO_ENABLED=0 go test ./...
go tool mygo vet .
```

覆盖：持久化往返、生成成功/失败/取消回滚、未就绪引导、克隆样本元数据、解码与质检、模型下载 302/206/断流/源回退、内置引擎定位、后端选择（有 GPU / 无 GPU / 探测失败）、Windows 构建。

---

## 9. 明确不做

- 不下载模型、不跑真实合成（留到设置页点下载后实测）
- 不做视频画面分析、不做字幕模式、不做混音导出（导出仍只记录路径）
- 不自动切换模型；GPU 不可用时回退 CPU 必须可见

---

## 11. 视频改音色模块（2026-12-10 实施）

在转语音之外新增「改音色」入口，用引擎的**声音转换（vc）**任务直接换音色：保留台词、语气与节奏，不需要台词文本，也没有时长对齐问题。

### 11.1 决策（用户拍板）

| 决策点 | 结论 |
|---|---|
| 换声路线 | VC 直接换声（新模块）与 TTS 台词路线（现有工作台）并存 |
| 说话人 | 本期单说话人整轨换声；自动说话人分离后续立项 |
| 导出 | 本期导出 mp4 成片：随包内置 ffmpeg，画面 `-c:v copy` 不重编码，音轨 AAC |
| VC 模型 | seed_vc（效果优先）+ meanvc2 q4_k（轻量兜底），均带「改音色」标签 |

### 11.2 数据流

```
视频 → media.SplitTrack（单声道 16-bit，按 30s 切段）
     → 每段 engine.Convert（POST /v1/tasks/run，audio + voice_ref 均为服务器本地路径）
     → media.AssembleTrack（按原时间戳放回，段间静音，10ms 淡入淡出，超长截断）
     → export.Muxer（ffmpeg -map 0:v:0 -map 1:a:0 -c:v copy -c:a aac -shortest）
```

### 11.3 关键实现

- `internal/export`：`Muxer` 接口 + ffmpeg 实现（stderr 手动管道解析 `time=` 进度、取消、错误摘要透传）+ 假 ffmpeg 脚本测试。
- `internal/media/track.go`：`SplitTrack`（解码即切，避免长视频全量驻留内存）、`AssembleTrack`（流式按段写，段文件逐个读取）。
- `internal/engine`：单模型命令行启动改为 **config 多模型启动**（`engine.json`：`lazy_load` + `max_loaded_models=1`，防止 TTS 与 VC 同时占满显存）；`Synthesize` 用 `dubman-tts` 条目，`Convert` 用 `dubman-vc` 条目，注册集合变化时重启子进程。
- `internal/download`：`Model` 增加 `Task` 字段（`tts`/`vc`）与 `ModelsByTask`；VC 模型字节数取自 HF `x-linked-size` 实测。
- `internal/store`：新表 `dubs` + `dub_segments`（`LoadDubs`/`SaveDubs`）。
- `app`：`page_dub.go`（空态引导 → 选视频 → 选声音 → 模型状态 → 换声进度/段状态/单段错误重试 → 试听整轨 → 导出成片）；`dub_actions.go`（切段→逐段转换→拼回→封装，复用真实进度/取消/重试模式）；改音色模型与 TTS 模型分开选择、分开持久化（`dub_model_id`），互不影响。
- `cmd/fetch-ffmpeg`：与 fetch-engine 同模式（固定 URL + SHA-256 + 尺寸校验）；两个平台均用 ffmpeg-static b6.1.1 构建（macOS arm64 静态二进制 + LGPL LICENSE，Windows x64 静态 exe + GPLv3 LICENSE）；`platform.ResolveFFmpegDir` + `DubMan_FFMPEG_DIR`。

### 11.4 待实测/风险

- VC 模型真实推理未端到端实测（模型权重未下载）；`/v1/tasks/run` 的 audio/voice_ref 均传服务器本地绝对路径，无 5 MiB 内联限制。
- 换声会替换整条音轨（包括背景音）；保留背景需要人声分离（voice_isolator），本期不做。
- seed_vc / meanvc2 的输入采样率与时长的隐含上限未知；30s 切段 + 真实错误 + 单段重试兜底。
- ffmpeg 二进制随包分发需要签名（macOS 同引擎二进制一并处理）。

---

## 12. 视频配音工作区界面重做（2026-12-11 实施）

把打开项目后的工作区从「说话人 / 舞台 / 检查器」三栏改成「舞台 + 台词与角色」两栏，为后续把「视频改音色」与「视频配音」合并成「视频配音」打底。本轮**只改界面与交互，数据模型、存储和后端都不变**。

### 12.1 结构

- `app/workspace.go`：工作区外壳、顶栏、舞台与右侧面板布局、播放位置 → `nowLine` 高亮、`Esc` / `Space` / `↑` / `↓` 快捷键。
- `app/workspace_script.go`：角色标签、全部/单角色头部、角色改名、声音选择/试听/克隆、台词行内编辑、状态 pill、角色 chip、时间弹层、句子级按钮、滚动定位。
- `app/script_actions.go`：模型/界面动作分离的台词编辑（插入、按播放头拆分、与上一句合并、删除并清理 take、改角色、时间校验）。纯函数有单元测试。
- 删除不可达的 `workspace_inspector.go`，以及 `speakerPanel` / `speakerCard` / `lineInspector` / `voiceCardFor`。

### 12.2 关键取舍

- 声音属于角色，不属于全局面板；右侧面板在选中角色时直接提供选声音入口。
- 台词表用 `ui.For` 按稳定 ID 渲染，不用虚拟列表；行内文本用局部信号 + `ui.Watch` 写回，保证输入焦点不丢。
- 拆分复用原句 ID，因此补一个「模型 → 行内信号」的 watcher，避免拆分后前半句显示旧文字。
- 合并生成新 ID，让新行重新初始化；原两句的 take 文件删除。
- 修改文字、时间或角色都会把该句重置为待生成，避免旧配音与新内容不一致。

### 12.3 暂缓

- 视频改音色片段（VC clip）与手动说话人时间范围。
- 翻译列、逐句覆盖声音、SRT 导入。
- 时间轴拖拽编辑、撤销/重做。
- 真实混音导出（当前「记录导出位置」仍只记录路径）。

---

## 13. 自动识别台词与说话人（2026-12-11 实施）

导入视频后，用户点一次「自动识别台词」，本地模型完成转写、时间戳和说话人分离，结果直接填入工作区。模型缺失时在同一个弹窗里下载并自动继续，不需要先去设置页。

### 13.1 结构

- `internal/download`：新增 `moss_transcribe_diarize_q8_0`（family `moss_transcribe_diarize`，task `asr`，约 1.13 GB）；新增 `DefaultModelID`，设置页按 task 显示「自动识别」标签。
- `internal/engine`：`Service` 增加 `SetTranscribeModel` / `Transcribe`；`buildConfig` 注册 `dubman-asr` 条目；`POST /v1/audio/transcriptions/details` 返回 `segments` 与 `speaker_turns`，采样点偏移按 `sample_rate` 换算为秒。
- `internal/media/extract.go`：`ExtractAudio` 把视频音轨解码成单声道 16 kHz WAV，源采样率不同则线性插值重采样；识别请求只传服务器本地路径。
- `internal/transcribe`：纯函数 `Build` 优先使用带文字的 `speaker_turns`；只有时间段时按重叠把 segment 分给最可能说话人；相邻同角色、间隔 <0.35s 的短句合并；越界时间按视频时长裁剪。带单元测试。
- `app/recognize_actions.go`：模型注册、入口、确认/下载后继续、音轨提取、引擎调用、取消与 job 去重、结果写回项目。
- `app/recognize_dialog.go`：确认、缺模型引导、下载进度、识别进度、替换警告与错误重试。
- `app/workspace_script.go`：面板头部与空态加入「自动识别台词」；识别中显示阶段条与「查看进度」。
- `app/page_settings.go`：模型列表显示 ASR 模型；设置页能力说明同步更新。转语音 / 改音色页共用的紧凑模型弹窗不列识别模型，识别模型的下载在识别流程里完成。
- 生成语音（逐句生成、朗读、改音色）进行中时，识别入口在弹窗里提示等当前任务结束，避免识别加载模型把正在用的模型换出显存。

### 13.2 关键取舍

- 不引入 sherpa-onnx 等第二套二进制/模型栈：audio.cpp 已支持 MOSS-Transcribe-Diarize 单 GGUF，同时给出转写与说话人。
- 识别结果会替换现有台词；已有角色按顺序保留，之前选好的声音不丢。重新识别因此不会清空声音库绑定。
- 关闭弹窗或按 Esc 会取消正在进行的识别，避免后台突然替换台词；模型下载继续，未完成文件可续传。
- 本地引擎当前 `LazyLoad: true, MaxLoadedModels: 1`，识别期间 TTS/VC 会被换出；长视频内存随音频增长，后续可加分段识别。

### 13.3 暂缓

- 长音频分段与进度百分比（当前只显示阶段）。
- 识别结果的人工说话人合并/拆分、词级时间戳。
- 独立的识别模型管理页（当前复用设置页模型列表与弹窗内下载）。

---

## 10. 风险

- **CosyVoice3 无样本文本时的克隆相似度未实测**。这是模型能力问题：届时让用户改用 Qwen3-TTS 或补填样本文本，**不自动换模型**。
- Vulkan 在部分老驱动/虚拟机上的稳定性未知；同一内置包内含 CPU 后端，失败时回退 CPU 并在界面明示。
- CUDA 包与驱动版本强相关（12.8 / 13.3），默认不选，只作为「我已装 CUDA」的高级选项。
- 引擎二进制未签名（`spctl` rejected）。本地可跑；分发时需随包签名/公证。
- 首次下载 55 MB（引擎）+ 2.26 GB（模型）较长：必须可取消、可续传、有明确进度。

---

## 14. 绿色软件：数据随程序目录（2026-12-11）

用户决定把配音侠做成绿色软件：所有依赖和生成的文件都保存在程序安装目录下。

- `internal/platform.DataDir()`：数据根 = `<可执行文件目录>/data`；**开发环境从可执行目录和工作目录往上找 `mygo.json` / `go.mod` 定位到项目根**，用 `<项目根>/data`——`mygo dev` 的可执行文件在 `.mygo/dev/…/MacOS/` 包里也不丢数据；`DubMan_DATA_DIR` 可显式覆盖。
- `MigrateLegacyData`：启动时把旧位置的数据搬到新分类目录——`mygo dev` 误放进可执行包的 `data`、系统用户目录（Application Support / AppData）下的模型与子目录；散在旧根下的 gguf 归入 `models`，已存在的目标不覆盖。
- **分类子目录**（不是全堆在 data 根下）：`data/db`（SQLite 及 WAL）、`data/models`（模型 gguf）、`data/engine`（引擎工作文件：engine.json、logs、voices——声音样本 ref.wav 也在这里，与引擎 `--voice-dir` 保持一致）、`data/takes`（逐句配音）、`data/tts`、`data/dubs`（改音色任务）、`data/tracks`（生成的音轨版本）、`data/runtime`（临时录音）、`data/导出`（默认导出目录）。
- `main.go`：数据根传给 `app.New`，mygo 自己的 `userData` 指到 `data/app`（语言、恢复文档），`logs` / `cache` 单独成目录，都不落到系统用户目录。
- 覆盖范围（全部从 `app.userData` 派生，自动随根切换）：SQLite 数据库、模型缓存、声音样本、逐句配音 take、TTS 结果、改音色中间文件、合成的音轨 WAV；音轨版本目录由 `dubs/<项目>` 改名 `tracks/<项目>`，避免与改音色任务的 `dubs` 混淆。
- 导出目录默认值改为 `<数据根>/导出`（此前默认 ~/Movies/配音侠导出）；用户手动改过的导出目录设置仍生效。
- 临时文件也不出数据目录：ASR 提取音轨的临时目录走 `data/runtime`（`app.tempDir`），克隆预览录音同样在 `runtime`。
- 测试：`app/data_layout_test.go` 断言数据根下只有分类目录、没有散落文件；`internal/platform/portable_test.go` 覆盖安装目录、开发目录回退、环境变量覆盖与 dev 判定。
- 迁移提示：旧安装的系统目录数据不会自动迁移，需要手动拷贝到 `data/`（或重新下载模型）。
- 测试：`internal/platform/portable_test.go` 覆盖安装目录、开发目录回退、环境变量覆盖与 dev 判定。

---

## 15. 克隆样本文本与生成质量守卫（2026-12-11）

用户实测：克隆出的声音与文案对不上、只有不到 1 秒的响声。排查数据库发现声音的 `sample_text` 为空——CosyVoice 的克隆必须用样本文本对齐参考音频，缺文本引擎就会输出碎片。

- **模型显示名去掉量化后缀**：`CosyVoice3 Q8_0` → `CosyVoice3`、`MeanVC2 Q4_K` → `MeanVC2` 等（模型 ID 与文件不变）。
- **克隆流程内提示**：所选模型需要样本台词时（当前 CosyVoice3），克隆向导第二步的字段标为「必填」、边框黄色、顶部给引导文案；**保存按钮禁用直到填好**，不再等生成出来不对才发现。
- **自动识别样本台词**：选好样本（上传/录音完成）后台自动用「自动识别」模型转写，填进样本台词框，用户可改；台词为空时可手动点「自动识别文案」。识别模型缺失时给「去下载」入口。识别用 `ExtractAudio` 转 16 kHz 后走引擎 `Transcribe`。
- **生成质量守卫**：文案足够长（≥8 字）而合成结果不足 1 秒、或试听文本 ≥20 字而结果不足 1.5 秒时，按失败处理，错误信息给出可操作建议（检查样本太短/太吵、补样本文本）。引擎偶尔返回的坏结果不再静默成功。

### 修复：模型目录双层嵌套（本轮）

UI 提示「未下载」但文件其实在——根因：`download.New(root)` 内部会自己拼 `models/` 子目录，而调用方（`app.New`）又传了 `<数据根>/models`，结果模型落到了 `data/models/models/`，UI 只扫描 `data/models/`。修正为传数据根 `download.New(userData)`（`data/models/` 单层）；`MigrateLegacyData` 增加兜底扁平化（发现 `models/models` 自动上移）；磁盘上的文件已手工归位。
