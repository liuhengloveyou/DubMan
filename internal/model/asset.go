package model

// AssetType 区分素材是视频还是音频。
type AssetType string

const (
	AssetVideo AssetType = "video"
	AssetAudio AssetType = "audio"
)

// AudioFormat 描述素材的音频参数，用于混音前的格式对齐。
type AudioFormat struct {
	SampleRate int
	Channels   int
	BitDepth   int
	Codec      string
}

// Asset 是一个实际存在的媒体文件。
//
// 设计原则：素材与时间轴片段分离。一个音频素材可以被时间轴上多个 Clip
// 引用；Line.TakePath 之类的业务字段只是引用，不等于素材本身。
type Asset struct {
	ID   string
	Type AssetType
	Name string
	Path string

	DurationNS int64

	Audio *AudioFormat

	CreatedAt int64
}

// AudioAsset 报告这是否是一个带有效路径的音频素材。
// 文件是否真实存在由调用方用 os.Stat 检查，模型层保持纯粹。
func (a Asset) AudioAsset() bool { return a.Type == AssetAudio && a.Path != "" }
