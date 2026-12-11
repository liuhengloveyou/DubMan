# DubMan（配音侠）真实语音克隆 · 实施方案 v2

> 目标：实现使用 audio.cpp 的**同语言换声**配音工具，不预置项目或声音，不生成占位音频。
> 本轮边界：**不下载模型、不跑真实合成**。架构、引擎获取、GPU 选择、持久化、真实音频处理、代码结构全部落地；模型由用户在设置页点下载后生效。
>
> 技术栈：MyGo `v1.0.0-beta.10`、纯 Go SQLite（`modernc.org/sqlite`）、MyGo `audio` 包。

---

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
│  ├─ app.go                   # app 结构、依赖注入、路由、view 组合
│  ├─ state_workspace.go       # 工作台信号
│  ├─ state_library.go
│  ├─ state_clone.go
│  ├─ state_settings.go
│  ├─ page_projects.go
│  ├─ workspace_layout.go      # 原 1144 行拆成 5 个
│  ├─ workspace_speakers.go
│  ├─ workspace_player.go
│  ├─ workspace_inspector.go
│  ├─ workspace_actions.go
│  ├─ page_voices.go
│  ├─ page_settings.go
│  ├─ clone_dialog.go
│  ├─ widgets.go / theme.go / icons.go / copy.go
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

## 10. 风险

- **CosyVoice3 无样本文本时的克隆相似度未实测**。这是模型能力问题：届时让用户改用 Qwen3-TTS 或补填样本文本，**不自动换模型**。
- Vulkan 在部分老驱动/虚拟机上的稳定性未知；同一内置包内含 CPU 后端，失败时回退 CPU 并在界面明示。
- CUDA 包与驱动版本强相关（12.8 / 13.3），默认不选，只作为「我已装 CUDA」的高级选项。
- 引擎二进制未签名（`spctl` rejected）。本地可跑；分发时需随包签名/公证。
- 首次下载 55 MB（引擎）+ 2.26 GB（模型）较长：必须可取消、可续传、有明确进度。
