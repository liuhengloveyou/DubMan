package timeline

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"DubMan/internal/model"
)

// MixerVersion 标识混音算法/参数版本。算法变化（如 filter 结构、
// 内部采样率）时递增它，使旧缓存自动失效。
// v3：编译输出时长改为内容结束时间（方案 §5.10），不再按节目时长截断，
// 旧缓存里被截断的尾音必须全部作废。
const MixerVersion = 3

// contentHashLimit 是做内容哈希的文件大小上限。超过它只组合
// 大小 + 修改时间 + 素材 Revision：完整整轨 WAV 可能上 GB，
// 每次编辑都全量哈希不可接受，Revision 弥补时间戳精度不足。
const contentHashLimit = 16 << 20 // 16MB

// CacheKey 唯一标识一次混音结果。任一因子变化都会得到不同的键。
type CacheKey struct {
	ProjectID          string
	TimelineVersion    int64
	MixerVersion       int
	ContentFingerprint string
}

// String 返回稳定的十六进制键串。
func (k CacheKey) String() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%d\x00%d\x00%s", k.ProjectID, k.TimelineVersion, k.MixerVersion, k.ContentFingerprint)
	return hex.EncodeToString(h.Sum(nil))[:24]
}

// Cache 管理时间轴混音结果的缓存文件。
type Cache struct {
	dir string

	// hashMu/hashCache 缓存小文件的内容哈希，键为路径。
	// 命中条件是文件大小与修改时间都没变；变更后重新读取。
	// 并发安全：ProjectCacheKey 可能被预览与导出同时调用。
	hashMu    sync.Mutex
	hashCache map[string]hashEntry
}

type hashEntry struct {
	size  int64
	modNS int64
	rev   int64
	hash  string
}

func NewCache(dir string) *Cache { return &Cache{dir: dir, hashCache: map[string]hashEntry{}} }

// Path 返回某个键对应的缓存文件路径。
func (c *Cache) Path(key CacheKey) string {
	return filepath.Join(c.dir, "mix-"+key.String()+".wav")
}

// Get 返回命中缓存的有效文件；未命中或文件不存在返回 ok=false。
func (c *Cache) Get(key CacheKey) (string, bool) {
	path := c.Path(key)
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() == 0 {
		return "", false
	}
	return path, true
}

// Put 把新生成的混音文件原子替换进缓存。
func (c *Cache) Put(key CacheKey, src string) (string, error) {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return "", err
	}
	dst := c.Path(key)
	tmp := dst + ".partial"
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return dst, nil
}

// Invalidate 清空全部混音缓存（时间轴被重置或项目删除时调用）。
// 缓存文件可由 CompileAudio 随时再生，删除是安全的。projectID 参数保留
// 以便未来做按项目精确清理，当前实现清空整个缓存目录。
func (c *Cache) Invalidate(projectID string) error {
	_ = projectID
	entries, err := os.ReadDir(c.dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() && len(e.Name()) >= 4 && e.Name()[:4] == "mix-" {
			_ = os.Remove(filepath.Join(c.dir, e.Name()))
		}
	}
	return nil
}

// assetFingerprint 计算单个素材的稳定指纹。
//
//   - 小文件（≤16MB）：sha256 文件内容。方案 §10 明确“只用文件大小和
//     修改时间是轻量缓存指纹，不足以防止同大小同时间戳替换”，因此
//     逐句配音这类小素材必须以内容为准。结果按大小+修改时间+Revision
//     缓存，没变的文件不重复读取。
//   - 大文件：sha256(路径, 大小, 修改时间, Revision)。
func (c *Cache) assetFingerprint(a model.Asset) string {
	st, err := os.Stat(a.Path)
	if err != nil || st.IsDir() {
		return "file=missing;"
	}
	size, modNS := st.Size(), st.ModTime().UnixNano()
	if size <= contentHashLimit {
		return "content=" + c.contentHash(a.Path, size, modNS, a.Revision)
	}
	h := sha256.New()
	fmt.Fprintf(h, "large=%s,%d,%d,%d", a.Path, size, modNS, a.Revision)
	return "large=" + hex.EncodeToString(h.Sum(nil))[:24]
}

func (c *Cache) contentHash(path string, size, modNS, rev int64) string {
	c.hashMu.Lock()
	e, ok := c.hashCache[path]
	c.hashMu.Unlock()
	if ok && e.size == size && e.modNS == modNS && e.rev == rev {
		return e.hash
	}
	data, err := os.ReadFile(path)
	var hexed string
	if err != nil {
		hexed = "read-error"
	} else {
		sum := sha256.Sum256(data)
		hexed = hex.EncodeToString(sum[:])
	}
	c.hashMu.Lock()
	c.hashCache[path] = hashEntry{size: size, modNS: modNS, rev: rev, hash: hexed}
	c.hashMu.Unlock()
	return hexed
}

// ProjectCacheKey fingerprints the complete mix input, not only the manually
// maintained timeline version. This prevents stale previews when an asset is
// replaced in place or a clip field changes without a version increment.
func (c *Cache) ProjectCacheKey(p model.Project) CacheKey {
	h := sha256.New()
	fmt.Fprintf(h, "duration=%d;", p.Timeline.DurationNS)
	for _, tr := range p.Timeline.Tracks {
		fmt.Fprintf(h, "track=%q,%q,%q,%t,%t,%.17g;", tr.ID, tr.Name, tr.Type, tr.Enabled, tr.Muted, tr.Volume)
		for _, cl := range tr.Clips {
			fmt.Fprintf(h, "clip=%q,%q,%q,%d,%d,%d,%.17g,%.17g,%d,%d,%t;",
				cl.ID, cl.AssetID, cl.LineID, cl.StartNS, cl.SourceInNS, cl.SourceOutNS,
				cl.EffectivePlaybackRate(), cl.Volume, cl.FadeInNS, cl.FadeOutNS, cl.Enabled)
		}
	}
	assets := append([]model.Asset(nil), p.Assets...)
	sort.Slice(assets, func(i, j int) bool { return assets[i].ID < assets[j].ID })
	for _, asset := range assets {
		fmt.Fprintf(h, "asset=%q,%q,%q,%d,%d;", asset.ID, asset.Type, asset.Path, asset.DurationNS, asset.Revision)
		fmt.Fprintf(h, "%s", c.assetFingerprint(asset))
	}
	return CacheKey{
		ProjectID:          p.ID,
		TimelineVersion:    p.Timeline.Version,
		MixerVersion:       MixerVersion,
		ContentFingerprint: hex.EncodeToString(h.Sum(nil)),
	}
}
