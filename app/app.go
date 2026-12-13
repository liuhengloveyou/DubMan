package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"DubMan/internal/download"
	"DubMan/internal/engine"
	"DubMan/internal/export"
	"DubMan/internal/history"
	"DubMan/internal/jobs"
	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/platform"
	"DubMan/internal/playback"
	"DubMan/internal/playback/mixer"
	"DubMan/internal/playback/timeline"
	"DubMan/internal/playhead"
	"DubMan/internal/render"
	"DubMan/internal/store"
	"DubMan/internal/voicerec"
	mediaPlayer "DubMan/player"

	"github.com/egoist/mygo/ui"
)

type project = model.Project
type speaker = model.Speaker
type line = model.Line
type voice = model.Voice

const (
	takePending = model.TakePending
	takeWorking = model.TakeWorking
	takeReady   = model.TakeReady
	takeFailed  = model.TakeFailed
)

type app struct {
	store                    *store.Store
	engine                   engine.Service
	media                    *media.Service
	timelineMixer            mixer.Mixer
	playback                 *playback.Controller // 视频、原声与配音轨的唯一播放入口
	audition                 *playback.Controller // 独立样本试听，不替换视频会话
	resumeVideoAfterAudition bool
	jobs                     *jobs.Queue    // 所有模型任务的唯一入口（方案 §15）
	history                  *history.Stack // 唯一的撤销/重做入口（方案 §9.5）
	aligner                  *takeAligner   // 逐句配音的自动时长对齐（方案 §7.4）
	downloader               *download.Downloader
	recorder                 voicerec.Recorder
	userData                 string
	engineState              *ui.Signal[string]
	engineError              *ui.Signal[string]
	modelID                  *ui.Signal[string]
	modelPath                *ui.Signal[string]
	modelDialogOpen          *ui.Signal[bool]
	modelAvailable           *ui.Signal[bool]
	modelAvailableIDs        *ui.Signal[[]string]
	modelError               *ui.Signal[string]
	modelErrorID             *ui.Signal[string]
	engineDevices            *ui.Signal[[]engine.Device]
	modelProgress            *ui.Signal[string]
	modelProgressRatio       *ui.Signal[float64]
	downloadModelID          *ui.Signal[string]
	// 自动识别：把视频音轨转写成台词和角色。模型与 TTS/VC 分开记录，
	// 但都通过同一个本地引擎服务进程按需加载。
	asrModelID    *ui.Signal[string]
	asrModelPath  *ui.Signal[string]
	recognizeOpen *ui.Signal[bool]
	// recognizeAudioAssetID 是识别使用的音轨 Asset ID；空表示默认流。
	recognizeAudioAssetID  *ui.Signal[string]
	recognizing            *ui.Signal[bool]
	recognizeStage         *ui.Signal[string]
	recognizeError         *ui.Signal[string]
	audioAnalysisWorking   *ui.Signal[bool]
	audioAnalysisStage     *ui.Signal[string]
	audioAnalysisCancel    context.CancelFunc
	audioAnalysisJob       int
	recognizeAfterDownload bool
	recognizeCancel        context.CancelFunc
	recognizeJob           int
	generationCancel       func()
	downloadCancel         context.CancelFunc
	samplePath             *ui.Signal[string] // 选中的样本原文件，试听直接播放它
	sampleRefPath          string             // 按需生成一次、供引擎使用的短 WAV
	sampleRefOwned         bool               // 参考 WAV 是否为应用生成的临时文件
	sampleSourceOwned      bool               // 样本是否为应用自己产生的临时文件（录音）
	sampleInfo             *ui.Signal[string]
	samplePeaks            *ui.Signal[[]media.Peak]
	recordPath             string
	recordCancel           context.CancelFunc
	recordJob              int

	projects     *ui.Signal[[]project]
	voices       *ui.Signal[[]voice]
	scriptPanelW *ui.Signal[float32] // 台词与角色面板宽度，可拖拽调整

	// 音轨选择：视频播放时选中的音轨（原声 / 每次生成的配音版本）。
	// 跟随播放由统一的 playback.Controller 管理，不再单独持有播放器。
	audioTrackSel *ui.Signal[string]
	// 模型列表的用途标签页（tts / vc / asr），设置页与模型弹窗共用。
	modelListTab *ui.Signal[string]

	page     *ui.Signal[int]
	openID   *ui.Signal[string]
	darkMode *ui.Signal[bool]

	selSpeaker           *ui.Signal[string]
	selLine              *ui.Signal[int]
	scriptRole           *ui.Signal[string]  // 台词面板当前查看的角色：all 或说话人 ID
	nowLine              *ui.Signal[int]     // 播放头所在的台词，用于高亮
	scriptScroll         *ui.ScrollState     // 右侧台词表的滚动位置
	timelineScroll       *ui.ScrollState     // 底部时间轴的横向/纵向滚动位置
	timelineZoom         *ui.Signal[float64] // 时间轴缩放倍数
	playhead             *ui.Signal[float64]
	playheadTrack        *playhead.Tracker // 播放头显示插值，不是同步时钟（§11.3）
	videoPlaying         *ui.Signal[bool]  // 视频会话是否正在播放；播放按钮、播放头共用这一份状态
	player               *ui.Signal[*mediaPlayer.Player]
	playerPath           string // 当前 Player 打开的原始视频源
	playerSourceIdentity string // 视频与外部音轨集合签名；切换选择不改变它
	playbackIdentity     string // 当前视频源/外部音轨集合及选中音轨签名
	playbackError        *ui.Signal[string]
	muxer                export.Muxer
	audioPlayer          *ui.Signal[*mediaPlayer.Player]
	audioPlayingLabel    *ui.Signal[string] // 正在播的音频标签（声音样本 / 克隆试听…），空表示没在播
	generating           *ui.Signal[bool]

	query       *ui.Signal[string]
	voiceDetail *ui.Signal[*voice]

	voiceDeleteAsk     *ui.Signal[bool]
	voiceDeleteID      string
	voicePreviewID     *ui.Signal[string]
	voicePreviewPath   *ui.Signal[string]
	voicePreviewErr    *ui.Signal[string]
	voicePreviewCancel context.CancelFunc
	voicePreviewJob    int
	voicePeaksDone     bool

	projectDeleteAsk *ui.Signal[bool]
	projectDeleteID  string

	projectInfoOpen *ui.Signal[bool]

	cloneOpen       *ui.Signal[bool]
	closingClone    bool
	cloneStep       *ui.Signal[int]
	cloneMode       *ui.Signal[int]
	cloneRecordText *ui.Signal[string]
	recording       *ui.Signal[bool]
	recordSeconds   *ui.Signal[float64]
	recordLevel     *ui.Signal[float64]
	recordError     *ui.Signal[string]

	cloneSample      *ui.Signal[string]
	cloneName        *ui.Signal[string]
	cloneDesc        *ui.Signal[string]
	cloneLang        *ui.Signal[string]
	cloneSampleText  *ui.Signal[string]
	cloneForSpeaker  *ui.Signal[string]
	clonePreview     *ui.Signal[bool]
	cloneSynthesis   *ui.Signal[bool]
	cloneResultPath  *ui.Signal[string]
	cloneError       *ui.Signal[string]
	cloneUploadError *ui.Signal[string]
	cloneASRRunning  *ui.Signal[bool]   // 自动识别样本台词进行中
	cloneASRError    *ui.Signal[string] // 自动识别失败的原因
	cloneASRJob      int
	// 样本转写的取消：弹窗关掉时终止还在跑的识别，把引擎让给别的任务。
	cloneASRMu     sync.Mutex
	cloneASRCancel context.CancelFunc
	cloneASRToken  int
	// 保存前校验样本台词：与自动识别结果比对，避免声音克隆出来对不上文案。
	cloneCheckRunning  *ui.Signal[bool]
	cloneCheckMsg      *ui.Signal[string]
	cloneCheckGot      *ui.Signal[string]
	cloneCheckJob      int
	cloneAssign        *ui.Signal[bool]
	clonePreviewCancel context.CancelFunc
	clonePreviewJob    int

	// 文本转语音：文字 + 声音库里的音色，生成独立 WAV。
	ttsText       *ui.Signal[string]
	ttsVoiceID    *ui.Signal[string]
	ttsSampleID   *ui.Signal[string] // 正在试听样本的声音 ID
	ttsWorking    *ui.Signal[bool]
	ttsResultPath *ui.Signal[string]
	ttsDuration   *ui.Signal[float64]
	ttsPeaks      *ui.Signal[[]model.Peak]
	ttsError      *ui.Signal[string]
	ttsCancel     context.CancelFunc
	ttsJob        int

	// 视频改音色：一个视频 + 一个声音，按段换声后拼回整条音轨。
	dub           *ui.Signal[*model.Dub] // nil 表示还没有任务
	dubVoiceID    *ui.Signal[string]
	dubModelID    *ui.Signal[string]
	dubWorking    *ui.Signal[bool]
	dubStemAck    *ui.Signal[bool]   // 未接入分离时的显式知悉确认（§8.1）
	dubStage      *ui.Signal[string] // splitting / converting / assembling
	dubProgress   *ui.Signal[string]
	dubRatio      *ui.Signal[float64]
	dubError      *ui.Signal[string]
	dubErrorIndex int // 出错段的编号，0 表示不是段错误
	dubRetryOnly  int // 单段重试时的段编号，0 表示全部待处理段
	dubJob        int
	dubCancel     context.CancelFunc
	dubPlaying    *ui.Signal[bool]

	dubExporting    *ui.Signal[bool]
	dubExportRatio  *ui.Signal[float64]
	dubExportText   *ui.Signal[string]
	dubExportError  *ui.Signal[string]
	dubExportCancel context.CancelFunc
	dubExportJob    int
	// renderer 是按时间轴渲染成片的 Render Engine（与预览共用 Timeline Compiler）。
	renderer render.Renderer
	// mixCache 缓存时间轴混音结果，避免每次播放/导出都重新完整混音。
	mixCache *timeline.Cache

	exportDir *ui.Signal[string]
	// 配音视频导出：进行中标志 + 进度（0–1）+ 取消。
	exportWorking *ui.Signal[bool]
	exportRatio   *ui.Signal[float64]
	exportCancel  context.CancelFunc
}

type Application = app

func newApp() *app {
	a := &app{
		projects: ui.NewSignalFunc([]project(nil), nil),
		voices:   ui.NewSignalFunc([]voice(nil), nil),
		// 0 表示还没手动调过面板宽度：显示时按窗口宽的 50% 自动算。
		scriptPanelW:  ui.NewSignal(float32(0)),
		audioTrackSel: ui.NewSignal(audioTrackOriginal),
		modelListTab:  ui.NewSignal("tts"),

		// 新装先引导到声音库：克隆一个音色，再去转语音或改音色。
		page:     ui.NewSignal(pageVoices),
		openID:   ui.NewSignal(""),
		darkMode: ui.NewSignal(false),

		selSpeaker:        ui.NewSignal(""),
		selLine:           ui.NewSignal(0),
		scriptRole:        ui.NewSignal("all"),
		nowLine:           ui.NewSignal(0),
		scriptScroll:      ui.NewScrollState(),
		timelineScroll:    ui.NewScrollState(),
		timelineZoom:      ui.NewSignal(1.0),
		playhead:          ui.NewSignal(0.0),
		playheadTrack:     playhead.New(0), // 默认 250ms 采样周期
		videoPlaying:      ui.NewSignal(false),
		player:            ui.NewSignal[*mediaPlayer.Player](nil),
		playbackError:     ui.NewSignal(""),
		playback:          playback.New(func() playback.Backend { return playback.NewPlayerBackend() }),
		audition:          playback.New(func() playback.Backend { return playback.NewPlayerBackend() }),
		jobs:              jobs.New(nil),
		audioPlayer:       ui.NewSignal[*mediaPlayer.Player](nil),
		audioPlayingLabel: ui.NewSignal(""),
		generating:        ui.NewSignal(false),

		query:       ui.NewSignal(""),
		voiceDetail: ui.NewSignal[*voice](nil),

		voiceDeleteAsk:   ui.NewSignal(false),
		voicePreviewID:   ui.NewSignal(""),
		voicePreviewPath: ui.NewSignal(""),
		voicePreviewErr:  ui.NewSignal(""),

		projectDeleteAsk: ui.NewSignal(false),
		projectDeleteID:  "",
		projectInfoOpen:  ui.NewSignal(false),

		cloneOpen:         ui.NewSignal(false),
		cloneStep:         ui.NewSignal(0),
		cloneMode:         ui.NewSignal(cloneByUpload),
		cloneRecordText:   ui.NewSignal(cloneRecordPrompt),
		recording:         ui.NewSignal(false),
		recordSeconds:     ui.NewSignal(0.0),
		recordLevel:       ui.NewSignal(0.0),
		recordError:       ui.NewSignal(""),
		cloneSample:       ui.NewSignal(""),
		cloneName:         ui.NewSignal(""),
		cloneDesc:         ui.NewSignal(""),
		cloneLang:         ui.NewSignal("中文"),
		cloneSampleText:   ui.NewSignal(""),
		cloneForSpeaker:   ui.NewSignal(""),
		clonePreview:      ui.NewSignal(false),
		cloneSynthesis:    ui.NewSignal(false),
		cloneResultPath:   ui.NewSignal(""),
		cloneError:        ui.NewSignal(""),
		cloneAssign:       ui.NewSignal(true),
		cloneUploadError:  ui.NewSignal(""),
		cloneASRRunning:   ui.NewSignal(false),
		cloneASRError:     ui.NewSignal(""),
		cloneCheckRunning: ui.NewSignal(false),
		cloneCheckMsg:     ui.NewSignal(""),
		cloneCheckGot:     ui.NewSignal(""),

		ttsText:       ui.NewSignal(ttsDefaultText),
		ttsVoiceID:    ui.NewSignal(""),
		ttsSampleID:   ui.NewSignal(""),
		ttsWorking:    ui.NewSignal(false),
		ttsResultPath: ui.NewSignal(""),
		ttsDuration:   ui.NewSignal(0.0),
		ttsPeaks:      ui.NewSignalFunc([]model.Peak(nil), nil),
		ttsError:      ui.NewSignal(""),

		dub:            ui.NewSignal[*model.Dub](nil),
		dubVoiceID:     ui.NewSignal(""),
		dubModelID:     ui.NewSignal(""),
		dubWorking:     ui.NewSignal(false),
		dubStemAck:     ui.NewSignal(false),
		dubStage:       ui.NewSignal(""),
		dubProgress:    ui.NewSignal(""),
		dubRatio:       ui.NewSignal(0.0),
		dubError:       ui.NewSignal(""),
		dubPlaying:     ui.NewSignal(false),
		dubExporting:   ui.NewSignal(false),
		dubExportRatio: ui.NewSignal(0.0),
		dubExportText:  ui.NewSignal(""),
		dubExportError: ui.NewSignal(""),

		exportDir:     ui.NewSignal(defaultExportDir()),
		exportWorking: ui.NewSignal(false),
		exportRatio:   ui.NewSignal(0.0),

		engineState:           ui.NewSignal("尚未探测"),
		engineError:           ui.NewSignal(""),
		modelID:               ui.NewSignal("cosyvoice3_q8_0"),
		modelPath:             ui.NewSignal(""),
		modelDialogOpen:       ui.NewSignal(false),
		modelAvailable:        ui.NewSignal(false),
		modelAvailableIDs:     ui.NewSignalFunc([]string(nil), nil),
		modelError:            ui.NewSignal(""),
		modelErrorID:          ui.NewSignal(""),
		engineDevices:         ui.NewSignalFunc([]engine.Device(nil), nil),
		modelProgress:         ui.NewSignal(""),
		modelProgressRatio:    ui.NewSignal(0.0),
		downloadModelID:       ui.NewSignal(""),
		asrModelID:            ui.NewSignal(""),
		asrModelPath:          ui.NewSignal(""),
		recognizeOpen:         ui.NewSignal(false),
		recognizeAudioAssetID: ui.NewSignal(""),
		recognizing:           ui.NewSignal(false),
		recognizeStage:        ui.NewSignal(""),
		recognizeError:        ui.NewSignal(""),
		audioAnalysisWorking:  ui.NewSignal(false),
		audioAnalysisStage:    ui.NewSignal(""),
		samplePath:            ui.NewSignal(""),
		sampleInfo:            ui.NewSignal(""),
		samplePeaks:           ui.NewSignalFunc([]media.Peak(nil), nil),
	}
	// 历史栈上限遵循方案 §9.5：200 条 / 64MB，超出淘汰最早的命令并
	// 触发墓碑清理（清理前复核引用关系）。
	a.history = history.NewStack(history.DefaultLimit, history.DefaultMaxMem, a.evictTombstones)
	a.aligner = newTakeAligner()
	return a
}

func New(userData string) (*Application, error) {
	// 绿色软件的分类目录：<数据根>/db 存数据库，/models 存模型，
	// /engine 存引擎工作文件（含声音样本与日志），其余生成文件
	//（takes/tts/dubs/tracks/runtime）按各自子目录落在数据根下。
	st, err := store.Open(filepath.Join(userData, "db"))
	if err != nil {
		return nil, err
	}
	a := newApp()
	a.store, a.userData = st, userData
	a.media = media.New()
	// 注入对齐器依赖：开关读设置，模型标识随当前 TTS 模型变化（方案 §7.4）。
	if a.aligner != nil {
		a.aligner.bind(a.alignmentSetting, func() string { return a.modelID.Peek() })
	}
	a.downloader = download.New(userData) // download 包内部自己拼 models/ 子目录
	if r, err := voicerec.NewRecorder(); err == nil {
		a.recorder = r
	}
	manager := engine.New(filepath.Join(userData, "engine"), platform.ResolveEngineDir())
	a.engine = manager
	projects, voices, err := st.Load()
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("读取本地数据库失败: %w", err)
	}
	// 旧项目没有统一的 Timeline/Assets，打开时按旧字段迁移一次并持久化。
	// MigrateAll 幂等：已有 Timeline 的项目原样跳过，没有变化就不写库。
	changedCount, migrateErr := store.MigrateAll(projects, nil)
	needsSave := migrateErr == nil && changedCount > 0
	for i := range projects {
		// 版本记录存在但时间轴上没有对应轨道时补建整轨轨道，否则该版本
		// 在界面上点不动、预览也会因为没有启用音频而重建失败。
		if store.EnsureAudioTrackTracks(&projects[i]) {
			needsSave = true
		}
		if normalizeAudioVersionTracks(&projects[i]) {
			needsSave = true
		}
	}
	if needsSave {
		_ = st.Save(projects, voices)
	}
	a.projects.Set(projects)
	a.voices.Set(voices)
	if !platform.Supported() {
		a.engineState.Set("unsupported")
		a.engineError.Set("当前系统暂不支持本地语音引擎")
	} else if manager.EnginePath() == "" {
		a.engineState.Set("engineMissing")
		a.engineError.Set("未找到本地语音引擎；检查安装包或设置 DubMan_AUDIOCPP_DIR")
	} else {
		devices, backend, probeErr := manager.Probe(context.Background())
		a.engineDevices.Set(devices)
		if probeErr != nil {
			if errors.Is(probeErr, engine.ErrEngineMissing) {
				a.engineState.Set("engineMissing")
			} else {
				a.engineState.Set("failed")
			}
			a.engineError.Set(probeErr.Error())
		} else if backend == "cpu" {
			a.engineState.Set("CPU 后端可用")
		} else {
			a.engineState.Set(backend + " 后端可用")
		}
	}
	if v, err := st.GetSetting("model_id"); err == nil && v != "" {
		a.modelID.Set(v)
	}
	a.modelPath.Set(a.downloader.Path(a.modelID.Peek()))
	var installedModels []string
	for _, model := range download.Models {
		if _, err := os.Stat(a.downloader.Path(model.ID)); err == nil {
			installedModels = append(installedModels, model.ID)
		}
	}
	a.modelAvailableIDs.Set(installedModels)
	a.modelAvailable.Set(a.modelIsAvailable(a.modelID.Peek()))
	if family, ok := download.ModelFamily(a.modelID.Peek()); ok {
		a.engine.SetModel(a.modelPath.Peek(), family, "DubMan")
	}
	a.asrModelID.Set(download.DefaultModelID("asr"))
	if v, err := st.GetSetting("asr_model_id"); err == nil && download.ModelTask(v) == "asr" {
		a.asrModelID.Set(v)
	}
	a.asrModelPath.Set(a.downloader.Path(a.asrModelID.Peek()))
	a.syncASRModel()
	if v, err := st.GetSetting("script_panel_w"); err == nil && v != "" {
		if w, err := strconv.ParseFloat(v, 32); err == nil && w > 0 {
			// 上限随窗口大小变化，这里只钳下限；显示时由 MaxWidth 兜底。
			a.scriptPanelW.Set(max(float32(w), scriptPanelMinW))
		}
	}
	if v, err := st.GetSetting("export_dir"); err == nil && v != "" {
		a.exportDir.Set(v)
	}
	if v, err := st.GetSetting("theme"); err == nil {
		a.darkMode.Set(v == "dark")
	}
	a.timelineMixer = mixer.NewFFmpeg("")
	a.muxer = export.NewFFmpeg("")
	a.mixCache = timeline.NewCache(filepath.Join(userData, "mixcache"))
	a.renderer = newRenderer("", a.mixCache)
	a.dubModelID.Set(defaultDubModel(a.modelAvailableIDs.Peek()))
	if id := a.dubModelID.Peek(); id != "" {
		if v, err := st.GetSetting("dub_model_id"); err == nil && v != "" && a.modelIsAvailable(v) {
			a.dubModelID.Set(v)
		}
		a.syncDubModel()
	}
	dubs, err := st.LoadDubs()
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("读取改音色任务失败: %w", err)
	}
	if len(dubs) > 0 {
		latest := dubs[len(dubs)-1]
		a.dub.Set(&latest)
		if id := latest.VoiceID; id != "" {
			if _, ok := findVoiceIn(a.voices.Peek(), id); ok {
				a.dubVoiceID.Set(id)
			}
		}
	}
	return a, nil
}

func (a *app) View() { a.view() }

func (a *app) Close() error {
	a.cancelGeneration()
	a.cancelRecognition()
	if a.audioAnalysisCancel != nil {
		a.audioAnalysisCancel()
	}
	a.closeClone()
	a.cancelTTS()
	a.stopTTSSample()
	a.clearTTSResult()
	a.cancelDub()
	a.cancelDubExport()
	a.closePlayer()
	if a.playback != nil {
		a.playback.Close()
	}
	if a.audition != nil {
		a.audition.Close()
	}
	if a.jobs != nil {
		a.jobs.Close()
	}
	// 项目关闭时执行历史栈的墓碑清理（方案 §9.5：物理清理延后到此刻）。
	if a.history != nil {
		a.history.Close()
	}
	if a.downloadCancel != nil {
		a.downloadCancel()
	}
	if a.engine != nil {
		a.engine.Close()
	}
	if a.store != nil {
		return a.store.Close()
	}
	return nil
}

func (a *app) persist() {
	if a.store == nil {
		return
	}
	if err := a.store.Save(a.projects.Peek(), a.voices.Peek()); err != nil {
		a.engineError.Set("保存失败：" + err.Error())
	}
}

func findProject(list []project, id string) (project, bool) {
	for _, p := range list {
		if p.ID == id {
			return p, true
		}
	}
	return project{}, false
}

func (a *app) currentGet() project {
	p, _ := findProject(a.projects.Get(), a.openID.Get())
	return p
}

func (a *app) currentPeek() project {
	p, _ := findProject(a.projects.Peek(), a.openID.Peek())
	return p
}

func (a *app) update(fn func(*project)) {
	id := a.openID.Peek()
	list := append([]project(nil), a.projects.Peek()...)
	for i := range list {
		if list[i].ID == id {
			fn(&list[i])
			list[i].Updated = "刚刚"
			a.projects.Set(list)
			a.persist()
			return
		}
	}
}

func (a *app) updateSpeaker(id string, fn func(*speaker)) {
	a.update(func(p *project) {
		oldVoice := ""
		for i := range p.Speakers {
			if p.Speakers[i].ID == id {
				oldVoice = p.Speakers[i].VoiceID
				fn(&p.Speakers[i])
				break
			}
		}
		currentVoice := ""
		for i := range p.Speakers {
			if p.Speakers[i].ID == id {
				currentVoice = p.Speakers[i].VoiceID
				break
			}
		}
		if oldVoice != currentVoice {
			for i := range p.Lines {
				ln := &p.Lines[i]
				if ln.SpeakerID == id {
					invalidateLineTakes(ln)
				}
			}
		}
	})
}

func (a *app) updateLine(id int, fn func(*line)) {
	a.update(func(p *project) {
		for i := range p.Lines {
			ln := &p.Lines[i]
			if ln.ID != id {
				continue
			}
			oldText := ln.Text
			fn(ln)
			if ln.Text != oldText {
				invalidateLineTakes(ln)
			}
			return
		}
	})
}

func (a *app) findVoice(id string) (voice, bool) {
	for _, v := range a.voices.Get() {
		if v.ID == id {
			return v, true
		}
	}
	return voice{}, false
}
