package timeline

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

// MixerVersion 标识混音算法/参数版本。算法变化（如 filter 结构、
// 内部采样率）时递增它，使旧缓存自动失效。
const MixerVersion = 1

// CacheKey 唯一标识一次混音结果。任一因子变化都会得到不同的键。
type CacheKey struct {
	ProjectID      string
	TimelineVersion int64
	MixerVersion    int
}

// String 返回稳定的十六进制键串。
func (k CacheKey) String() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%d\x00%d", k.ProjectID, k.TimelineVersion, k.MixerVersion)
	return hex.EncodeToString(h.Sum(nil))[:24]
}

// Cache 管理时间轴混音结果的缓存文件。
type Cache struct {
	dir string
}

func NewCache(dir string) *Cache { return &Cache{dir: dir} }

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
