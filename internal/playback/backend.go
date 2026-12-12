// Package playback 提供统一的播放生命周期管理。
//
// 所有声音输出（TTS 试听、VC 试听、声音样本、视频配音跟随、整轨试听）
// 都通过 Controller 完成，避免多个播放器各自管理状态造成声音重叠、
// 停止不彻底和旧回调污染新会话。
package playback

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/egoist/mygo/audio"
)

// Source 是一次播放所需的数据，由调用方（时间轴编译器或试听入口）生成。
// 第一阶段只用到 AudioPath；VideoPath / DurationNS 为视频同步预留。
type Source struct {
	// AudioPath remains for standalone audio previews during migration.
	AudioPath string
	// VideoPath opens the master media session; AudioTracks are attached to it.
	VideoPath string
	AudioTracks []AudioTrackSource
	SelectedAudioTrack string
	// StartPaused opens the session on its first frame without starting playback.
	StartPaused bool
	DurationNS int64
}

// Backend 是播放后端。Controller 只依赖这个接口，真正的音频输出
// （mygo audio.Player、未来的视频同步后端、测试用假后端）各自实现。
type Backend interface {
	Open(ctx context.Context, source Source) error
	Play() error
	Pause() error
	Stop() error
	SeekNS(positionNS int64) error
	PositionNS() int64
	DurationNS() int64
	SetVolume(volume float64) error
	SetMuted(muted bool) error
	SetRate(rate float64) error
	// OnEnd 注册播放到末尾的回调，返回注销函数。
	OnEnd(fn func()) (off func())
	Close() error
}

// AudioBackend 用 mygo 的 audio.Player 播放一个音频文件。
type AudioBackend struct {
	player *audio.Player
	volume float64
	muted  bool
}

// 确保接口实现在编译期检查。
var _ Backend = (*AudioBackend)(nil)

func NewAudioBackend() *AudioBackend { return &AudioBackend{volume: 1} }

// Player 返回底层播放器，仅供 UI 作为“是否在播”的信号镜像读取；
// 播放控制必须通过 Controller，不要直接操作返回的播放器。
func (b *AudioBackend) Player() *audio.Player { return b.player }

func (b *AudioBackend) Open(ctx context.Context, source Source) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if source.AudioPath == "" {
		return errors.New("播放源缺少音频路径")
	}
	f, err := os.Open(source.AudioPath)
	if err != nil {
		return err
	}
	p, err := audio.OpenStream(f)
	if err != nil {
		// OpenStream 失败时不会接管文件，这里显式关闭。
		_ = f.Close()
		return err
	}
	b.player = p
	b.applyVolume()
	return nil
}

func (b *AudioBackend) Play() error {
	if b.player == nil {
		return errors.New("播放器未打开")
	}
	b.player.Play()
	return nil
}

func (b *AudioBackend) Pause() error {
	if b.player != nil {
		b.player.Pause()
	}
	return nil
}

func (b *AudioBackend) Stop() error {
	if b.player != nil {
		b.player.Stop()
	}
	return nil
}

func (b *AudioBackend) SeekNS(positionNS int64) error {
	if b.player != nil {
		b.player.Seek(time.Duration(positionNS))
	}
	return nil
}

func (b *AudioBackend) PositionNS() int64 {
	if b.player == nil {
		return 0
	}
	return int64(b.player.Position())
}

func (b *AudioBackend) DurationNS() int64 {
	if b.player == nil {
		return 0
	}
	return int64(b.player.Duration())
}

func (b *AudioBackend) SetVolume(volume float64) error {
	b.volume = volume
	b.applyVolume()
	return nil
}

func (b *AudioBackend) SetMuted(muted bool) error {
	b.muted = muted
	b.applyVolume()
	return nil
}

// SetRate 以保音高方式微调实时播放速度，用于校正视频/音频时钟的微小漂移。
func (b *AudioBackend) SetRate(rate float64) error {
	if b.player == nil { return nil }
	if rate < 0.98 { rate = 0.98 }
	if rate > 1.02 { rate = 1.02 }
	b.player.SetPreservesPitch(true).SetSpeed(rate)
	return nil
}

func (b *AudioBackend) applyVolume() {
	if b.player == nil {
		return
	}
	v := b.volume
	if b.muted {
		v = 0
	}
	b.player.SetVolume(v)
}

func (b *AudioBackend) OnEnd(fn func()) func() {
	if b.player == nil {
		return func() {}
	}
	return b.player.OnEnd(fn)
}

func (b *AudioBackend) Close() error {
	if b.player != nil {
		b.player.Close()
		b.player = nil
	}
	return nil
}
