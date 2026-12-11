package app

import (
	"context"
	"errors"
	"fmt"
	"os"

	"DubMan/internal/download"
	"DubMan/internal/engine"
	"DubMan/internal/export"
	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/platform"
	"DubMan/internal/store"
	"DubMan/internal/voicerec"

	"github.com/egoist/mygo/audio"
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
	store              *store.Store
	engine             engine.Service
	media              *media.Service
	downloader         *download.Downloader
	recorder           voicerec.Recorder
	userData           string
	engineState        *ui.Signal[string]
	engineError        *ui.Signal[string]
	modelID            *ui.Signal[string]
	modelPath          *ui.Signal[string]
	modelDialogOpen    *ui.Signal[bool]
	modelAvailable     *ui.Signal[bool]
	modelAvailableIDs  *ui.Signal[[]string]
	modelError         *ui.Signal[string]
	modelErrorID       *ui.Signal[string]
	engineDevices      *ui.Signal[[]engine.Device]
	modelProgress      *ui.Signal[string]
	modelProgressRatio *ui.Signal[float64]
	downloadModelID    *ui.Signal[string]
	generationCancel   func()
	downloadCancel     context.CancelFunc
	samplePath         *ui.Signal[string] // 选中的样本原文件，试听直接播放它
	sampleRefPath      string             // 按需生成一次、供引擎使用的短 WAV
	sampleRefOwned     bool               // 参考 WAV 是否为应用生成的临时文件
	sampleSourceOwned  bool               // 样本是否为应用自己产生的临时文件（录音）
	sampleInfo         *ui.Signal[string]
	samplePeaks        *ui.Signal[[]media.Peak]
	recordPath         string
	recordCancel       context.CancelFunc
	recordJob          int

	projects *ui.Signal[[]project]
	voices   *ui.Signal[[]voice]

	page     *ui.Signal[int]
	openID   *ui.Signal[string]
	darkMode *ui.Signal[bool]

	selSpeaker   *ui.Signal[string]
	selLine      *ui.Signal[int]
	scriptRole   *ui.Signal[string] // 台词面板当前查看的角色：all 或说话人 ID
	nowLine      *ui.Signal[int]    // 播放头所在的台词，用于高亮
	scriptScroll *ui.ScrollState    // 右侧台词表的滚动位置
	playhead     *ui.Signal[float64]
	player       *ui.Signal[*ui.VideoPlayer]
	audioPlayer  *ui.Signal[*audio.Player]
	generating   *ui.Signal[bool]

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

	cloneOpen       *ui.Signal[bool]
	closingClone    bool
	cloneStep       *ui.Signal[int]
	cloneMode       *ui.Signal[int]
	cloneRecordText *ui.Signal[string]
	recording       *ui.Signal[bool]
	recordSeconds   *ui.Signal[float64]
	recordLevel     *ui.Signal[float64]
	recordError     *ui.Signal[string]

	cloneSample        *ui.Signal[string]
	cloneName          *ui.Signal[string]
	cloneDesc          *ui.Signal[string]
	cloneLang          *ui.Signal[string]
	cloneSampleText    *ui.Signal[string]
	cloneForSpeaker    *ui.Signal[string]
	clonePreview       *ui.Signal[bool]
	cloneSynthesis     *ui.Signal[bool]
	cloneResultPath    *ui.Signal[string]
	cloneError         *ui.Signal[string]
	cloneUploadError   *ui.Signal[string]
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
	muxer           export.Muxer

	exportDir *ui.Signal[string]

	nextProject int
}

type Application = app

func newApp() *app {
	return &app{
		projects: ui.NewSignalFunc([]project(nil), nil),
		voices:   ui.NewSignalFunc([]voice(nil), nil),

		// 新装先引导到声音库：克隆一个音色，再去转语音或改音色。
		page:     ui.NewSignal(pageVoices),
		openID:   ui.NewSignal(""),
		darkMode: ui.NewSignal(false),

		selSpeaker:   ui.NewSignal(""),
		selLine:      ui.NewSignal(0),
		scriptRole:   ui.NewSignal("all"),
		nowLine:      ui.NewSignal(0),
		scriptScroll: ui.NewScrollState(),
		playhead:     ui.NewSignal(0.0),
		player:       ui.NewSignal[*ui.VideoPlayer](nil),
		audioPlayer:  ui.NewSignal[*audio.Player](nil),
		generating:   ui.NewSignal(false),

		query:       ui.NewSignal(""),
		voiceDetail: ui.NewSignal[*voice](nil),

		voiceDeleteAsk:   ui.NewSignal(false),
		voicePreviewID:   ui.NewSignal(""),
		voicePreviewPath: ui.NewSignal(""),
		voicePreviewErr:  ui.NewSignal(""),

		cloneOpen:        ui.NewSignal(false),
		cloneStep:        ui.NewSignal(0),
		cloneMode:        ui.NewSignal(cloneByUpload),
		cloneRecordText:  ui.NewSignal(cloneRecordPrompt),
		recording:        ui.NewSignal(false),
		recordSeconds:    ui.NewSignal(0.0),
		recordLevel:      ui.NewSignal(0.0),
		recordError:      ui.NewSignal(""),
		cloneSample:      ui.NewSignal(""),
		cloneName:        ui.NewSignal(""),
		cloneDesc:        ui.NewSignal(""),
		cloneLang:        ui.NewSignal("中文"),
		cloneSampleText:  ui.NewSignal(""),
		cloneForSpeaker:  ui.NewSignal(""),
		clonePreview:     ui.NewSignal(false),
		cloneSynthesis:   ui.NewSignal(false),
		cloneResultPath:  ui.NewSignal(""),
		cloneError:       ui.NewSignal(""),
		cloneAssign:      ui.NewSignal(true),
		cloneUploadError: ui.NewSignal(""),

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
		dubStage:       ui.NewSignal(""),
		dubProgress:    ui.NewSignal(""),
		dubRatio:       ui.NewSignal(0.0),
		dubError:       ui.NewSignal(""),
		dubPlaying:     ui.NewSignal(false),
		dubExporting:   ui.NewSignal(false),
		dubExportRatio: ui.NewSignal(0.0),
		dubExportText:  ui.NewSignal(""),
		dubExportError: ui.NewSignal(""),

		exportDir: ui.NewSignal(defaultExportDir()),

		engineState:        ui.NewSignal("尚未探测"),
		engineError:        ui.NewSignal(""),
		modelID:            ui.NewSignal("cosyvoice3_q8_0"),
		modelPath:          ui.NewSignal(""),
		modelDialogOpen:    ui.NewSignal(false),
		modelAvailable:     ui.NewSignal(false),
		modelAvailableIDs:  ui.NewSignalFunc([]string(nil), nil),
		modelError:         ui.NewSignal(""),
		modelErrorID:       ui.NewSignal(""),
		engineDevices:      ui.NewSignalFunc([]engine.Device(nil), nil),
		modelProgress:      ui.NewSignal(""),
		modelProgressRatio: ui.NewSignal(0.0),
		downloadModelID:    ui.NewSignal(""),
		samplePath:         ui.NewSignal(""),
		sampleInfo:         ui.NewSignal(""),
		samplePeaks:        ui.NewSignalFunc([]media.Peak(nil), nil),
	}
}

func New(userData string) (*Application, error) {
	st, err := store.Open(userData)
	if err != nil {
		return nil, err
	}
	a := newApp()
	a.store, a.userData = st, userData
	a.media = media.New()
	// 引擎工作文件（voices、logs）和下载的模型放在开发版与发布版共用的
	// 目录里，避免同一个模型被两份重复下载。
	shared := platform.ResolveSharedDir(userData)
	a.downloader = download.New(shared)
	if r, err := voicerec.NewRecorder(); err == nil {
		a.recorder = r
	}
	manager := engine.New(shared, platform.ResolveEngineDir())
	a.engine = manager
	projects, voices, err := st.Load()
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("读取本地数据库失败: %w", err)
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
	if v, err := st.GetSetting("export_dir"); err == nil && v != "" {
		a.exportDir.Set(v)
	}
	if v, err := st.GetSetting("theme"); err == nil {
		a.darkMode.Set(v == "dark")
	}
	a.muxer = export.NewFFmpeg("")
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
	a.closeClone()
	a.cancelTTS()
	a.stopTTSSample()
	a.clearTTSResult()
	a.cancelDub()
	a.cancelDubExport()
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
					ln.Status, ln.TakeVoice, ln.TakePath, ln.TakeDuration, ln.TakeError = takePending, "", "", 0, ""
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
				ln.Status, ln.TakeVoice, ln.TakePath, ln.TakeDuration, ln.TakeError = takePending, "", "", 0, ""
			}
			return
		}
	})
}

func (a *app) voiceLabel(id string) string {
	v, _ := a.findVoice(id)
	return v.Name
}

func (a *app) findVoice(id string) (voice, bool) {
	for _, v := range a.voices.Get() {
		if v.ID == id {
			return v, true
		}
	}
	return voice{}, false
}
