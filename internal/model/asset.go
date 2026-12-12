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

// Derivation 记录素材的派生链：这个文件由哪个模型、基于哪个源素材生成。
// 文本直接合成的素材（TTS take）没有 SourceAssetID，只有模型与参数信息。
// 派生链断裂（SourceAssetID 在项目中不存在）时，该素材不得参与混音。
type Derivation struct {
	SourceAssetID string `json:"sourceAssetId,omitempty"`
	// SourceInNS / SourceOutNS 是派生时使用的源素材内部区间；文本合成时为 0。
	SourceInNS   int64  `json:"sourceInNS,omitempty"`
	SourceOutNS  int64  `json:"sourceOutNS,omitempty"`
	Model        string `json:"model,omitempty"`
	ModelVersion string `json:"modelVersion,omitempty"`
	// Params 是影响输出的全部参数的稳定序列化（如输入签名）。
	Params string `json:"params,omitempty"`
	TaskID string `json:"taskId,omitempty"`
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

	// Revision 在素材内容被原地替换时递增，作为缓存指纹的一部分。
	// 只用文件大小 + 修改时间不足以防止同大小同时间戳的替换。
	Revision int64

	// DerivedFrom 记录模型派生链；原始导入/录制的素材为 nil。
	DerivedFrom *Derivation

	CreatedAt int64
}

// AudioAsset 报告这是否是一个带有效路径的音频素材。
// 文件是否真实存在由调用方用 os.Stat 检查，模型层保持纯粹。
func (a Asset) AudioAsset() bool { return a.Type == AssetAudio && a.Path != "" }
